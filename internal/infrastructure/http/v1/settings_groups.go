package v1

import (
	"fmt"
	"slices"

	"github.com/alex-bogatiuk/metapus/internal/domain/settings"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

// RegisterSettings adds a group of the configuration's settings and binds it
// to the platform's PostgreSQL store. The platform shows the group on the
// settings page to system administrators.
func (r *FactoryRegistry) RegisterSettings(group settings.DeclaredGroup) {
	key := group.Definition().Key
	if r.declarationsClosed {
		panic(fmt.Sprintf("settings group %q: registry is closed for declarations", key))
	}
	if slices.ContainsFunc(r.settings, func(g settings.DeclaredGroup) bool { return g.Definition().Key == key }) {
		panic("duplicate settings group: " + key)
	}
	group.Bind(postgres.NewSettingsGroupRepo(func(refType string) string { return r.settingTables[refType] }))
	r.settings = append(r.settings, group)
}

// SettingsGroups returns the declared groups in registration order.
func (r *FactoryRegistry) SettingsGroups() []settings.DeclaredGroup { return slices.Clone(r.settings) }

// resolveSettings finds the tables the groups' references lead to and
// reports whether there are any. names maps a reference type to an entity,
// tables an entity to its table.
func (r *FactoryRegistry) resolveSettings(names, tables map[string]string) bool {
	found := map[string]string{}
	for _, group := range r.settings {
		for _, ref := range group.References() {
			table := tables[names[ref.Type]]
			if table == "" {
				panic(fmt.Sprintf("settings group %q: field %s refers to unknown type %q", group.Definition().Key, ref.Field, ref.Type))
			}
			found[ref.Type] = table
		}
	}
	r.settingTables = found
	return len(found) > 0
}
