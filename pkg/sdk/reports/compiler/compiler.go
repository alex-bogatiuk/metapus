// Package compiler compiles report queries to SQL.
package compiler

import (
	core "github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/compiler"
)

type (
	// Compiler is the core Query Engine.
	// Thread-safe after construction — all mutable state is per-request.
	Compiler = core.Compiler
	// QueryRequest is the JSON body sent by the frontend to execute a report.
	QueryRequest = core.QueryRequest
)
