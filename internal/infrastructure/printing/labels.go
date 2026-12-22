package printing

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	printmodel "github.com/alex-bogatiuk/metapus/internal/domain/printing"
)

const (
	_sheetWidth  = 210
	_sheetHeight = 297
	_sheetMargin = 10
)

type labelsView struct {
	printmodel.Labels
	PageWidth, PageHeight, Margin, Columns int
	Pages                                  [][]printmodel.Label
}

var labelRenderer = sync.OnceValues(NewRenderer)

// RenderLabels writes labels as one self-contained page, ready to print.
func RenderLabels(labels printmodel.Labels) (string, error) {
	format := labels.Format
	view := labelsView{Labels: labels, PageWidth: format.Width, PageHeight: format.Height, Columns: 1}
	rows := 1
	if format.Sheet {
		view.PageWidth, view.PageHeight, view.Margin = _sheetWidth, _sheetHeight, _sheetMargin
		if format.Width > 0 && format.Height > 0 {
			view.Columns = (_sheetWidth - 2*_sheetMargin) / format.Width
			rows = (_sheetHeight - 2*_sheetMargin) / format.Height
		}
	}
	if format.Width <= 0 || format.Height <= 0 || view.Columns == 0 || rows == 0 {
		return "", fmt.Errorf("label format %d × %d mm does not fit the page", format.Width, format.Height)
	}
	total := 0
	for _, label := range labels.Items {
		// Each count is checked before it is added, so the sum cannot overflow.
		if label.Copies > printmodel.MaxLabels-total {
			return "", apperror.NewValidation(fmt.Sprintf("За один раз можно напечатать не больше %d этикеток", printmodel.MaxLabels))
		}
		total += max(0, label.Copies)
	}
	if total == 0 {
		return "", apperror.NewValidation("Нет этикеток для печати")
	}
	all := make([]printmodel.Label, 0, total)
	for _, label := range labels.Items {
		for range label.Copies {
			all = append(all, label)
		}
	}
	view.Pages = slices.Collect(slices.Chunk(all, view.Columns*rows))
	renderer, err := labelRenderer()
	if err != nil {
		return "", err
	}
	var page strings.Builder
	if err := renderer.templates.ExecuteTemplate(&page, "labels.gohtml", view); err != nil {
		return "", fmt.Errorf("render labels: %w", err)
	}
	return page.String(), nil
}
