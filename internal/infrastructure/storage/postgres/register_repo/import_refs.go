package register_repo

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
)

const _referenceBatch = 1000

type importReference struct {
	key    string
	table  string
	fields []int
}

func (s *importStage) references() []importReference {
	groups := make([]importReference, 0)
	for i, field := range s.plan.Fields {
		if field.Type != information.FieldRef {
			continue
		}
		index := slices.IndexFunc(groups, func(group importReference) bool { return group.key == field.RefKey })
		if index < 0 {
			groups = append(groups, importReference{key: field.RefKey, table: field.RefTable, fields: []int{i}})
		} else {
			groups[index].fields = append(groups[index].fields, i)
		}
	}
	slices.SortFunc(groups, func(a, b importReference) int {
		if order := strings.Compare(a.table, b.table); order != 0 {
			return order
		}
		return strings.Compare(a.key, b.key)
	})
	return groups
}

func (s *importStage) Resolve(ctx context.Context, checkpoint func() error) error {
	groups := s.references()
	if len(groups) == 0 {
		return nil
	}
	for _, ddl := range []string{
		"CREATE TEMP TABLE " + _importTokens + " (token text PRIMARY KEY, uid uuid, matches bigint) ON COMMIT DROP",
		"CREATE TEMP TABLE " + _importMatches + " (uid uuid, token text, PRIMARY KEY (uid,token)) ON COMMIT DROP",
		"CREATE TEMP TABLE " + _importAllowed + " (uid uuid PRIMARY KEY) ON COMMIT DROP",
	} {
		if _, err := s.tx.Exec(ctx, ddl); err != nil {
			return err
		}
	}
	for _, group := range groups {
		if err := s.resolveGroup(ctx, group, checkpoint); err != nil {
			return err
		}
	}
	return nil
}

func (s *importStage) resolveGroup(ctx context.Context, group importReference, checkpoint func() error) error {
	if _, err := s.tx.Exec(ctx, "TRUNCATE "+_importTokens+","+_importMatches+","+_importAllowed); err != nil {
		return err
	}
	def, err := s.reads.Require(ctx, group.key)
	if err != nil && !apperror.IsForbidden(err) {
		return err
	}
	if err == nil {
		if err := s.matchReferences(ctx, group, def, checkpoint); err != nil {
			return err
		}
	}
	for _, i := range group.fields {
		raw := rawName(i)
		col := quote(s.plan.Fields[i].Column)
		_, err := s.tx.Exec(ctx, "UPDATE "+_importRows+" r SET "+col+"=t.uid FROM "+_importTokens+
			" t WHERE t.token=lower(r."+raw+") AND t.matches=1")
		if err != nil {
			return err
		}
		_, err = s.tx.Exec(ctx, `INSERT INTO `+_importIssues+`
			SELECT r._line,$1,
				CASE WHEN t.matches>1 THEN 'AMBIGUOUS_REFERENCE' ELSE 'REFERENCE_NOT_FOUND' END,
				CASE WHEN t.matches>1 THEN 'Найдено несколько доступных элементов' ELSE 'Элемент не найден' END
			FROM `+_importRows+" r LEFT JOIN "+_importTokens+" t ON t.token=lower(r."+raw+") "+
			"WHERE r."+raw+" IS NOT NULL AND r."+col+" IS NULL", i)
		if err != nil {
			return err
		}
		if err := checkpoint(); err != nil {
			return err
		}
	}
	return nil
}

func (s *importStage) matchReferences(ctx context.Context, group importReference, def readaccess.Definition, checkpoint func() error) error {
	for _, i := range group.fields {
		raw := rawName(i)
		_, err := s.tx.Exec(ctx, "INSERT INTO "+_importTokens+" (token) SELECT DISTINCT lower("+raw+") FROM "+
			_importRows+" WHERE "+raw+" IS NOT NULL ON CONFLICT DO NOTHING")
		if err != nil {
			return err
		}
	}
	if _, err := s.tx.Exec(ctx, "ANALYZE "+_importTokens); err != nil {
		return err
	}

	// UUID inputs only participate in ID lookup. Code and name predicates
	// are built exclusively from fields the author may read.
	table := quote(group.table)
	lookup := "INSERT INTO " + _importMatches + " (uid,token) SELECT c.id,t.token FROM " + table + " c JOIN " + _importTokens + " t ON "
	// CASE guards the cast regardless of the planner's predicate ordering.
	uuid := "c.id=CASE WHEN left(t.token,2)='u:' THEN substr(t.token,3)::uuid END"
	guards := liveElementFilter(def)
	if _, err := s.tx.Exec(ctx, lookup+uuid+guards+" ON CONFLICT DO NOTHING"); err != nil {
		return err
	}
	for _, field := range def.Fields {
		if (field.Column != "code" && field.Column != "name") || !readaccess.FieldAllowed(ctx, def, field) {
			continue
		}
		join := "t.token='t:'||lower(c." + quote(field.Column) + ")"
		if _, err := s.tx.Exec(ctx, lookup+join+guards+" ON CONFLICT DO NOTHING"); err != nil {
			return err
		}
	}
	if _, err := s.tx.Exec(ctx, "ANALYZE "+_importMatches); err != nil {
		return err
	}
	for after := id.Nil(); ; {
		ids, err := selectIDs(ctx, s.tx, "SELECT DISTINCT uid FROM "+_importMatches+
			" WHERE uid>$1 ORDER BY uid LIMIT $2", after, _referenceBatch)
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			break
		}
		after = ids[len(ids)-1]
		allowed, err := s.reads.ReadIDs(ctx, group.key, ids)
		if err != nil {
			return err
		}
		if len(allowed) > 0 {
			_, err := s.tx.CopyFrom(ctx, pgx.Identifier{"pg_temp", "mp_import_allowed"}, []string{"uid"},
				pgx.CopyFromSlice(len(allowed), func(i int) ([]any, error) { return []any{allowed[i].ID}, nil }))
			if err != nil {
				return err
			}
		}
		if err := checkpoint(); err != nil {
			return err
		}
	}
	_, err := s.tx.Exec(ctx, "UPDATE "+_importTokens+` t SET uid=m.uid,matches=m.n FROM (
		SELECT token,min(m.uid::text)::uuid AS uid,count(*) AS n FROM `+_importMatches+" m JOIN "+
		_importAllowed+" a USING (uid) GROUP BY token) m WHERE m.token=t.token")
	return err
}

func liveElementFilter(def readaccess.Definition) string {
	filter := " WHERE true"
	if def.SoftDelete {
		filter += " AND c._deleted_at IS NULL"
	}
	if def.HasFolder {
		filter += " AND NOT c.is_folder"
	}
	if def.HasDeletionMark {
		filter += " AND NOT c.deletion_mark"
	}

	return filter
}

func selectIDs(ctx context.Context, tx interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, query string, args ...any) ([]id.ID, error) {
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[id.ID])
}

func (s *importStage) Recheck(ctx context.Context, checkpoint func() error) error {
	for _, group := range s.references() {
		if err := s.recheckGroup(ctx, group, checkpoint); err != nil {
			return err
		}
	}
	return nil
}

func (s *importStage) recheckGroup(ctx context.Context, group importReference, checkpoint func() error) error {
	def, ok := s.reads.Definition(group.key)
	if !ok {
		return fmt.Errorf("reference catalog is unavailable")
	}
	if _, err := s.tx.Exec(ctx, "TRUNCATE "+_importAllowed); err != nil {
		return err
	}
	for _, i := range group.fields {
		col := quote(s.plan.Fields[i].Column)
		_, err := s.tx.Exec(ctx, "INSERT INTO "+_importAllowed+" SELECT DISTINCT "+col+" FROM "+
			_importRows+" WHERE "+col+" IS NOT NULL ON CONFLICT DO NOTHING")
		if err != nil {
			return err
		}
	}
	for after := id.Nil(); ; {
		ids, err := selectIDs(ctx, s.tx, "SELECT uid FROM "+_importAllowed+" WHERE uid>$1 ORDER BY uid LIMIT $2", after, _referenceBatch)
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		after = ids[len(ids)-1]
		locked, err := selectIDs(ctx, s.tx, "SELECT c.id FROM "+quote(group.table)+" c"+liveElementFilter(def)+
			" AND c.id=ANY($1) ORDER BY c.id FOR SHARE", ids)
		if err != nil {
			return err
		}
		allowed, err := s.reads.ReadIDs(ctx, group.key, locked)
		if err != nil {
			return err
		}
		invalid := make(map[id.ID]bool, len(ids))
		for _, uid := range ids {
			invalid[uid] = true
		}
		for _, row := range allowed {
			delete(invalid, row.ID)
		}
		if len(invalid) > 0 {
			bad := make([]id.ID, 0, len(invalid))
			for uid := range invalid {
				bad = append(bad, uid)
			}
			for _, i := range group.fields {
				_, err := s.tx.Exec(ctx, `INSERT INTO `+_importIssues+`
					SELECT _line,$1,'REFERENCE_NOT_FOUND','Элемент не найден' FROM `+_importRows+
					" WHERE "+quote(s.plan.Fields[i].Column)+"=ANY($2)", i, bad)
				if err != nil {
					return err
				}
			}
		}
		if err := checkpoint(); err != nil {
			return err
		}
	}
}
