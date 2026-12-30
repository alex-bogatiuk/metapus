// Package schema declares report datasets.
package schema

import (
	core "github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
)

type (
	// Dataset describes a single data source for the Query Engine.
	//
	// Simple datasets select from their "base" source and leave ExecutorKey empty.
	// Complex datasets (CTE, UNION ALL, parametric subqueries) name an Executor
	// and the Query Compiler calls Executor.BuildQuery() instead of selecting from
	// the base source.
	Dataset = core.Dataset
	// Field describes a single field in a Dataset.
	Field       = core.Field
	FieldAccess = core.FieldAccess
	// FilterDef describes a dataset-level filter parameter (not a column).
	// These are rendered as filter controls in the frontend.
	FilterDef = core.FilterDef
	// SortDef defines a default sort order.
	SortDef = core.SortDef
	// Source declares every pre-aggregation input and its entity policy. Aliases
	// are fixed by the dataset registration, never accepted from HTTP parameters.
	Source         = core.Source
	SourceRelation = core.SourceRelation
	// RegisterView is a virtual table of an accumulation register.
	RegisterView = core.RegisterView
	// FieldType is the type of a field's values.
	FieldType = core.FieldType
	// EnumValue is a value of a TypeEnum field and its label for people.
	EnumValue = core.EnumValue
)

// Virtual tables of an accumulation register and their period parameters.
const (
	ViewMovements            = core.ViewMovements
	ViewBalances             = core.ViewBalances
	ViewTurnovers            = core.ViewTurnovers
	ViewBalancesAndTurnovers = core.ViewBalancesAndTurnovers
	ParamFromDate            = core.ParamFromDate
	ParamToDate              = core.ParamToDate
	ParamAsOfDate            = core.ParamAsOfDate
	ColumnPeriod             = core.ColumnPeriod
	ColumnRecorder           = core.ColumnRecorder
)

const (
	AggSum = core.AggSum
	// FieldAttribute is an informational field that is not aggregated (e.g. description).
	FieldAttribute = core.FieldAttribute
	// FieldDimension is a grouping/filterable field (e.g. wallet, token).
	FieldDimension = core.FieldDimension
	// FieldMeasure is an aggregatable numeric field (e.g. quantity, amount).
	FieldMeasure  = core.FieldMeasure
	FilterBoolean = core.FilterBoolean
	FilterDate    = core.FilterDate
	FilterString  = core.FilterString
	TypeBoolean   = core.TypeBoolean
	TypeDate      = core.TypeDate
	TypeDatetime  = core.TypeDatetime
	// TypeEnum is one of the field's EnumValues: reports show and filter by the label.
	TypeEnum     = core.TypeEnum
	TypeInteger  = core.TypeInteger
	TypeMoney    = core.TypeMoney
	TypeQuantity = core.TypeQuantity
	// TypeRef is a reference to the object RefEntity names; the fields of that
	// object are offered in columns and filters.
	TypeRef      = core.TypeRef
	TypeString   = core.TypeString
	TypeTypedRef = core.TypeTypedRef
)
