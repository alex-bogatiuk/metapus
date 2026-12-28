package metadata

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/core/formula"
)

// metaList is the names of a meta tag key separated by |, as in refs.
func metaList(field reflect.StructField, key string) []string {
	value := metaValue(field, key)
	if value == "" {
		return nil
	}
	return strings.Split(value, "|")
}

// checkedColumns returns the columns of a table part once it has checked their
// recalculations. A formula the form could not work out is a mistake in the
// model, so it panics at registration, as a wrong default does.
func checkedColumns(cols []FieldDef, owner string) []FieldDef {
	for i := range cols {
		if err := checkRecalc(&cols[i], cols); err != nil {
			panic(fmt.Sprintf("%s.%s: recalc %q: %v", owner, cols[i].Name, cols[i].Recalc, err))
		}
		if err := checkClear(&cols[i], cols); err != nil {
			panic(fmt.Sprintf("%s.%s: clearOn %q: %v", owner, cols[i].Name, strings.Join(cols[i].ClearOn, "|"), err))
		}
		if err := checkFrom(&cols[i], cols); err != nil {
			panic(fmt.Sprintf("%s.%s: from %q: %v", owner, cols[i].Name, cols[i].From, err))
		}
	}
	return cols
}

func checkRecalc(def *FieldDef, cols []FieldDef) error {
	if def.Recalc == "" {
		if len(def.RecalcOn) > 0 {
			return fmt.Errorf("recalcOn needs a formula")
		}
		return nil
	}
	if def.ReadOnly {
		return fmt.Errorf("the form does not fill a read-only or calculated column")
	}
	if !isFormulaNumber(def) {
		return fmt.Errorf("the column is not a number")
	}
	expr, err := formula.Parse(def.Recalc)
	if err != nil {
		return err
	}
	if len(expr.Sums()) > 0 {
		return fmt.Errorf("a line has no table parts to total")
	}
	vars := expr.Vars()
	if slices.Contains(vars, def.Name) {
		return fmt.Errorf("the column reads itself")
	}
	for _, name := range vars {
		if !slices.ContainsFunc(cols, func(c FieldDef) bool { return c.Name == name && isFormulaNumber(&c) }) {
			return fmt.Errorf("%q is not a numeric column of the line", name)
		}
	}
	for _, name := range def.RecalcOn {
		if !slices.Contains(vars, name) {
			return fmt.Errorf("recalcOn %q is not in the formula", name)
		}
	}
	return nil
}

func checkClear(def *FieldDef, cols []FieldDef) error {
	if len(def.ClearOn) == 0 {
		return nil
	}
	if def.ReadOnly {
		return fmt.Errorf("the form does not fill a read-only or calculated column")
	}
	for _, name := range def.ClearOn {
		if name == def.Name {
			return fmt.Errorf("the column clears itself")
		}
		if !slices.ContainsFunc(cols, func(c FieldDef) bool { return c.Name == name }) {
			return fmt.Errorf("%q is not a column of the line", name)
		}
	}
	return nil
}

// checkFrom checks the line's side of From. The field it names is checked with
// the registry, which knows what the reference refers to.
func checkFrom(def *FieldDef, cols []FieldDef) error {
	if def.From == "" {
		return nil
	}
	if !def.ReadOnly {
		return fmt.Errorf("the column must be read-only: the server works it out")
	}
	reference, field, ok := strings.Cut(def.From, ".")
	if !ok || field == "" {
		return fmt.Errorf("expected a reference and its field: packageId.ratio")
	}
	if !slices.ContainsFunc(cols, func(c FieldDef) bool { return c.Name == reference && c.Type == TypeReference }) {
		return fmt.Errorf("%q is not a reference of the line", reference)
	}
	return nil
}

func isFormulaNumber(def *FieldDef) bool {
	switch def.Type {
	case TypeMoney, TypeInteger, TypeNumber, TypeDecimal:
		return true
	default:
		return false
	}
}
