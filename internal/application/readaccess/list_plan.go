package readaccess

import (
	"context"
	"slices"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// ListPlan separates the public fields serialized in <Name>ListRow, the
// reference presentations to resolve, and the DB/extension columns required to
// read and authorize the page.
type ListPlan struct {
	ResponseFields map[string]bool
	Presentations  []string
	Projection     domain.ListProjection
}

// PlanList validates requested public list-row keys against the entity's
// compiled ReadSchema and builds an authorized narrow read plan.
//
// Rules:
//   - Unknown, dotted, table-part, non-list or write-only keys fail with a
//     generic validation error without disclosing internal names or policies.
//   - Known readable keys denied by FLS or disabled by functional options are
//     excluded from SQL, reference resolution and JSON so saved UI column
//     preferences continue working without leaking restricted data.
//   - Mandatory minimum list fields (id, version, deletionMark; plus posted and
//     postedVersion for documents) are always loaded subject to read access.
//   - Requesting a reference display (e.g. "customer") loads its FK column in
//     SQL and resolves the display without adding "customerId" to JSON unless
//     explicitly requested; requesting "customerId" alone never resolves the
//     display.
//   - Requesting a money field includes the entity's readable currency display
//     (and currency_id column) so multi-scale money values format accurately.
func (s *Service) PlanList(ctx context.Context, key string, requested []string) (ListPlan, error) {
	d, err := s.requireRows(ctx, key)
	if err != nil {
		return ListPlan{}, err
	}
	if d.Schema == nil || !d.Schema.Listable() {
		return ListPlan{}, apperror.NewForbidden("list unavailable")
	}
	if !d.Schema.ListProjection() {
		return ListPlan{}, apperror.NewValidation("fields projection is not supported for this entity")
	}
	if len(requested) == 0 {
		return ListPlan{}, apperror.NewValidation("invalid fields parameter")
	}

	canReadField := func(f metadata.ReadField) bool {
		if f.WriteOnly {
			return false
		}
		if options.Hidden(ctx, d.Key, "", f.Key) {
			return false
		}
		policyKey := f.PolicyKey
		if policyKey == "" {
			policyKey = f.DBColumn
		}
		if policyKey == "" && f.Extension != nil {
			policyKey = f.Extension.Column
		}
		return FieldAllowed(ctx, d, Field{Name: f.Key, Column: policyKey, WriteOnly: f.WriteOnly})
	}

	idField, ok := d.Schema.Field("id")
	if !ok || !canReadField(idField) {
		return ListPlan{}, apperror.NewForbidden("identity unavailable")
	}

	baseSeen := map[string]bool{"id": true}
	baseCols := []string{"id"}
	extSeen := map[string]map[string]bool{}
	extCols := map[string][]string{}
	responseFields := make(map[string]bool, len(requested)+4)
	presSeen := map[string]bool{}
	presentations := make([]string, 0, len(requested))

	addStorage := func(f metadata.ReadField) {
		if f.Extension != nil {
			tbl, col := f.Extension.Table, f.Extension.Column
			if tbl == "" || col == "" {
				return
			}
			if extSeen[tbl] == nil {
				extSeen[tbl] = map[string]bool{}
			}
			if !extSeen[tbl][col] {
				extSeen[tbl][col] = true
				extCols[tbl] = append(extCols[tbl], col)
			}
			return
		}
		if f.DBColumn != "" && !baseSeen[f.DBColumn] {
			baseSeen[f.DBColumn] = true
			baseCols = append(baseCols, f.DBColumn)
		}
	}

	// Minimum service fields of <Name>ListRow.
	minKeys := []string{"version", "deletionMark"}
	if d.Schema.Document() {
		minKeys = append(minKeys, "posted", "postedVersion")
	}
	for _, minKey := range minKeys {
		if f, exists := d.Schema.Field(minKey); exists && canReadField(f) {
			addStorage(f)
		}
	}

	needCurrency := false
	for _, rawKey := range requested {
		if !d.Schema.HasListField(rawKey) {
			return ListPlan{}, apperror.NewValidation("invalid fields parameter")
		}
		field, isDisplay, exists := d.Schema.FieldByPublicKey(rawKey)
		if !exists || field.WriteOnly {
			return ListPlan{}, apperror.NewValidation("invalid fields parameter")
		}
		if !canReadField(field) {
			continue
		}
		addStorage(field)
		responseFields[rawKey] = true
		if isDisplay && !presSeen[rawKey] {
			presSeen[rawKey] = true
			presentations = append(presentations, rawKey)
		}
		if field.IsMoney {
			needCurrency = true
		}
	}

	if needCurrency {
		if currField, hasCurr := d.Schema.CurrencyField(); hasCurr && canReadField(currField) {
			addStorage(currField)
			if currField.DisplayKey != "" && d.Schema.HasListField(currField.DisplayKey) {
				responseFields[currField.DisplayKey] = true
				if !presSeen[currField.DisplayKey] {
					presSeen[currField.DisplayKey] = true
					presentations = append(presentations, currField.DisplayKey)
				}
			}
		}
	}

	slices.Sort(presentations)
	return ListPlan{
		ResponseFields: responseFields,
		Presentations:  presentations,
		Projection: domain.ListProjection{
			BaseColumns:      baseCols,
			ExtensionColumns: extCols,
		},
	}, nil
}
