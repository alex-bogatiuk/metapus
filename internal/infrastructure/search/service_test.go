package search_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/search"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type optionReader struct {
	calls   int
	enabled map[string]bool
	err     error
}

func (r *optionReader) EnabledKeys(context.Context) (map[string]bool, error) {
	r.calls++
	return r.enabled, r.err
}

type recordingReads struct {
	definitions map[string]readaccess.Definition
	required    []string
	searched    []string
}

func (r *recordingReads) Definition(key string) (readaccess.Definition, bool) {
	r.required = append(r.required, key)
	d, ok := r.definitions[key]
	return d, ok
}

func (r *recordingReads) Read(_ context.Context, d readaccess.Definition, q readaccess.Query) ([]readaccess.Record, error) {
	r.searched = append(r.searched, d.Key)
	return []readaccess.Record{{ID: id.New(), Fields: map[string]any{"name": q.Search}}}, nil
}

func TestSearchSkipsDisabledOptions(t *testing.T) {
	failure := errors.New("options unavailable")
	tests := []struct {
		name      string
		bindings  map[string]string
		err       error
		wantReads int
		want      []string
	}{
		{"enabled and free only", map[string]string{"on": "enabled", "off": "disabled", "free": ""}, nil, 1, []string{"free", "on"}},
		{"option read fails before permissions or rows", map[string]string{"on": "enabled", "free": ""}, failure, 1, nil},
		{"no bound options", map[string]string{"free": ""}, nil, 0, []string{"free"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := appctx.WithUser(security.WithSystemScope(t.Context()), &appctx.UserContext{IsAdmin: true})
			meta := metadata.NewRegistry()
			repo := &recordingReads{definitions: make(map[string]readaccess.Definition, len(tt.bindings))}
			for key, option := range tt.bindings {
				table := "cat_" + key
				meta.Register(metadata.EntityDef{Key: key, Name: key, TableName: table, Type: metadata.TypeCatalog, Option: option})
				repo.definitions[key] = readaccess.Definition{Key: key, Table: table, Permission: key + ":read",
					Fields: []readaccess.Field{{Name: "name", Column: "name"}}}
			}
			reader := &optionReader{enabled: map[string]bool{"enabled": true, "disabled": false}, err: tt.err}
			service := search.NewService(meta, readaccess.New(repo, repo, nil), reader)
			result, err := service.Search(ctx, "needle", 5)
			require.Equal(t, tt.wantReads, reader.calls)
			require.ElementsMatch(t, tt.want, repo.searched)
			if tt.err != nil {
				require.ErrorIs(t, err, tt.err)
				require.Nil(t, result)
				require.Empty(t, repo.required)
				return
			}
			require.NoError(t, err)
			keys := make([]string, 0, len(result.Results))
			for _, row := range result.Results {
				keys = append(keys, row.EntityKey)
			}
			require.ElementsMatch(t, tt.want, keys)
			require.ElementsMatch(t, tt.want, repo.required)
		})
	}
}

func TestNewServiceRequiresOptionReaderForBoundEntities(t *testing.T) {
	reg := metadata.NewRegistry()
	reg.Register(metadata.EntityDef{Key: "free", Name: "Free", TableName: "cat_free", Type: metadata.TypeCatalog})
	require.NotPanics(t, func() { search.NewService(reg, nil, nil) })

	reg.Register(metadata.EntityDef{Key: "bound", Name: "Bound", TableName: "cat_bound", Type: metadata.TypeCatalog, Option: "feature"})
	require.PanicsWithValue(t, "search: searchable entities bound to functional options require an option reader", func() {
		search.NewService(reg, nil, nil)
	})
}
