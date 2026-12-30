// Package compiler compiles report queries to SQL.
package compiler

import (
	"time"

	core "github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/compiler"
)

type (
	// Compiler is the core Query Engine.
	// Thread-safe after construction — all mutable state is per-request.
	Compiler = core.Compiler
	// QueryRequest is the JSON body sent by the frontend to execute a report.
	QueryRequest = core.QueryRequest
	// DrillDownSpec declares the drill-down columns, dimensions and movement schema
	// of a custom DatasetExecutor.
	DrillDownSpec = core.DrillDownSpec
	// DrillDownQuery is the authorized drill-down request passed to a DrillDownExecutor.
	DrillDownQuery = core.DrillDownQuery
	// DrillDownPlan is the SQL query and total expression returned by a DrillDownExecutor.
	DrillDownPlan = core.DrillDownPlan
	// DrillDownExecutor is an optional interface a DatasetExecutor may implement
	// to support movement drill-down to underlying documents.
	DrillDownExecutor = core.DrillDownExecutor
)

// Period reads the period parameters a dataset with an executor declares
// (schema.ParamFromDate, ParamToDate, ParamAsOfDate) as [from, to), the way a
// register view does; a bound without a parameter is zero.
func Period(params map[string]any, loc *time.Location) (from, to time.Time, err error) {
	return core.Period(params, loc)
}
