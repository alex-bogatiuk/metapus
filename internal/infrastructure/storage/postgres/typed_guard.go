package postgres

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/posting"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
	"github.com/alex-bogatiuk/metapus/internal/domain/settings"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

func (r *MarkedObjectsRepo) globalOrder() []string {
	defs := r.registry.List()
	names := make([]string, 0, len(defs))
	for _, d := range defs {
		if d.Type == metadata.TypeRegister {
			continue
		}
		names = append(names, d.Name)
	}
	return r.lockOrder(names)
}

// TypedGuards binds the immutable reference lock order of one resolved
// registry. It is never shared across registries or configuration revisions.
type TypedGuards struct {
	repo     *MarkedObjectsRepo
	order    []string
	groups   []settings.DeclaredGroup
	declared []information.Declared
}

// NewTypedGuards computes the dependency graph once, before binding entities.
func NewTypedGuards(reg *metadata.Registry, groups []settings.DeclaredGroup, declared ...information.Declared) *TypedGuards {
	repo := NewMarkedObjectsRepo(reg, nil)
	return &TypedGuards{repo: repo, order: repo.globalOrder(), groups: groups, declared: declared}
}

// TableOrder gives registers the same target-before-source order as the guards.
func (b *TypedGuards) TableOrder() []string {
	reg, order := b.repo.registry, b.order
	tables := make([]string, 0, len(order))
	seen := make(map[string]bool, len(order))
	for _, name := range order {
		d, ok := reg.Get(name)
		if !ok {
			continue
		}
		table := deriveTableName(d)
		if table == "" || seen[table] {
			continue
		}
		seen[table] = true
		tables = append(tables, table)
	}
	return tables
}

type lockedTypedRefsKey struct{}

// WithLockedTypedRefs records polymorphic targets already validated and locked
// FOR KEY SHARE (or stronger) in the current transaction so subsequent register
// writes do not re-lock them out of order.
func WithLockedTypedRefs(ctx context.Context, locked map[string]map[id.ID]bool) context.Context {
	if len(locked) == 0 {
		return ctx
	}
	merged := map[string]map[id.ID]bool{}
	if prev, ok := ctx.Value(lockedTypedRefsKey{}).(map[string]map[id.ID]bool); ok {
		for table, ids := range prev {
			merged[table] = maps.Clone(ids)
		}
	}
	for table, ids := range locked {
		if merged[table] == nil {
			merged[table] = make(map[id.ID]bool, len(ids))
		}
		maps.Copy(merged[table], ids)
	}
	return context.WithValue(ctx, lockedTypedRefsKey{}, merged)
}

// IsTypedRefLocked reports whether (table, key) was already locked in ctx.
func IsTypedRefLocked(ctx context.Context, table string, key id.ID) bool {
	locked, _ := ctx.Value(lockedTypedRefsKey{}).(map[string]map[id.ID]bool)
	return locked[table][key]
}

type registerTypedRefSpec struct {
	table  string
	column string
}

type typedGuard struct {
	repo         *MarkedObjectsRepo
	def          metadata.EntityDef
	order        []string
	incoming     []refFieldSpec
	registerRefs []registerTypedRefSpec
	settingRefs  []settingReference
}

// NewTypedGuard guards the entity name against references no foreign key
// protects: composite ones, and those of the settings groups and declared.
func NewTypedGuard(reg *metadata.Registry, name string, groups []settings.DeclaredGroup, declared ...information.Declared) domain.TypedReferenceGuard {
	return NewTypedGuards(reg, groups, declared...).ForEntity(name)
}

// ForEntity prepares the incoming references specific to one entity.
func (b *TypedGuards) ForEntity(name string) domain.TypedReferenceGuard {
	repo := b.repo
	d, ok := repo.registry.Get(name)
	if !ok {
		panic("unknown entity " + name)
	}
	g := &typedGuard{repo: repo, def: d, order: b.order, settingRefs: settingReferences(repo.registry, b.groups, d)}
	for _, register := range b.declared {
		schema := register.Schema()
		for _, field := range slices.Concat(schema.Dimensions, schema.Resources) {
			if field.Type == registers.FieldTypedRef && slices.Contains(field.AllowedRefTypes, d.Name) {
				g.registerRefs = append(g.registerRefs, registerTypedRefSpec{table: schema.Table, column: field.Column})
			}
		}
	}
	for _, spec := range repo.finder.buildRefSpecs(name) {
		if spec.isTypedRef {
			g.incoming = append(g.incoming, spec)
		}
	}
	return g
}

func (g *typedGuard) CheckDelete(ctx context.Context, key id.ID) error {
	if len(g.incoming) == 0 && len(g.registerRefs) == 0 && len(g.settingRefs) == 0 {
		return nil
	}
	q := MustGetTxManager(ctx).GetQuerier(ctx)
	if _, err := q.Exec(ctx, "SELECT id FROM "+g.def.TableName+" WHERE id=$1 FOR UPDATE", key); err != nil {
		return err
	}
	for _, ref := range g.settingRefs {
		used, err := ref.used(ctx, key)
		if err != nil {
			return err
		}
		if used {
			return apperror.NewConflict(fmt.Sprintf("Объект выбран в настройках: «%s», поле «%s». Удаление невозможно.", ref.group.Label, ref.Label))
		}
	}
	for _, spec := range g.registerRefs {
		var count int64
		query := fmt.Sprintf("SELECT count(*) FROM %s WHERE %s = $1 AND %s = $2",
			pgx.Identifier{spec.table}.Sanitize(),
			pgx.Identifier{spec.column + "_type"}.Sanitize(),
			pgx.Identifier{spec.column + "_id"}.Sanitize(),
		)
		if err := q.QueryRow(ctx, query, g.def.Name, key).Scan(&count); err != nil {
			return fmt.Errorf("count references in %s: %w", spec.table, err)
		}
		if count > 0 {
			return apperror.NewConflict("Объект используется в регистре сведений. Удаление невозможно.")
		}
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
	_, err := g.CheckWriteWithRefs(ctx, model, existing, nil)
	return err
}

func (g *typedGuard) CheckWriteWithRefs(ctx context.Context, model any, existing bool, extra []posting.PlannedTypedRef) (context.Context, error) {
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
			owner, column := row, field.DBColumn
			if ext := field.Extension; ext != nil {
				column = ext.Column
				doc := model.(entity.Extensible)
				if prefix == "" {
					owner = reflect.ValueOf(doc.ExtensionValues().Find(reflect.PointerTo(ext.Model)))
				} else {
					key, ok := fieldByDBTag(row.Interface(), "line_id")
					if !ok {
						return fmt.Errorf("%s: missing line_id", prefix)
					}
					owner = entity.LineExtensionValues(doc, ext.Model, false).MapIndex(key)
				}
				if !owner.IsValid() || owner.IsNil() {
					continue
				}
			}
			v, ok := fieldByDBTag(owner.Interface(), column)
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
		return ctx, err
	}
	for _, part := range g.def.TableParts {
		if !slices.ContainsFunc(part.Columns, func(f metadata.FieldDef) bool { return f.Type == metadata.TypeTypedRef }) {
			continue
		}
		if part.AddedModel != nil {
			lines := entity.AddedPartLines(model.(entity.Extensible), part.AddedModel, false)
			if lines.IsValid() {
				for i := 0; i < lines.Len(); i++ {
					if err := check(lines.Index(i), part.Columns, fmt.Sprintf("%s[%d].", part.Name, i)); err != nil {
						return ctx, err
					}
				}
			}
			continue
		}
		for f := range StructFieldsWithEmbedded(header.Type()) {
			if strings.Split(f.Tag.Get("json"), ",")[0] != part.Name {
				continue
			}
			lines := header.FieldByIndex(f.Index)
			for i := 0; i < lines.Len(); i++ {
				if err := check(lines.Index(i), part.Columns, fmt.Sprintf("%s[%d].", part.Name, i)); err != nil {
					return ctx, err
				}
			}
		}
	}
	locked := map[string]map[id.ID]bool{}
	markLocked := func(table string, key id.ID) {
		if table == "" {
			return
		}
		if locked[table] == nil {
			locked[table] = map[id.ID]bool{}
		}
		locked[table][key] = true
	}
	movements := map[string]bool{}
	for _, item := range extra {
		if item.Ref.Validate() != nil {
			return ctx, apperror.NewValidation("Недопустимая ссылка").WithDetail("field", item.Field)
		}
		d, ok := g.repo.registry.Get(item.Ref.Type)
		if !ok || deriveTableName(d) == "" {
			return ctx, apperror.NewValidation("Недопустимая ссылка").WithDetail("field", item.Field)
		}
		if item.Ref == source {
			if !existing {
				// New recorder row is inserted later in the same transaction;
				// CheckRecorder validates it against the saved document.
				markLocked(deriveTableName(d), source.ID)
			}
			continue
		}
		add(item.Ref, item.Field)
		movements[item.Field] = true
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
		table := deriveTableName(d)
		for key := range keys {
			markLocked(table, key)
		}
		var updateID id.ID
		if existing && name == source.Type {
			updateID = source.ID
		}
		if err := LockTypedReferences(ctx, table, keys, updateID, func(path string) error {
			if movements[path] {
				return MissingMovementTarget(path)
			}
			return MissingObject(path)
		}); err != nil {
			return ctx, err
		}
	}
	return WithLockedTypedRefs(ctx, locked), nil
}

// LockTypedReferences checks and locks a table's targets for the current
// transaction. keys maps IDs to field paths and is consumed by the check;
// missing builds the error for the first path whose target does not exist.
// Pass the source ID for an update of the same table, otherwise the zero ID.
func LockTypedReferences(ctx context.Context, table string, keys map[id.ID]string, updateID id.ID, missing func(path string) error) error {
	ids := slices.Collect(maps.Keys(keys))
	slices.SortFunc(ids, func(a, b id.ID) int { return bytes.Compare(a[:], b[:]) })
	// Split at the source so all locks, including the stronger source lock, follow ID order.
	for len(ids) > 0 {
		n := len(ids)
		mode := "FOR KEY SHARE"
		if !id.IsNil(updateID) {
			if ids[0] == updateID {
				n = 1
				mode = "FOR NO KEY UPDATE"
			} else if i := slices.Index(ids, updateID); i > 0 {
				n = i
			}
		}
		rows, err := MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, "SELECT id FROM "+pgx.Identifier{table}.Sanitize()+" WHERE id=ANY($1) ORDER BY id "+mode, ids[:n])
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
		return missing(path)
	}
	return nil
}

// MissingObject rejects a field that refers to an object that does not exist.
func MissingObject(path string) error {
	return apperror.NewValidation("Объект не найден").WithDetail("field", path)
}

// MissingMovementTarget rejects a planned movement whose target does not
// exist. The message names the register field ("<register>.<field>"), since a
// movement has no form field for the detail to point at.
func MissingMovementTarget(path string) error {
	return apperror.NewValidation(path+": объект не найден").WithDetail("field", path)
}
