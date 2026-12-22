// Package readaccess applies entity permissions, row policies and field
// projections before supplemental reads leave the application boundary.
package readaccess

import (
	"context"
	"crypto/cipher"
	"fmt"
	"slices"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type Field struct {
	Name, Column string
	WriteOnly    bool
}
type Definition struct {
	Schema                 *metadata.ReadSchema
	Key, Permission, Table string
	RequiredRoles          []string
	Dimensions             map[string]string
	Fields                 []Field
	SoftDelete             bool
	HasDeletionMark        bool
	HasFolder              bool
	// MovementSources maps movement column keys to the source document
	// fields that disclose them (see platform.MovementSourceProvider).
	MovementSources map[string][]string
	// AddOnMovementSources selects column dependencies by register key. An
	// empty entry hides all columns of that register under a document policy.
	AddOnMovementSources map[string]map[string][]string
	// Register marks a declarative accumulation register: it has no rows by
	// id; its movements are read with its own permission, RLS and rules.
	Register bool
}
type Registry interface {
	Definition(string) (Definition, bool)
}

const IDBatchSize = 1000

type Query struct {
	PresentationOnly bool
	// ResponseColumns is a closed selection of registered display columns.
	// A non-nil empty slice requests identity only.
	ResponseColumns []string
	PolicyColumns   map[string]bool
	IDs             []id.ID
	After           id.ID
	Limit           uint64
	Search          string
	SearchColumns   []string
	Scope           *security.DataScope
	// IncludeDeletionMarked also returns rows hidden by the soft-delete
	// filter. Setting a deletion mark fills _deleted_at, so ordinary reads
	// never see marked objects; tools that work on them (the deletion plan,
	// "Найти ссылки") opt in. Every other constraint still applies.
	IncludeDeletionMarked bool
}
type Record struct {
	ID         id.ID
	Entity     any
	Fields     map[string]any
	Dimensions map[string]string
}
type Repository interface {
	Read(context.Context, Definition, Query) ([]Record, error)
}
type Projection struct {
	ID     id.ID
	Fields map[string]any
}
type Service struct {
	cursors  cipher.AEAD
	registry Registry
	repo     Repository
	policies *security.PolicyEngine
}

func New(reg Registry, repo Repository, policies *security.PolicyEngine) *Service {
	return &Service{registry: reg, repo: repo, policies: policies, cursors: newCursorCipher()}
}

func (s *Service) Definition(key string) (Definition, bool) { return s.registry.Definition(key) }
func (s *Service) Require(ctx context.Context, key string) (Definition, error) {
	d, ok := s.registry.Definition(key)
	if !ok || (d.Permission == "" && len(d.RequiredRoles) == 0) {
		return Definition{}, apperror.NewForbidden("entity read permission is not registered")
	}
	user := appctx.GetUser(ctx)
	if user == nil {
		return Definition{}, apperror.NewUnauthorized("authentication required")
	}
	for _, role := range d.RequiredRoles {
		if !slices.Contains(user.Roles, role) {
			return Definition{}, apperror.NewForbidden("insufficient role")
		}
	}
	if d.Permission != "" && !user.IsAdmin && !slices.Contains(user.Permissions, d.Permission) {
		return Definition{}, apperror.NewForbidden("insufficient permissions").WithDetail("required_permission", d.Permission)
	}
	return d, nil
}

func FieldAllowed(ctx context.Context, d Definition, field Field) bool {
	if field.WriteOnly {
		return false
	}
	policy := security.GetFieldPolicy(ctx, d.Key, "read")
	if policy == nil {
		return true
	}
	name := field.Column
	if name == "" {
		name = field.Name
	}
	return policy.IsFieldAllowed(name)
}

func (s *Service) ReadIDs(ctx context.Context, key string, ids []id.ID) ([]Projection, error) {
	return s.readIDs(ctx, key, ids, false, false)
}

// ReadIDsWithDeletionMarked is ReadIDs that also returns deletion-marked rows.
func (s *Service) ReadIDsWithDeletionMarked(ctx context.Context, key string, ids []id.ID) ([]Projection, error) {
	return s.readIDs(ctx, key, ids, true, false)
}

func (s *Service) readIDs(ctx context.Context, key string, ids []id.ID, includeMarked, presentationOnly bool) ([]Projection, error) {
	d, err := s.requireRows(ctx, key)
	if err != nil {
		return nil, err
	}
	unique := make([]id.ID, 0, len(ids))
	seen := make(map[id.ID]bool, len(ids))
	for _, v := range ids {
		if !id.IsNil(v) && !seen[v] {
			seen[v] = true
			unique = append(unique, v)
		}
	}
	if len(unique) == 0 {
		return []Projection{}, nil
	}
	result := make([]Projection, 0, len(unique))
	for batch := range slices.Chunk(unique, IDBatchSize) {
		rows, err := s.read(ctx, d, Query{IDs: batch, IncludeDeletionMarked: includeMarked, PresentationOnly: presentationOnly})
		if err != nil {
			return nil, err
		}
		result = append(result, s.project(ctx, d, rows)...)
	}
	return result, nil
}

// requireRows is Require for an entity read as rows by ID: a register is
// read only through its report views and document movements.
func (s *Service) requireRows(ctx context.Context, key string) (Definition, error) {
	d, err := s.Require(ctx, key)
	if err != nil {
		return Definition{}, err
	}
	if d.Register {
		return Definition{}, apperror.NewForbidden("a register is read through its reports")
	}
	return d, nil
}

func (s *Service) ReadOne(ctx context.Context, key string, uid id.ID) (Projection, error) {
	rows, err := s.ReadIDs(ctx, key, []id.ID{uid})
	if err != nil {
		return Projection{}, err
	}
	if len(rows) == 0 {
		return Projection{}, apperror.NewNotFound(key, uid.String())
	}
	return rows[0], nil
}

// SearchTarget describes a registered search source and its presentation.
// A nil DisplayColumns requests the regular field projection; a non-nil
// empty slice requests identity only.
type SearchTarget struct {
	Key                           string
	SearchColumns, DisplayColumns []string
}

type searchPlan struct {
	query  PresentationQuery
	output Definition
}

func (s *Service) prepareSearch(ctx context.Context, d Definition, target SearchTarget, query string, limit int) (*searchPlan, error) {
	allowed := make([]string, 0, len(target.SearchColumns))
	for _, column := range target.SearchColumns {
		for _, field := range d.Fields {
			if field.Column == column && FieldAllowed(ctx, d, field) {
				allowed = append(allowed, column)
				break
			}
		}
	}
	if len(allowed) == 0 || limit <= 0 {
		return nil, nil
	}
	// Search predicates and presentation columns have independent permissions.
	var display []string
	output := d
	if target.DisplayColumns != nil {
		display = make([]string, 0, len(target.DisplayColumns))
		output.Fields = make([]Field, 0, len(target.DisplayColumns))
		for _, field := range d.Fields {
			if slices.Contains(target.DisplayColumns, field.Column) && FieldAllowed(ctx, d, field) {
				display = append(display, field.Column)
				output.Fields = append(output.Fields, field)
			}
		}
	}
	request, allowedRead, err := s.prepareRead(ctx, d, Query{Search: query, SearchColumns: allowed, ResponseColumns: display})
	if err != nil || !allowedRead {
		return nil, err
	}
	// With CEL, inspect batches so denied rows do not consume the result limit.
	candidateLimit := limit
	if len(security.GetApplicableRules(ctx, d.Key, "read")) > 0 {
		candidateLimit = 100
	}
	request.Limit = uint64(candidateLimit)
	return &searchPlan{query: PresentationQuery{Key: target.Key, Definition: d, Query: request}, output: output}, nil
}

// Search checks fields before building predicates. Candidate batches are
// exhausted until enough allowed rows are found, without exposing raw totals.
func (s *Service) Search(ctx context.Context, key, query string, columns []string, limit int) ([]Projection, error) {
	d, err := s.requireRows(ctx, key)
	if err != nil {
		return nil, err
	}
	plan, err := s.prepareSearch(ctx, d, SearchTarget{Key: key, SearchColumns: columns}, query, limit)
	if err != nil {
		return nil, err
	}
	if plan == nil {
		return []Projection{}, nil
	}
	rows, err := s.repo.Read(ctx, plan.query.Definition, plan.query.Query)
	if err != nil {
		return nil, err
	}
	return s.finishSearch(ctx, plan, rows, limit)
}

// SearchEntities batches the first bounded candidate page of each allowed
// source. Result positions follow the registration order, including empty
// sources; a partially denied source continues using its own last scanned ID.
func (s *Service) SearchEntities(ctx context.Context, targets []SearchTarget, query string, limit int) ([][]Projection, error) {
	out := make([][]Projection, len(targets))
	type source struct {
		index int
		plan  *searchPlan
	}
	sources := make([]source, 0, len(targets))
	for i, target := range targets {
		d, err := s.requireRows(ctx, target.Key)
		if apperror.IsForbidden(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		plan, err := s.prepareSearch(ctx, d, target, query, limit)
		if err != nil {
			return nil, err
		}
		if plan != nil {
			sources = append(sources, source{i, plan})
		}
	}
	const maxQueries = 8
	for group := range slices.Chunk(sources, maxQueries) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		queries := make([]PresentationQuery, len(group))
		for i, src := range group {
			queries[i] = src.plan.query
		}
		rows, err := s.readGroup(ctx, queries)
		if err != nil {
			return nil, err
		}
		if len(rows) != len(group) {
			return nil, fmt.Errorf("incomplete search batch")
		}
		for i, src := range group {
			out[src.index], err = s.finishSearch(ctx, src.plan, rows[i], limit)
			if err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

func (s *Service) finishSearch(ctx context.Context, plan *searchPlan, rows []Record, limit int) ([]Projection, error) {
	request := plan.query.Query
	result := make([]Projection, 0, limit)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		result = append(result, s.project(ctx, plan.output, rows)...)
		if len(result) >= limit || uint64(len(rows)) < request.Limit {
			break
		}
		request.After = rows[len(rows)-1].ID
		var err error
		rows, err = s.repo.Read(ctx, plan.query.Definition, request)
		if err != nil {
			return nil, err
		}
	}
	return result[:min(len(result), limit)], nil
}

func (s *Service) prepareRead(ctx context.Context, d Definition, q Query) (Query, bool, error) {
	// All constraints originate here. Adapters do not reconstruct policies.
	q.Scope = security.GetDataScope(ctx)
	rules := security.GetApplicableRules(ctx, d.Key, "read")
	if len(rules) > 0 {
		var used map[string]bool
		if q.PresentationOnly || q.ResponseColumns != nil {
			used = map[string]bool{}
		}
		if s.policies == nil {
			return Query{}, false, apperror.NewForbidden("policy evaluator is unavailable")
		}
		available := make(map[string]bool, len(d.Fields))
		for _, f := range d.Fields {
			if f.Column != "" {
				available[f.Name] = true
			}
		}
		if err := s.policies.CheckProjection(rules, available, used); err != nil {
			return Query{}, false, nil
		}
		if q.PresentationOnly || q.ResponseColumns != nil {
			q.PolicyColumns = map[string]bool{}
			for _, f := range d.Fields {
				if used[f.Name] {
					q.PolicyColumns[f.Column] = true
				}
			}
		}
	}
	return q, true, nil
}

func (s *Service) read(ctx context.Context, d Definition, q Query) ([]Record, error) {
	q, allowed, err := s.prepareRead(ctx, d, q)
	if err != nil || !allowed {
		return nil, err
	}
	rows, err := s.repo.Read(ctx, d, q)
	if err != nil {
		return nil, fmt.Errorf("authorized read %s: %w", d.Key, err)
	}
	return rows, nil
}

func (s *Service) project(ctx context.Context, d Definition, rows []Record) []Projection {
	rules := security.GetApplicableRules(ctx, d.Key, "read")
	scope := security.GetDataScope(ctx)
	allowed := make(map[string]bool, len(d.Fields))
	for _, field := range d.Fields {
		if FieldAllowed(ctx, d, field) {
			allowed[field.Name] = true
		}
	}
	result := make([]Projection, 0, len(rows))
	for _, row := range rows {
		if !scope.CanAccessRecord(d.Key, row.Dimensions) {
			continue
		}
		if len(rules) > 0 && (s.policies == nil || s.policies.Evaluate(ctx, rules, "read", row.Entity) != nil) {
			continue
		}
		fields := make(map[string]any, len(row.Fields))
		for name, value := range row.Fields {
			if allowed[name] {
				fields[name] = value
			}
		}
		result = append(result, Projection{ID: row.ID, Fields: fields})
	}
	return result
}

type contextKey struct{}

func WithService(ctx context.Context, s *Service) context.Context {
	return context.WithValue(ctx, contextKey{}, s)
}

func FromContext(ctx context.Context) (*Service, bool) {
	s, ok := ctx.Value(contextKey{}).(*Service)
	return s, ok && s != nil
}

// Definitions and PolicyEngine expose framework-free dependencies to outbound
// query adapters. Application never receives their SQL representation.
func (s *Service) Definitions() Registry                { return s.registry }
func (s *Service) PolicyEngine() *security.PolicyEngine { return s.policies }

// ReadPresentations reads one target type with the same PresentationOnly
// projection as ReadReferenceGroups. Catalog codes are part of the label.
// Additional rule inputs are available only to the evaluator.
func (s *Service) ReadPresentations(ctx context.Context, key string, ids []id.ID) ([]Projection, error) {
	return s.readIDs(ctx, key, ids, false, true)
}
