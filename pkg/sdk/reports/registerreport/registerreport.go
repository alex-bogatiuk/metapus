// Package registerreport declares report datasets over accumulation
// registers: a configuration names the register and its virtual table, the
// platform derives the fields, their field policies and the period
// parameters, and builds the SQL with the register's permission, RLS and
// read rules applied before any sum.
package registerreport

import (
	core "github.com/alex-bogatiuk/metapus/internal/domain/reports/registerreport"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
)

// Register is what a dataset needs of an accumulation register.
type Register = core.Register

// Sum is a quantity of a combined report: the balance of one register, or
// what the executor computes from the balances of several.
type Sum = core.Sum

// Dataset declares the report key named name over the view of reg, with the
// permission report:<key>:read.
func Dataset(key, name string, reg Register, view schema.RegisterView) *schema.Dataset {
	return core.Dataset(key, name, reg, view)
}

// Combined declares the report key named name over the current balances of
// several registers. The executor puts them side by side by the dimensions they
// share; the platform folds its rows, checks the rights to every register and
// keeps the reader to what all of them let the reader see.
func Combined(key, name, executor string, dimensions []string, sums ...Sum) *schema.Dataset {
	return core.Combined(key, name, executor, dimensions, sums...)
}
