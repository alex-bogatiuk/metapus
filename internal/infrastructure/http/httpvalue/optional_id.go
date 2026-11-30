package httpvalue

import (
	"encoding/json/jsontext"
	"fmt"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

// OptionalID is an omitted, cleared (null), or populated reference in a request.
type OptionalID struct {
	Value *id.ID
	Set   bool
}

func (r *OptionalID) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	token, err := dec.ReadToken()
	if err != nil {
		return err
	}
	switch token.Kind() {
	case 'n':
		*r = OptionalID{Set: true}
		return nil
	case '"':
		value := token.String()
		if parsed, err := id.Parse(value); len(value) == 36 && err == nil && !id.IsNil(parsed) {
			*r = OptionalID{Value: &parsed, Set: true}
			return nil
		}
	}
	return fmt.Errorf("reference must be a non-zero UUID or null")
}
