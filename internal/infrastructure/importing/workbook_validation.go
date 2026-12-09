package importing

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"

	"golang.org/x/net/html/charset"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
)

const _registerUnzipLimit = 10 * MaxUnzipBytes

// SpreadsheetML main namespaces: transitional and strict Office Open XML.
const (
	_spreadsheetNS       = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	_strictSpreadsheetNS = "http://purl.oclc.org/ooxml/spreadsheetml/main"
)

// _sharedStringsPart is the part Excelize reads shared strings from; it
// matches the name case-insensitively and ignores workbook relationships.
const _sharedStringsPart = "xl/sharedstrings.xml"

var errUnzipLimit = fmt.Errorf("workbook exceeds the %d-byte unzip limit", _registerUnzipLimit)

// validateWorkbook reads the original first worksheet to EOF with a strict
// XML decoder. Excelize's row iterator suppresses token errors and can
// otherwise expose the valid prefix of a truncated sheet as a complete file.
func validateWorkbook(ctx context.Context, source io.Reader) error {
	data, err := io.ReadAll(source)
	if err != nil {
		return err
	}
	if err := checkWorkbook(ctx, data); err != nil {
		return unreadableWorkbook(err)
	}
	return nil
}

func unreadableWorkbook(err error) error {
	return apperror.NewValidation("Файл не читается как XLSX").WithCause(err)
}

// checkUnzipLimit applies the cumulative size limit to the ZIP directory.
// Excelize checks the same sizes while extracting, but by then it may have
// written large parts to temporary files that it never removes on error.
func checkUnzipLimit(file *zip.Reader) error {
	remaining := uint64(_registerUnzipLimit)
	for _, entry := range file.File {
		if entry.UncompressedSize64 > remaining {
			return errUnzipLimit
		}
		remaining -= entry.UncompressedSize64
	}
	return nil
}

func checkWorkbook(ctx context.Context, data []byte) error {
	file, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	if err := checkUnzipLimit(file); err != nil {
		return err
	}
	parts := make(map[string]*zip.File, len(file.File))
	var sharedStrings *zip.File
	for _, entry := range file.File {
		name := strings.ReplaceAll(entry.Name, "\\", "/")
		if _, exists := parts[name]; exists {
			return fmt.Errorf("duplicate workbook part")
		}
		parts[name] = entry
		if strings.EqualFold(name, _sharedStringsPart) {
			if sharedStrings != nil {
				return fmt.Errorf("shared strings part is ambiguous")
			}
			sharedStrings = entry
		}
	}

	var root relationships
	if err := decodePart(parts["_rels/.rels"], &root); err != nil {
		return err
	}
	for _, relation := range root.Items {
		if relation.Type != "http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" &&
			relation.Type != "http://purl.oclc.org/ooxml/officeDocument/relationships/officeDocument" {
			continue
		}
		sheet, err := firstWorksheet(parts, strings.TrimPrefix(relation.Target, "/"))
		if err != nil {
			return err
		}
		maxIndex, err := checkWorksheet(ctx, sheet)
		if err != nil || maxIndex < 0 {
			return err
		}
		if sharedStrings == nil {
			return fmt.Errorf("first worksheet refers to a missing shared strings part")
		}
		count, err := checkSharedStrings(ctx, sharedStrings)
		if err != nil {
			return err
		}
		if maxIndex >= count {
			return fmt.Errorf("first worksheet refers to shared string %d of %d", maxIndex, count)
		}
		return nil
	}
	return fmt.Errorf("workbook relationship is missing")
}

type relationships struct {
	Items []struct {
		ID     string `xml:"Id,attr"`
		Type   string `xml:"Type,attr"`
		Target string `xml:"Target,attr"`
	} `xml:"Relationship"`
}

func firstWorksheet(parts map[string]*zip.File, workbook string) (*zip.File, error) {
	var book struct {
		Sheets []struct {
			ID       string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
			StrictID string `xml:"http://purl.oclc.org/ooxml/officeDocument/relationships id,attr"`
			Name     string `xml:"name,attr"`
		} `xml:"sheets>sheet"`
	}
	if err := decodePart(parts[workbook], &book); err != nil {
		return nil, err
	}
	if len(book.Sheets) == 0 {
		return nil, fmt.Errorf("workbook has no first sheet")
	}
	firstID := book.Sheets[0].ID
	if strictID := book.Sheets[0].StrictID; strictID != "" {
		if firstID != "" {
			return nil, fmt.Errorf("first worksheet relationship is ambiguous")
		}
		firstID = strictID
	}
	if firstID == "" {
		return nil, fmt.Errorf("first worksheet relationship is missing")
	}
	for _, sheet := range book.Sheets[1:] {
		if strings.EqualFold(sheet.Name, book.Sheets[0].Name) {
			return nil, fmt.Errorf("first worksheet name is ambiguous")
		}
	}
	var links relationships
	if err := decodePart(parts[path.Join(path.Dir(workbook), "_rels", path.Base(workbook)+".rels")], &links); err != nil {
		return nil, err
	}
	var first *zip.File
	for _, link := range links.Items {
		if link.ID != firstID {
			continue
		}
		target := path.Clean(link.Target)
		if !strings.HasPrefix(link.Target, "/") {
			target = path.Join(path.Dir(workbook), link.Target)
		}
		target = strings.TrimPrefix(strings.ReplaceAll(target, "\\", "/"), "/")
		if first != nil || parts[target] == nil {
			return nil, fmt.Errorf("first worksheet part is missing or ambiguous")
		}
		first = parts[target]
	}
	if first == nil {
		return nil, fmt.Errorf("first worksheet relationship is missing")
	}
	return first, nil
}

func decodePart(part *zip.File, dst any) error {
	if part == nil {
		return fmt.Errorf("workbook part is missing")
	}
	reader, err := part.Open()
	if err != nil {
		return err
	}
	defer func() { _ = reader.Close() }()
	return workbookXML(reader).Decode(dst)
}

// workbookXML skips a single UTF-8 byte order mark: encoding/xml would
// return it as character data outside the root element.
func workbookXML(source io.Reader) *xml.Decoder {
	reader := bufio.NewReader(source)
	if bom, _ := reader.Peek(3); bytes.Equal(bom, []byte("\xef\xbb\xbf")) {
		_, _ = reader.Discard(3)
	}
	decoder := xml.NewDecoder(reader)
	decoder.CharsetReader = charset.NewReaderLabel
	return decoder
}

// strictPart reads a SpreadsheetML part to EOF and returns the tokens of
// its single root element. Only whitespace may surround the root.
type strictPart struct {
	decoder *xml.Decoder
	root    string
	depth   int
	started bool
}

func (p *strictPart) next(ctx context.Context) (xml.Token, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		token, err := p.decoder.Token()
		if errors.Is(err, io.EOF) && p.started && p.depth == 0 {
			return nil, io.EOF
		}
		if err != nil {
			return nil, fmt.Errorf("read %s XML: %w", p.root, err)
		}
		switch token := token.(type) {
		case xml.StartElement:
			if p.depth == 0 {
				if p.started || !isSpreadsheetName(token.Name, p.root) {
					return nil, fmt.Errorf("unexpected %s XML root", p.root)
				}
				p.started = true
			}
			p.depth++
		case xml.EndElement:
			p.depth--
		case xml.CharData:
			if p.depth == 0 {
				if len(bytes.TrimSpace(token)) != 0 {
					return nil, fmt.Errorf("character data outside %s XML root", p.root)
				}
				continue
			}
		}
		return token, nil
	}
}

func isSpreadsheetName(name xml.Name, local string) bool {
	return name.Local == local && (name.Space == _spreadsheetNS || name.Space == _strictSpreadsheetNS)
}

func openStrictPart(part *zip.File, root string) (*strictPart, func(), error) {
	reader, err := part.Open()
	if err != nil {
		return nil, nil, err
	}
	return &strictPart{decoder: workbookXML(reader), root: root}, func() { _ = reader.Close() }, nil
}

// checkWorksheet returns the largest shared string index of the first
// worksheet, or -1. Excelize reads a missing or malformed index as its
// digits or as the first shared string instead of reporting an error.
//
// A cell's value follows Excelize's cellXMLHandler: the last v element at
// any depth inside the cell wins, while f, is and v subtrees are decoded
// whole, so a v inside them does not count.
func checkWorksheet(ctx context.Context, sheet *zip.File) (int, error) {
	part, closePart, err := openStrictPart(sheet, "worksheet")
	if err != nil {
		return -1, err
	}
	defer closePart()
	maxIndex := -1
	cellDepth, wholeDepth, valueDepth := -1, -1, -1
	var shared bool
	var value []byte
	for {
		token, err := part.next(ctx)
		if errors.Is(err, io.EOF) {
			return maxIndex, nil
		}
		if err != nil {
			return -1, err
		}
		switch token := token.(type) {
		case xml.StartElement:
			level := part.depth - 1
			switch {
			case wholeDepth >= 0:
				// Inside f, is or v: Excelize decodes the subtree as a whole.
			case token.Name.Local == "c":
				if cellDepth >= 0 {
					return -1, fmt.Errorf("nested worksheet cell")
				}
				cellDepth, shared, value = level, false, value[:0]
				// The last attribute with a matching local name wins.
				for _, attr := range token.Attr {
					if attr.Name.Local == "t" {
						shared = attr.Value == "s"
					}
				}
			case cellDepth < 0:
			case token.Name.Local == "v":
				wholeDepth, valueDepth, value = level, level, value[:0]
			case token.Name.Local == "f" || token.Name.Local == "is":
				wholeDepth = level
			}
		case xml.CharData:
			if valueDepth >= 0 && part.depth == valueDepth+1 {
				value = append(value, token...)
			}
		case xml.EndElement:
			switch part.depth {
			case wholeDepth:
				wholeDepth, valueDepth = -1, -1
			case cellDepth:
				if shared && len(value) != 0 {
					index, err := strconv.Atoi(strings.TrimSpace(string(value)))
					if err != nil || index < 0 {
						return -1, fmt.Errorf("invalid shared string index")
					}
					maxIndex = max(maxIndex, index)
				}
				cellDepth = -1
			}
		}
	}
}

// checkSharedStrings reads the shared string table to EOF and counts its
// items. Excelize counts every si element when it streams a large table
// and only the root's children otherwise, so an si anywhere else is
// rejected to keep both counts equal.
func checkSharedStrings(ctx context.Context, table *zip.File) (int, error) {
	part, closePart, err := openStrictPart(table, "sst")
	if err != nil {
		return 0, err
	}
	defer closePart()
	count := 0
	for {
		token, err := part.next(ctx)
		if errors.Is(err, io.EOF) {
			return count, nil
		}
		if err != nil {
			return 0, err
		}
		if start, ok := token.(xml.StartElement); ok && start.Name.Local == "si" {
			if part.depth != 2 {
				return 0, fmt.Errorf("shared string item outside the table root")
			}
			count++
		}
	}
}
