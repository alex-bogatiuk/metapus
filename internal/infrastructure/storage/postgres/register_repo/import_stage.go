package register_repo

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/application/registerimport"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

type importStage struct {
	tx      *postgres.Tx
	plan    registerimport.Plan
	reads   *readaccess.Service
	index   map[string]int
	columns []string
	key     []string
}

const (
	_importRows    = "pg_temp.mp_import_rows"
	_importIssues  = "pg_temp.mp_import_issues"
	_importTokens  = "pg_temp.mp_import_tokens"
	_importMatches = "pg_temp.mp_import_matches"
	_importAllowed = "pg_temp.mp_import_allowed"
	_importDeletes = "pg_temp.mp_import_deletes"
)

func NewImportStage(ctx context.Context, plan registerimport.Plan, reads *readaccess.Service) (registerimport.Stage, error) {
	s := &importStage{tx: postgres.MustGetTxManager(ctx).GetTx(ctx), plan: plan, reads: reads, key: plan.Schema.KeyColumns(),
		index: make(map[string]int, len(plan.Fields)), columns: make([]string, 1, len(plan.Fields)*2+1)}
	s.columns[0] = "_line"
	definitions := []string{"_line integer PRIMARY KEY"}
	for i, field := range plan.Fields {
		s.index[field.Column] = i
		if field.Type == information.FieldRef {
			s.columns = append(s.columns, rawName(i))
			definitions = append(definitions, rawName(i)+" text", quote(field.Column)+" uuid")
			continue
		}
		s.columns = append(s.columns, field.Column)
		dataType := field.Type.SQLType()
		if field.Column == "period" {
			dataType = "timestamptz"
		}
		definitions = append(definitions, quote(field.Column)+" "+dataType)
	}
	if _, err := s.tx.Exec(ctx, "CREATE TEMP TABLE "+_importRows+" ("+strings.Join(definitions, ", ")+") ON COMMIT DROP"); err != nil {
		return nil, err
	}
	if _, err := s.tx.Exec(ctx, "CREATE TEMP TABLE "+_importIssues+" (line integer, field integer, code text, message text) ON COMMIT DROP"); err != nil {
		return nil, err
	}
	if plan.Mode == registerimport.Replace {
		scope := registerimport.Row{Values: make([]any, len(plan.Fields))}
		for i, field := range plan.Fields {
			if field.Column == "period" {
				scope.Values[i] = plan.Period
			} else if value, ok := plan.Scope[field.Column]; ok {
				scope.Values[i] = strings.TrimSpace(value)
			}
		}
		if err := s.Copy(ctx, []registerimport.Row{scope}, nil); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func rawName(index int) string { return "_raw_" + strconv.Itoa(index) }

func (s *importStage) Copy(ctx context.Context, rows []registerimport.Row, issues []registerimport.RowError) error {
	_, err := s.tx.CopyFrom(ctx, pgx.Identifier{"pg_temp", "mp_import_rows"}, s.columns, pgx.CopyFromSlice(len(rows), func(i int) ([]any, error) {
		row := rows[i]
		values := make([]any, 1, len(s.columns))
		values[0] = row.Line
		for j, value := range row.Values {
			if s.plan.Fields[j].Type == information.FieldRef && value != nil {
				text := value.(string)
				if uid, err := id.Parse(text); err == nil {
					value = "u:" + uid.String()
				} else {
					value = "t:" + text
				}
			}
			values = append(values, value)
		}
		return values, nil
	}))
	if err != nil || len(issues) == 0 {
		return err
	}
	_, err = s.tx.CopyFrom(ctx, pgx.Identifier{"pg_temp", "mp_import_issues"}, []string{"line", "field", "code", "message"},
		pgx.CopyFromSlice(len(issues), func(i int) ([]any, error) {
			row := issues[i]
			return []any{row.Line, s.index[row.Column], row.Code, row.Message}, nil
		}))
	return err
}

func matchKey(columns []string, left, right string) string {
	exprs := make([]string, len(columns))
	for i, column := range columns {
		c := quote(column)
		exprs[i] = left + "." + c + " = " + right + "." + c
	}
	return strings.Join(exprs, " AND ")
}

func (s *importStage) Check(ctx context.Context) error {
	key := strings.Join(quoted(s.key), ", ")
	if _, err := s.tx.Exec(ctx, "CREATE INDEX ON "+_importRows+" ("+key+") WHERE _line > 0"); err != nil {
		return err
	}
	if _, err := s.tx.Exec(ctx, "ANALYZE "+_importRows); err != nil {
		return err
	}
	nonnull := make([]string, len(s.key))
	for i, column := range s.key {
		nonnull[i] = quote(column) + " IS NOT NULL"
	}
	_, err := s.tx.Exec(ctx, `INSERT INTO `+_importIssues+`
		SELECT _line, $1, 'DUPLICATE_KEY', 'Ключ записи повторяется в файле'
		FROM (SELECT _line, count(*) OVER (PARTITION BY `+key+`) AS copies
			FROM `+_importRows+` WHERE _line > 0 AND `+strings.Join(nonnull, " AND ")+`) d WHERE copies > 1`, s.index[s.key[0]])
	if err != nil || s.plan.Mode != registerimport.Replace {
		return err
	}
	for _, col := range s.scopeColumns() {
		_, err := s.tx.Exec(ctx, `INSERT INTO `+_importIssues+`
			SELECT row._line,$1,'OUTSIDE_SCOPE','Значение вне области замещения'
			FROM `+_importRows+` row CROSS JOIN `+_importRows+` scope
			WHERE scope._line=0 AND row._line>0 AND row.`+quote(col)+` <> scope.`+quote(col), s.index[col])
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *importStage) Errors(ctx context.Context, filePositions []int) (int64, []registerimport.RowError, error) {
	var count int64
	if err := s.tx.QueryRow(ctx, "SELECT count(*) FROM "+_importIssues).Scan(&count); err != nil || count == 0 {
		return count, nil, err
	}
	rows, err := s.tx.Query(ctx, "SELECT line,field,code,message FROM "+_importIssues+
		` ORDER BY line, (($1::integer[])[field+1] < 0), ($1::integer[])[field+1], field, code LIMIT $2`,
		filePositions, registerimport.MaxErrors)
	if err != nil {
		return count, nil, err
	}
	defer rows.Close()
	result := make([]registerimport.RowError, 0, min(int64(registerimport.MaxErrors), count))
	for rows.Next() {
		var issue registerimport.RowError
		var field int
		if err := rows.Scan(&issue.Line, &field, &issue.Code, &issue.Message); err != nil {
			return count, nil, err
		}
		issue.Column = s.plan.Fields[field].Column
		result = append(result, issue)
	}
	return count, result, rows.Err()
}

func (s *importStage) scopeColumns() []string {
	columns := make([]string, 0, len(s.plan.Scope)+1)
	for _, column := range s.key {
		if _, ok := s.plan.Scope[column]; ok || column == "period" {
			columns = append(columns, column)
		}
	}
	return columns
}

func (s *importStage) victims(selectList string) string {
	scope := s.scopeColumns()
	filters := make([]string, 0, len(scope)+1)
	for _, column := range scope {
		col := quote(column)
		filters = append(filters, "target."+col+" = (SELECT "+col+" FROM "+_importRows+" WHERE _line=0)")
	}
	filters = append(filters, "NOT EXISTS (SELECT 1 FROM "+_importRows+" row WHERE row._line>0 AND "+matchKey(s.key, "target", "row")+")")
	return "SELECT " + selectList + " FROM " + quote(s.plan.Schema.Table) + " target WHERE " + strings.Join(filters, " AND ")
}

func (s *importStage) Forecast(ctx context.Context) (registerimport.Result, error) {
	var result registerimport.Result
	if err := s.tx.QueryRow(ctx, "SELECT count(*) FROM "+_importRows+" WHERE _line>0").Scan(&result.WouldWrite); err != nil {
		return result, err
	}
	if s.plan.Mode == registerimport.Replace {
		err := s.tx.QueryRow(ctx, s.victims("count(*)")).Scan(&result.WouldDelete)
		return result, err
	}
	return result, nil
}

func (s *importStage) Lock(ctx context.Context) error {
	err := LockInformationRegister(ctx, s.plan.Schema, false)
	if errors.Is(err, postgres.ErrRelationBusy) {
		return fmt.Errorf("%w: %w", registerimport.ErrWriterBusy, err)
	}
	return err
}

func (s *importStage) Apply(ctx context.Context, batchSize int, progress func(int64) error) (result registerimport.Result, err error) {
	if s.plan.Mode == registerimport.Replace {
		// Smaller batches let PostgreSQL find each victim via the register's
		// primary key and bound the work of one DELETE on large registers.
		result.Deleted, err = s.deleteMissing(ctx, min(batchSize, 1000), progress)
		if err != nil {
			return result, err
		}
	}
	var after, written int
	statement := s.upsertStatement()
	for {
		if err := s.tx.QueryRow(ctx, statement, after, batchSize).Scan(&after, &written); err != nil {
			return result, err
		}
		if written == 0 {
			return result, nil
		}
		result.Written += int64(written)
		if err := progress(int64(written)); err != nil {
			return result, err
		}
	}
}

func (s *importStage) upsertStatement() string {
	columns := strings.Join(quoted(s.plan.Schema.Columns()), ", ")
	updates := make([]string, 0, len(s.plan.Schema.Resources))
	for _, col := range s.plan.Schema.ResourceColumns() {
		q := quote(col)
		updates = append(updates, q+"=EXCLUDED."+q)
	}
	return `WITH picked AS MATERIALIZED (SELECT _line, ` + columns + " FROM " + _importRows + `
		WHERE _line > $1 ORDER BY _line LIMIT $2), applied AS (
			INSERT INTO ` + quote(s.plan.Schema.Table) + " (" + columns + ") SELECT " + columns + ` FROM picked
			ON CONFLICT (` + strings.Join(quoted(s.key), ", ") + ") DO UPDATE SET " + strings.Join(updates, ", ") + `
			RETURNING 1)
		SELECT coalesce((SELECT max(_line) FROM picked),0),count(*) FROM applied`
}

func (s *importStage) deleteMissing(ctx context.Context, batchSize int, progress func(int64) error) (int64, error) {
	keys := make([]string, len(s.key))
	for i, column := range s.key {
		keys[i] = "target." + quote(column)
	}
	tag, err := s.tx.Exec(ctx, "CREATE TEMP TABLE "+_importDeletes+" ON COMMIT DROP AS "+
		s.victims("row_number() OVER () AS _n, "+strings.Join(keys, ", ")))
	if err != nil {
		return 0, err
	}
	if _, err := s.tx.Exec(ctx, "CREATE UNIQUE INDEX ON "+_importDeletes+" (_n)"); err != nil {
		return 0, err
	}
	if _, err := s.tx.Exec(ctx, "ANALYZE "+_importDeletes); err != nil {
		return 0, err
	}
	statement := s.deleteStatement()
	var deleted int64
	for offset := int64(0); offset < tag.RowsAffected(); offset += int64(batchSize) {
		batch, err := s.tx.Exec(ctx, statement, offset, offset+int64(batchSize))
		if err != nil {
			return 0, err
		}
		deleted += batch.RowsAffected()
		if err := progress(0); err != nil {
			return 0, err
		}
	}
	return deleted, nil
}

func (s *importStage) deleteStatement() string {
	return "DELETE FROM " + quote(s.plan.Schema.Table) + " target USING " + _importDeletes + " victim WHERE victim._n > $1 AND victim._n <= $2 AND " +
		matchKey(s.key, "target", "victim")
}

// ClassifyImportApplyError preserves the SQL error and classifies an
// interrupted application, including an error from its final commit.
func ClassifyImportApplyError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && slices.Contains([]string{"40P01", "40001", "55P03"}, pgErr.Code) {
		return fmt.Errorf("%w: %w", registerimport.ErrInterrupted, err)
	}
	return err
}
