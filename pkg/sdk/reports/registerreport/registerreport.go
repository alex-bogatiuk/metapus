// Package registerreport declares report datasets over accumulation
// registers: a configuration names the register and its virtual table, the
// platform derives the fields, their field policies and the period
// parameters, and builds the SQL with the register's permission, RLS and
// read rules applied before any sum.
package registerreport

import (
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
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

// Source is a dataset's base source: the view of reg.
func Source(reg Register, view schema.RegisterView) schema.Source { return core.Source(reg, view) }

// Fields are the dataset fields of the view of s.
func Fields(s *accumulation.Schema, view schema.RegisterView) []schema.Field {
	return core.Fields(s, view)
}

// Filters are the view's period parameters.
func Filters(s *accumulation.Schema, view schema.RegisterView) []schema.FilterDef {
	return core.Filters(s, view)
}
