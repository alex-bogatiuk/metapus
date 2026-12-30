package v1

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/application/processing"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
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
		"view_mode":            {{Key: "check", Label: "Проверка", Preview: run, Mode: operation.Atomic}},
		"sensitive_view":       {{Key: "check", Label: "Проверка", Preview: run, Sensitive: true}},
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

func TestProcessingNamesTheWrongParameter(t *testing.T) {
	type line struct {
		Article  string `json:"article" meta:"label:Артикул" binding:"required"`
		Quantity int    `json:"qty" meta:"label:Количество" binding:"max=5"`
	}
	type params struct {
		Name  string `json:"name" meta:"label:Название" binding:"required"`
		Copy  int    `json:"copies" meta:"label:Копий"`
		Items []line `json:"items" meta:"label:Товары" binding:"required,min=1"`
		Dived []line `json:"dived" meta:"label:Замены" binding:"dive"`
	}
	reg := NewFactoryRegistry()
	reg.RegisterProcessing(processing.Definition[params]{Key: "labels", Label: "Этикетки", Subsystem: "Склад",
		Commands: []processing.Command[params]{{Key: "print", Label: "Печать",
			Preview: func(context.Context, params) (processing.Result, error) { return processing.Result{Message: "ok"}, nil },
			Run:     func(context.Context, params) (processing.Result, error) { return processing.Result{}, nil }}}})
	ctx := appctx.WithUser(t.Context(), &appctx.UserContext{IsAdmin: true})
	action, err := reg.processings.Lookup(ctx, "labels", "print")
	require.NoError(t, err)
	const items = `"items":[{"article":"A","qty":1}]`
	tests := []struct {
		name, body, message string
		details             map[string]any
	}{
		{"missing", `{"name":"",` + items + `}`, "Заполните поле «Название»", map[string]any{"field": "name"}},
		{"type", `{"name":"a","copies":"two",` + items + `}`, "Проверьте поле «Копий»", map[string]any{"field": "copies"}},
		{"no_rows", `{"name":"a"}`, "Заполните таблицу «Товары»", map[string]any{"tablePart": "items"}},
		{"row_missing", `{"name":"a","items":[{"article":"A"},{"article":""}]}`, "Заполните поле «Артикул» в строке 2 таблицы «Товары»",
			map[string]any{"field": "article", "tablePart": "items", "row": 2}},
		{"row_rule", `{"name":"a","items":[{"article":"A","qty":6}]}`, "Проверьте поле «Количество» в строке 1 таблицы «Товары»",
			map[string]any{"field": "qty", "tablePart": "items", "row": 1}},
		{"row_dived", `{"name":"a",` + items + `,"dived":[{"article":"A"},{}]}`, "Заполните поле «Артикул» в строке 2 таблицы «Замены»",
			map[string]any{"field": "article", "tablePart": "dived", "row": 2}},
		{"row_type", `{"name":"a","items":[{"article":"A","qty":"x"}]}`, "Проверьте поле «Количество» в строке 1 таблицы «Товары»",
			map[string]any{"field": "qty", "tablePart": "items", "row": 1}},
		{"row_not_object", `{"name":"a","items":[7]}`, "Проверьте строку 1 таблицы «Товары»", map[string]any{"tablePart": "items", "row": 1}},
		{"unknown", `{"name":"a","extra":1,` + items + `}`, "Проверьте параметр «extra»", map[string]any{"field": "extra"}},
		{"long_unknown", `{"` + strings.Repeat("x", 1000) + `":1}`, "Проверьте состав параметров", nil},
		{"syntax", `{"name":`, "Проверьте состав и типы параметров обработки", nil},
		{"not_object", `[]`, "Проверьте состав и типы параметров обработки", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := action.Preview(ctx, json.RawMessage(tt.body))
			app, ok := apperror.AsAppError(err)
			require.True(t, ok, "%v", err)
			require.Equal(t, apperror.CodeValidation, app.Code)
			require.Equal(t, tt.message, app.Message)
			require.Equal(t, tt.details, app.Details)
		})
	}
	_, err = action.Preview(ctx, json.RawMessage(`{"name":"a",`+items+`}`))
	require.NoError(t, err)
}

// A command with only a preview shows its result and has nothing to run.
func TestProcessingViewCommand(t *testing.T) {
	type p struct{}
	reg := NewFactoryRegistry()
	reg.RegisterProcessing(processing.Definition[p]{Key: "labels", Label: "Этикетки", Subsystem: "Склад",
		Commands: []processing.Command[p]{{Key: "layout", Label: "Макет", Preview: func(context.Context, p) (processing.Result, error) {
			return processing.Result{Page: "<!DOCTYPE html>"}, nil
		}}}})
	ctx := appctx.WithUser(t.Context(), &appctx.UserContext{IsAdmin: true})
	action, err := reg.processings.Lookup(ctx, "labels", "layout")
	require.NoError(t, err)
	require.Equal(t, processing.ModeView, action.Info.Mode)
	require.Empty(t, ProcessingQueues(reg, nil))
	result, err := action.Preview(ctx, json.RawMessage("{}"))
	require.NoError(t, err)
	require.Equal(t, "<!DOCTYPE html>", result.Page)
	_, err = action.Invoke(ctx, json.RawMessage("{}"), "key", nil, nil)
	require.True(t, apperror.IsNotFound(err), "%v", err)
}

func TestProcessingOptionPropagatesToSummary(t *testing.T) {
	type p struct{}
	reg := NewFactoryRegistry()
	reg.RegisterProcessing(processing.Definition[p]{
		Key:       "service_only",
		Label:     "Сервисная обработка",
		Subsystem: "Продажи",
		Option:    "auto_service",
		Commands: []processing.Command[p]{{
			Key:     "view",
			Label:   "Показать",
			Preview: func(context.Context, p) (processing.Result, error) { return processing.Result{}, nil },
		}},
	})
	ctx := appctx.WithUser(t.Context(), &appctx.UserContext{Permissions: []string{"processing:service_only:run"}})
	list := reg.processings.List(ctx)
	require.Len(t, list, 1)
	require.Equal(t, "auto_service", list[0].Option)
	tree := reg.processings.Tree(ctx)
	require.Len(t, tree, 1)
	require.Equal(t, "auto_service", tree[0].Option)
}
