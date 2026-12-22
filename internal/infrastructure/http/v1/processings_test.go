package v1

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/application/processing"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

func TestProcessingLayersAndRights(t *testing.T) {
	type params struct {
		Name string `json:"name" binding:"required" meta:"label:Название"`
	}
	run := func(context.Context, params) (processing.Result, error) { return processing.Result{}, nil }
	reg := NewFactoryRegistry()
	base := processing.Definition[params]{Key: "stock", Label: "Остатки", Subsystem: "Склад",
		Commands: []processing.Command[params]{{Key: "update", Label: "Пересчитать", Run: run, Restricted: true}}}
	addOn := processing.Definition[params]{Key: "pick", Label: "Подбор", Subsystem: "Склад",
		Commands: []processing.Command[params]{{Key: "select", Label: "Подобрать", Run: run}}}
	RegisterInLayer(reg, RegistrationLayer{Kind: LayerBase, Name: "base"}, func(r *FactoryRegistry) { r.RegisterProcessing(base) })
	RegisterInLayer(reg, RegistrationLayer{Kind: LayerAddOn, Name: "addon"}, func(r *FactoryRegistry) {
		require.Panics(t, func() { r.RegisterProcessing(base) })
		r.RegisterProcessing(addOn)
	})
	ResolvePoints(reg)
	require.Panics(t, func() { addOn.Key = "late"; reg.RegisterProcessing(addOn) })
	require.Equal(t, []string{"processing:pick:run", "processing:stock:run", "processing:stock:update"}, derivedCodes(reg))
	perm := reg.Permissions()[2]
	require.Equal(t, "processing_stock", perm.Resource)
	require.Equal(t, "Остатки: Пересчитать", perm.Name)
	ctx := appctx.WithUser(t.Context(), &appctx.UserContext{Permissions: []string{"processing:stock:run", "processing:pick:run"}})
	tree := reg.processings.Tree(ctx)
	require.Len(t, tree, 1)
	require.Equal(t, metadata.TypeProcessing, tree[0].Type)
	require.Equal(t, "pick", tree[0].Key)
	require.True(t, tree[0].Fields[0].Required)
	require.Equal(t, "Название", tree[0].Fields[0].Label)
	require.Empty(t, ProcessingQueues(reg, nil))
}

func TestProcessingDeclarationFailsEarly(t *testing.T) {
	type p struct{}
	run := func(context.Context, p) (processing.Result, error) { return processing.Result{}, nil }
	job := func(context.Context, operation.Run[p]) (processing.Result, error) { return processing.Result{}, nil }
	valid := processing.Command[p]{Key: "run", Label: "Пуск", Run: run}
	for name, cmds := range map[string][]processing.Command[p]{
		"empty":                nil,
		"duplicates":           {valid, valid},
		"missing_handler":      {{Key: "check", Label: "Проверка"}},
		"mixed":                {{Key: "check", Label: "Проверка", Run: run, Background: job}},
		"mode":                 {{Key: "check", Label: "Проверка", Background: job, Mode: "unknown"}},
		"sync_queue":           {{Key: "check", Label: "Проверка", Run: run, QueueKey: func(context.Context, p) string { return "" }}},
		"permission_collision": {{Key: "run", Label: "Пуск", Run: run, Restricted: true}},
		"invalid_route":        {{Key: "a/b", Label: "Пуск", Run: run}},
	} {
		t.Run(name, func(t *testing.T) {
			require.Panics(t, func() {
				NewFactoryRegistry().RegisterProcessing(processing.Definition[p]{Key: "probe", Label: "Проба", Subsystem: "Склад", Commands: cmds})
			})
		})
	}
}
