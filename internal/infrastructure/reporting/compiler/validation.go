package compiler

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
)

func reportPathError(message, field string, err error) error {
	var app *apperror.AppError
	if errors.As(err, &app) {
		return err
	}
	return apperror.NewValidation(message).WithDetail("field", field).WithCause(err)
}

func (c *Compiler) validateParameters(ctx context.Context, ds *schema.Dataset, params map[string]any) error {
	definitions := make(map[string]schema.FilterDef, len(ds.Filters))
	for _, definition := range ds.Filters {
		definitions[definition.Key] = definition
		if definition.Required {
			if _, ok := params[definition.Key]; !ok {
				return apperror.NewValidation("required report parameter is missing").WithDetail("field", definition.Key)
			}
		}
	}
	// Rights first, over every parameter, so that the answer never depends
	// on the order of the map: a hidden field is refused before any format.
	keys := slices.Sorted(maps.Keys(params))
	for _, key := range keys {
		var access []schema.FieldAccess
		if definition, ok := definitions[key]; ok {
			access = definition.Access
		} else if field := ds.FindField(key); field != nil && field.Type != schema.TypeTypedRef {
			access = field.Access
		} else {
			continue
		}
		if len(access) == 0 {
			return apperror.NewForbidden("report parameter policy is not registered")
		}
		if err := c.reads.RequireReportFields(ctx, access); err != nil {
			return err
		}
	}
	for _, key := range keys {
		value := params[key]
		if definition, ok := definitions[key]; ok {
			valid := false
			switch definition.Type {
			case schema.FilterDate:
				if text, ok := value.(string); ok {
					_, full := time.Parse(time.RFC3339, text)
					_, date := time.Parse("2006-01-02", text)
					valid = full == nil || date == nil
				}
			case schema.FilterBoolean:
				_, valid = value.(bool)
			case schema.FilterString, schema.FilterEnum:
				_, valid = value.(string)
			case schema.FilterRef:
				valid = validReferenceParameter(value)
			}
			if !valid {
				return apperror.NewValidation("invalid report parameter").WithDetail("field", key)
			}
			continue
		}
		field := ds.FindField(key)
		if field == nil || field.Type == schema.TypeTypedRef {
			return apperror.NewValidation("unknown report parameter").WithDetail("field", key)
		}
		// Executors declare their parameter contract through Filters. Their only
		// direct field parameters are reference IDs (scope dimensions): a list
		// or, from the address of a report's page, one.
		if text, ok := value.(string); ok {
			value = []string{text}
		}
		if ds.ExecutorKey != "" && (field.Type != schema.TypeRef || !validReferenceParameter(value)) {
			return apperror.NewValidation("unsupported report parameter").WithDetail("field", key)
		}
	}
	return nil
}

func validReferenceParameter(value any) bool {
	var values []string
	switch list := value.(type) {
	case []string:
		values = list
	case []any:
		for _, item := range list {
			text, ok := item.(string)
			if !ok {
				return false
			}
			values = append(values, text)
		}
	default:
		return false
	}
	for _, value := range values {
		if _, err := id.Parse(value); err != nil {
			return false
		}
	}
	return true
}
