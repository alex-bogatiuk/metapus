package domain

import (
	"context"
	"reflect"
	"sync"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

// TypedReferenceGuard participates in the service's write transaction.
type TypedReferenceGuard interface {
	CheckWrite(context.Context, any, bool) error
	CheckDelete(context.Context, id.ID) error
}

// Service constructors, including SDK factories, receive a Go model, not an
// HTTP registry. Compose binds the immutable guard before constructing services.
// No connection or tenant state belongs to this index.
var serviceGuards sync.Map // reflect.Type -> TypedReferenceGuard

func BindTypedReferenceGuard(model any, guard TypedReferenceGuard) {
	t := reflect.TypeOf(model)
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	serviceGuards.Store(t, guard)
}

func serviceGuard[T any]() TypedReferenceGuard {
	t := reflect.TypeFor[T]()
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if guard, ok := serviceGuards.Load(t); ok {
		return guard.(TypedReferenceGuard)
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
