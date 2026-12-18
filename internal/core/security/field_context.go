package security

import (
	"context"
	"maps"
	"slices"
)

type fieldPoliciesKey struct{}

// HiddenField restricts an existing policy without changing the role's
// permissions. An empty Part names a header field or register dimension.
type HiddenField struct{ Entity, Part, Column string }

type fieldAccess struct {
	roles, effective map[string]*FieldPolicy
	hidden           []HiddenField
}

func currentAccess(ctx context.Context) fieldAccess {
	a, _ := ctx.Value(fieldPoliciesKey{}).(fieldAccess)
	return a
}

// WithFieldPolicies replaces the principal's policies, keeping tenant restrictions.
func WithFieldPolicies(ctx context.Context, policies map[string]*FieldPolicy) context.Context {
	access := currentAccess(ctx)
	if policies == nil && access.roles == nil {
		return ctx
	}
	access.roles = policies
	return access.bind(ctx)
}

// WithHiddenFields applies tenant restrictions to both read and write policies.
// The list is immutable for the lifetime of the request.
func WithHiddenFields(ctx context.Context, fields []HiddenField) context.Context {
	access := currentAccess(ctx)
	access.hidden = fields
	return access.bind(ctx)
}

// GetFieldPolicies returns the original role policies, keyed by "entity:action".
func GetFieldPolicies(ctx context.Context) map[string]*FieldPolicy {
	return currentAccess(ctx).roles
}

// GetFieldPolicy returns the intersection used by reads, writes and reports.
func GetFieldPolicy(ctx context.Context, entityName, action string) *FieldPolicy {
	return currentAccess(ctx).effective[entityName+":"+action]
}

func (a fieldAccess) bind(ctx context.Context) context.Context {
	a.effective = a.roles
	if len(a.hidden) > 0 {
		a.effective = make(map[string]*FieldPolicy, len(a.roles))
		maps.Copy(a.effective, a.roles)
		for _, field := range a.hidden {
			for _, action := range []string{"read", "write"} {
				key := field.Entity + ":" + action
				p := a.effective[key]
				if p == a.roles[key] {
					if p == nil {
						p = &FieldPolicy{EntityName: field.Entity, Action: action, AllowedFields: []string{"*"}}
					} else {
						clone := *p
						clone.TableParts = maps.Clone(p.TableParts)
						p = &clone
					}
					a.effective[key] = p
				}
				p.exclude(field.Part, field.Column)
			}
		}
	}
	return context.WithValue(ctx, fieldPoliciesKey{}, a)
}

// exclude handles both the wildcard DSL and explicit allowlists. It must
// never mutate a slice shared with the cached security profile.
func (p *FieldPolicy) exclude(part, name string) {
	fields := p.AllowedFields
	if part != "" {
		if p.TableParts == nil {
			p.TableParts = map[string][]string{}
		}
		var ok bool
		fields, ok = p.TableParts[part]
		if !ok {
			fields = []string{"*"}
		}
	}
	fields = slices.Clone(fields)
	if slices.Contains(fields, "*") {
		fields = append(fields, "-"+name)
	} else {
		fields = slices.DeleteFunc(fields, func(s string) bool { return s == name })
	}
	if part == "" {
		p.AllowedFields = fields
	} else {
		p.TableParts[part] = fields
	}
}
