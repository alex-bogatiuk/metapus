//go:build integration && (darwin || linux)

package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/registerimport"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/importing"
)

const _measureWorkbookRows = 200_000

func measuredWorkbookArticle(n int) string {
	return fmt.Sprintf("%06d-%s", n, strings.Repeat("x", 200))
}

func measuredWorkbook(t *testing.T) []byte {
	t.Helper()
	header := []string{"Поставщик", "Артикул", "Цена", "Валюта", "Количество", "Признак"}
	fixedStrings := append(header, "SUP", "CUR", "да")
	template := workbookTemplate(t)
	return rewriteWorkbook(t, template, func(part *zip.File, dst io.Writer) {
		switch part.Name {
		case _firstSheetPart:
			_, err := io.WriteString(dst, `<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1">`)
			require.NoError(t, err)
			for i := range header {
				_, err := fmt.Fprintf(dst, `<c r="%c1" t="s"><v>%d</v></c>`, 'A'+i, i)
				require.NoError(t, err)
			}
			_, err = io.WriteString(dst, "</row>")
			require.NoError(t, err)
			for i := range _measureWorkbookRows {
				line := i + 2
				_, err := fmt.Fprintf(dst, `<row r="%[1]d"><c r="A%[1]d" t="s"><v>6</v></c><c r="B%[1]d" t="s"><v>%[2]d</v></c><c r="C%[1]d"><v>%[3]d</v></c><c r="D%[1]d" t="s"><v>7</v></c><c r="E%[1]d"><v>2</v></c><c r="F%[1]d" t="s"><v>8</v></c></row>`,
					line, len(fixedStrings)+i, i+1)
				require.NoError(t, err)
			}
			_, err = io.WriteString(dst, "</sheetData></worksheet>")
			require.NoError(t, err)
		case "[Content_Types].xml", "xl/_rels/workbook.xml.rels":
			var original bytes.Buffer
			copyWorkbookPart(t, &original, part)
			entry, closeTag := `<Override PartName="/xl/sharedStrings.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sharedStrings+xml"/>`, "</Types>"
			if part.Name == "xl/_rels/workbook.xml.rels" {
				entry, closeTag = `<Relationship Id="rId900" Target="sharedStrings.xml" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/sharedStrings"/>`, "</Relationships>"
			}
			_, err := io.WriteString(dst, strings.Replace(original.String(), closeTag, entry+closeTag, 1))
			require.NoError(t, err)
		default:
			copyWorkbookPart(t, dst, part)
		}
	}, func(archive *zip.Writer) {
		dst, err := archive.Create("xl/sharedStrings.xml")
		require.NoError(t, err)
		_, err = fmt.Fprintf(dst, `<?xml version="1.0" encoding="UTF-8"?><sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" count="%d" uniqueCount="%d">`,
			len(header)+_measureWorkbookRows*4, len(fixedStrings)+_measureWorkbookRows)
		require.NoError(t, err)
		for _, text := range fixedStrings {
			_, err := fmt.Fprintf(dst, "<si><t>%s</t></si>", text)
			require.NoError(t, err)
		}
		for i := range _measureWorkbookRows {
			_, err := fmt.Fprintf(dst, "<si><t>%s</t></si>", measuredWorkbookArticle(i))
			require.NoError(t, err)
		}
		_, err = io.WriteString(dst, "</sst>")
		require.NoError(t, err)
	})
}

// Keep the workbook and ZIP reader out of the measured operation's scope.
func uploadMeasuredWorkbook(t *testing.T, f *registerImportFixture) (id.ID, int, map[string]uint64) {
	t.Helper()
	data := measuredWorkbook(t)
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	sizes := map[string]uint64{}
	for _, entry := range archive.File {
		sizes[entry.Name] = entry.UncompressedSize64
	}
	for _, part := range []string{_firstSheetPart, "xl/sharedStrings.xml"} {
		require.Greater(t, sizes[part], uint64(importing.MaxUnzipXMLBytes))
	}
	return f.upload("sub_offer", "memory.xlsx", data), len(data), sizes
}

// Run preview and worker in separate go test processes so the RSS peak
// from one operation cannot contribute to the other.
func TestMeasureRegisterImportWorkbookRSS(t *testing.T) {
	for _, name := range []string{"preview", "worker"} {
		t.Run(name, func(t *testing.T) {
			f := newRegisterImportFixture(t)
			uid, size, sizes := uploadMeasuredWorkbook(t, f)
			if name == "worker" {
				f.call(f.ctx, "POST", importPath(uid)+"/start", offerMapping(), 202)
			}
			runtime.GC()
			before := importPeakRSS(t)
			start := time.Now()
			switch name {
			case "preview":
				response := f.call(f.ctx, "POST", importPath(uid)+"/preview", nil, 200)
				var result registerimport.Preview
				require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
				require.Len(t, result.Rows, 10)
				for i, row := range result.Rows {
					require.Equal(t, measuredWorkbookArticle(i), row[1])
				}
			case "worker":
				job := f.run(uid, registerimport.Completed)
				require.EqualValues(t, _measureWorkbookRows, job.Result.Written)
			}
			elapsed := time.Since(start)
			peak := importPeakRSS(t)
			t.Logf("xlsx operation=%s compressed=%d worksheet=%d shared_strings=%d elapsed=%s peak_before=%.1f MiB peak_after=%.1f MiB",
				name, size, sizes[_firstSheetPart], sizes["xl/sharedStrings.xml"], elapsed, before, peak)
			if name == "worker" {
				require.EqualValues(t, _measureWorkbookRows, f.offerCount())
				require.EqualValues(t, _measureWorkbookRows, f.offerAt(measuredWorkbookArticle(_measureWorkbookRows-1)).Price)
			}
		})
	}
}
