package readaccess

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

// PresentationQuery describes one authorized ID chunk. Key preserves the
// caller's alias even when multiple aliases share a definition.
type PresentationQuery struct {
	Key        string
	Definition Definition
	Query      Query
}

// Batch readers return one result per input, in order. Other repositories
// can serve the same authorized requests through Read.
type presentationBatchReader interface {
	ReadPresentationBatch(context.Context, []PresentationQuery) ([][]Record, error)
}

// ReadReferenceGroups resolves deduplicated IDs. Denied targets stay
// unresolved. An execution error invalidates the entire page.
func ReadReferenceGroups(ctx context.Context, pending map[string]map[id.ID]struct{}) (map[string][]Projection, error) {
	out := make(map[string][]Projection, len(pending))
	if len(pending) == 0 {
		return out, nil
	}
	s, ok := FromContext(ctx)
	if !ok {
		return nil, apperror.NewForbidden("authorized reference reader is unavailable")
	}
	var queries []PresentationQuery
	for key, set := range pending {
		d, err := s.requireRows(ctx, key)
		if apperror.IsForbidden(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		q, allowed, err := s.prepareRead(ctx, d, Query{PresentationOnly: true})
		if err != nil {
			return nil, err
		}
		if !allowed {
			continue
		}
		for ids := range slices.Chunk(slices.Collect(maps.Keys(set)), IDBatchSize) {
			q.IDs = ids
			queries = append(queries, PresentationQuery{key, d, q})
		}
	}
	// Bound in-flight models for exports with many distinct targets.
	const maxQueries = 8
	for group := range slices.Chunk(queries, maxQueries) {
		rows, err := s.readGroup(ctx, group)
		if err != nil {
			return nil, err
		}
		if len(rows) != len(group) {
			return nil, fmt.Errorf("incomplete presentation batch")
		}
		for i, q := range group {
			out[q.Key] = append(out[q.Key], s.project(ctx, q.Definition, rows[i])...)
		}
	}
	return out, nil
}

func (s *Service) readGroup(ctx context.Context, group []PresentationQuery) ([][]Record, error) {
	if reader, ok := s.repo.(presentationBatchReader); ok && len(group) > 1 {
		return reader.ReadPresentationBatch(ctx, group)
	}
	rows := make([][]Record, len(group))
	for i, r := range group {
		result, err := s.repo.Read(ctx, r.Definition, r.Query)
		if err != nil {
			return nil, fmt.Errorf("resolve %s: %w", r.Key, err)
		}
		rows[i] = result
	}
	return rows, nil
}
