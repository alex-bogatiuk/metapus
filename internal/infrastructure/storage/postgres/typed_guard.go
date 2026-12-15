package postgres

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

func (r *MarkedObjectsRepo) globalOrder() []string {
	defs := r.registry.List()
	names := make([]string, 0, len(defs))
	for _, d := range defs {
		if d.Register != nil {
			continue
		}
		names = append(names, d.Name)
	}
	return r.lockOrder(names)
}

type typedGuard struct {
	repo     *MarkedObjectsRepo
	def      metadata.EntityDef
	order    []string
	incoming []refFieldSpec
}

func NewTypedGuard(reg *metadata.Registry, name string) domain.TypedReferenceGuard {
	d, ok := reg.Get(name)
	if !ok {
		panic("unknown entity " + name)
	}
	repo := NewMarkedObjectsRepo(reg, nil)
	g := &typedGuard{repo: repo, def: d, order: repo.globalOrder()}
	for _, spec := range repo.finder.buildRefSpecs(name) {
		if spec.isTypedRef {
			g.incoming = append(g.incoming, spec)
		}
	}
	return g
}

func (g *typedGuard) CheckDelete(ctx context.Context, key id.ID) error {
	if len(g.incoming) == 0 {
		return nil
	}
	q := MustGetTxManager(ctx).GetQuerier(ctx)
	if _, err := q.Exec(ctx, "SELECT id FROM "+g.def.TableName+" WHERE id=$1 FOR UPDATE", key); err != nil {
		return err
	}
	for _, spec := range g.incoming {
		sql, args := g.repo.finder.buildCountQuery(spec, domain.FindReferencesRequest{EntityName: g.def.Name, EntityID: key})
		var count int
		if err := q.QueryRow(ctx, sql, args...).Scan(&count); err != nil {
			return err
		}
		if count > 0 {
			return apperror.NewConflict("Объект используется в других документах. Удаление невозможно.").WithDetail("entity", g.def.TableName).WithDetail("id", key.String())
		}
	}
	return nil
}

func (g *typedGuard) CheckWrite(ctx context.Context, model any, existing bool) error {
	source := entity.NewTypedRef(g.def.Name, model.(interface{ GetID() id.ID }).GetID())
	targets := map[string]map[id.ID]string{}
	add := func(ref entity.TypedRef, path string) {
		if targets[ref.Type] == nil {
			targets[ref.Type] = map[id.ID]string{}
		}
		targets[ref.Type][ref.ID] = path
	}
	check := func(row reflect.Value, fields []metadata.FieldDef, prefix string) error {
		for _, field := range fields {
			if field.Type != metadata.TypeTypedRef {
				continue
			}
			v, ok := fieldByDBTag(row.Interface(), field.DBColumn)
			if !ok {
				return fmt.Errorf("%s.%s: missing field", g.def.Name, field.Name)
			}
			ref := v.Interface().(entity.TypedRef)
			if ref.IsZero() {
				continue
			}
			path := prefix + field.Name
			if ref.Validate() != nil || !slices.Contains(field.AllowedRefTypes, ref.Type) {
				return apperror.NewValidation("Недопустимая ссылка").WithDetail("field", path)
			}
			if ref != source {
				add(ref, path)
			}
		}
		return nil
	}
	header := reflect.Indirect(reflect.ValueOf(model))
	if err := check(header, g.def.Fields, ""); err != nil {
		return err
	}
	for _, part := range g.def.TableParts {
		if !slices.ContainsFunc(part.Columns, func(f metadata.FieldDef) bool { return f.Type == metadata.TypeTypedRef }) {
			continue
		}
		for f := range StructFieldsWithEmbedded(header.Type()) {
			if strings.Split(f.Tag.Get("json"), ",")[0] != part.Name {
				continue
			}
			lines := header.FieldByIndex(f.Index)
			for i := 0; i < lines.Len(); i++ {
				if err := check(lines.Index(i), part.Columns, fmt.Sprintf("%s[%d].", part.Name, i)); err != nil {
					return err
				}
			}
		}
	}
	if existing {
		add(source, "id")
	}
	for _, name := range g.order {
		keys := targets[name]
		if len(keys) == 0 {
			continue
		}
		d, _ := g.repo.registry.Get(name)
		ids := slices.Collect(maps.Keys(keys))
		slices.SortFunc(ids, func(a, b id.ID) int { return bytes.Compare(a[:], b[:]) })
		// Split at the source so all locks, including the stronger source lock, follow ID order.
		for len(ids) > 0 {
			n := len(ids)
			mode := "FOR KEY SHARE"
			if name == source.Type && existing {
				if ids[0] == source.ID {
					n = 1
					mode = "FOR NO KEY UPDATE"
				} else if i := slices.Index(ids, source.ID); i > 0 {
					n = i
				}
			}
			rows, err := MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, "SELECT id FROM "+d.TableName+" WHERE id=ANY($1) ORDER BY id "+mode, ids[:n])
			if err != nil {
				return err
			}
			for rows.Next() {
				var key id.ID
				if err := rows.Scan(&key); err != nil {
					rows.Close()
					return err
				}
				delete(keys, key)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
			ids = ids[n:]
		}
		for _, path := range keys {
			return apperror.NewValidation("Объект не найден").WithDetail("field", path)
		}
	}
	return nil
}
