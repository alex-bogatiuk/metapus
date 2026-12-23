package register_repo

import (
	"context"
	"fmt"
	"iter"
	"slices"

	"github.com/alex-bogatiuk/metapus/internal/application/registerimport"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

// Load writes the records through the staging tables of the file loading, in
// the transaction of the caller. With a scope it also deletes the records of
// the scope that records do not name.
func (s *InformationStore) Load(ctx context.Context, schema *information.Schema, scope information.Filter, records iter.Seq2[information.Record, error]) (information.LoadResult, error) {
	if postgres.MustGetTxManager(ctx).GetTx(ctx) == nil {
		return information.LoadResult{}, fmt.Errorf("loading a register requires a transaction")
	}
	plan := registerimport.Plan{Schema: schema, Mode: registerimport.Upsert}
	if schema.Periodic() {
		plan.Fields = append(plan.Fields, registerimport.Field{Column: "period"})
	}
	for _, f := range slices.Concat(schema.Dimensions, schema.Resources) {
		plan.Fields = append(plan.Fields, registerimport.Field{Column: f.Column, Type: f.Type})
	}
	if len(scope) > 0 {
		plan.Mode, plan.Scope = registerimport.Replace, make(map[string]string, len(scope))
		for column := range scope {
			plan.Scope[column] = "" // the stage reads the values from the row below
		}
	}
	stage, err := newStage(ctx, plan, nil, true)
	if err != nil {
		return information.LoadResult{}, err
	}
	if len(scope) > 0 {
		row := registerimport.Row{Values: make([]any, len(plan.Fields))}
		for i, field := range plan.Fields {
			row.Values[i] = scope[field.Column]
		}
		if err := stage.Copy(ctx, []registerimport.Row{row}, nil); err != nil {
			return information.LoadResult{}, fmt.Errorf("stage the scope: %w", err)
		}
	}
	if err := stage.fill(ctx, schema, records); err != nil {
		return information.LoadResult{}, err
	}
	if err := stage.Check(ctx); err != nil {
		return information.LoadResult{}, err
	}
	count, issues, err := stage.Errors(ctx, make([]int, len(plan.Fields)))
	if err != nil {
		return information.LoadResult{}, err
	}
	if count > 0 {
		return information.LoadResult{}, apperror.NewValidation(fmt.Sprintf("«%s»: %s (запись %d)", schema.Label, issues[0].Message, issues[0].Line))
	}
	if err := stage.Lock(ctx); err != nil {
		return information.LoadResult{}, err
	}
	result, err := stage.Apply(ctx, registerimport.BatchSize, func(int64) error { return ctx.Err() })
	if err != nil {
		return information.LoadResult{}, err
	}
	// Another load may follow in the same transaction.
	for _, table := range []string{_importRows, _importIssues, _importDeletes} {
		if _, err := stage.tx.Exec(ctx, "DROP TABLE IF EXISTS "+table); err != nil {
			return information.LoadResult{}, err
		}
	}
	return information.LoadResult{Written: result.Written, Deleted: result.Deleted}, nil
}

func (s *importStage) fill(ctx context.Context, schema *information.Schema, records iter.Seq2[information.Record, error]) error {
	batch := make([]registerimport.Row, 0, registerimport.BatchSize)
	line := 0
	for record, err := range records {
		if err != nil {
			return err
		}
		line++
		batch = append(batch, registerimport.Row{Line: line, Values: schema.Values(record)})
		if len(batch) == cap(batch) {
			if err := s.Copy(ctx, batch, nil); err != nil {
				return fmt.Errorf("stage records: %w", err)
			}
			batch = batch[:0]
		}
	}
	if len(batch) == 0 {
		return nil
	}
	if err := s.Copy(ctx, batch, nil); err != nil {
		return fmt.Errorf("stage records: %w", err)
	}
	return nil
}
