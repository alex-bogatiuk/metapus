package readaccess

import (
	"context"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain"
)

type ReadSnapshot func(context.Context, func(context.Context) error) error

// ReadMovements authorizes the complete source document before any provider is
// called. Source, movement data and related presentations share one snapshot.
func (s *Service) ReadMovements(ctx context.Context, key string, uid id.ID, snapshot ReadSnapshot, authorize func(context.Context, id.ID) error, providers []entity.MovementProvider, resolver domain.RefResolver) ([]entity.DocumentMovement, error) {
	definition, err := s.Require(ctx, key)
	if err != nil {
		return nil, err
	}
	result := make([]entity.DocumentMovement, 0)
	err = snapshot(ctx, func(ctx context.Context) error {
		if err := authorize(ctx, uid); err != nil {
			return err
		}
		for _, provider := range providers {
			rows, err := s.providerMovements(ctx, provider, uid)
			if err != nil {
				return err
			}
			for _, row := range rows {
				projected, ok := projectMovement(ctx, definition, row)
				if ok {
					result = append(result, projected)
				}
			}
		}
		if resolver != nil {
			return EnrichMovementRefs(ctx, result, resolver)
		}
		for _, row := range result {
			for _, column := range row.Columns {
				if column.Type == "typed_ref" || column.Type == "ref" || column.Type == "amount" {
					delete(row.Data, column.Key)
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// ReadableMovementProvider is a register whose document movements are read
// under its own permission, RLS and read rules (a declarative accumulation
// register).
type ReadableMovementProvider interface {
	entity.MovementProvider
	Key() string
	ReadableDocumentMovements(ctx context.Context, recorderID id.ID, keep func(movement any, references map[string]string) bool) ([]entity.DocumentMovement, error)
}

// providerMovements reads a provider's movements of the document. A
// registered accumulation register shows nothing to a reader without its
// read permission, and only the movements its RLS and read rules admit; the
// check uses the stored values, before columns are hidden. Other registers
// show their movements under the document's permission alone.
func (s *Service) providerMovements(ctx context.Context, provider entity.MovementProvider, uid id.ID) ([]entity.DocumentMovement, error) {
	register, ok := provider.(ReadableMovementProvider)
	if !ok {
		return provider.GetDocumentMovements(ctx, uid)
	}
	key := register.Key()
	definition, known := s.registry.Definition(key)
	if !known || !definition.Register {
		return provider.GetDocumentMovements(ctx, uid)
	}
	if _, err := s.Require(ctx, key); err != nil {
		return nil, nil
	}
	scope := security.GetDataScope(ctx)
	rules := security.GetApplicableRules(ctx, key, "read")
	return register.ReadableDocumentMovements(ctx, uid, func(movement any, references map[string]string) bool {
		dimensions := make(map[string]string, len(definition.Dimensions))
		for dimension, column := range definition.Dimensions {
			value := references[column]
			if value == "" {
				return false
			}
			dimensions[dimension] = value
		}
		if !scope.CanAccessRecord(key, dimensions) {
			return false
		}
		return len(rules) == 0 || (s.policies != nil && s.policies.Evaluate(ctx, rules, "read", movement) == nil)
	})
}

func sourceFieldAllowed(policy *security.FieldPolicy, path string) bool {
	if part, field, ok := strings.Cut(path, "."); ok {
		return policy.IsFieldAllowed(path) && policy.IsFieldAllowed(part) && policy.IsTablePartFieldAllowed(part, field)
	}
	return policy.IsFieldAllowed(path)
}

// projectMovement hides movement columns the reader may not see. A source
// field policy admits only columns the document declares in MovementSources
// with every listed field readable; a register policy admits only readable
// PolicyFields.
func projectMovement(ctx context.Context, source Definition, row entity.DocumentMovement) (entity.DocumentMovement, bool) {
	sourcePolicy := security.GetFieldPolicy(ctx, source.Key, "read")
	registerPolicy := security.GetFieldPolicy(ctx, row.PolicyEntity, "read")
	if sourcePolicy != nil && !sourcePolicy.IsFieldAllowed("record_type") {
		row.RecordType = ""
	}
	if registerPolicy != nil {
		if !registerPolicy.IsFieldAllowed("period") {
			row.Period = time.Time{}
		}
		if !registerPolicy.IsFieldAllowed("record_type") {
			row.RecordType = ""
		}
	}
	dependencies := source.MovementSources
	if columns, addOn := source.AddOnMovementSources[row.PolicyEntity]; addOn {
		dependencies = columns
	}
	// Presence of a movement would disclose the posting state itself.
	if sourcePolicy != nil && !sourcePolicy.IsFieldAllowed("posted") {
		return entity.DocumentMovement{}, false
	}
	if sourcePolicy != nil && !sourcePolicy.IsFieldAllowed("date") {
		row.Period = time.Time{}
	}
	// Only a role policy requires an explicit source mapping for every
	// column. Hiding one optional field must not remove unrelated movements.
	requireMapping := security.GetFieldPolicies(ctx)[source.Key+":read"] != nil
	columns := make([]entity.MovementColumnDef, 0, len(row.Columns))
	values := make(map[string]any)
	for _, column := range row.Columns {
		paths, mapped := dependencies[column.Key]
		allowed := true
		if sourcePolicy != nil {
			allowed = mapped || !requireMapping
			for _, path := range paths {
				allowed = allowed && sourceFieldAllowed(sourcePolicy, path)
			}
		}
		if registerPolicy != nil {
			allowed = allowed && column.PolicyField != "" && registerPolicy.IsFieldAllowed(column.PolicyField)
		}
		if allowed {
			columns = append(columns, column)
			if value, ok := row.Data[column.Key]; ok {
				values[column.Key] = value
			}
		}
	}
	row.Columns, row.Data = columns, values
	return row, len(columns) > 0
}
