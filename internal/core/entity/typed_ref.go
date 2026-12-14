package entity

import (
	"errors"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
)

// TypedRef identifies an object by its registered entity name and ID.
type TypedRef struct {
	Type string `json:"refType"`
	ID   id.ID  `json:"refId"`
}

func NewTypedRef(name string, target id.ID) TypedRef { return TypedRef{Type: name, ID: target} }
func (r TypedRef) IsZero() bool                      { return r.Type == "" && id.IsNil(r.ID) }
func (r TypedRef) Validate() error {
	if (r.Type == "") != id.IsNil(r.ID) {
		return errors.New("укажите тип и объект ссылки")
	}
	return nil
}

type refJSON TypedRef

func (r TypedRef) MarshalJSON() ([]byte, error) {
	if r.IsZero() {
		return []byte("null"), nil
	}
	if err := r.Validate(); err != nil {
		return nil, err
	}
	return json.Marshal(refJSON(r))
}

func (r *TypedRef) UnmarshalJSON(data []byte) error {
	var value refJSON
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	ref := TypedRef(value)
	if err := ref.Validate(); err != nil {
		return err
	}
	if ref.IsZero() && string(data) != "null" {
		return errors.New("пустая ссылка должна быть null")
	}
	*r = ref
	return nil
}

// RefOption describes a permitted target in a filter or report.
type RefOption struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Category string `json:"category"`
	Route    string `json:"route"`
}
