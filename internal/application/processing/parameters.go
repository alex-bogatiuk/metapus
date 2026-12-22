package processing

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// Violation is the first binding rule a parameter breaks. Path is the Go path
// below the checked struct, such as "Items[2].Article".
type Violation struct {
	Path    string
	Missing bool
}

// location is a parameter by its JSON names. Row counts from one; zero is no row.
type location struct {
	part  string
	row   int
	field string
}

// invalidJSON names the parameter that does not fit its declared type.
func (e *entry) invalidJSON(err error) error {
	var semantic *json.SemanticError
	if !errors.As(err, &semantic) {
		return e.invalid(location{}, false)
	}
	tokens := slices.Collect(semantic.JSONPointer.Tokens())
	var at location
	if len(tokens) > 0 && e.part(tokens[0]) != nil {
		at.part, tokens = tokens[0], tokens[1:]
		if len(tokens) > 0 {
			index, _ := strconv.Atoi(tokens[0])
			at.row, tokens = index+1, tokens[1:]
		}
	}
	if len(tokens) > 0 {
		at.field = tokens[0]
	}
	return e.invalid(at, false)
}

// violated translates the Go path of a broken rule within t.
func (e *entry) violated(t reflect.Type, at location, v *Violation) error {
	head, rest, _ := strings.Cut(v.Path, ".")
	name, index, inRow := strings.Cut(strings.TrimSuffix(head, "]"), "[")
	field, ok := t.FieldByName(name)
	if !ok {
		return e.invalid(at, false)
	}
	key, _, _ := strings.Cut(field.Tag.Get("json"), ",")
	if at.part != "" || e.part(key) == nil {
		at.field = key
		return e.invalid(at, v.Missing)
	}
	at.part = key
	if !inRow {
		return e.invalid(at, v.Missing)
	}
	row, _ := strconv.Atoi(index)
	at.row = row + 1
	return e.violated(field.Type.Elem(), at, &Violation{Path: rest, Missing: v.Missing})
}

func (e *entry) part(name string) *metadata.TablePartDef {
	if i := slices.IndexFunc(e.parts, func(p metadata.TablePartDef) bool { return p.Name == name }); i >= 0 {
		return &e.parts[i]
	}
	return nil
}

// invalid tells the user which parameter to correct, by its label on the form.
func (e *entry) invalid(at location, missing bool) error {
	verb := "Проверьте"
	if missing {
		verb = "Заполните"
	}
	fields, place := e.fields, ""
	if at.part != "" {
		part := e.part(at.part)
		fields = part.Columns
		place = fmt.Sprintf("таблицу «%s»", labelOr(part.Label, part.Name))
		if at.row > 0 {
			place = fmt.Sprintf("строку %d таблицы «%s»", at.row, labelOr(part.Label, part.Name))
		}
	}
	if at.field != "" {
		i := slices.IndexFunc(fields, func(f metadata.FieldDef) bool { return f.Name == at.field })
		switch {
		case i >= 0:
			place = fmt.Sprintf("поле «%s»", labelOr(fields[i].Label, at.field))
		case len(at.field) <= 64:
			place = fmt.Sprintf("параметр «%s»", at.field)
		default: // An undeclared name comes from the request: do not echo a long one.
			place, at.field = "состав параметров", ""
		}
		if at.row > 0 {
			place += fmt.Sprintf(" в строке %d таблицы «%s»", at.row, labelOr(e.part(at.part).Label, at.part))
		}
	}
	if place == "" {
		return apperror.NewValidation("Проверьте состав и типы параметров обработки")
	}
	err := apperror.NewValidation(verb + " " + place)
	if at.field != "" {
		err = err.WithDetail("field", at.field)
	}
	if at.part != "" {
		err = err.WithDetail("tablePart", at.part)
	}
	if at.row > 0 {
		err = err.WithDetail("row", at.row)
	}
	return err
}

func labelOr(label, name string) string {
	if label != "" {
		return label
	}
	return name
}
