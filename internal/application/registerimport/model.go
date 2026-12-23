// Package registerimport loads the records of information registers from a
// file: it is the platform's processing "load_register".
package registerimport

import (
	"context"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
)

const (
	// Key names the processing and its form.
	Key = "load_register"

	BatchSize = 10_000

	Upsert  = "upsert"
	Replace = "replace"
)

// Permission lets the user load the register, in addition to the permission
// of the processing.
func Permission(key string) string { return "register:" + key + ":import" }

// Params are the parameters of every command of the processing.
type Params struct {
	Register string        `json:"register" meta:"label:Регистр" binding:"max=200"`
	File     id.ID         `json:"file" meta:"label:Файл,type:file"`
	Columns  []FileColumn  `json:"columns" meta:"label:Колонки файла" binding:"max=1000"`
	Mode     string        `json:"mode" meta:"label:Режим" binding:"omitempty,oneof=upsert replace"`
	Scope    []ScopeColumn `json:"scope" meta:"label:Область замещения" binding:"max=1000"`
	Period   string        `json:"period" meta:"label:Период" binding:"max=50"`
}

// FileColumn says which column of the register a column of the file fills.
type FileColumn struct {
	Header string `json:"header" meta:"label:Колонка файла" binding:"required"`
	Column string `json:"column" meta:"label:Реквизит регистра" binding:"required"`
}

// ScopeColumn is a dimension with the value it has in all the replaced records.
type ScopeColumn struct {
	Column string `json:"column" meta:"label:Измерение" binding:"required"`
	Value  string `json:"value" meta:"label:Значение" binding:"required"`
}

// Result counts what a load has written, or what a check would write.
type Result struct {
	Written     int64 `json:"written,omitzero"`
	Deleted     int64 `json:"deleted,omitzero"`
	WouldWrite  int64 `json:"wouldWrite,omitzero"`
	WouldDelete int64 `json:"wouldDelete,omitzero"`
}

type Field struct {
	Column    string              `json:"column"`
	Label     string              `json:"label"`
	Type      registers.FieldType `json:"type"`
	Dimension bool                `json:"dimension"`
	Required  bool                `json:"required"`
	RefKey    string              `json:"refKey,omitempty"`
	RefTable  string              `json:"-"`
	Currency  string              `json:"currency,omitempty"`
}

// Register is an importable register as the form shows it.
type Register struct {
	Key         string                  `json:"key"`
	Label       string                  `json:"label"`
	Periodicity information.Periodicity `json:"periodicity"`
	Columns     []Field                 `json:"columns"`
}

// Sample is the beginning of a file with the columns recognized by their headers.
type Sample struct {
	Headers []string     `json:"headers"`
	Rows    [][]string   `json:"rows"`
	Columns []FileColumn `json:"columns"`
}

// CatalogLookup answers the table of the catalog a reference leads to.
type CatalogLookup func(key string) (table string, ok bool)

type Plan struct {
	Schema *information.Schema
	Fields []Field
	Mode   string
	// Scope and Mapping are by column of the register and by header of the file.
	Scope   map[string]string
	Period  time.Time
	Mapping map[string]string
	// Location is the time zone the periods of the file are read in.
	Location *time.Location
}

type Row struct {
	Line   int
	Values []any
}

// Stage lives inside one transaction and returns a bounded error sample.
type Stage interface {
	// Copy adds rows and the errors found in them, by column of the register.
	Copy(context.Context, []Row, []operation.RowError) error
	Resolve(context.Context, func() error) error
	Check(context.Context) error
	// Errors names the fields by their labels.
	Errors(ctx context.Context, filePositions []int) (int64, []operation.RowError, error)
	Forecast(context.Context) (Result, error)
	Lock(context.Context) error
	Recheck(context.Context, func() error) error
	Apply(context.Context, int, func(int64) error) (Result, error)
}

type OpenStage func(context.Context, Plan) (Stage, error)
