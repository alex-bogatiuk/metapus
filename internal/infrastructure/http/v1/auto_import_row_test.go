package v1

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type importTestItemKind string

const (
	importTestGoods   importTestItemKind = "goods"
	importTestService importTestItemKind = "service"
	importTestWork    importTestItemKind = "work"
)

type importTestCatalog struct {
	entity.Catalog
	Kind importTestItemKind `db:"kind" json:"kind" meta:"label:Вид номенклатуры"`
}

func (importTestCatalog) EntityDefinition() entity.Definition {
	return entity.Definition{Kind: entity.CatalogKind, Key: "import_test_catalog", Name: "ImportTestCatalog", Table: "cat_import_test"}
}

func TestImportParsesEnumByLabelAndCode(t *testing.T) {
	metadata.RegisterEnum[importTestItemKind]([]metadata.EnumValue{
		{Value: string(importTestGoods), Label: "Товар"},
		{Value: string(importTestService), Label: "Услуга"},
		{Value: string(importTestWork), Label: "Работа"},
	})
	shape := autoShapeFor[importTestCatalog]()
	im := newImporter[importTestCatalog, *importTestCatalog](importTestCatalog{}.EntityDefinition(), shape, nil, nil, optionGate{})
	kindField, ok := im.fieldByName("kind")
	require.True(t, ok, "kind field must be present in importer")

	tests := []struct {
		name string
		give string
		want importTestItemKind
	}{
		{name: "russian label exact", give: "Товар", want: importTestGoods},
		{name: "russian label case-insensitive", give: "  услуга  ", want: importTestService},
		{name: "wire enum code", give: "work", want: importTestWork},
		{name: "unknown value stays raw for validation", give: "НесуществующийВид", want: importTestItemKind("НесуществующийВид")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			val, err := im.convert(context.Background(), kindField, tt.give, nil)
			require.NoError(t, err)
			require.Equal(t, reflect.ValueOf(tt.want).Interface(), val.Interface())
		})
	}
}

func TestImportRowFailureShowsOnlyClientErrors(t *testing.T) {
	t.Parallel()
	disabled := apperror.NewOptionDisabled("work_orders", "Сервисные работы", "Заказ-наряд")
	tests := []struct {
		name        string
		err         error
		wantCode    string
		wantMessage string
		wantColumn  string
	}{
		{name: "client error", err: disabled, wantCode: apperror.CodeOptionDisabled, wantMessage: disabled.Message},
		{name: "cell error", err: &importCellError{column: "Количество", err: importValueError("не число")},
			wantMessage: "не число", wantColumn: "Количество"},
		{name: "internal error", err: apperror.NewInternal(errors.New("connection reset")), wantMessage: "строка не записана"},
		{name: "plain error", err: errors.New("boom"), wantMessage: "строка не записана"},
		{name: "wrapped database cell error", err: &importCellError{column: "Валюта", err: fmt.Errorf("lookup: %w", &apperror.AppError{
			Code: apperror.CodeDatabase, HTTPStatus: 422, Message: "private detail",
		})}, wantColumn: "Валюта", wantMessage: "строка не записана"},
		{name: "internal cell error with 4xx", err: &importCellError{column: "Валюта", err: &apperror.AppError{
			Code: apperror.CodeInternal, HTTPStatus: 422, Message: "private detail",
		}}, wantColumn: "Валюта", wantMessage: "строка не записана"},
		{name: "no HTTP status", err: &apperror.AppError{Code: "OTHER", Message: "private detail"}, wantMessage: "строка не записана"},

		{name: "status without code class", err: &apperror.AppError{Code: apperror.CodeInternal, Message: "secret"}, wantMessage: "строка не записана"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := importRowFailure(7, nil, tt.err)
			require.Equal(t, 7, got.Line)
			require.Equal(t, tt.wantCode, got.Code)
			require.Equal(t, tt.wantMessage, got.Message)
			require.Equal(t, tt.wantColumn, got.Column)
		})
	}
}
