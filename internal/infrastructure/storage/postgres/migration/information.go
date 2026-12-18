package migration

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
)

// WithInformationRegisters makes Run check, after the migrations, that the
// tenant database holds the tables of the given information registers as
// they are declared (CheckInformationRegisters).
func WithInformationRegisters(schemas []*information.Schema) Option {
	return func(o *options) { o.information = append(o.information, schemas...) }
}

// InformationDDL is the SQL that creates an information register's table in
// a configuration's migration; the tenant migration checks the table against
// the same schema. The platform owns the accounting currency foreign key.
// Other foreign keys are left for the author.
func InformationDDL(schema *information.Schema) string {
	var b strings.Builder
	fmt.Fprintf(&b, "CREATE TABLE %s (\n", schema.Table)
	for _, c := range informationColumns(schema) {
		fmt.Fprintf(&b, " %s %s NOT NULL%s,\n", c.name, strings.ToUpper(sqlName(c.dataType)), accountingReference(schema.AccountingColumn(), c.name))
	}
	fmt.Fprintf(&b, " PRIMARY KEY (%s)\n);\n", strings.Join(schema.KeyColumns(), ", "))
	fmt.Fprintf(&b, "COMMENT ON TABLE %s IS '%s';\n", schema.Table, escapeLiteral(schema.Label))
	if schema.Mode == information.Recorder {
		fmt.Fprintf(&b, "CREATE INDEX idx_%s_recorder ON %s (recorder_id);\n", schema.Table, schema.Table)
	}
	for _, f := range slices.Concat(schema.Dimensions, schema.Resources) {
		if f.Indexed {
			fmt.Fprintf(&b, "CREATE INDEX idx_%s_%s ON %s (%s);\n", schema.Table, f.Column, schema.Table, strings.Join(f.Columns(), ", "))
		}
	}
	return b.String()
}

// sqlName is the DDL spelling of an information_schema data type.
func sqlName(dataType string) string {
	if dataType == "timestamp with time zone" {
		return "timestamptz"
	}
	return dataType
}

func informationColumns(schema *information.Schema) []column {
	var columns []column
	if schema.Periodic() {
		columns = append(columns, column{"period", "timestamp with time zone"})
	}
	if schema.Mode == information.Recorder {
		columns = append(columns, column{"recorder_id", "uuid"}, column{"recorder_type", "text"})
	}
	for _, f := range append(append([]information.Field(nil), schema.Dimensions...), schema.Resources...) {
		if f.Type == information.FieldTypedRef {
			columns = append(columns, column{f.Column + "_type", "text"}, column{f.Column + "_id", "uuid"})
		} else {
			columns = append(columns, column{f.Column, f.Type.SQLType()})
		}
	}
	return columns
}

// CheckInformationRegisters compares each register's declaration with its
// table: columns, types, NOT NULL, no other column, the primary key of the
// period and dimensions, and an index led by each indexed field. A mismatch names every difference and shows the
// SQL the declaration expects.
func CheckInformationRegisters(ctx context.Context, db *sql.DB, schemas []*information.Schema) error {
	var errs []error
	for _, schema := range schemas {
		problems, err := tableProblems(ctx, db, schema.Table, informationColumns(schema), schema.AccountingColumn())
		if err != nil {
			return fmt.Errorf("check register %s: %w", schema.Key, err)
		}
		key, err := primaryKey(ctx, db, schema.Table)
		if err != nil {
			return fmt.Errorf("check register %s: %w", schema.Key, err)
		}
		if want := slices.Sorted(slices.Values(schema.KeyColumns())); len(problems) == 0 && !slices.Equal(key, want) {
			problems = append(problems, fmt.Sprintf("the primary key of %s is (%s), not the period and dimensions (%s)",
				schema.Table, strings.Join(key, ", "), strings.Join(want, ", ")))
		}
		if len(problems) == 0 {
			leading, err := indexedColumns(ctx, db, schema.Table)
			if err != nil {
				return fmt.Errorf("check register %s: %w", schema.Key, err)
			}
			for _, field := range slices.Concat(schema.Dimensions, schema.Resources) {
				if !field.Indexed {
					continue
				}
				column := strings.Join(field.Columns(), ", ")
				if !slices.Contains(leading, column) {
					problems = append(problems, fmt.Sprintf("no index of %s starts with the indexed field %s", schema.Table, column))
				}
			}
		}
		if len(problems) > 0 {
			errs = append(errs, fmt.Errorf("register %s does not match its table:\n  - %s\nexpected:\n%s",
				schema.Key, strings.Join(problems, "\n  - "), InformationDDL(schema)))
		}
	}
	return errors.Join(errs...)
}

// indexedColumns are the columns that lead a valid, complete index of table:
// a partial or expression index does not serve every query of the field.
func indexedColumns(ctx context.Context, db *sql.DB, table string) ([]string, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT a.attname, COALESCE(b.attname,'')
		FROM pg_index i
		JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = i.indkey[0]
		LEFT JOIN pg_attribute b ON b.attrelid=i.indrelid AND i.indnkeyatts >= 2 AND b.attnum=i.indkey[1]
		WHERE i.indrelid = to_regclass($1) AND i.indisvalid AND i.indpred IS NULL`, table)
	if err != nil {
		return nil, err
	}
	var columns []string
	for rows.Next() {
		var name, second string
		if err := rows.Scan(&name, &second); err != nil {
			_ = rows.Close()
			return nil, err
		}
		columns = append(columns, name)
		if second != "" {
			columns = append(columns, name+", "+second)
		}
	}
	return columns, errors.Join(rows.Err(), rows.Close())
}
