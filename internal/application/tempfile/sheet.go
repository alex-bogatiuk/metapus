package tempfile

// Sheet is a spreadsheet (XLSX, CSV) read row by row: Header is its first
// filled row, Next answers io.EOF after the last one. Every row has as many
// cells as the header, trimmed. Close it when done.
type Sheet interface {
	Header() []string
	Next() (line int, cells []string, err error)
	Close() error
}

// SheetSample is the header of a spreadsheet with its first rows.
type SheetSample struct {
	Name    string
	Headers []string
	Rows    [][]string
}
