//go:build integration

package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/application/registerimport"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/importing"
)

const _firstSheetPart = "xl/worksheets/sheet1.xml"

func workbookTemplate(t *testing.T, rows ...[]any) []byte {
	t.Helper()
	book := excelize.NewFile()
	defer func() { require.NoError(t, book.Close()) }()
	for i, row := range rows {
		cell, err := excelize.CoordinatesToCellName(1, i+1)
		require.NoError(t, err)
		require.NoError(t, book.SetSheetRow("Sheet1", cell, &row))
	}
	data, err := book.WriteToBuffer()
	require.NoError(t, err)
	return data.Bytes()
}

// rewriteWorkbook uses a ZIP writer so the directory and entry CRCs remain
// valid when a test introduces a defect in the worksheet XML itself.
func rewriteWorkbook(t *testing.T, data []byte, replace func(part *zip.File, dst io.Writer), extra func(*zip.Writer)) []byte {
	t.Helper()
	source, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	var buffer bytes.Buffer
	dst := zip.NewWriter(&buffer)
	for _, part := range source.File {
		writer, err := dst.Create(part.Name)
		require.NoError(t, err)
		replace(part, writer)
	}
	if extra != nil {
		extra(dst)
	}
	require.NoError(t, dst.Close())
	return buffer.Bytes()
}

func copyWorkbookPart(t *testing.T, dst io.Writer, part *zip.File) {
	t.Helper()
	stream, err := part.Open()
	require.NoError(t, err)
	_, err = io.Copy(dst, stream)
	require.NoError(t, err)
	require.NoError(t, stream.Close())
}

func testRegisterImportTruncatedWorkbook(t *testing.T) {
	f := newRegisterImportFixture(t)
	for _, row := range []importOffer{f.offerRecord("kept", 5), f.offerRecord("also-kept", 7)} {
		require.NoError(t, f.offer.Set(f.ctx, row))
	}
	before, err := f.offer.Records(f.ctx, nil, time.Time{}, time.Time{})
	require.NoError(t, err)
	book := excelize.NewFile()
	defer func() { require.NoError(t, book.Close()) }()
	_, err = book.NewSheet("Prices")
	require.NoError(t, err)
	require.NoError(t, book.MoveSheet("Prices", "Sheet1"))
	header := []any{"Поставщик", "Артикул", "Цена", "Валюта", "Количество", "Признак"}
	row := []any{"SUP", "kept", 299, "CUR", 4, "да"}
	require.NoError(t, book.SetSheetRow("Prices", "A1", &header))
	require.NoError(t, book.SetSheetRow("Prices", "A2", &row))
	data, err := book.WriteToBuffer()
	require.NoError(t, err)
	truncated := rewriteWorkbook(t, data.Bytes(), func(part *zip.File, dst io.Writer) {
		// Prices is first in workbook.xml and uses the second sheet part.
		if part.Name != "xl/worksheets/sheet2.xml" {
			copyWorkbookPart(t, dst, part)
			return
		}
		var xml bytes.Buffer
		copyWorkbookPart(t, &xml, part)
		end := bytes.Index(xml.Bytes(), []byte("</sheetData>"))
		require.Greater(t, end, 0)
		_, err := dst.Write(xml.Bytes()[:end])
		require.NoError(t, err)
	}, nil)
	source, err := zip.NewReader(bytes.NewReader(truncated), int64(len(truncated)))
	require.NoError(t, err)
	for _, part := range source.File {
		copyWorkbookPart(t, io.Discard, part)
	}
	uid := f.queue("sub_offer", "truncated.xlsx", truncated, replaceOptions())
	failed := f.run(uid, operation.Failed)
	require.Equal(t, apperror.CodeValidation, failed.ErrorCode)
	require.Equal(t, "Файл не читается как XLSX", failed.ErrorMessage)
	require.Empty(t, failed.Result.Data)
	after, err := f.offer.Records(f.ctx, nil, time.Time{}, time.Time{})
	require.NoError(t, err)
	require.Equal(t, before, after)
}

func testRegisterImportWorkbookUnzipLimit(t *testing.T) {
	f := newRegisterImportFixture(t)
	source := workbookTemplate(t, []any{"Поставщик", "Артикул", "Валюта"}, []any{"SUP", "kept", "CUR"})
	oversized := rewriteWorkbook(t, source, func(part *zip.File, dst io.Writer) {
		copyWorkbookPart(t, dst, part)
	}, func(archive *zip.Writer) {
		sheet, err := archive.Create("xl/worksheets/sheet9.xml")
		require.NoError(t, err)
		_, err = io.WriteString(sheet, strings.Repeat("x", importing.MaxUnzipXMLBytes+1))
		require.NoError(t, err)
		entry, err := archive.Create("padding.bin")
		require.NoError(t, err)
		block := strings.Repeat("x", 1<<20)
		for range 10 * importing.MaxUnzipBytes / len(block) {
			_, err := io.WriteString(entry, block)
			require.NoError(t, err)
		}
	})
	require.Less(t, len(oversized), importing.MaxWorkbookSize)
	file := f.upload("too-large.xlsx", oversized)
	// Excelize writes a large worksheet part to a temporary file before it
	// reaches the limit and keeps the file when it fails.
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	response := f.preview(f.ctx, "columns", registerimport.Params{Register: "sub_offer", File: file}, 400)
	require.Contains(t, response.Body.String(), "Файл не читается как XLSX")
	entries, err := os.ReadDir(tmp)
	require.NoError(t, err)
	require.Empty(t, entries)
	job := f.run(f.start("sub_offer", file, offerMapping()), operation.Failed)
	entries, err = os.ReadDir(tmp)
	require.NoError(t, err)
	require.Empty(t, entries)
	require.Equal(t, apperror.CodeValidation, job.ErrorCode)
	require.Equal(t, "Файл не читается как XLSX", job.ErrorMessage)
	require.Zero(t, f.offerCount())
}

// testRegisterImportCorruptSharedStrings writes the article cell last, so it
// gets the last shared string. A table above the streaming threshold whose
// XML breaks before that item makes Excelize return the index digits as the
// article: replace would then delete the scope and write a foreign key.
func testRegisterImportCorruptSharedStrings(t *testing.T) {
	f := newRegisterImportFixture(t)
	for _, row := range []importOffer{f.offerRecord("kept", 5), f.offerRecord("also-kept", 7)} {
		require.NoError(t, f.offer.Set(f.ctx, row))
	}
	before, err := f.offer.Records(f.ctx, nil, time.Time{}, time.Time{})
	require.NoError(t, err)
	book := excelize.NewFile()
	defer func() { require.NoError(t, book.Close()) }()
	header := []any{"Поставщик", "Артикул", "Цена", "Валюта", "Количество", "Признак"}
	require.NoError(t, book.SetSheetRow("Sheet1", "A1", &header))
	for cell, value := range map[string]any{"A2": "SUP", "C2": 299, "D2": "CUR", "E2": 4, "F2": "да"} {
		require.NoError(t, book.SetCellValue("Sheet1", cell, value))
	}
	require.NoError(t, book.SetCellValue("Sheet1", "B2", "kept"))
	data, err := book.WriteToBuffer()
	require.NoError(t, err)
	corrupt := rewriteWorkbook(t, data.Bytes(), func(part *zip.File, dst io.Writer) {
		if part.Name != "xl/sharedStrings.xml" {
			copyWorkbookPart(t, dst, part)
			return
		}
		var xml bytes.Buffer
		copyWorkbookPart(t, &xml, part)
		last := bytes.LastIndex(xml.Bytes(), []byte("<si>"))
		require.Greater(t, last, 0)
		require.Contains(t, string(xml.Bytes()[last:]), "kept")
		padding := "<!--" + strings.Repeat("x", importing.MaxUnzipXMLBytes) + "-->"
		_, err := fmt.Fprintf(dst, "%s%s<<%s", xml.Bytes()[:last], padding, xml.Bytes()[last:])
		require.NoError(t, err)
	}, nil)
	uid := f.queue("sub_offer", "shared.xlsx", corrupt, replaceOptions())
	failed := f.run(uid, operation.Failed)
	require.Equal(t, apperror.CodeValidation, failed.ErrorCode)
	require.Equal(t, "Файл не читается как XLSX", failed.ErrorMessage)
	require.Empty(t, failed.Result.Data)
	after, err := f.offer.Records(f.ctx, nil, time.Time{}, time.Time{})
	require.NoError(t, err)
	require.Equal(t, before, after)
}
