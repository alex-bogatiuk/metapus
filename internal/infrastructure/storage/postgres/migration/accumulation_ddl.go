package migration

import (
	"fmt"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
)

// The platform owns the currency catalog. Preserve the historical unit even
// if another currency becomes the default or the original is marked for deletion.
func accountingReference(unit, column string) string {
	if unit != "" && column == unit {
		return " REFERENCES cat_currencies(id)"
	}
	return ""
}

// AccumulationDDL is the SQL that creates a declarative register's tables in
// a configuration's migration: the movements table, its indexes and the
// triggers that keep the balances table, for a Balances register. The tenant
// migration checks the tables against the same schema
// (CheckAccumulationRegisters), so a migration that starts from
// this text passes the check. Only the accounting currency foreign key is
// supplied. The author knows the remaining referenced tables; a column that
// may be empty stores the nil UUID then and takes no foreign key.
func AccumulationDDL(schema *accumulation.Schema) string {
	var b strings.Builder
	movements := schema.MovementsTable()
	fmt.Fprintf(&b, "CREATE TABLE %s (\n", movements)
	fmt.Fprintf(&b, " line_id          UUID        PRIMARY KEY,\n")
	fmt.Fprintf(&b, " recorder_id      UUID        NOT NULL,\n")
	fmt.Fprintf(&b, " recorder_type    TEXT        NOT NULL,\n")
	fmt.Fprintf(&b, " recorder_version INT         NOT NULL,\n")
	fmt.Fprintf(&b, " period           TIMESTAMPTZ NOT NULL,\n")
	fmt.Fprintf(&b, " record_type      TEXT        NOT NULL CHECK (record_type IN ('receipt', 'expense')),\n")
	fmt.Fprintf(&b, " created_at       TIMESTAMPTZ NOT NULL,\n")
	for _, f := range schema.PhysicalDimensions() {
		fmt.Fprintf(&b, " %s %s NOT NULL%s,\n", f.Column, strings.ToUpper(f.SQLType), accountingReference(schema.AccountingColumn(), f.Column))
	}
	own := make([]string, 0, len(schema.Resources)+len(schema.Attributes))
	for _, f := range schema.Resources {
		own = append(own, f.Column+" BIGINT NOT NULL")
	}
	for _, f := range schema.PhysicalAttributes() {
		own = append(own, f.Column+" "+strings.ToUpper(f.SQLType)+" NOT NULL")
	}
	fmt.Fprintf(&b, " %s\n);\n", strings.Join(own, ",\n "))
	fmt.Fprintf(&b, "COMMENT ON TABLE %s IS '%s — движения';\n", movements, escapeLiteral(schema.Label))
	fmt.Fprintf(&b, "CREATE INDEX idx_%s_recorder ON %s (recorder_id, recorder_version);\n", movements, movements)
	fmt.Fprintf(&b, "CREATE INDEX idx_%s_dimensions ON %s (%s, period);\n", movements, movements, strings.Join(schema.DimensionColumns(), ", "))
	fmt.Fprintf(&b, "CREATE INDEX idx_%s_period ON %s (period, line_id);\n", movements, movements)
	fmt.Fprintf(&b, "CREATE TRIGGER trg_%s_immutable BEFORE UPDATE ON %s\n    FOR EACH ROW EXECUTE FUNCTION sys_accumulation_movements_immutable();\n", schema.Table, movements)
	if schema.Kind != accumulation.Balances {
		return b.String()
	}
	balances := schema.BalancesTable()
	fmt.Fprintf(&b, "\nCREATE TABLE %s (\n", balances)
	for _, f := range schema.PhysicalDimensions() {
		fmt.Fprintf(&b, " %s %s NOT NULL%s,\n", f.Column, strings.ToUpper(f.SQLType), accountingReference(schema.AccountingColumn(), f.Column))
	}
	for _, f := range schema.Resources {
		fmt.Fprintf(&b, " %s BIGINT NOT NULL DEFAULT 0,\n", f.Column)
	}
	fmt.Fprintf(&b, " updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),\n")
	fmt.Fprintf(&b, " PRIMARY KEY (%s)\n);\n", strings.Join(schema.DimensionColumns(), ", "))
	fmt.Fprintf(&b, "COMMENT ON TABLE %s IS '%s — остатки, ведутся триггерами движений';\n", balances, escapeLiteral(schema.Label))
	args := TriggerArguments(schema)
	for _, op := range []struct{ name, event, transition string }{{"insert", "INSERT", "NEW TABLE AS new_rows"}, {"delete", "DELETE", "OLD TABLE AS old_rows"}} {
		fmt.Fprintf(&b, "CREATE TRIGGER trg_%s_balances_%s\n    AFTER %s ON %s\n    REFERENCING %s\n    FOR EACH STATEMENT EXECUTE FUNCTION sys_accumulation_balances('%s');\n",
			schema.Table, op.name, op.event, movements, op.transition, strings.Join(args, "', '"))
	}
	if schema.MonthlyTotals {
		b.WriteString(monthlyTotalsDDL(schema))
	}
	return b.String()
}

func monthlyTotalsDDL(schema *accumulation.Schema) string {
	var b strings.Builder
	movements, months, totals, dirty := schema.MovementsTable(), schema.MonthlyBoundariesTable(), schema.MonthlyTotalsTable(), schema.MonthlyDirtyTable()
	fmt.Fprintf(&b, "\nCREATE TABLE %s (_boundary DATE PRIMARY KEY CHECK (extract(day FROM _boundary)=1));\n", months)
	fmt.Fprintf(&b, "CREATE TABLE %s (\n _boundary DATE NOT NULL REFERENCES %s(_boundary) ON DELETE CASCADE,\n", totals, months)
	for _, field := range schema.PhysicalDimensions() {
		fmt.Fprintf(&b, " %s %s NOT NULL,\n", field.Column, strings.ToUpper(field.SQLType))
	}
	for _, field := range schema.Resources {
		// Cumulative resources are numeric to avoid intermediate bigint
		// overflow when later movements bring a balance back into range.
		fmt.Fprintf(&b, " %s NUMERIC NOT NULL,\n", field.Column)
	}
	fmt.Fprintf(&b, " PRIMARY KEY (_boundary, %s)\n);\n", strings.Join(schema.DimensionColumns(), ", "))
	fmt.Fprintf(&b, "CREATE TABLE %s (_boundary DATE NOT NULL);\n", dirty)
	fmt.Fprintf(&b, "CREATE INDEX idx_%s_boundary ON %s (_boundary);\n", dirty, dirty)
	for _, event := range []struct{ name, action, transition string }{{"insert", "INSERT", "REFERENCING NEW TABLE AS new_rows"}, {"delete", "DELETE", "REFERENCING OLD TABLE AS old_rows"}, {"truncate", "TRUNCATE", ""}} {
		fmt.Fprintf(&b, "CREATE TRIGGER trg_%s_month_dirty_%s\n    AFTER %s ON %s %s\n    FOR EACH STATEMENT EXECUTE FUNCTION sys_accumulation_monthly_dirty('%s');\n", schema.Table, event.name, event.action, movements, event.transition, dirty)
	}
	return b.String()
}

// TriggerArguments are the arguments of the register's balance triggers:
// the balances table, the dimension columns and the resource columns.
func TriggerArguments(schema *accumulation.Schema) []string {
	args := []string{schema.BalancesTable(), strings.Join(schema.DimensionColumns(), ","), strings.Join(schema.ResourceColumns(), ",")}
	if schema.HasTypedRefDimensions() {
		args = append(args, "drop_zero")
	}
	return args
}

func escapeLiteral(s string) string { return strings.ReplaceAll(s, "'", "''") }
