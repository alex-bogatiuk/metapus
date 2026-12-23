// Package importing reads the temporary files of processings as spreadsheets
// (XLSX, CSV, TXT). It is an adapter: use it in the infrastructure of a
// configuration.
package importing

import (
	"context"
	"io"

	"github.com/alex-bogatiuk/metapus/internal/application/tempfile"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	core "github.com/alex-bogatiuk/metapus/internal/infrastructure/importing"
)

type (
	// Sheet is a spreadsheet read row by row.
	Sheet = core.Sheet
	// SheetSample is the header of a spreadsheet with its first rows.
	SheetSample = core.SheetSample
)

// OpenTemporary reads a temporary file of the current user, inside a
// transaction; close the sheet when done. source is the Run.File of the
// background command that reads it.
func OpenTemporary(ctx context.Context, uid id.ID, source io.Reader) (tempfile.File, Sheet, error) {
	return core.OpenTemporary(ctx, uid, source)
}

// SampleTemporary reads the header and up to limit first rows for a preview.
func SampleTemporary(ctx context.Context, uid id.ID, limit int) (SheetSample, error) {
	return core.SampleTemporary(ctx, uid, limit)
}
