// Package settings declares a configuration's settings (константы) and
// stores the platform's own ones.
//
// A group of settings is a package variable of the configuration's domain,
// registered with registry.Registry.RegisterSettings:
//
//	type OrderSettings struct {
//		NewOrderStateID id.ID `json:"newOrderStateId" meta:"label:Состояние нового заказа,ref:customer_order_state" binding:"required"`
//	}
//
//	var Settings = settings.NewGroup(settings.GroupDefinition{
//		Key: "customer_orders", Label: "Заказы покупателей",
//	}, OrderSettings{NewOrderStateID: order_state.New})
//
// The platform keeps the values, checks references, shows the form on the
// settings page and writes changes to the event log. The configuration reads
// the values with Settings.Get(ctx). Fields are strings, numbers, booleans,
// enumerations, dates and references; the only binding rule is "required",
// other rules go to the method Validate(ctx) error of the struct, and those
// that need the database to Group.Checked.
package settings

import (
	core "github.com/alex-bogatiuk/metapus/internal/domain/settings"
)

type (
	// Repository defines storage operations for tenant-level system settings.
	Repository = core.Repository
	// Group is a declared group of settings with values of type T.
	Group[T any] = core.Group[T]
	// GroupDefinition names a group: key, label, description.
	GroupDefinition = core.GroupDefinition
	// DeclaredGroup is a group whatever the type of its values.
	DeclaredGroup = core.DeclaredGroup
)

// NewGroup declares a group of settings with its default values.
func NewGroup[T any](def GroupDefinition, defaults T) *Group[T] {
	return core.NewGroup(def, defaults)
}
