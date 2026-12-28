// Package packaging is how a line of a document counts goods in packages. The
// line's quantity is always in the item's unit, and the registers, the cost and
// the prices know nothing else. Beside it the line keeps what the user entered:
// the package, how many of them, and how many units one held at that time.
package packaging

import (
	"context"
	"fmt"

	"github.com/shopspring/decimal"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// CodeMismatch refuses a quantity that is not what the packages hold.
const CodeMismatch = "TRADE_PACKAGE_MISMATCH"

// Line is the fields of a document's line Fill completes.
type Line struct {
	LineID, ItemID id.ID
	PackageID      **id.ID
	Packages       *types.Quantity
	Ratio          *types.Quantity
	Quantity       *types.Quantity
}

// Document is a document whose lines may count goods in packages.
type Document interface {
	GetID() id.ID
	PackedLines() []Line
}

// Package is a package as it is stored.
type Package struct {
	ItemID       id.ID
	Name         string
	Ratio        types.Quantity
	DeletionMark bool
}

// Reader reads packages and keeps them as they are until the transaction ends.
type Reader interface {
	Packages(ctx context.Context, ids []id.ID) (map[id.ID]Package, error)
}

// Snapshot is the package a stored line was entered with.
type Snapshot struct {
	ItemID, PackageID id.ID
	Ratio             types.Quantity
}

// Stored returns the snapshots of a document's stored lines by line.
type Stored func(ctx context.Context, document id.ID) (map[id.ID]Snapshot, error)

// Fill completes the packages of a document before it is written. A line that
// keeps its item and package keeps its ratio, so a new ratio in the catalog
// changes no old document; any other line takes the catalog's. Of the quantity
// and the number of packages an empty one follows from the other. When both are
// given they must agree: after the ratio has changed the document is refused
// rather than silently recounted.
func Fill(ctx context.Context, reader Reader, stored Stored, doc Document) error {
	lines := doc.PackedLines()
	var ids []id.ID
	for _, line := range lines {
		if *line.PackageID != nil && id.IsNil(**line.PackageID) {
			*line.PackageID = nil
		}
		if *line.PackageID == nil {
			*line.Packages, *line.Ratio = 0, 0
			continue
		}
		ids = append(ids, **line.PackageID)
	}
	if len(ids) == 0 {
		return nil
	}
	former, err := stored(ctx, doc.GetID())
	if err != nil {
		return err
	}
	found, err := reader.Packages(ctx, ids)
	if err != nil {
		return err
	}
	for i, line := range lines {
		if *line.PackageID == nil {
			continue
		}
		if was := former[line.LineID]; was.ItemID == line.ItemID && was.PackageID == **line.PackageID {
			*line.Ratio = was.Ratio
		} else {
			pack, ok := found[**line.PackageID]
			switch {
			case !ok || pack.ItemID != line.ItemID:
				return refuse(i, "packageId", "выберите упаковку этой номенклатуры")
			case pack.DeletionMark:
				return refuse(i, "packageId", fmt.Sprintf("упаковка «%s» помечена на удаление", pack.Name))
			}
			*line.Ratio = pack.Ratio
		}
		if err := count(i, line); err != nil {
			return err
		}
	}
	return nil
}

func count(i int, line Line) error {
	quantity, packages, ratio := *line.Quantity, *line.Packages, *line.Ratio
	if packages.IsNegative() {
		return refuse(i, "packages", "число упаковок не может быть отрицательным")
	}
	if quantity.IsNegative() || quantity.IsZero() && packages.IsZero() {
		return refuse(i, "quantity", "количество должно быть больше нуля")
	}
	units, err := Units(packages, ratio)
	if err != nil {
		return refuse(i, "packages", "количество превышает допустимое значение")
	}
	packed, err := Packed(quantity, ratio)
	if err != nil {
		return refuse(i, "quantity", "количество превышает допустимое значение")
	}
	switch {
	case quantity.IsZero():
		quantity = units
	case packages.IsZero():
		packages = packed
	case quantity != units && packages != packed:
		return apperror.NewBusinessRule(CodeMismatch, fmt.Sprintf(
			"Строка %d: количество не сходится с числом упаковок. Возможно, изменилось содержимое упаковки. Исправьте количество или число упаковок", i+1)).
			WithDetail("field", "goods.quantity")
	}
	if !quantity.IsPositive() || !packages.IsPositive() {
		return refuse(i, "packages", "количество слишком мало для этой упаковки. Уберите упаковку")
	}
	*line.Quantity, *line.Packages = quantity, packages
	return nil
}

// Units is how many of the item's units the packages hold.
func Units(packages, ratio types.Quantity) (types.Quantity, error) {
	return rounded(scaled(packages).Mul(scaled(ratio)).DivRound(decimal.NewFromInt(types.QuantityScale), 0))
}

// Packed is how many packages the units fill.
func Packed(units, ratio types.Quantity) (types.Quantity, error) {
	return rounded(scaled(units).Mul(decimal.NewFromInt(types.QuantityScale)).DivRound(scaled(ratio), 0))
}

func scaled(q types.Quantity) decimal.Decimal { return decimal.NewFromInt(q.Int64Scaled()) }

func rounded(value decimal.Decimal) (types.Quantity, error) {
	result := value.BigInt()
	if !result.IsInt64() {
		return 0, fmt.Errorf("quantity outside int64 range")
	}
	return types.Quantity(result.Int64()), nil
}

func refuse(i int, field, reason string) error {
	return apperror.NewValidation(fmt.Sprintf("Строка %d: %s", i+1, reason)).WithDetail("field", "goods."+field)
}
