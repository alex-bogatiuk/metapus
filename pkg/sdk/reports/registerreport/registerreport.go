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

// Dataset declares the report key named name over the view of reg, with the
// permission report:<key>:read.
func Dataset(key, name string, reg Register, view schema.RegisterView) *schema.Dataset {
	return core.Dataset(key, name, reg, view)
}
