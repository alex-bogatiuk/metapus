package domain

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/posting"
)

// TypedReferenceGuard participates in the service's write transaction.
type TypedReferenceGuard interface {
	CheckWrite(context.Context, any, bool) error
	CheckWriteWithRefs(context.Context, any, bool, []posting.PlannedTypedRef) (context.Context, error)
	CheckDelete(context.Context, id.ID) error
}

// Service constructors, including SDK factories, receive a Go model, not an
// HTTP registry. Compose binds the immutable guard before constructing services.
// No connection or tenant state belongs to this index.
var serviceGuards sync.Map // reflect.Type -> referenceBinding

type referenceBinding struct {
	guard  TypedReferenceGuard
	fields map[string][]string
}

func TypedFilterTypes(t reflect.Type, field string) []string {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if binding, ok := serviceGuards.Load(t); ok {
		return slices.Clone(binding.(referenceBinding).fields[field])
	}
	return nil
}

func filterPolicyName[T any](field string) string {
	if name, ok := strings.CutSuffix(field, "_type"); ok && len(TypedFilterTypes(reflect.TypeFor[T](), name)) > 0 {
		return name
	}
	return field
}

func BindTypedReferenceGuard(model any, guard TypedReferenceGuard, fields map[string][]string) {
	t := reflect.TypeOf(model)
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	index := make(map[string][]string, len(fields))
	for key, names := range fields {
		index[key] = slices.Clone(names)
	}
	serviceGuards.Store(t, referenceBinding{guard, index})
}

func serviceGuard[T any]() TypedReferenceGuard {
	t := reflect.TypeFor[T]()
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if guard, ok := serviceGuards.Load(t); ok {
		return guard.(referenceBinding).guard
	}
	if containsTypedRef(t, map[reflect.Type]bool{}) {
		panic(t.String() + ": missing typed reference registration")
	}
	return nil
}

func containsTypedRef(t reflect.Type, seen map[reflect.Type]bool) bool {
	if t.Kind() != reflect.Struct || seen[t] {
		return false
	}
	seen[t] = true
	for field := range t.Fields() {
		if !field.IsExported() {
			continue
		}
		if field.Type == reflect.TypeFor[entity.TypedRef]() {
			return true
		}
		if field.Anonymous && containsTypedRef(field.Type, seen) {
			return true
		}
		if field.Type.Kind() == reflect.Slice && containsTypedRef(field.Type.Elem(), seen) {
			return true
		}
	}
	return false
}
