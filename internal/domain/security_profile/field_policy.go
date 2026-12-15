package security_profile

import (
	"maps"
	"slices"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
)

// FieldVocabulary tells what a field policy of an entity may name: the
// identifiers the server's field checks compare against (DB columns), header
// and table-part, keyed by the exact entity key. metadata.Registry provides it.
type FieldVocabulary interface {
	FieldPolicyVocabulary(entityKey string) (fields map[string]bool, parts map[string]map[string]bool, ok bool)
}

// ValidateFieldPolicies refuses a field policy that names an entity, action,
// field or table part the server never checks by that name. Such a policy
// would be saved and silently do nothing: an exclusion would leave the field
// readable, a whitelist would hide the fields it means to show.
func (p *SecurityProfile) ValidateFieldPolicies(vocabulary FieldVocabulary) error {
	for _, key := range slices.Sorted(maps.Keys(p.FieldPolicies)) {
		policy := p.FieldPolicies[key]
		if policy == nil {
			continue
		}
		if policy.Action != "read" && policy.Action != "write" {
			return apperror.NewValidation("field policy action must be read or write").
				WithDetail("entity", policy.EntityName).WithDetail("action", policy.Action)
		}
		fields, parts, ok := vocabulary.FieldPolicyVocabulary(policy.EntityName)
		if !ok {
			return fieldPolicyError("field policy names an unknown entity", policy.EntityName, "")
		}
		if field, ok := unknownToken(policy.AllowedFields, fields); !ok {
			return fieldPolicyError("field policy names a field the entity does not have", policy.EntityName, field)
		}
		for _, part := range slices.Sorted(maps.Keys(policy.TableParts)) {
			columns, known := parts[part]
			if !known {
				return fieldPolicyError("field policy names a table part the entity does not have", policy.EntityName, part)
			}
			if column, ok := unknownToken(policy.TableParts[part], columns); !ok {
				return fieldPolicyError("field policy names a table-part column the entity does not have", policy.EntityName, part+"."+column)
			}
		}
	}
	return nil
}

// unknownToken returns the first entry of a field DSL (["*", "-name"] or
// ["name", ...]) that is not "*" and names nothing in known.
func unknownToken(dsl []string, known map[string]bool) (string, bool) {
	for _, token := range dsl {
		if token == "*" {
			continue
		}
		if name := strings.TrimPrefix(token, "-"); !known[name] {
			return token, false
		}
	}
	return "", true
}

func fieldPolicyError(message, entity, field string) error {
	err := apperror.NewValidation(message).WithDetail("entity", entity)
	if field != "" {
		err = err.WithDetail("field", field)
	}
	return err
}
