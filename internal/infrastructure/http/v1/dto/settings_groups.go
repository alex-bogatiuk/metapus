package dto

import (
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/domain/settings"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// SettingsGroupResponse is a group of a configuration's settings: the fields
// of its form and the values that apply to the tenant. Version is 0 until the
// group is saved for the first time.
type SettingsGroupResponse struct {
	Key         string              `json:"key"`
	Label       string              `json:"label"`
	Description string              `json:"description"`
	Version     int                 `json:"version"`
	Fields      []metadata.FieldDef `json:"fields"`
	Values      json.RawMessage     `json:"values"`
}

// NewSettingsGroupResponse builds the response of a group.
func NewSettingsGroupResponse(state settings.GroupState) SettingsGroupResponse {
	return SettingsGroupResponse{Key: state.Key, Label: state.Label, Description: state.Description,
		Version: state.Version, Fields: state.Fields, Values: state.Values}
}

// UpdateSettingsGroupRequest replaces all values of a group.
type UpdateSettingsGroupRequest struct {
	Values  json.RawMessage `json:"values" binding:"required"`
	Version *int            `json:"version" binding:"required"`
}
