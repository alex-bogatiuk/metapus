//go:build integration

package content_test

import (
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Compare the write cost of the same catalog schema with and without its
// search indexes on isolated copies, including pending-list flush on VACUUM.
func TestSearchIndexCost(t *testing.T) {
	if os.Getenv("METAPUS_SEARCH_PROFILE") != "1" {
		t.Skip("opt-in index cost profile")
	}
	f := newStockFixture(t)
	for _, spec := range []struct {
		table    string
		ginCount int
		insert   string
		args     []any
		update   string
	}{
		{"cat_items", 2, `INSERT INTO profile_rows(name,code,attributes) SELECT 'Item '||lpad(i::text,6,'0'),'P-'||i,jsonb_build_object('text',repeat('x',128)) FROM generate_series(1,120000)i`, nil, "UPDATE profile_rows SET name=name||' U' WHERE code > 'P-%d' AND code < 'P-%d'"},
		{"doc_customer_orders", 1, `INSERT INTO profile_rows(id,number,date,description,customer_id,organization_id,warehouse_id,currency_id)
         SELECT gen_random_uuid_v7(),'DOC-'||i,now(),repeat('x',256),$1,$2,$3,$4 FROM generate_series(1,120000)i`,
			[]any{f.supplier, f.organization, f.warehouse, f.currency}, "UPDATE profile_rows SET number=number||' U' WHERE number > 'DOC-%d' AND number < 'DOC-%d'"},
	} {
		t.Run(spec.table, func(t *testing.T) {
			for _, phase := range []string{"before", "after", "after", "before", "before", "after"} {
				f.exec(t, "CREATE TABLE profile_rows (LIKE "+spec.table+" INCLUDING ALL)")
				if phase == "before" {
					var names []string
					require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT coalesce(array_agg(c.relname),ARRAY[]::name[]) FROM pg_index i JOIN pg_class c ON c.oid=i.indexrelid JOIN pg_am a ON a.oid=c.relam WHERE i.indrelid='profile_rows'::regclass AND a.amname='gin'`).Scan(&names))
					require.Len(t, names, spec.ginCount)
					for _, name := range names {
						f.exec(t, "DROP INDEX "+name)
					}
				}
				exec := func(sql string, args ...any) time.Duration {
					start := time.Now()
					f.exec(t, sql, args...)
					return time.Since(start)
				}
				insert := exec(spec.insert, spec.args...)
				vacuum := exec("VACUUM ANALYZE profile_rows")
				var size int64
				require.NoError(t, f.db.Pool.QueryRow(f.ctx, "SELECT pg_indexes_size('profile_rows')").Scan(&size))
				var updates []time.Duration
				for i := range 5 {
					updates = append(updates, exec(fmt.Sprintf(spec.update, i*1000+10000, i*1000+11000)))
				}
				slices.Sort(updates)
				t.Logf("%s %s insert=%s vacuum=%s indexes=%d update-p50=%s", spec.table, phase, insert, vacuum, size, updates[2])
				f.exec(t, "DROP TABLE profile_rows")
			}
		})
	}
}
