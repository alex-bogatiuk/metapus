package importing

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
)

const (
	_testRelsNS    = "http://schemas.openxmlformats.org/package/2006/relationships"
	_officeRels    = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	_strictRels    = "http://purl.oclc.org/ooxml/officeDocument/relationships"
	_testSheetBody = `<sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>Код</t></is></c></row></sheetData>`
)

type bookPart struct{ name, body string }

// testBook is a minimal package: the validator reads the root and workbook
// relationships, the workbook, the first worksheet and the shared strings.
type testBook struct {
	officeRels, workbookNS, sheetLink, firstSheet string
	parts                                         []bookPart
}

func newTestBook(sheet string) *testBook {
	return linkedTestBook("worksheets/sheet1.xml").with("xl/worksheets/sheet1.xml", sheet)
}

func linkedTestBook(target string) *testBook {
	return &testBook{officeRels: _officeRels, workbookNS: _officeRels, sheetLink: target, firstSheet: `r:id="rId1"`}
}

func worksheet(namespace, body string) string {
	return `<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="` + namespace + `">` + body + `</worksheet>`
}

func sharedTable(items ...string) string {
	var body strings.Builder
	for _, item := range items {
		body.WriteString("<si><t>" + item + "</t></si>")
	}
	return `<sst xmlns="` + _spreadsheetNS + `">` + body.String() + `</sst>`
}

func (b *testBook) with(name, body string) *testBook {
	b.parts = append(b.parts, bookPart{name, body})
	return b
}

func (b *testBook) bytes(t *testing.T) []byte {
	t.Helper()
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	parts := append([]bookPart{
		{"_rels/.rels", `<Relationships xmlns="` + _testRelsNS + `"><Relationship Id="rId1" Type="` +
			b.officeRels + `/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		{"xl/workbook.xml", `<workbook xmlns="` + _spreadsheetNS + `" xmlns:r="` + b.workbookNS + `" xmlns:s="` + _strictRels +
			`"><sheets><sheet name="Данные" sheetId="1" ` + b.firstSheet + `/><sheet name="Прочее" sheetId="2" r:id="rId2"/></sheets></workbook>`},
		{"xl/_rels/workbook.xml.rels", `<Relationships xmlns="` + _testRelsNS + `"><Relationship Id="rId1" Type="` +
			b.officeRels + `/worksheet" Target="` + b.sheetLink + `"/><Relationship Id="rId2" Type="` +
			b.officeRels + `/worksheet" Target="worksheets/sheet2.xml"/></Relationships>`},
	}, b.parts...)
	for _, part := range parts {
		writer, err := archive.Create(part.name)
		require.NoError(t, err)
		_, err = writer.Write([]byte(part.body))
		require.NoError(t, err)
	}
	require.NoError(t, archive.Close())
	return buffer.Bytes()
}

func TestCheckWorkbook(t *testing.T) {
	const bom = "\xef\xbb\xbf"
	valid := worksheet(_spreadsheetNS, _testSheetBody)
	sharedCell := func(value string) string {
		return worksheet(_spreadsheetNS, `<sheetData><row r="1"><c r="A1" t="s">`+value+`</c></row></sheetData>`)
	}
	tests := []struct {
		name  string
		book  *testBook
		valid bool
	}{
		{"transitional", newTestBook(valid), true},
		{"byte_order_mark", newTestBook(bom + valid), true},
		{"second_byte_order_mark", newTestBook(bom + bom + valid), false},
		{"strict_namespace", newTestBook(worksheet(_strictSpreadsheetNS, _testSheetBody)), true},
		{"prefixed_root", newTestBook(`<x:worksheet xmlns:x="` + _spreadsheetNS + `"/>`), true},
		{"foreign_namespace", newTestBook(worksheet("urn:example:other", _testSheetBody)), false},
		{"no_namespace", newTestBook(`<worksheet>` + _testSheetBody + `</worksheet>`), false},
		{"foreign_root", newTestBook(`<sst xmlns="` + _spreadsheetNS + `"/>`), false},
		{"second_root", newTestBook(valid + `<worksheet xmlns="` + _spreadsheetNS + `"/>`), false},
		{"text_after_root", newTestBook(valid + "tail"), false},
		{"truncated", newTestBook(strings.TrimSuffix(valid, "</worksheet>")), false},
		{"strict_relationships", func() *testBook {
			b := newTestBook(valid)
			b.officeRels, b.workbookNS = "http://purl.oclc.org/ooxml/officeDocument/relationships", _strictRels
			return b
		}(), true},
		{"ambiguous_relationship", func() *testBook {
			b := newTestBook(valid)
			b.firstSheet = `r:id="rId1" s:id="rId1"`
			return b
		}(), false},
		{"strict_relationship_attribute", func() *testBook {
			b := newTestBook(valid)
			b.firstSheet = `s:id="rId1"`
			return b
		}(), true},
		{"missing_relationship_attribute", func() *testBook {
			b := newTestBook(valid)
			b.firstSheet = ``
			return b
		}(), false},
		{"first_sheet_elsewhere", linkedTestBook("/xl/worksheets/data.xml").with("xl/worksheets/data.xml", valid).
			// sheet1.xml exists but is not the first sheet, and is not valid XML.
			with("xl/worksheets/sheet1.xml", "<broken"), true},
		{"missing_first_sheet", linkedTestBook("worksheets/none.xml"), false},
		{"shared_string", newTestBook(sharedCell("<v>1</v>")).with("xl/sharedStrings.xml", sharedTable("a", "b")), true},
		{"shared_strings_case", newTestBook(sharedCell("<v>0</v>")).with("xl/SharedStrings.xml", sharedTable("a")), true},
		{"shared_string_bom", newTestBook(sharedCell("<v>0</v>")).with("xl/sharedStrings.xml", bom+sharedTable("a")), true},
		{"shared_string_out_of_range", newTestBook(sharedCell("<v>2</v>")).with("xl/sharedStrings.xml", sharedTable("a", "b")), false},
		{"shared_string_last_value", newTestBook(sharedCell("<v>0</v><v>2</v>")).with("xl/sharedStrings.xml", sharedTable("a", "b")), false},
		{"shared_string_nested_value", newTestBook(sharedCell(`<v>0</v><x:ext xmlns:x="urn:x"><v>2</v></x:ext>`)).
			with("xl/sharedStrings.xml", sharedTable("a", "b")), false},
		{"shared_string_value_in_formula", newTestBook(sharedCell(`<f><v>9</v></f><v>0</v>`)).
			with("xl/sharedStrings.xml", sharedTable("a")), true},
		{"shared_string_value_in_inline", newTestBook(sharedCell(`<is><v>9</v></is><v>0</v>`)).
			with("xl/sharedStrings.xml", sharedTable("a")), true},
		{"shared_string_blank", newTestBook(sharedCell("<v> </v>")).with("xl/sharedStrings.xml", sharedTable("a")), false},
		{"shared_string_negative", newTestBook(sharedCell("<v>-1</v>")).with("xl/sharedStrings.xml", sharedTable("a")), false},
		{"shared_string_text", newTestBook(sharedCell("<v>x</v>")).with("xl/sharedStrings.xml", sharedTable("a")), false},
		{"shared_strings_missing", newTestBook(sharedCell("<v>0</v>")), false},
		{"shared_strings_truncated", newTestBook(sharedCell("<v>0</v>")).with("xl/sharedStrings.xml",
			strings.TrimSuffix(sharedTable("a", "b"), "</sst>")), false},
		{"shared_strings_nested_item", newTestBook(sharedCell("<v>0</v>")).with("xl/sharedStrings.xml",
			`<sst xmlns="`+_spreadsheetNS+`"><extLst><si><t>a</t></si></extLst></sst>`), false},
		{"shared_strings_foreign_root", newTestBook(sharedCell("<v>0</v>")).with("xl/sharedStrings.xml",
			`<sst xmlns="urn:example:other"><si><t>a</t></si></sst>`), false},
		{"shared_strings_ambiguous", newTestBook(sharedCell("<v>0</v>")).with("xl/sharedStrings.xml", sharedTable("a")).
			with("xl/SHAREDSTRINGS.xml", sharedTable("b")), false},
		{"shared_strings_unused", newTestBook(valid).with("xl/sharedStrings.xml", "<broken"), true},
		{"empty_shared_value", newTestBook(sharedCell("<v></v>")), true},
		{"nested_cell", newTestBook(worksheet(_spreadsheetNS, `<sheetData><row><c t="s"><c/><v>9</v></c></row></sheetData>`)).
			with("xl/sharedStrings.xml", sharedTable("a")), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := checkWorkbook(context.Background(), tt.book.bytes(t))
			if tt.valid {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		})
	}
}

// declaredOversize claims an uncompressed size above the limit in the ZIP
// directory without writing that much data.
func declaredOversize(t *testing.T) []byte {
	t.Helper()
	data := newTestBook(worksheet(_spreadsheetNS, _testSheetBody)).bytes(t)
	source, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	for _, part := range source.File {
		require.NoError(t, archive.Copy(part))
	}
	writer, err := archive.CreateRaw(&zip.FileHeader{Name: "padding.bin", Method: zip.Store,
		CompressedSize64: 1, UncompressedSize64: _registerUnzipLimit})
	require.NoError(t, err)
	_, err = writer.Write([]byte("x"))
	require.NoError(t, err)
	require.NoError(t, archive.Close())
	return buffer.Bytes()
}

func TestWorkbookUnzipLimit(t *testing.T) {
	data := declaredOversize(t)
	require.ErrorIs(t, checkWorkbook(context.Background(), data), errUnzipLimit)

	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	_, err := OpenRegisterPreview(context.Background(), "book.xlsx", bytes.NewReader(data))
	var app *apperror.AppError
	require.ErrorAs(t, err, &app)
	require.Equal(t, apperror.CodeValidation, app.Code)
	require.ErrorIs(t, err, errUnzipLimit)
	entries, err := os.ReadDir(tmp)
	require.NoError(t, err)
	require.Empty(t, entries)
}
