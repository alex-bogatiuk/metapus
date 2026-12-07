package v1

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
)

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
		{name: "cell error", err: &importCellError{column: "Количество", err: errors.New("не число")},
			wantMessage: "не число", wantColumn: "Количество"},
		{name: "internal error", err: apperror.NewInternal(errors.New("connection reset")), wantMessage: "строка не записана"},
		{name: "plain error", err: errors.New("boom"), wantMessage: "строка не записана"},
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
