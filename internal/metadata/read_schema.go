package metadata

import (
	"fmt"
	"slices"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/core/formula"
)

// ReadSchema belongs to one registry. Only computed dependencies are edges:
// parent links and other references can legitimately point back to the entity.
type ReadSchema struct {
	fields         map[string]ReadField
	displayToField map[string]string
	listFields     map[string]bool
	currencyField  string
	document, list bool
	listProjection bool
}

type ReadField struct {
	Key, PolicyKey, ReferenceType string
	DBColumn, DisplayKey          string
	Stored, WriteOnly             bool
	IsMoney, IsTypedRef           bool
	Targets, Requires             []string
	Extension                     *ExtensionColumn
}

func (s *ReadSchema) Field(key string) (ReadField, bool) {
	f, ok := s.fields[key]
	f.Targets = slices.Clone(f.Targets)
	f.Requires = slices.Clone(f.Requires)
	if f.Extension != nil {
		x := *f.Extension
		f.Extension = &x
	}
	return f, ok
}
func (s *ReadSchema) Document() bool       { return s.document }
func (s *ReadSchema) Listable() bool       { return s.list }
func (s *ReadSchema) ListProjection() bool { return s.listProjection }

// HasListField reports whether key is a public JSON key of the entity's <Name>ListRow.
func (s *ReadSchema) HasListField(key string) bool {
	return s.listFields[key]
}

// FieldByPublicKey resolves a top-level public JSON key (either a field key
// such as "customerId" / "number" or a reference display key such as
// "customer" / "basisDisplay") to its ReadField. Dotted keys are rejected.
func (s *ReadSchema) FieldByPublicKey(key string) (ReadField, bool, bool) {
	if key == "" || strings.Contains(key, ".") {
		return ReadField{}, false, false
	}
	if fieldKey, isDisplay := s.displayToField[key]; isDisplay {
		f, ok := s.Field(fieldKey)
		return f, true, ok
	}
	f, ok := s.Field(key)
	return f, false, ok
}

// CurrencyField returns the entity's header currency reference field, if any.
func (s *ReadSchema) CurrencyField() (ReadField, bool) {
	if s.currencyField == "" {
		return ReadField{}, false
	}
	return s.Field(s.currencyField)
}

func compileReadSchema(d EntityDef) (*ReadSchema, error) {
	s := &ReadSchema{
		fields:         make(map[string]ReadField),
		displayToField: make(map[string]string),
		listFields:     make(map[string]bool, len(d.ListFields)),
		document:       d.Type == TypeDocument,
		list:           d.Type == TypeCatalog || d.Type == TypeDocument && (d.Capabilities == nil || d.Capabilities.List),
		listProjection: d.ListProjection,
	}
	for _, name := range d.ListFields {
		s.listFields[name] = true
	}
	add := func(prefix string, fields []FieldDef) error {
		for _, field := range fields {
			// Reporting registries may describe a storage-only column.
			// No public key means it is never selectable by a client.
			if field.Name == "" && field.DBColumn != "" {
				continue
			}
			key := prefix + field.Name
			if _, exists := s.fields[key]; exists || field.Name == "" {
				return fmt.Errorf("%s: duplicate or empty read field %q", d.Name, key)
			}
			f := ReadField{
				Key:           key,
				PolicyKey:     field.PolicyKey,
				ReferenceType: field.ReferenceType,
				DBColumn:      field.DBColumn,
				Stored:        field.DBColumn != "",
				WriteOnly:     field.WriteOnly,
				IsMoney:       field.Type == TypeMoney,
				IsTypedRef:    field.Type == TypeTypedRef,
				Targets:       slices.Clone(field.AllowedRefTypes),
			}
			if prefix == "" {
				if field.Type == TypeTypedRef {
					f.DisplayKey = field.Name + "Display"
				} else if (field.Type == TypeReference || field.ReferenceType != "") && strings.HasSuffix(field.Name, "Id") && field.Name != "Id" {
					f.DisplayKey = strings.TrimSuffix(field.Name, "Id")
				}
				if f.DisplayKey != "" {
					s.displayToField[f.DisplayKey] = f.Key
				}
				if s.currencyField == "" && (field.ReferenceType == "currency" || field.Name == "currencyId") && f.DisplayKey != "" {
					s.currencyField = f.Key
				}
			}
			if field.Extension != nil {
				x := *field.Extension
				f.Extension = &x
			}
			if field.Calc != "" {
				expr, err := formula.Parse(field.Calc)
				if err != nil {
					return fmt.Errorf("%s.%s: %w", d.Name, key, err)
				}
				for _, v := range expr.Vars() {
					f.Requires = append(f.Requires, prefix+v)
				}
				for _, sum := range expr.Sums() {
					f.Requires = append(f.Requires, sum.Part+"."+sum.Field)
				}
			}
			s.fields[key] = f
		}
		return nil
	}
	if err := add("", d.Fields); err != nil {
		return nil, err
	}
	for _, part := range d.TableParts {
		if err := add(part.Name+".", part.Columns); err != nil {
			return nil, err
		}
	}
	state := map[string]uint8{}
	var visit func(string, []string) error
	visit = func(key string, path []string) error {
		f, ok := s.fields[key]
		if !ok {
			return fmt.Errorf("%s: unknown dependency %q", d.Name, key)
		}
		if state[key] == 1 {
			return fmt.Errorf("%s: computed cycle %s", d.Name, strings.Join(append(path, key), " -> "))
		}
		if state[key] == 2 {
			return nil
		}
		state[key] = 1
		for _, dep := range f.Requires {
			if err := visit(dep, append(path, key)); err != nil {
				return err
			}
		}
		state[key] = 2
		return nil
	}
	for key := range s.fields {
		if err := visit(key, nil); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (r *Registry) ReadSchema(key string) *ReadSchema { return r.readSchemas[key] }
