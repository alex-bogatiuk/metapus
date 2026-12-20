// Package registermaintenance checks the balances of accumulation registers
// against their movements, rebuilds them and refreshes the planner statistics
// of the registers' tables.
package registermaintenance

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/tx"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
)

// Service maintains the registers the server declares. A rebuild and the event
// that records it are one transaction: without the record there is no change.
type Service struct {
	store     accumulation.IntegrityStore
	txm       tx.Manager
	events    eventlog.Writer
	registers []*accumulation.Schema
}

// New creates the service over the declared registers.
func New(store accumulation.IntegrityStore, txm tx.Manager, events eventlog.Writer, registers []accumulation.Declared) *Service {
	schemas := make([]*accumulation.Schema, len(registers))
	for i, r := range registers {
		schemas[i] = r.Schema()
	}
	slices.SortFunc(schemas, func(a, b *accumulation.Schema) int { return strings.Compare(a.Key, b.Key) })
	return &Service{store: store, txm: txm, events: events, registers: schemas}
}

// Check compares the balances of the register key, or of every register that
// keeps balances when key is empty, with their movements. The differing
// combinations are rows of any organization, so only a reader whose profile
// limits nothing sees them; the others see how many there are.
func (s *Service) Check(ctx context.Context, key string) (accumulation.IntegrityCheckResult, error) {
	result := accumulation.IntegrityCheckResult{Registers: []accumulation.IntegrityReport{}}
	checked := s.registers
	if key != "" {
		schema, err := s.balances(key)
		if err != nil {
			return result, err
		}
		checked = []*accumulation.Schema{schema}
	}
	for _, schema := range checked {
		if schema.Kind != accumulation.Balances {
			continue
		}
		report, err := s.store.CheckBalances(ctx, schema)
		if err != nil {
			return result, err
		}
		if !security.GetDataScope(ctx).IsAdmin {
			report.Samples = []accumulation.BalanceDrift{}
		}
		result.Registers = append(result.Registers, report)
	}
	return result, nil
}

// Rebuild writes the balances of the register key anew from its movements.
func (s *Service) Rebuild(ctx context.Context, key, clientIP string) (accumulation.RebuildBalancesResult, error) {
	var result accumulation.RebuildBalancesResult
	schema, err := s.balances(key)
	if err != nil {
		return result, err
	}
	err = s.txm.RunInTransaction(ctx, func(ctx context.Context) error {
		var err error
		if result, err = s.store.RebuildBalances(ctx, schema); err != nil {
			return err
		}
		return s.events.Write(ctx, eventlog.Event{
			Category: eventlog.CategorySystem, Severity: eventlog.SeverityWarning, EventType: eventlog.EventSystemBalancesRebuilt,
			ClientIP: clientIP, EntityType: schema.Key,
			Message: fmt.Sprintf("Пересчитаны остатки регистра «%s»", schema.Label),
			Details: map[string]any{"writtenRows": result.WrittenRows, "deletedRows": result.DeletedRows},
		})
	})
	if errors.Is(err, accumulation.ErrRegisterBusy) {
		return result, apperror.NewConflict(fmt.Sprintf("Регистр «%s» занят проведением документов. Повторите пересчёт позже", schema.Label)).WithCause(err)
	}
	return result, err
}

// Analyze refreshes the planner statistics of the tables of every register.
func (s *Service) Analyze(ctx context.Context, clientIP string) (accumulation.AnalyzeResult, error) {
	result := accumulation.AnalyzeResult{Tables: []string{}}
	for _, schema := range s.registers {
		result.Tables = append(result.Tables, schema.MovementsTable())
		if schema.Kind == accumulation.Balances {
			result.Tables = append(result.Tables, schema.BalancesTable())
		}
	}
	err := s.txm.RunInTransaction(ctx, func(ctx context.Context) error {
		for _, table := range result.Tables {
			if err := s.store.AnalyzeTable(ctx, table); err != nil {
				return err
			}
		}
		return s.events.Write(ctx, eventlog.Event{
			Category: eventlog.CategorySystem, Severity: eventlog.SeverityInfo, EventType: eventlog.EventSystemTablesAnalyzed,
			ClientIP: clientIP, Message: "Обновлена статистика таблиц регистров",
			Details: map[string]any{"tables": len(result.Tables)},
		})
	})
	return result, err
}

// balances is the register key, which has to keep balances.
func (s *Service) balances(key string) (*accumulation.Schema, error) {
	for _, schema := range s.registers {
		if schema.Key == key && schema.Kind == accumulation.Balances {
			return schema, nil
		}
	}
	return nil, apperror.NewNotFound("регистр остатков", key)
}
