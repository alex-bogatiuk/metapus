package dto

import "github.com/alex-bogatiuk/metapus/internal/metadata"

// EntitySummaryResponse is the lightweight metadata contract used by navigation.
type EntitySummaryResponse struct {
	Option       string                         `json:"option,omitempty"`
	Owner        string                         `json:"owner,omitempty"`
	Key          string                         `json:"key"`
	Name         string                         `json:"name"`
	Type         metadata.EntityType            `json:"type"`
	RegisterKind metadata.RegisterKind          `json:"registerKind,omitempty"`
	Presentation metadata.Presentation          `json:"presentation"`
	RoutePrefix  string                         `json:"routePrefix,omitempty"`
	Capabilities *metadata.DocumentCapabilities `json:"capabilities,omitempty"`
	Actions      []metadata.EntityActionDef     `json:"actions,omitempty"`
	// Code is how the server fills a catalog's code; forms show it on an
	// empty code field.
	Code *metadata.CodeAssignment `json:"code,omitempty"`
	// Hierarchy is how the items of a hierarchical catalog nest; pickers load
	// a tree of groups only for a catalog that has them.
	Hierarchy *metadata.HierarchyRule `json:"hierarchy,omitempty"`
	// ReadPermission is the permission that opens the entity's list and
	// records; navigation hides the entity from users without it.
	ReadPermission string `json:"readPermission,omitempty"`
	// ListProjection reports whether GET /list accepts ?fields=... projection.
	ListProjection bool `json:"listProjection,omitzero"`
	// Scan tells that the catalog answers GET /scan.
	Scan bool `json:"scan,omitzero"`
}
