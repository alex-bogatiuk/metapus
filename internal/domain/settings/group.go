package settings

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// GroupDefinition names a group of a configuration's settings.
type GroupDefinition struct {
	// Key identifies the group; snake case, unique across the layers.
	Key string
	// Label is the group's name for people ("Заказы покупателей").
	Label string
	// Description is one line about what the group sets.
	Description string
}

// Reference is a field of a group that refers to an object.
type Reference struct {
	// Field is the JSON name of the field, Label its name for people.
	Field, Label string
	// Type is the reference type of meta:"ref:<type>".
	Type string
	// Default is the object the field refers to until the tenant changes it.
	Default id.ID
}

// Stored is what the tenant keeps of a group; Version is zero and Values
// empty until the group is saved for the first time.
type Stored struct {
	Values  json.RawMessage
	Version int
}

// GroupStore keeps the values of declared groups; the platform's PostgreSQL
// store implements it.
type GroupStore interface {
	Load(ctx context.Context, key string) (Stored, error)
	// Save writes the values if the stored version is still version.
	Save(ctx context.Context, key string, values json.RawMessage, version int) error
	// LockReference checks that the object a field refers to exists and keeps
	// it from being deleted until the transaction ends.
	LockReference(ctx context.Context, ref Reference, target id.ID) error
}

// DeclaredGroup is a group of settings whatever the type of its values.
type DeclaredGroup interface {
	Definition() GroupDefinition
	Fields() []metadata.FieldDef
	References() []Reference
	Bind(store GroupStore)

	storage() (GroupStore, error)
	// effective is what applies for the stored values: they over the defaults.
	effective(stored json.RawMessage) (json.RawMessage, error)
	// accept checks values sent by a user and returns them as they are kept,
	// with the objects they refer to.
	accept(ctx context.Context, sent json.RawMessage) (json.RawMessage, map[string]id.ID, error)
}

// Group is a group of a configuration's settings (константы) with values of
// the struct T. Declare it once as a package variable with NewGroup and
// register it with the configuration's registry, which binds its storage and
// gives it a form, a route and an event log entry:
//
//	type OrderSettings struct {
//		NewOrderStateID id.ID `json:"newOrderStateId" meta:"label:Состояние нового заказа,ref:customer_order_state" binding:"required"`
//	}
//
//	var Settings = settings.NewGroup(settings.GroupDefinition{
//		Key: "customer_orders", Label: "Заказы покупателей",
//	}, OrderSettings{NewOrderStateID: order_state.New})
//
// Values a tenant has not saved, and fields added after it saved the group,
// have their default. A group is not a place for secrets: whoever opens the
// settings reads its values, and the event log keeps them.
type Group[T any] struct {
	def        GroupDefinition
	fields     []metadata.FieldDef
	references []Reference
	defaults   json.RawMessage
	store      atomic.Pointer[groupStoreBox]
}

type groupStoreBox struct{ GroupStore }

var groupKey = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

// NewGroup declares the group def with the given default values; it panics
// when the description is wrong.
func NewGroup[T any](def GroupDefinition, defaults T) *Group[T] {
	t := reflect.TypeFor[T]()
	if !groupKey.MatchString(def.Key) || strings.TrimSpace(def.Label) == "" || t.Kind() != reflect.Struct || t.NumField() == 0 {
		panic(fmt.Sprintf("settings group %q: needs a snake case key, a label and a struct with fields", def.Key))
	}
	checkGroupFields(t, def.Key)
	g := &Group[T]{def: def, fields: metadata.Inspect(new(T), def.Key, metadata.TypeSettings).Fields}
	if len(g.fields) != t.NumField() {
		panic(fmt.Sprintf("settings group %q: only plain fields are supported", def.Key))
	}
	raw, err := json.MarshalDeterministic(defaults)
	if err != nil {
		panic(fmt.Sprintf("settings group %q: default values: %v", def.Key, err))
	}
	g.defaults = raw
	targets := g.targets(defaults)
	for _, field := range g.fields {
		switch field.Type {
		case metadata.TypeString, metadata.TypeInteger, metadata.TypeNumber, metadata.TypeBoolean,
			metadata.TypeEnum, metadata.TypeDate, metadata.TypeDatetime:
		case metadata.TypeReference:
			g.references = append(g.references, Reference{Field: field.Name, Label: field.Label, Type: field.ReferenceType, Default: targets[field.Name]})
		default:
			panic(fmt.Sprintf("settings group %q: field %s of type %s is not supported", def.Key, field.Name, field.Type))
		}
	}
	return g
}

// checkGroupFields refuses fields the form or the check of sent values would
// silently treat otherwise than declared.
func checkGroupFields(t reflect.Type, key string) {
	names := map[string]bool{}
	for f := range t.Fields() {
		// With omitempty a cleared value would go back to its default.
		name, options, _ := strings.Cut(f.Tag.Get("json"), ",")
		meta := f.Tag.Get("meta")
		switch rule := f.Tag.Get("binding"); {
		case !f.IsExported() || f.Anonymous || name == "" || name == "-" || options != "" || names[name]:
			panic(fmt.Sprintf("settings group %q: %s needs a json name of its own without options", key, f.Name))
		case rule != "" && rule != "required":
			panic(fmt.Sprintf("settings group %q: %s: binding %q is not supported, check it in Validate", key, f.Name, rule))
		case strings.Contains(meta, "name:") || strings.Contains(meta, "writeOnly") || strings.Contains(meta, "default:"):
			panic(fmt.Sprintf("settings group %q: %s: name, writeOnly and default do not apply to settings", key, f.Name))
		}
		names[name] = true
	}
}

// Definition returns the group's names.
func (g *Group[T]) Definition() GroupDefinition { return g.def }

// Fields describe the values for the form.
func (g *Group[T]) Fields() []metadata.FieldDef { return slices.Clone(g.fields) }

// References are the fields that refer to objects.
func (g *Group[T]) References() []Reference { return slices.Clone(g.references) }

// Bind gives the group its storage.
func (g *Group[T]) Bind(store GroupStore) { g.store.Store(&groupStoreBox{store}) }

func (g *Group[T]) storage() (GroupStore, error) {
	box := g.store.Load()
	if box == nil {
		return nil, apperror.NewInternal(fmt.Errorf("settings group %s is not bound to storage", g.def.Key))
	}
	return box.GroupStore, nil
}

// Get returns the tenant's values. Each call reads them, in the transaction
// of ctx if there is one: take them once per operation.
func (g *Group[T]) Get(ctx context.Context) (T, error) {
	var none T
	store, err := g.storage()
	if err != nil {
		return none, err
	}
	stored, err := store.Load(ctx, g.def.Key)
	if err != nil {
		return none, err
	}
	return g.decode(stored.Values)
}

// Checked adds a check of the values that needs the database; it runs in the
// transaction that saves them. A check of the values alone is the method
// Validate(ctx) error of T.
func (g *Group[T]) Checked(check func(context.Context, T) error) DeclaredGroup {
	return &checkedGroup[T]{Group: g, check: check}
}

type checkedGroup[T any] struct {
	*Group[T]
	check func(context.Context, T) error
}

func (g *checkedGroup[T]) accept(ctx context.Context, sent json.RawMessage) (json.RawMessage, map[string]id.ID, error) {
	return g.acceptWith(ctx, sent, g.check)
}

// decode reads the stored values over the defaults. Members the type no
// longer has are ignored: a field may go in an update.
func (g *Group[T]) decode(stored json.RawMessage) (T, error) {
	var values T
	if err := json.Unmarshal(g.defaults, &values); err != nil {
		return values, fmt.Errorf("default settings %s: %w", g.def.Key, err)
	}
	if len(stored) > 0 {
		if err := json.Unmarshal(stored, &values); err != nil {
			return values, fmt.Errorf("stored settings %s: %w", g.def.Key, err)
		}
	}
	return values, nil
}

func (g *Group[T]) effective(stored json.RawMessage) (json.RawMessage, error) {
	values, err := g.decode(stored)
	if err != nil {
		return nil, err
	}
	return json.MarshalDeterministic(values)
}

func (g *Group[T]) accept(ctx context.Context, sent json.RawMessage) (json.RawMessage, map[string]id.ID, error) {
	return g.acceptWith(ctx, sent, nil)
}

func (g *Group[T]) acceptWith(ctx context.Context, sent json.RawMessage, check func(context.Context, T) error) (json.RawMessage, map[string]id.ID, error) {
	var values T
	if err := json.UnmarshalStrict(sent, &values); err != nil {
		return nil, nil, g.malformed(err)
	}
	row := reflect.ValueOf(values)
	for i, field := range g.fields {
		value := row.Field(i)
		if field.Required && blank(value) {
			return nil, nil, apperror.NewValidation(fmt.Sprintf("Заполните поле «%s»", field.Label)).WithDetail("field", field.Name)
		}
		if len(field.EnumValues) > 0 && !blank(value) && !slices.ContainsFunc(field.EnumValues, func(v metadata.EnumValue) bool {
			return v.Value == fmt.Sprint(reflect.Indirect(value).Interface())
		}) {
			return nil, nil, apperror.NewValidation(fmt.Sprintf("Выберите значение поля «%s» из списка", field.Label)).WithDetail("field", field.Name)
		}
	}
	if v, ok := any(&values).(interface{ Validate(context.Context) error }); ok {
		if err := v.Validate(ctx); err != nil {
			return nil, nil, err
		}
	}
	if check != nil {
		if err := check(ctx, values); err != nil {
			return nil, nil, err
		}
	}
	raw, err := json.MarshalDeterministic(values)
	if err != nil {
		return nil, nil, fmt.Errorf("encode settings %s: %w", g.def.Key, err)
	}
	return raw, g.targets(values), nil
}

// blank tells an empty value from a filled one. False and zero are values.
func blank(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Float32, reflect.Float64:
		return false
	default:
		return v.IsZero()
	}
}

// targets are the objects the reference fields of values refer to.
func (g *Group[T]) targets(values T) map[string]id.ID {
	row := reflect.ValueOf(values)
	targets := map[string]id.ID{}
	for i, field := range g.fields {
		if field.Type != metadata.TypeReference {
			continue
		}
		v := reflect.Indirect(row.Field(i))
		if !v.IsValid() {
			continue
		}
		target, ok := v.Interface().(id.ID)
		if !ok {
			panic(fmt.Sprintf("settings group %q: reference %s is not an id.ID", g.def.Key, field.Name))
		}
		if !id.IsNil(target) {
			targets[field.Name] = target
		}
	}
	return targets
}

// malformed names the field that does not fit its type.
func (g *Group[T]) malformed(err error) error {
	var semantic *json.SemanticError
	if errors.As(err, &semantic) {
		for token := range semantic.JSONPointer.Tokens() {
			for _, field := range g.fields {
				if field.Name == token {
					return apperror.NewValidation(fmt.Sprintf("Проверьте поле «%s»", field.Label)).WithDetail("field", field.Name)
				}
			}
			break
		}
	}
	return apperror.NewInvalidRequest(err)
}
