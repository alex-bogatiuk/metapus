package security_profile

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
)

// eventEntityType is the entity type of profile records in the event log.
const eventEntityType = "security_profile"

// Action is what a record in the history of a profile says was done.
type Action string

const (
	ActionCreate     Action = "create"
	ActionUpdate     Action = "update"
	ActionDelete     Action = "delete"
	ActionAssignUser Action = "assign_user"
	ActionRemoveUser Action = "remove_user"
	ActionAddRule    Action = "add_rule"
	ActionUpdateRule Action = "update_rule"
	ActionDeleteRule Action = "delete_rule"
)

var actionMessages = map[Action]string{
	ActionCreate:     "создан",
	ActionUpdate:     "изменён",
	ActionDelete:     "удалён",
	ActionAssignUser: "назначен пользователю",
	ActionRemoveUser: "снят с пользователя",
	ActionAddRule:    "добавлено правило",
	ActionUpdateRule: "изменено правило",
	ActionDeleteRule: "удалено правило",
}

// Change is one record in the history of a profile. Changes holds {old, new}
// of every changed field for updates and the values themselves otherwise.
type Change struct {
	ID        id.ID
	Action    Action
	UserID    string
	UserEmail string
	Changes   map[string]any
	CreatedAt time.Time
}

// History returns the latest changes of a profile, newest first. A deleted
// profile keeps its history.
func (s *Service) History(ctx context.Context, profileID id.ID, limit int) ([]Change, error) {
	events, err := s.Journal.ListChanges(ctx, eventlog.EventSecurityProfileChanged, eventEntityType, profileID, limit)
	if err != nil {
		return nil, err
	}
	changes := make([]Change, len(events))
	for i, event := range events {
		action, _ := event.Details["action"].(string)
		changes[i] = Change{ID: event.ID, Action: Action(action), UserID: event.UserID, UserEmail: event.UserEmail, Changes: event.Changes, CreatedAt: event.CreatedAt}
	}
	return changes, nil
}

// record writes a change to the event log. The general journal can be read
// without the right to read profiles, so it gets the action and the names of
// the changed fields; the values go to Event.Changes.
func (s *Service) record(ctx context.Context, profile *SecurityProfile, action Action, fields []string, changes map[string]any) error {
	details := map[string]any{"action": string(action)}
	if len(fields) > 0 {
		details["fields"] = fields
	}
	err := s.Journal.Write(ctx, eventlog.Event{
		Category: eventlog.CategorySecurity, Severity: eventlog.SeverityInfo,
		EventType: eventlog.EventSecurityProfileChanged, Source: "api",
		EntityType: eventEntityType, EntityID: &profile.ID, EntityNumber: profile.Code,
		Message: fmt.Sprintf("Профиль безопасности %s: %s", profile.Code, actionMessages[action]),
		Details: details, Changes: changes,
	})
	if err != nil {
		return fmt.Errorf("record security profile change: %w", err)
	}
	return nil
}

// profileValues lists what a record keeps of a profile. Absent and empty
// restrictions are stored alike, so both are left out.
func profileValues(p *SecurityProfile) map[string]any {
	values := map[string]any{"code": p.Code, "name": p.Name}
	if p.Description != "" {
		values["description"] = p.Description
	}
	if len(p.Dimensions) > 0 {
		values["dimensions"] = dimensionValues(p.Dimensions)
	}
	entities := map[string]map[string][]string{}
	for entity, dimensions := range p.EntityDimensions {
		if len(dimensions) > 0 {
			entities[entity] = dimensionValues(dimensions)
		}
	}
	if len(entities) > 0 {
		values["entityDimensions"] = entities
	}
	policies := map[string]map[string]any{}
	for key, policy := range p.FieldPolicies {
		if policy == nil {
			continue
		}
		value := map[string]any{"allowedFields": append([]string{}, policy.AllowedFields...)}
		if len(policy.TableParts) > 0 {
			value["tableParts"] = dimensionValues(policy.TableParts)
		}
		policies[key] = value
	}
	if len(policies) > 0 {
		values["fieldPolicies"] = policies
	}
	return values
}

// dimensionValues copies named lists; an empty list restricts to nothing and
// is kept.
func dimensionValues(lists map[string][]string) map[string][]string {
	values := make(map[string][]string, len(lists))
	for name, list := range lists {
		values[name] = append([]string{}, list...)
	}
	return values
}

func ruleValues(r *PolicyRule) map[string]any {
	values := map[string]any{
		"name": r.Name, "entityName": r.EntityName, "actions": append([]string{}, r.Actions...),
		"expression": r.Expression, "effect": r.Effect, "priority": r.Priority, "enabled": r.Enabled,
	}
	if r.Description != "" {
		values["description"] = r.Description
	}
	return values
}

// ruleRecord says which rule the values belong to.
func ruleRecord(r *PolicyRule, values map[string]any) map[string]any {
	record := maps.Clone(values)
	record["ruleId"], record["ruleName"] = r.ID.String(), r.Name
	return record
}

func userValues(userID id.ID, email string) map[string]any {
	return map[string]any{"userId": userID.String(), "userEmail": email}
}

// diffValues returns the sorted names of the fields that differ and their
// {old, new} values.
func diffValues(before, after map[string]any) ([]string, map[string]any) {
	changes := map[string]any{}
	for _, values := range []map[string]any{before, after} {
		for field := range values {
			if !reflect.DeepEqual(before[field], after[field]) {
				changes[field] = map[string]any{"old": before[field], "new": after[field]}
			}
		}
	}
	return slices.Sorted(maps.Keys(changes)), changes
}
