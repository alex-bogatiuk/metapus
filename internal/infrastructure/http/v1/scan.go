package v1

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
)

const (
	scanPath = "/scan"
	// maxScanCode is longer than any linear barcode.
	maxScanCode = 200
)

// ScanMatch is an item a scanned code may mean. Quantity is what one scan
// adds, 1 when zero. Note tells matches of one item apart. Cells fill other
// columns of the line, where the table part has them.
type ScanMatch struct {
	ItemID   id.ID
	Quantity types.Quantity
	Note     string
	Cells    []ScanCell
}

// ScanCell is a value for the column of a line with the JSON name Column: an
// ID with its presentation in Name, or a decimal in text.
type ScanCell = dto.ScanCell

// ScanFunc finds the items a scanned code may mean, best first.
type ScanFunc func(ctx context.Context, code string) ([]ScanMatch, error)

// Scan lets the table parts that pick from the catalog find its items by a
// scanned code. Without it they search the list by code, article and name.
// find returns every item the code may mean, and the user chooses. The platform
// leaves out the items the user may not read and those marked for deletion;
// find itself checks the rights to whatever else it reads.
func (r *AutoCatalog[T, PT]) Scan(find ScanFunc) *AutoCatalog[T, PT] {
	r.scan = find
	return r
}

func (r *AutoCatalog[T, PT]) scans() bool { return r.scan != nil }

// scanner is a catalog handler that may serve scans.
type scanner interface{ scanHandler() gin.HandlerFunc }

func (h importCatalogHandler[PT, C, U]) scanHandler() gin.HandlerFunc { return h.scan }

func mountScan(group *gin.RouterGroup, handler any, permission string) {
	if s, ok := handler.(scanner); ok && s.scanHandler() != nil {
		group.GET(scanPath, middleware.RequirePermission(permission+":read"), s.scanHandler())
	}
}

func newScanHandler(key string, find ScanFunc) gin.HandlerFunc {
	if find == nil {
		return nil
	}
	return func(c *gin.Context) {
		items, err := scan(c.Request.Context(), key, find, c.Query("code"))
		if err != nil {
			_ = c.Error(err)
			c.Abort()
			return
		}
		c.JSON(http.StatusOK, dto.ScanResponse{Items: items})
	}
}

func scan(ctx context.Context, key string, find ScanFunc, code string) ([]dto.ScanItem, error) {
	code = strings.TrimSpace(code)
	if code == "" || len(code) > maxScanCode {
		return nil, apperror.NewValidation("Некорректный код").WithDetail("field", "code")
	}
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return nil, apperror.NewInternal(fmt.Errorf("scan: no read access in the request"))
	}
	matches, err := find(ctx, code)
	if err != nil {
		return nil, err
	}
	ids := make([]id.ID, len(matches))
	for i, match := range matches {
		ids[i] = match.ItemID
	}
	rows, err := reads.ReadIDs(ctx, key, ids)
	if err != nil {
		return nil, err
	}
	readable := make(map[id.ID]readaccess.Projection, len(rows))
	for _, row := range rows {
		readable[row.ID] = row
	}
	items := make([]dto.ScanItem, 0, len(matches))
	for _, match := range matches {
		row, ok := readable[match.ItemID]
		if !ok {
			continue
		}
		found := dto.ScanItem{ID: match.ItemID, Quantity: match.Quantity, Note: match.Note, Cells: append([]dto.ScanCell{}, match.Cells...)}
		found.Code, _ = row.Fields["code"].(string)
		found.Name, _ = row.Fields["name"].(string)
		if found.Quantity.IsZero() {
			found.Quantity = types.Quantity(types.QuantityScale)
		}
		items = append(items, found)
	}
	return items, nil
}
