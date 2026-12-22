package security_profile

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/tx"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
)

type scopeTx struct{}

func (scopeTx) RunInTransaction(ctx context.Context, fn func(context.Context) error) error {
	ctx, scope := tx.WithCommitScope(ctx)
	if err := fn(ctx); err != nil {
		return err
	}
	scope.Commit(ctx)
	return nil
}

type journalStub struct {
	Journal
	err    error
	events []eventlog.Event
}

func (j *journalStub) Write(_ context.Context, event eventlog.Event) error {
	j.events = append(j.events, event)
	return j.err
}

type storedProfile struct {
	Repository
	profile SecurityProfile
}

func (r *storedProfile) Lock(context.Context, id.ID) (*SecurityProfile, error) {
	profile := r.profile
	return &profile, nil
}
func (r *storedProfile) GetByID(context.Context, id.ID) (*SecurityProfile, error) {
	return &r.profile, nil
}
func (r *storedProfile) Update(_ context.Context, profile *SecurityProfile) error {
	r.profile = *profile
	return nil
}

type clearCounter struct {
	ProfileProvider
	count int
}

func (c *clearCounter) InvalidateAll() { c.count++ }

func TestServiceReportsAnUnwrittenRecord(t *testing.T) {
	failure := errors.New("journal is down")
	journal, cache := &journalStub{err: failure}, &clearCounter{}
	repo := &storedProfile{profile: SecurityProfile{ID: id.New(), Code: "STORE", Name: "Store"}}
	service := NewService(ServiceDeps{Profiles: repo, Tx: scopeTx{}, Journal: journal, Provider: cache})
	rename := func(p *SecurityProfile) { p.Name = "Shop" }

	_, err := service.Update(t.Context(), repo.profile.ID, rename)
	require.ErrorIs(t, err, failure)
	require.Zero(t, cache.count, "a change that did not happen keeps the caches")

	journal.err, repo.profile.Name = nil, "Store"
	stored, err := service.Update(t.Context(), repo.profile.ID, rename)
	require.NoError(t, err)
	require.Equal(t, "Shop", stored.Name)
	require.Equal(t, 1, cache.count)

	// Stored absent restrictions and empty ones sent back are the same.
	_, err = service.Update(t.Context(), repo.profile.ID, func(p *SecurityProfile) {
		p.Dimensions, p.EntityDimensions = map[string][]string{}, map[string]map[string][]string{"currency": {}}
	})
	require.NoError(t, err)
	require.Len(t, journal.events, 2)
	require.Equal(t, 1, cache.count)

	// An empty list allows nothing: it is a restriction of its own.
	_, err = service.Update(t.Context(), repo.profile.ID, func(p *SecurityProfile) {
		p.Dimensions = map[string][]string{"organization": {}}
	})
	require.NoError(t, err)
	require.Len(t, journal.events, 3)
	require.Equal(t, map[string]any{"action": "update", "fields": []string{"dimensions"}}, journal.events[2].Details)
}
