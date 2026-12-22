package metadata

import (
	"fmt"
	"slices"

	"github.com/alex-bogatiuk/metapus/internal/core/formula"
)

// checkedColumns returns the columns of a table part once it has checked their
// recalculations. A formula the form could not work out is a mistake in the
// model, so it panics at registration, as a wrong default does.
func checkedColumns(cols []FieldDef, owner string) []FieldDef {
	for i := range cols {
		if err := checkRecalc(&cols[i], cols); err != nil {
			panic(fmt.Sprintf("%s.%s: recalc %q: %v", owner, cols[i].Name, cols[i].Recalc, err))
		}
	}
	return cols
}

func checkRecalc(def *FieldDef, cols []FieldDef) error {
	if def.Recalc == "" {
		if def.RecalcOn != "" {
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
	if def.RecalcOn != "" && !slices.Contains(vars, def.RecalcOn) {
		return fmt.Errorf("recalcOn %q is not in the formula", def.RecalcOn)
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
