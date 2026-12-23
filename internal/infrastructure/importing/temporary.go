package importing

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/application/tempfile"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/tempfile_repo"
)

// Names of the spreadsheet types for the code that reads one.
type (
	Sheet       = tempfile.Sheet
	SheetSample = tempfile.SheetSample
)

// MaxWorkbookSize is the largest XLSX file; a CSV may take tempfile.MaxSize.
const MaxWorkbookSize = 100 << 20

// OpenTemporary reads a temporary file of the current user as a spreadsheet,
// inside a transaction of the caller. source is the same file from its
// beginning: the Run.File of a background command, whose reading the platform
// counts and whose checksum it verifies before the run commits. The first pass
// over the file takes source to its end, the second one parses the rows.
func OpenTemporary(ctx context.Context, uid id.ID, source io.Reader) (tempfile.File, Sheet, error) {
	store := tempfile_repo.Store{}
	file, err := findSheet(ctx, store, uid)
	if err != nil {
		return file, nil, err
	}
	open := func() (io.Reader, error) { return tempfile.Reader(ctx, store, file), nil }
	sheet, err := openSheet(ctx, file.Name, source, open)
	return file, sheet, err
}

// SampleTemporary reads the header and up to limit first rows. It suits a
// preview: a CSV is not read further, and nothing is locked.
func SampleTemporary(ctx context.Context, uid id.ID, limit int) (SheetSample, error) {
	store := tempfile_repo.Store{}
	file, err := findSheet(ctx, store, uid)
	if err != nil {
		return SheetSample{}, err
	}
	sheet, err := openPreview(file.Name, tempfile.Reader(ctx, store, file))
	if err != nil {
		return SheetSample{}, err
	}
	defer func() { _ = sheet.Close() }()
	sample := SheetSample{Name: file.Name, Headers: sheet.Header(), Rows: make([][]string, 0, limit)}
	for len(sample.Rows) < limit {
		_, cells, err := sheet.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return SheetSample{}, err
		}
		sample.Rows = append(sample.Rows, cells)
	}
	return sample, nil
}

func findSheet(ctx context.Context, store tempfile_repo.Store, uid id.ID) (tempfile.File, error) {
	owner, err := tempfile.Owner(ctx)
	if err != nil {
		return tempfile.File{}, err
	}
	file, err := store.FindOwned(ctx, uid, owner)
	if apperror.IsNotFound(err) {
		return file, apperror.NewValidation("Файл больше недоступен. Выберите его ещё раз")
	}
	if err != nil {
		return file, fmt.Errorf("find temporary file: %w", err)
	}
	switch strings.ToLower(filepath.Ext(file.Name)) {
	case ".xlsx":
		if file.Size > MaxWorkbookSize {
			return file, apperror.NewValidation("Файл XLSX больше 100 МБ: сохраните его в CSV")
		}
	case ".csv", ".txt":
	default:
		return file, apperror.NewValidation("Загрузить можно файл XLSX, CSV или TXT")
	}
	complete, err := store.HasAllChunks(ctx, file)
	if err != nil {
		return file, fmt.Errorf("check temporary file: %w", err)
	}
	if !complete {
		return file, apperror.NewValidation("Загружены не все части файла")
	}
	return file, nil
}
