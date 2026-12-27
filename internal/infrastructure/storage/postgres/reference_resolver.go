// Package postgres provides the generic ReferenceResolver for batch-resolving
// catalog IDs to their display names. This eliminates N+1 queries when
// building response DTOs that contain reference fields.
//
// Analogous to 1C's "Presentation()" / ERPNext's link title_field resolution.
package postgres

import (
	"context"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

// RefDisplay is a lightweight representation of a referenced catalog item or
// document.
// Sent alongside the raw ID so the frontend can display human-readable names.
type RefDisplay struct {
	TypeLabel     string `json:"typeLabel,omitempty"`
	ID            string `json:"id"`
	Name          string `json:"name"`
	Code          string `json:"code,omitempty"`
	Symbol        string `json:"symbol,omitempty"`
	DecimalPlaces *int   `json:"decimalPlaces,omitempty"`
}

// ReferenceResolver batch-resolves catalog IDs to display names.
// Each table gets one SELECT per IDBatchSize distinct keys. Multiple
// statements can share a single batch on the request's connection.
type ReferenceResolver struct {
	// table → set of IDs to resolve
	pending map[string]map[id.ID]struct{}
}

// NewReferenceResolver creates a new resolver.
func NewReferenceResolver() *ReferenceResolver {
	return &ReferenceResolver{
		pending: make(map[string]map[id.ID]struct{}),
	}
}

// Add registers an ID to be resolved from the given table.
// Nil/zero IDs are silently ignored.
func (r *ReferenceResolver) Add(table string, entityID id.ID) {
	if id.IsNil(entityID) {
		return
	}
	if r.pending[table] == nil {
		r.pending[table] = make(map[id.ID]struct{})
	}
	r.pending[table][entityID] = struct{}{}
}

// AddPtr registers a pointer ID (for optional references).
func (r *ReferenceResolver) AddPtr(table string, entityID *id.ID) {
	if entityID == nil || id.IsNil(*entityID) {
		return
	}
	r.Add(table, *entityID)
}

// ResolvedRefs maps table → id_string → RefDisplay.
type ResolvedRefs map[string]map[string]RefDisplay

// Get returns the display for a given table and ID. Returns empty RefDisplay if not found.
func (rr ResolvedRefs) Get(table string, entityID id.ID) RefDisplay {
	if id.IsNil(entityID) {
		return RefDisplay{}
	}
	if m, ok := rr[table]; ok {
		if d, ok := m[entityID.String()]; ok {
			return d
		}
	}
	return RefDisplay{}
}

// GetPtr returns a *RefDisplay for an optional reference. Returns nil if ID is nil.
func (rr ResolvedRefs) GetPtr(table string, entityID *id.ID) *RefDisplay {
	if entityID == nil || id.IsNil(*entityID) {
		return nil
	}
	d := rr.Get(table, *entityID)
	if d.ID == "" {
		return nil
	}
	return &d
}

// Empty reports whether no reference was added, so nothing needs to be read.
func (r *ReferenceResolver) Empty() bool { return len(r.pending) == 0 }

// Resolve reads only authorized display fields, grouped by target table.
func (r *ReferenceResolver) Resolve(ctx context.Context) (ResolvedRefs, error) {
	groups, err := readaccess.ReadReferenceGroups(ctx, r.pending)
	if err != nil {
		return nil, err
	}
	result := make(ResolvedRefs, len(r.pending))
	for table := range r.pending {
		result[table] = referenceDisplays(table, groups[table])
	}
	return result, nil
}

func referenceDisplays(table string, rows []readaccess.Projection) map[string]RefDisplay {
	result := make(map[string]RefDisplay, len(rows))
	for _, row := range rows {
		name, _ := row.Fields["name"].(string)
		code, _ := row.Fields["code"].(string)
		if table == "users" {
			first, _ := row.Fields["firstName"].(string)
			last, _ := row.Fields["lastName"].(string)
			name = strings.TrimSpace(last + " " + first)
			if name == "" {
				name, _ = row.Fields["email"].(string)
			}
		}
		if name == "" {
			// A document has no name of its own: lists show its number.
			name, _ = row.Fields["number"].(string)
		}
		display := RefDisplay{ID: row.ID.String(), Name: name, Code: code}
		if symbol, ok := row.Fields["symbol"].(string); ok && symbol != "" {
			display.Symbol = symbol
		}
		if dp, ok := row.Fields["decimalPlaces"].(int); ok {
			display.DecimalPlaces = &dp
		}
		result[row.ID.String()] = display
	}
	return result
}

func (d RefDisplay) DisplayName() string { return d.Name }
