//go:build integration

package register_repo_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"

	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/register_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
)

// offerRecord is a supplier's offer by day, found by its normalized article.
type offerRecord struct {
	information.RecordBase
	SupplierID id.ID  `db:"supplier_id" json:"supplierId" meta:"ref:supplier" register:"dimension"`
	Article    string `db:"article" json:"article" register:"dimension"`
	Normalized string `db:"normalized" json:"normalized" register:"resource,index"`
	ItemID     id.ID  `db:"item_id" json:"itemId" meta:"ref:item" register:"resource,index"`
	Note       string `db:"note" json:"note" register:"resource"`
}

// sourceRecord is a register without dimensions: one series of values.
type sourceRecord struct {
	information.RecordBase
	Source string `db:"source" json:"source" register:"resource,index"`
}

func TestIndexedResourcesSelectRecords(t *testing.T) {
	tenant := testsupport.NewSecurityTenants(t)[0]
	ctx := tenant.Context(appctx.UserContext{UserID: id.New().String(), IsAdmin: true})
	offers := information.New[offerRecord](information.Definition{
		Key: "test_offers", Label: "Предложения (тест)", Table: "reg_test_offers", Periodicity: information.Day, Mode: information.Independent,
	})
	sources := information.New[sourceRecord](information.Definition{
		Key: "test_sources", Label: "Источник (тест)", Table: "reg_test_sources", Periodicity: information.Day, Mode: information.Independent,
	})
	ddl := migration.InformationDDL(offers.Schema())
	require.Contains(t, ddl, "CREATE INDEX idx_reg_test_offers_normalized ON reg_test_offers (normalized);")
	require.Contains(t, ddl, "CREATE INDEX idx_reg_test_offers_item_id ON reg_test_offers (item_id);")
	for _, register := range []information.Declared{offers, sources} {
		_, err := tenant.Pool.Exec(ctx, migration.InformationDDL(register.Schema()))
		require.NoError(t, err)
		register.Bind(register_repo.NewInformationStore())
	}

	supplier, other, item := id.New(), id.New(), id.New()
	day := func(n int) time.Time { return time.Date(2026, 12, n, 0, 0, 0, 0, time.UTC) }
	for _, r := range []offerRecord{
		// A-1 was sold as OLD, then renamed to NEW on day 3.
		{RecordBase: information.RecordBase{Period: day(1)}, SupplierID: supplier, Article: "A-1", Normalized: "OLD", ItemID: item},
		{RecordBase: information.RecordBase{Period: day(3)}, SupplierID: supplier, Article: "A-1", Normalized: "NEW", ItemID: item},
		{RecordBase: information.RecordBase{Period: day(2)}, SupplierID: other, Article: "B-7", Normalized: "OLD", Note: "аналог"},
	} {
		require.NoError(t, offers.Set(ctx, r))
	}
	slice := func(at time.Time, filter information.Filter) []string {
		rows, err := offers.SliceLast(ctx, at, filter)
		require.NoError(t, err)
		found := make([]string, 0, len(rows))
		for _, r := range rows {
			found = append(found, r.Article+"="+r.Normalized)
		}
		return found
	}

	// The condition holds for the record valid at the moment, not for an older one.
	require.ElementsMatch(t, []string{"B-7=OLD"}, slice(day(5), information.Filter{"normalized": "OLD"}))
	require.ElementsMatch(t, []string{"A-1=OLD", "B-7=OLD"}, slice(day(2), information.Filter{"normalized": "OLD"}))
	require.ElementsMatch(t, []string{"A-1=NEW"}, slice(day(5), information.Filter{"normalized": "NEW"}))
	require.ElementsMatch(t, []string{"A-1=NEW", "B-7=OLD"}, slice(day(5), information.Filter{"normalized": []string{"OLD", "NEW"}}))
	require.ElementsMatch(t, []string{"B-7=OLD"}, slice(day(5), information.Filter{"normalized": "OLD", "supplier_id": other}))
	require.Empty(t, slice(day(5), information.Filter{"normalized": "OLD", "supplier_id": supplier}))
	require.ElementsMatch(t, []string{"A-1=NEW"}, slice(day(5), information.Filter{"item_id": item}))

	// Records keep the history: both records of A-1 had the item.
	history, err := offers.Records(ctx, information.Filter{"item_id": item}, time.Time{}, time.Time{})
	require.NoError(t, err)
	require.Len(t, history, 2)
	old, err := offers.Records(ctx, information.Filter{"normalized": "OLD"}, day(2), time.Time{})
	require.NoError(t, err)
	require.Len(t, old, 1)
	require.Equal(t, "B-7", old[0].Article)

	_, err = offers.SliceLast(ctx, day(5), information.Filter{"note": "аналог"})
	require.ErrorContains(t, err, "has no dimension or indexed resource note")

	// Without dimensions the slice is the single latest record.
	require.NoError(t, sources.Set(ctx, sourceRecord{RecordBase: information.RecordBase{Period: day(1)}, Source: "manual"}))
	require.NoError(t, sources.Set(ctx, sourceRecord{RecordBase: information.RecordBase{Period: day(4)}, Source: "feed"}))
	latest := func(at time.Time, value string) int {
		rows, err := sources.SliceLast(ctx, at, information.Filter{"source": value})
		require.NoError(t, err)
		return len(rows)
	}
	require.Equal(t, 0, latest(day(5), "manual"))
	require.Equal(t, 1, latest(day(5), "feed"))
	require.Equal(t, 1, latest(day(2), "manual"))

	// On a large table the slice finds its combinations through the index.
	_, err = tenant.Pool.Exec(ctx, `INSERT INTO reg_test_offers (period, supplier_id, article, normalized, item_id, note)
		SELECT DATE '2026-12-01' + (n % 5), $1, 'X-' || n, 'N' || n, $2, '' FROM generate_series(1, 50000) n`, supplier, id.New())
	require.NoError(t, err)
	_, err = tenant.Pool.Exec(ctx, `ANALYZE reg_test_offers`)
	require.NoError(t, err)
	var before, after int64
	require.NoError(t, tenant.Tx.RunInTransaction(ctx, func(ctx context.Context) error {
		// The backend's counter of the index, read on the store's connection
		// before and after the slice: the difference is the slice's scans.
		count := func(dst *int64) error {
			return postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx,
				`SELECT pg_stat_get_xact_numscans('idx_reg_test_offers_normalized'::regclass)`).Scan(dst)
		}
		if err := count(&before); err != nil {
			return err
		}
		rows, err := offers.SliceLast(ctx, day(9), information.Filter{"normalized": "N777"})
		if err != nil {
			return err
		}
		require.Len(t, rows, 1)
		require.Equal(t, "X-777", rows[0].Article)
		return count(&after)
	}))
	require.Greater(t, after, before, "the slice must read the index of the resource")

	// The tenant check wants an index led by each indexed field.
	db := stdlib.OpenDBFromPool(tenant.Pool)
	t.Cleanup(func() { _ = db.Close() })
	schemas := []*information.Schema{offers.Schema(), sources.Schema()}
	require.NoError(t, migration.CheckInformationRegisters(ctx, db, schemas))
	for _, statement := range []string{
		`DROP INDEX idx_reg_test_offers_normalized`,
		`CREATE INDEX idx_partial ON reg_test_offers (normalized) WHERE note = ''`,
		`DROP INDEX idx_reg_test_offers_item_id`,
		`CREATE INDEX idx_item_period ON reg_test_offers (item_id, period)`,
	} {
		_, err := tenant.Pool.Exec(ctx, statement)
		require.NoError(t, err, statement)
	}
	err = migration.CheckInformationRegisters(ctx, db, schemas)
	require.ErrorContains(t, err, "no index of reg_test_offers starts with the indexed field normalized")
	require.NotContains(t, err.Error(), "indexed field item_id", "a composite index led by the field serves it")
	require.ErrorContains(t, err, "CREATE INDEX idx_reg_test_offers_normalized")
}
