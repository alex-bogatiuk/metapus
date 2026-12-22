package readaccess_test

import (
	"context"
	"testing"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/cursor"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
	"github.com/stretchr/testify/require"
)

type lookupRegistry struct{ schema *metadata.ReadSchema }

func (r lookupRegistry) Definition(key string) (readaccess.Definition, bool) {
	d, ok := registry{}.Definition(key)
	d.Schema = r.schema
	return d, ok
}

type lookupSource func(domain.ListFilter) domain.LookupPage

func (s lookupSource) Lookup(_ context.Context, f domain.ListFilter, _ domain.LookupFields) (domain.LookupPage, error) {
	return s(f), nil
}

func TestLookupContinuation(t *testing.T) {
	reg := metadata.NewRegistry()
	reg.Register(metadata.EntityDef{Key: "entry", Type: metadata.TypeCatalog, Fields: []metadata.FieldDef{{Name: "id", DBColumn: "id"}, {Name: "name", DBColumn: "name"}}})
	reads := readaccess.New(lookupRegistry{reg.ReadSchema("entry")}, nil, nil)
	ctx := readerContext()
	const secret = "private boundary"
	calls := 0
	source := lookupSource(func(f domain.ListFilter) domain.LookupPage {
		calls++
		require.True(t, f.SkipCount)
		return domain.LookupPage{HasMore: true, NextCursor: secret}
	})
	f := domain.DefaultListFilter()
	_, err := reads.Lookup(ctx, "entry", f, source)
	require.ErrorContains(t, err, "did not advance")
	require.NotContains(t, err.Error(), secret)
	require.Equal(t, 2, calls)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = reads.Lookup(cancelled, "entry", f, source)
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, 2, calls)
	f.Limit = 1
	page, err := reads.Lookup(ctx, "entry", f, lookupSource(func(domain.ListFilter) domain.LookupPage {
		return domain.LookupPage{Items: []*domain.LookupRow{{}}, HasMore: true, NextCursor: secret}
	}))
	require.NoError(t, err)
	f.CursorReq = &cursor.Request{Direction: cursor.DirAfter, Token: page.NextCursor}
	_, err = reads.Lookup(readerContext(), "entry", f, source)
	require.ErrorContains(t, err, "invalid lookup cursor")
	require.Equal(t, 2, calls)
}
