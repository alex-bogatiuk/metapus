// Package marking_repo serializes identity transitions within the posting transaction.
package marking_repo

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/marking"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/item_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
)

type Document struct {
	ID   id.ID
	Kind string
	Key  string
	Date time.Time
}

func Post(ctx context.Context, d Document, lines []marking.Line) error {
	ids := make([]id.ID, 0, len(lines))
	for _, l := range lines {
		ids = append(ids, l.Item)
	}
	records := make(map[string]marking.Record, len(lines))
	products := make(map[id.ID]marking.Package, len(ids))
	if len(ids) > 0 {
		items, err := (item_repo.Reader{}).Items(ctx, ids)
		if err != nil {
			return err
		}
		for _, l := range lines {
			item, ok := items[l.Item]
			if !ok {
				return marking.Invalid("Не найдена карточка товара")
			}
			p := marking.Package{Group: item.MarkingGroup, GTIN: item.GTIN, Capacity: item.MarkingCapacity}
			products[l.Item] = p
			var rows []marking.Record
			if l.Workshop && p.Group != "" {
				rows, err = workshopConsumption(ctx, l)
			} else {
				rows, err = marking.Split(l, p)
			}
			if err != nil {
				return err
			}
			for _, r := range rows {
				if _, ok := records[r.CIS]; ok {
					return marking.Invalid("Код маркировки повторяется в документе")
				}
				records[r.CIS] = r
			}
		}
	}
	return replace(ctx, d, records, products)
}

func Undo(ctx context.Context, d Document) error { return replace(ctx, d, nil, nil) }

func replace(ctx context.Context, d Document, records map[string]marking.Record, products map[id.ID]marking.Package) error {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	rows, err := q.Query(ctx, `SELECT cis,operation,period FROM sys_marking_events WHERE document_type=$1 AND document_id=$2`, d.Kind, d.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	keys := make([]string, 0, len(records))
	for k := range records {
		keys = append(keys, k)
	}
	same := true
	count := 0
	for rows.Next() {
		var cis string
		var data []byte
		var at time.Time
		if err := rows.Scan(&cis, &data, &at); err != nil {
			return err
		}
		var old marking.Record
		if err := json.Unmarshal(data, &old); err != nil {
			return err
		}
		if old != records[cis] || !at.Equal(d.Date.Truncate(time.Microsecond)) {
			same = false
		}
		keys = append(keys, cis)
		count++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if same && count == len(records) {
		return nil
	}
	slices.Sort(keys)
	keys = slices.Compact(keys)
	for _, key := range keys {
		if _, err := q.Exec(ctx, `SELECT pg_advisory_xact_lock(1144001,hashtext($1))`, key); err != nil {
			return fmt.Errorf("lock package: %w", err)
		}
	}
	if count != 0 {
		var blocked bool
		err := q.QueryRow(ctx, `SELECT EXISTS(SELECT FROM sys_marking_events e WHERE document_type=$1 AND document_id=$2 AND
 EXISTS(SELECT FROM sys_marking_events n WHERE n.cis=e.cis AND n.event_no>e.event_no))
 OR EXISTS(SELECT FROM sys_marking_deliveries WHERE $1='GoodsReceipt' AND receipt_id=$2)
 OR EXISTS(SELECT FROM doc_tax_invoices WHERE basis_type=$1 AND basis_id=$2 AND posted)
 OR EXISTS(SELECT FROM doc_tax_corrections WHERE basis_type=$1 AND basis_id=$2 AND posted)`, d.Kind, d.ID).Scan(&blocked)
		if err != nil {
			return err
		}
		if blocked {
			return marking.Invalid("Есть последующая операция с кодом или проведённый закрывающий документ. Оформите возврат или корректировку")
		}
		if _, err := q.Exec(ctx, `DELETE FROM sys_marking_events WHERE document_type=$1 AND document_id=$2`, d.Kind, d.ID); err != nil {
			return err
		}
	}
	for _, key := range keys {
		r, ok := records[key]
		if !ok {
			continue
		}
		var data []byte
		var state marking.State
		err := q.QueryRow(ctx, `SELECT result FROM sys_marking_events WHERE cis=$1 ORDER BY event_no DESC LIMIT 1`, key).Scan(&data)
		if err == nil {
			if err := json.Unmarshal(data, &state); err != nil {
				return err
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if r.Action == marking.Return || r.Action == marking.SupplierReturn {
			var sealed bool
			if err := q.QueryRow(ctx, `SELECT EXISTS(SELECT FROM doc_tax_invoices WHERE basis_type='GoodsIssue' AND basis_id=$1 AND posted)
 OR EXISTS(SELECT FROM sys_marking_deliveries WHERE receipt_id=$1)`, r.Basis).Scan(&sealed); err != nil {
				return err
			}
			if sealed {
				return marking.Invalid("Сначала сверьте возврат маркированного товара по УПД. Автоматическое восстановление кода недоступно")
			}
		}
		next, err := marking.Apply(state, r, products[r.Item], d.ID, d.Date.Truncate(time.Microsecond))
		if err != nil {
			return err
		}
		op, err := json.Marshal(r)
		if err != nil {
			return err
		}
		result, err := json.Marshal(next)
		if err != nil {
			return err
		}
		if _, err := q.Exec(ctx, `INSERT INTO sys_marking_events(cis,document_type,document_id,line_no,period,organization_id,warehouse_id,item_id,operation,result,entity_key)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, key, d.Kind, d.ID, r.Number, d.Date, r.Organization, next.Warehouse, r.Item, op, result, d.Key); err != nil {
			return fmt.Errorf("record package transition: %w", err)
		}
	}
	return nil
}

// Invoice returns the identification part only, never GS or verification data.
type InvoiceLine struct {
	Group string
	Codes []string
}

func Invoice(ctx context.Context, kind string, doc id.ID) (map[int]InvoiceLine, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `SELECT line_no,marking_group,cis FROM sys_marking_events m JOIN cat_items i ON i.id=m.item_id
 WHERE document_type=$1 AND document_id=$2 AND NOT (operation->>'Material')::boolean ORDER BY line_no,cis`, kind, doc)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lines := make(map[int]InvoiceLine)
	for rows.Next() {
		var n int
		var group, cis string
		if err := rows.Scan(&n, &group, &cis); err != nil {
			return nil, err
		}
		l := lines[n]
		l.Group = group
		l.Codes = append(l.Codes, cis)
		lines[n] = l
	}
	return lines, rows.Err()
}

type Entry struct {
	Document
	State     marking.State
	Operation marking.Record
}

func History(ctx context.Context, identity marking.Identity) ([]Entry, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	rows, err := q.Query(ctx, `SELECT document_type,entity_key,document_id,period,operation,result FROM sys_marking_events WHERE cis=$1 ORDER BY event_no`, identity.CIS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return entries(rows, identity.Digest)
}

func entries(rows pgx.Rows, digest string) ([]Entry, error) {
	history := make([]Entry, 0)
	for rows.Next() {
		var e Entry
		var op, result []byte
		if err := rows.Scan(&e.Kind, &e.Key, &e.ID, &e.Date, &op, &result); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(op, &e.Operation); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(result, &e.State); err != nil {
			return nil, err
		}
		if digest != "" && e.State.Digest != digest {
			return nil, marking.Invalid("Код не найден")
		}
		history = append(history, e)
	}
	return history, rows.Err()
}

// workshopConsumption uses the posted allocation, including returns, instead
// of requesting another scan on the order or assuming a single lot per line.
func workshopConsumption(ctx context.Context, l marking.Line) ([]marking.Record, error) {
	if l.Codes != "" {
		return nil, marking.Invalid("При цеховом учёте укажите коды в выдаче и возврате, а не в наряде")
	}
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	rows, err := q.Query(ctx, `SELECT operation FROM sys_marking_events
 WHERE item_id=$1 AND operation->>'WorkOrder'=$2 AND (operation->>'WorkLine')::int=$3
 AND document_type IN ('WorkshopIssue','WorkshopReturn') ORDER BY event_no`, l.Item, l.WorkOrder.String(), l.WorkLine)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	allocations := make(map[string]marking.Record)
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		var r marking.Record
		if err := json.Unmarshal(data, &r); err != nil {
			return nil, err
		}
		prev := allocations[r.CIS]
		if r.Action == marking.WorkshopReturn {
			r.Quantity = -r.Quantity
		}
		r.Quantity += prev.Quantity
		r.Action = marking.Consume
		r.Material = l.Material
		r.Workshop = true
		r.Number = l.Number
		allocations[r.CIS] = r
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	left := l.Quantity
	out := make([]marking.Record, 0, len(allocations))
	for _, r := range allocations {
		if r.Quantity == 0 {
			continue
		}
		if r.Quantity < 0 || r.Quantity > left || r.Organization != l.Organization || r.Characteristic != l.Characteristic || r.From.Warehouse != l.From.Warehouse || !id.IsNil(l.Series) && l.Series != r.Series {
			return nil, marking.Invalid("Выдача по кодам не совпадает с нарядом")
		}
		left -= r.Quantity
		out = append(out, r)
	}
	if left != 0 {
		return nil, marking.Invalid("Сверьте выдачу и возврат по кодам с количеством в наряде")
	}
	return out, nil
}

// OpenPackages finds the latest events before applying location filters.
// A former warehouse must never offer a package already transferred away.
func OpenPackages(ctx context.Context, s marking.State) ([]Entry, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	rows, err := q.Query(ctx, `SELECT document_type,entity_key,document_id,period,operation,result FROM (
 SELECT DISTINCT ON (cis) * FROM sys_marking_events WHERE organization_id=$1 AND item_id=$2 ORDER BY cis,event_no DESC
 ) p WHERE warehouse_id=$3 AND (result->>'Opened')::boolean AND (result->>'Available')::numeric>0
 AND result->>'Bin'=$4 AND result->>'Series'=$5 AND result->>'Characteristic'=$6 ORDER BY period,event_no LIMIT 25`,
		s.Organization, s.Item, s.Warehouse, s.Bin.String(), s.Series.String(), s.Characteristic.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return entries(rows, "")
}
