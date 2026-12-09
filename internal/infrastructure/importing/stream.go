package importing

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
	"golang.org/x/text/encoding/charmap"

	"github.com/alex-bogatiuk/metapus/internal/application/registerimport"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
)

type stream struct {
	header []string
	next   func() (int, []string, error)
	close  func() error
}

// OpenRegisterFile inspects the verified stream before opening a fresh
// stream of the immutable parts for parsing.
func OpenRegisterFile(ctx context.Context, name string, source io.Reader, reopen func() (io.Reader, error)) (registerimport.File, error) {
	if strings.EqualFold(filepath.Ext(name), ".xlsx") {
		if err := validateWorkbook(ctx, source); err != nil {
			return nil, err
		}
		source, err := reopen()
		if err != nil {
			return nil, err
		}
		return openWorkbook(source)
	}
	legacy, err := detectCSVEncoding(bufio.NewReader(source))
	if err != nil {
		return nil, err
	}
	source, err = reopen()
	if err != nil {
		return nil, err
	}
	return openDelimited(bufio.NewReader(source), legacy)
}

// OpenRegisterPreview only needs a prefix of a CSV. The worker verifies
// the checksum and discovers the full file's encoding when it executes.
func OpenRegisterPreview(_ context.Context, name string, source io.Reader) (registerimport.File, error) {
	if strings.EqualFold(filepath.Ext(name), ".xlsx") {
		data, err := io.ReadAll(source)
		if err != nil {
			return nil, err
		}
		archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err == nil {
			err = checkUnzipLimit(archive)
		}
		if err != nil {
			return nil, unreadableWorkbook(err)
		}
		return openWorkbook(bytes.NewReader(data))
	}
	reader := bufio.NewReaderSize(source, 64<<10)
	sample, err := reader.Peek(reader.Size())
	if err != nil && err != io.EOF {
		return nil, err
	}
	for i := 0; i < len(sample); {
		if !utf8.FullRune(sample[i:]) && err != io.EOF {
			sample = sample[:i]
			break
		}
		_, size := utf8.DecodeRune(sample[i:])
		i += size
	}
	return openDelimited(reader, !utf8.Valid(sample))
}

// detectCSVEncoding drains the entire stream so the caller can verify its
// checksum even if a legacy byte is found before the end.
func detectCSVEncoding(reader *bufio.Reader) (bool, error) {
	for {
		r, size, err := reader.ReadRune()
		if err == io.EOF {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if r == utf8.RuneError && size == 1 {
			_, err := io.Copy(io.Discard, reader)
			return true, err
		}
	}
}

func openDelimited(reader *bufio.Reader, legacy bool) (registerimport.File, error) {
	if bom, _ := reader.Peek(3); bytes.Equal(bom, []byte("\xef\xbb\xbf")) {
		_, _ = reader.Discard(3)
	}
	first, err := reader.ReadBytes('\n')
	if err != nil && err != io.EOF {
		return nil, err
	}
	source := io.MultiReader(bytes.NewReader(first), reader)
	if legacy {
		source = charmap.Windows1251.NewDecoder().Reader(source)
	}
	csvReader := csv.NewReader(source)
	csvReader.Comma = separator(first)
	csvReader.FieldsPerRecord = -1
	csvReader.LazyQuotes = true
	return openRows(func() (int, []string, error) {
		cells, err := csvReader.Read()
		if err != nil {
			if err == io.EOF {
				return 0, nil, err
			}
			return 0, nil, apperror.NewValidation("Файл не читается как CSV").WithCause(err)
		}
		line, _ := csvReader.FieldPos(0)
		return line, cells, nil
	}, func() error { return nil })
}

// openWorkbook gives Excelize a temporary directory of its own: Excelize
// leaves the files of large parts behind when it fails to open a book.
func openWorkbook(source io.Reader) (registerimport.File, error) {
	tmp, err := os.MkdirTemp("", "metapus-xlsx-")
	if err != nil {
		return nil, err
	}
	file, err := openWorkbookIn(source, tmp)
	if err != nil {
		_ = os.RemoveAll(tmp)
	}
	return file, err
}

func openWorkbookIn(source io.Reader, tmp string) (registerimport.File, error) {
	book, err := excelize.OpenReader(source, excelize.Options{
		UnzipSizeLimit:    _registerUnzipLimit,
		UnzipXMLSizeLimit: MaxUnzipXMLBytes,
		TmpDir:            tmp,
	})
	if err != nil {
		if book != nil {
			_ = book.Close()
		}
		return nil, unreadableWorkbook(err)
	}
	sheets := book.GetSheetList()
	if len(sheets) == 0 {
		_ = book.Close()
		return nil, apperror.NewValidation("В книге нет листов")
	}
	rows, err := book.Rows(sheets[0])
	if err != nil {
		_ = book.Close()
		return nil, apperror.NewValidation("Лист не читается").WithCause(err)
	}
	line := 0
	return openRows(func() (int, []string, error) {
		if !rows.Next() {
			if err := rows.Error(); err != nil {
				return 0, nil, apperror.NewValidation("Лист не читается").WithCause(err)
			}
			return 0, nil, io.EOF
		}
		line++
		cells, err := rows.Columns()
		if err != nil {
			return 0, nil, apperror.NewValidation("Лист не читается").WithCause(err)
		}
		return line, cells, nil
	}, func() error {
		return errors.Join(rows.Close(), book.Close(), os.RemoveAll(tmp))
	})
}

func openRows(next func() (int, []string, error), closeFile func() error) (registerimport.File, error) {
	s := &stream{next: next, close: closeFile}
	_, header, err := s.Next()
	if err == io.EOF {
		err = apperror.NewBusinessRule("EMPTY_FILE", "В файле нет строк данных")
	}
	seen := make(map[string]bool, len(header))
	for i, cell := range header {
		key := strings.ToLower(cell)
		if cell == "" || seen[key] {
			err = apperror.NewValidation(fmt.Sprintf("Пустой или повторный заголовок колонки %d", i+1))
			break
		}
		seen[key] = true
	}
	if err != nil {
		_ = s.Close()
		return nil, err
	}
	s.header = header
	return s, nil
}

func (s *stream) Header() []string { return s.header }
func (s *stream) Close() error     { return s.close() }

func (s *stream) Next() (int, []string, error) {
	for {
		line, cells, err := s.next()
		if err != nil {
			return 0, nil, err
		}
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		if isEmpty(cells) {
			continue
		}
		if s.header != nil {
			if len(cells) < len(s.header) {
				cells = append(cells, make([]string, len(s.header)-len(cells))...)
			}
			cells = cells[:len(s.header)]
		}
		return line, cells, nil
	}
}
