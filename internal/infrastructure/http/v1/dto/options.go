package dto

import "github.com/alex-bogatiuk/metapus/internal/domain/options"

type OptionResponse struct {
	Key              string        `json:"key"`
	Label            string        `json:"label"`
	Layer            options.Layer `json:"layer"`
	Enabled          bool          `json:"enabled"`
	EnabledByDefault bool          `json:"enabledByDefault"`
	DependsOn        []string      `json:"dependsOn"`
}

type UpdateOptionRequest struct {
	Enabled *bool `json:"enabled" binding:"required"`
}
