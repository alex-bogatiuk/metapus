package printing

import (
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	printmodel "github.com/alex-bogatiuk/metapus/internal/domain/printing"
)

func TestRenderLabels(t *testing.T) {
	label := printmodel.Label{Title: `<b>Масло</b>`, Lines: []string{"Арт. 152648", ""}, Price: "1 200,00 RUB", Footer: "за шт.", Copies: 22}
	sheet, err := RenderLabels(printmodel.Labels{Title: "Ценники", Format: printmodel.LabelSheet, Items: []printmodel.Label{label}})
	require.NoError(t, err)
	require.Equal(t, 22, strings.Count(sheet, `class="label"`))
	require.Equal(t, 2, strings.Count(sheet, `class="page"`), "21 tags fit an A4 page")
	require.Equal(t, 22, strings.Count(sheet, `class="line"`), "an empty line takes no space")
	require.Contains(t, sheet, "size: 210mm 297mm; margin: 10mm")
	require.Contains(t, sheet, "repeat(3, 63mm); grid-auto-rows: 39mm")
	require.Contains(t, sheet, PrintCSP)
	require.Contains(t, sheet, "&lt;b&gt;Масло")
	require.NotContains(t, sheet, "<b>")

	label.Copies = 2
	roll, err := RenderLabels(printmodel.Labels{Title: "Этикетки", Format: printmodel.LabelRoll, Items: []printmodel.Label{label}})
	require.NoError(t, err)
	require.Contains(t, roll, "size: 58mm 40mm; margin: 0mm")
	require.Equal(t, 2, strings.Count(roll, `class="page"`), "a label printer feeds one label per page")
	require.NotContains(t, roll, `class="sheet"`)
}

func TestRenderLabelsRefuses(t *testing.T) {
	for name, tt := range map[string]struct {
		format printmodel.LabelFormat
		copies []int
	}{
		"no_labels":  {printmodel.LabelRoll, nil},
		"no_copies":  {printmodel.LabelRoll, []int{0, -1}},
		"too_many":   {printmodel.LabelRoll, []int{printmodel.MaxLabels, 1}},
		"overflow":   {printmodel.LabelRoll, []int{1, math.MaxInt}},
		"no_size":    {printmodel.LabelFormat{Sheet: true}, []int{1}},
		"over_sheet": {printmodel.LabelFormat{Width: 300, Height: 40, Sheet: true}, []int{1}},
	} {
		t.Run(name, func(t *testing.T) {
			labels := printmodel.Labels{Format: tt.format}
			for _, copies := range tt.copies {
				labels.Items = append(labels.Items, printmodel.Label{Copies: copies})
			}
			_, err := RenderLabels(labels)
			require.Error(t, err)
		})
	}
}
