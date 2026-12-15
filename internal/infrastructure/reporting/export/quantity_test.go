package export

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	reportcontract "github.com/alex-bogatiuk/metapus/internal/domain/reports/contract"
)

// A register report gives quantities as exact decimal text; the workbook
// holds them as numbers that Excel formats and sums.
func TestQuantityIsANumberCell(t *testing.T) {
	meta := reportcontract.ReportMeta{Name: "Запасы", Columns: []reportcontract.ReportColumn{{Key: "quantity", Label: "Количество", Type: "quantity"}}}
	var data bytes.Buffer
	require.NoError(t, XLSX(&data, meta, []map[string]any{{"quantity": "1.25"}, {"quantity": 3}}, nil, nil))
	workbook, err := excelize.OpenReader(bytes.NewReader(data.Bytes()))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, workbook.Close()) })
	for cell, want := range map[string]string{"A4": "1.25", "A5": "3"} {
		raw, err := workbook.GetCellValue("Sheet1", cell, excelize.Options{RawCellValue: true})
		require.NoError(t, err)
		require.Equal(t, want, raw)
		kind, err := workbook.GetCellType("Sheet1", cell)
		require.NoError(t, err)
		require.Contains(t, []excelize.CellType{excelize.CellTypeNumber, excelize.CellTypeUnset}, kind, cell)
	}
	require.Error(t, XLSX(&bytes.Buffer{}, meta, []map[string]any{{"quantity": "много"}}, nil, nil))
}
