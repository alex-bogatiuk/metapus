// Package price_list loads suppliers' price lists into the register of their
// offers. check and load read the file alike into staging tables of the run's
// transaction, compare it with the present offers there and differ only in
// what follows: load writes the outcome.
package price_list

import (
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"time"

	"github.com/shopspring/decimal"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/part_brand"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/part_brand_synonym"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/price_list_load"
	core "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/price_list"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/supplier_offers"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/importing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/operation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/information"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Services write what a load keeps besides the offers: each is the service of
// a registered catalog or document for the user of ctx.
type Services struct {
	Brands    func(context.Context) (*domain.CatalogService[*part_brand.PartBrand], error)
	Synonyms  func(context.Context) (*domain.CatalogService[*part_brand_synonym.PartBrandSynonym], error)
	Documents func(context.Context) (domain.DocumentService[*price_list_load.PriceListLoad], error)
}

const (
	_batch  = 10_000
	_sample = 5 // rows shown next to the headers
)

// Sample is what the form maps the columns by.
type Sample struct {
	FileName string     `json:"fileName"`
	Headers  []string   `json:"headers"`
	Rows     [][]string `json:"rows"`
}

// Columns shows the headers of the file and its first rows.
func Columns(ctx context.Context, p core.Params) (processing.Result, error) {
	sample, err := importing.SampleTemporary(ctx, p.File, _sample)
	if err != nil {
		return processing.Result{}, err
	}
	return processing.Output("", Sample{FileName: sample.Name, Headers: sample.Headers, Rows: sample.Rows})
}

// Check reads the whole file and reports what loading it would change.
func Check(ctx context.Context, run operation.Run[core.Params]) (processing.Result, error) {
	l, err := read(ctx, run)
	if err != nil {
		return processing.Result{}, err
	}
	return processing.Output(l.report.Message(), l.report)
}

// Load reads the file again and writes the offers, the decisions on brands and
// the document in the transaction of the run. The document has the ID of the
// run, so that a run never leaves two.
func (s Services) Load(ctx context.Context, run operation.Run[core.Params]) (processing.Result, error) {
	l, err := read(ctx, run)
	if err != nil {
		return processing.Result{}, err
	}
	if l.report.Offers()+l.report.Held == 0 {
		return processing.Result{}, apperror.NewValidation("В файле нет предложений, которые можно загрузить. Проверьте прайс и решения по брендам")
	}
	rate, err := rate(ctx, run.Options)
	if err != nil {
		return processing.Result{}, err
	}
	run.Advance(func(p *operation.Progress) { p.Phase = "Запись предложений" })
	if err := l.brands.save(ctx, s); err != nil {
		return processing.Result{}, err
	}
	if run.Options.LoadMode() == price_list_load.Replace {
		_, err = supplier_offers.Register.Replace(ctx, information.Filter{"supplier_id": run.Options.SupplierID}, l.records(ctx, true))
	} else {
		_, err = supplier_offers.Register.Load(ctx, l.records(ctx, false))
	}
	if err != nil {
		return processing.Result{}, err
	}
	run.Advance(func(p *operation.Progress) { p.Applied = int64(l.report.Added + l.report.Changed + l.report.Removed) })
	if err := l.record(ctx, run, rate, s); err != nil {
		return processing.Result{}, err
	}
	return processing.Output(l.report.Message(), l.report)
}

type loading struct {
	params   core.Params
	fileName string
	brands   *brands
	report   core.Report
	today    types.Date
}

const (
	_linesTable = "mp_price_lines"
	_staging    = `
		CREATE TEMP TABLE mp_price_lines (
			line INT, article TEXT, brand_id UUID, name TEXT, price BIGINT, stock BIGINT, stock_known BOOLEAN,
			delivery_days BIGINT, multiplicity BIGINT, probability BIGINT
		) ON COMMIT DROP;
		CREATE TEMP TABLE mp_price_offers (
			seq INT PRIMARY KEY, line INT, article TEXT, brand_id UUID, state TEXT, kept BOOLEAN, old_price BIGINT, new_price BIGINT, new_name TEXT,
			name TEXT, price BIGINT, currency_id UUID, stock BIGINT, stock_known BOOLEAN,
			delivery_days BIGINT, multiplicity BIGINT, probability BIGINT, actual_on DATE
		) ON COMMIT DROP`
	// One line stays of an article and brand: the readable, the cheapest, with
	// the larger stock, the first. It is compared with the present offer, which
	// a kept one repeats.
	_compare = `
		INSERT INTO mp_price_offers
		SELECT (row_number() OVER ())::int, c.line, c.article, c.brand_id, c.state, k.kept, c.old_price, c.price, c.name,
			CASE WHEN k.kept THEN c.old_name ELSE c.name END, CASE WHEN k.kept THEN c.old_price ELSE c.price END,
			CASE WHEN k.kept THEN c.old_currency ELSE $2 END, CASE WHEN k.kept THEN c.old_stock ELSE c.stock END,
			CASE WHEN k.kept THEN c.old_known ELSE c.stock_known END, CASE WHEN k.kept THEN c.old_days ELSE c.delivery_days END,
			CASE WHEN k.kept THEN c.old_multiplicity ELSE c.multiplicity END, CASE WHEN k.kept THEN c.old_probability ELSE c.probability END,
			CASE WHEN k.kept THEN c.old_actual ELSE $5::date END
		FROM (
			SELECT b.*, o.price AS old_price, o.name AS old_name, o.currency_id AS old_currency, o.stock AS old_stock, o.stock_known AS old_known,
				o.delivery_days AS old_days, o.multiplicity AS old_multiplicity, o.probability AS old_probability, o.actual_on AS old_actual,
				CASE
					WHEN o.supplier_id IS NULL THEN CASE WHEN b.price IS NOT NULL THEN 'new' END
					WHEN b.price IS NULL THEN 'unread'
					WHEN o.currency_id <> $2 THEN 'currency'
					WHEN abs(b.price::numeric - o.price) * 100 > o.price::numeric * $3 THEN 'deviation'
					WHEN (b.name, b.price, b.stock, b.stock_known, b.delivery_days, b.multiplicity, b.probability)
						= (o.name, o.price, o.stock, o.stock_known, o.delivery_days, o.multiplicity, o.probability) THEN 'same'
					ELSE 'changed'
				END AS state
			FROM (
				SELECT DISTINCT ON (article, brand_id) * FROM mp_price_lines
				ORDER BY article, brand_id, price NULLS LAST, stock DESC, line
			) b
			LEFT JOIN reg_supplier_offers o ON o.supplier_id = $1 AND o.article = b.article AND o.brand_id = b.brand_id
		) c CROSS JOIN LATERAL (SELECT c.state = 'unread' OR (c.state = 'deviation' AND $4) AS kept) k
		WHERE c.state IS NOT NULL`
)

var _lineColumns = []string{"line", "article", "brand_id", "name", "price", "stock", "stock_known", "delivery_days", "multiplicity", "probability"}

func read(ctx context.Context, run operation.Run[core.Params]) (*loading, error) {
	p := run.Options
	units, err := postgres.CurrencyUnits(ctx, []id.ID{p.CurrencyID})
	if err != nil {
		return nil, err
	}
	unit, ok := units[p.CurrencyID]
	if !ok {
		return nil, apperror.NewValidation("Валюта не найдена. Выберите другую")
	}
	location, err := postgres.TenantLocation(ctx)
	if err != nil {
		return nil, err
	}
	l := &loading{params: p, today: types.DateOf(time.Now(), location)}
	l.report.Currency, l.report.Places = unit.Code, unit.DecimalPlaces
	if l.brands, err = newBrands(ctx, p); err != nil {
		return nil, err
	}
	db := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	if _, err := db.Exec(ctx, _staging); err != nil {
		return nil, fmt.Errorf("create price list staging: %w", err)
	}
	run.Advance(func(p *operation.Progress) { p.Phase = "Чтение файла" })
	if err := l.stage(ctx, run, unit.DecimalPlaces); err != nil {
		return nil, err
	}
	if _, err := db.Exec(ctx, "ANALYZE "+_linesTable); err != nil {
		return nil, fmt.Errorf("analyze price list staging: %w", err)
	}
	run.Advance(func(p *operation.Progress) {
		p.Phase = "Сравнение с действующими предложениями"
	})
	if _, err := db.Exec(ctx, _compare, p.SupplierID, p.CurrencyID, p.MaxChange, p.Changes != core.Accept, l.today); err != nil {
		return nil, fmt.Errorf("compare the price list with the offers: %w", err)
	}
	return l, l.summarize(ctx)
}

// stage copies the lines of the file to the staging table.
func (l *loading) stage(ctx context.Context, run operation.Run[core.Params], places int) error {
	file, sheet, err := importing.OpenTemporary(ctx, l.params.File, run.File)
	if err != nil {
		return err
	}
	defer func() { _ = sheet.Close() }()
	l.fileName = file.Name
	reader, err := core.NewReader(l.params, sheet.Header(), places)
	if err != nil {
		return err
	}
	inserter := postgres.NewBatchInserter(postgres.MustGetTxManager(ctx))
	batch := make([][]any, 0, _batch)
	flush := func(read int) error {
		if len(batch) > 0 {
			if _, err := inserter.CopyFromSlice(ctx, _linesTable, _lineColumns, batch); err != nil {
				return fmt.Errorf("stage the price list: %w", err)
			}
			batch = batch[:0]
		}
		run.Advance(func(p *operation.Progress) { p.Rows = int64(read) })
		return ctx.Err()
	}
	for {
		number, cells, err := sheet.Next()
		if errors.Is(err, io.EOF) {
			return flush(l.report.Lines)
		}
		if err != nil {
			return err
		}
		l.report.Lines++
		line, problem := reader.Read(number, cells)
		var price *types.MinorUnits
		if problem != nil {
			l.report.Skipped++
			run.Report(operation.RowError{Line: number, Column: problem.Column, Message: problem.Message})
			if line.Article == "" {
				continue
			}
		} else {
			price = &line.Price
		}
		brand, ok := l.brands.resolve(line)
		if !ok {
			if problem == nil {
				l.report.Unbranded++
				if err := l.brands.miss(line); err != nil {
					return err
				}
			}
			continue
		}
		batch = append(batch, []any{line.Number, line.Article, brand, line.Name, price, line.Stock, line.StockKnown,
			line.DeliveryDays, line.Multiplicity, line.Probability})
		if len(batch) == cap(batch) {
			if err := flush(l.report.Lines); err != nil {
				return err
			}
		}
	}
}

func (l *loading) summarize(ctx context.Context) error {
	db := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	r := &l.report
	var deviating int
	if err := db.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE state = 'new'), count(*) FILTER (WHERE NOT kept AND state IN ('changed', 'currency', 'deviation')),
			count(*) FILTER (WHERE state = 'same'), count(*) FILTER (WHERE kept),
			count(*) FILTER (WHERE state = 'currency'), count(*) FILTER (WHERE state = 'deviation')
		FROM mp_price_offers`).Scan(&r.Added, &r.Changed, &r.Same, &r.Held, &r.Recurrency, &deviating); err != nil {
		return fmt.Errorf("count the offers of the price list: %w", err)
	}
	if l.params.LoadMode() == price_list_load.Replace {
		if err := db.QueryRow(ctx, `
			SELECT count(*) FROM reg_supplier_offers o WHERE o.supplier_id = $1
				AND NOT EXISTS (SELECT 1 FROM mp_price_offers n WHERE n.article = o.article AND n.brand_id = o.brand_id)`,
			l.params.SupplierID).Scan(&r.Removed); err != nil {
			return fmt.Errorf("count the removed offers: %w", err)
		}
	}
	r.Brands, r.BrandCount, r.DeviationNo = l.brands.report(), len(l.brands.unknown), deviating
	r.Deviations = []core.Deviation{}
	if deviating == 0 {
		return nil
	}
	rows, err := db.Query(ctx, `
		SELECT n.line, n.article, b.name, n.new_name, n.old_price, n.new_price
		FROM mp_price_offers n JOIN cat_part_brands b ON b.id = n.brand_id WHERE n.state = 'deviation'
		ORDER BY abs(n.new_price::numeric - n.old_price) / n.old_price DESC, n.line LIMIT $1`, core.MaxDeviations)
	if err != nil {
		return fmt.Errorf("read price deviations: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var d core.Deviation
		if err := rows.Scan(&d.Line, &d.Article, &d.Brand, &d.Name, &d.OldPrice, &d.NewPrice); err != nil {
			return fmt.Errorf("read price deviations: %w", err)
		}
		r.Deviations = append(r.Deviations, d)
	}
	return rows.Err()
}

// records reads the offers page by page, since the same transaction writes
// them. Replacing needs the kept ones too, or they would be deleted.
func (l *loading) records(ctx context.Context, withKept bool) iter.Seq2[supplier_offers.Record, error] {
	return func(yield func(supplier_offers.Record, error) bool) {
		for after := 0; ; after += _batch {
			page, err := l.page(ctx, after, withKept)
			if err != nil {
				yield(supplier_offers.Record{}, err)
				return
			}
			for _, record := range page {
				if !yield(record, nil) {
					return
				}
			}
			if after+_batch >= l.report.Offers()+l.report.Held {
				return
			}
		}
	}
}

func (l *loading) page(ctx context.Context, after int, withKept bool) ([]supplier_offers.Record, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT article, brand_id, name, price, currency_id, stock, stock_known, delivery_days, multiplicity, probability, actual_on
		FROM mp_price_offers WHERE seq > $1 AND seq <= $2 AND (NOT kept OR $3) ORDER BY seq`, after, after+_batch, withKept)
	if err != nil {
		return nil, fmt.Errorf("read staged offers: %w", err)
	}
	defer rows.Close()
	page := make([]supplier_offers.Record, 0, _batch)
	for rows.Next() {
		r := supplier_offers.Record{SupplierID: l.params.SupplierID}
		if err := rows.Scan(&r.Article, &r.BrandID, &r.Name, &r.Price, &r.CurrencyID, &r.Stock, &r.StockKnown,
			&r.DeliveryDays, &r.Multiplicity, &r.Probability, &r.ActualOn); err != nil {
			return nil, fmt.Errorf("read staged offers: %w", err)
		}
		page = append(page, r)
	}
	return page, rows.Err()
}

// record writes the document of the load.
func (l *loading) record(ctx context.Context, run operation.Run[core.Params], rate decimal.Decimal, services Services) error {
	service, err := services.Documents(ctx)
	if err != nil {
		return err
	}
	author, err := authorName(ctx)
	if err != nil {
		return err
	}
	r := &l.report
	doc := &price_list_load.PriceListLoad{
		Document: entity.NewDocument(), SupplierID: l.params.SupplierID, CurrencyID: l.params.CurrencyID, Rate: rate,
		Author: author, FileName: l.fileName, Mode: l.params.LoadMode(),
		Lines: r.Lines, Added: r.Added, Changed: r.Changed, Same: r.Same, Held: r.Held, Removed: r.Removed, Skipped: r.Skipped + r.Unbranded,
	}
	doc.ID = run.ID
	if err := service.Create(ctx, doc); err != nil {
		return fmt.Errorf("record the price list load: %w", err)
	}
	r.Rate, r.DocumentID, r.DocumentNumber = rate.String(), &doc.ID, doc.Number
	return nil
}

// authorName is the name of the user of ctx: readers of the document need not
// be allowed to read users.
func authorName(ctx context.Context) (string, error) {
	user, err := id.Parse(appctx.GetUserID(ctx))
	if err != nil {
		return "", apperror.NewInternal(fmt.Errorf("author of the price list load: %w", err))
	}
	cards, err := postgres.UserCards(ctx, []id.ID{user})
	if err != nil {
		return "", fmt.Errorf("read the author of the price list load: %w", err)
	}
	return cards[user].DisplayName, nil
}
