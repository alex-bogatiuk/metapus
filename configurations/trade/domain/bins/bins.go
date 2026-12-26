// Package bins checks the storage bins documents put goods into and take them
// from: that a bin is of the document's warehouse, holds what is taken and is
// used only while the option is enabled.
package bins

import (
	"context"
	"fmt"
	"strings"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/storage_bin"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/bin_stock"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
)

const (
	// CodeShortage refuses to take more than a bin holds.
	CodeShortage = "STORAGE_BIN_SHORTAGE"
	// CodeDisabled refuses to leave goods in a bin while bins are disabled.
	CodeDisabled = "STORAGE_BINS_DISABLED"
	// CodeNotEmpty refuses to disable the bins while they hold goods.
	CodeNotEmpty = "STORAGE_BINS_NOT_EMPTY"
)

// maxNamed keeps a message readable.
const maxNamed = 5

// Place is a bin a line of a document names. Warehouse is the one the bin must
// be of; Bin points at the line's field.
type Place struct {
	LineNo    int
	Warehouse id.ID
	Bin       **id.ID
}

// Document is a document whose lines name bins.
type Document interface {
	GetID() id.ID
	BinPlaces() []Place
}

// Bin is a bin as it is stored.
type Bin struct {
	Warehouse    id.ID
	Name         string
	DeletionMark bool
}

// Reader reads bins and keeps their warehouse as it is until the
// transaction ends.
type Reader interface {
	Bins(ctx context.Context, bins []id.ID) (map[id.ID]Bin, error)
}

// Stored are the bins the stored lines of a document name.
type Stored func(ctx context.Context, document id.ID) (map[id.ID]bool, error)

// Enabled tells whether the option is enabled, until the transaction ends.
type Enabled func(ctx context.Context) (bool, error)

// Save is the check of a document before it is written. A bin is one of
// its place's warehouse and, unless the document named it before, is not marked
// for deletion. With the bins disabled the user does not see them, so
// another warehouse takes the document's former bins away, as the form does with
// the bins enabled.
func Save(ctx context.Context, reader Reader, stored Stored, enabled Enabled, doc Document) error {
	places, found, err := read(ctx, reader, doc)
	if err != nil {
		return err
	}
	var former map[id.ID]bool
	for _, place := range places {
		bin := found[**place.Bin]
		foreign := bin.Warehouse != place.Warehouse
		if !foreign && !bin.DeletionMark {
			continue
		}
		if former == nil {
			if former, err = stored(ctx, doc.GetID()); err != nil {
				return err
			}
		}
		if !former[**place.Bin] {
			if foreign {
				return foreignBin(place, bin)
			}
			return apperror.NewValidation(fmt.Sprintf("Строка %d: ячейка «%s» помечена на удаление", place.LineNo, bin.Name))
		}
		if !foreign {
			continue
		}
		on, err := enabled(ctx)
		if err != nil {
			return err
		}
		if on {
			return foreignBin(place, bin)
		}
		*place.Bin = nil
	}
	return nil
}

// Check is the check of a document before it is posted: its bins are still
// those of their warehouses.
func Check(ctx context.Context, reader Reader, doc Document) error {
	places, found, err := read(ctx, reader, doc)
	if err != nil {
		return err
	}
	for _, place := range places {
		if bin := found[**place.Bin]; bin.Warehouse != place.Warehouse {
			return foreignBin(place, bin)
		}
	}
	return nil
}

func foreignBin(place Place, bin Bin) error {
	return apperror.NewValidation(fmt.Sprintf("Строка %d: ячейка «%s» относится к другому складу. Выберите ячейку склада, указанного в документе", place.LineNo, bin.Name))
}

// read returns the places that name a bin with the bins as they are stored.
func read(ctx context.Context, reader Reader, doc Document) ([]Place, map[id.ID]Bin, error) {
	var places []Place
	var ids []id.ID
	for _, place := range doc.BinPlaces() {
		if *place.Bin == nil {
			continue
		}
		if id.IsNil(**place.Bin) {
			*place.Bin = nil
			continue
		}
		places, ids = append(places, place), append(ids, **place.Bin)
	}
	if len(places) == 0 {
		return nil, nil, nil
	}
	found, err := reader.Bins(ctx, ids)
	if err != nil {
		return nil, nil, err
	}
	for _, place := range places {
		if _, ok := found[**place.Bin]; !ok {
			return nil, nil, apperror.NewValidation(fmt.Sprintf("Строка %d: ячейка не найдена", place.LineNo))
		}
	}
	return places, found, nil
}

// Control is the control of the bin stock register (Register.Control). It
// runs once the stock register has let the posting pass, so a shortage of the
// warehouse is named once and without bins. Goods stay in a bin
// only while the bins are enabled: the check looks at what the posting leaves,
// so an old document whose goods have left the bin is still reposted.
func Control(enabled Enabled) func(context.Context, posting.Postable, []bin_stock.Movement) error {
	return func(ctx context.Context, _ posting.Postable, balances []bin_stock.Movement) error {
		var short []bin_stock.Movement
		binned := false
		for _, balance := range balances {
			binned = binned || balance.BinID != bin_stock.Outside() && !balance.Quantity.IsZero()
			if balance.Quantity.IsNegative() {
				short = append(short, balance)
			}
		}
		if binned {
			on, err := enabled(ctx)
			if err != nil {
				return err
			}
			if !on {
				return apperror.NewBusinessRule(CodeDisabled, "Складские ячейки выключены. Включите их в настройках, чтобы провести документ с ячейками")
			}
		}
		if len(short) == 0 {
			return nil
		}
		return shortage(ctx, short)
	}
}

// shortage names what is missing where. An object the user may not read is
// named by its kind.
func shortage(ctx context.Context, short []bin_stock.Movement) error {
	rest := max(0, len(short)-maxNamed)
	short = short[:len(short)-rest]
	refs := make([]entity.TypedRef, 0, 2*len(short))
	for _, balance := range short {
		refs = append(refs, entity.NewTypedRef(item.Definition.Key, balance.ItemID))
		if balance.BinID != bin_stock.Outside() {
			refs = append(refs, entity.NewTypedRef(storage_bin.Definition.Key, balance.BinID))
		}
	}
	names, err := bin_stock.Register.Present(ctx, refs)
	if err != nil {
		return err
	}
	name := func(key string, object id.ID, kind string) string {
		if named := names[entity.NewTypedRef(key, object)].Presentation; named != "" {
			return kind + " «" + named + "»"
		}
		return kind
	}
	lines := make([]string, len(short))
	for i, balance := range short {
		goods := name(item.Definition.Key, balance.ItemID, "номенклатура")
		missing := strings.TrimRight(strings.TrimRight(balance.Quantity.Neg().String(), "0"), ".")
		if balance.BinID == bin_stock.Outside() {
			lines[i] = fmt.Sprintf("вне ячеек, %s: не хватает %s, остальное лежит в ячейках", goods, missing)
			continue
		}
		lines[i] = fmt.Sprintf("%s, %s: не хватает %s", name(storage_bin.Definition.Key, balance.BinID, "ячейка"), goods, missing)
	}
	message := "Недостаточно товара: " + strings.Join(lines, "; ")
	if rest > 0 {
		message += fmt.Sprintf("; и ещё %d", rest)
	}
	return apperror.NewBusinessRule(CodeShortage, message)
}

// Occupied reads the names of the warehouses whose bins hold goods, up to limit.
type Occupied func(ctx context.Context, limit int) ([]string, error)

// CanDisable is the check before the option is disabled: goods in a bin nobody
// sees could be neither found nor sold.
func CanDisable(occupied Occupied) func(context.Context) error {
	return func(ctx context.Context) error {
		warehouses, err := occupied(ctx, maxNamed+1)
		if err != nil || len(warehouses) == 0 {
			return err
		}
		more := ""
		if len(warehouses) > maxNamed {
			warehouses, more = warehouses[:maxNamed], " и другие"
		}
		quoted := make([]string, len(warehouses))
		for i, warehouse := range warehouses {
			quoted[i] = "«" + warehouse + "»"
		}
		return apperror.NewBusinessRule(CodeNotEmpty, fmt.Sprintf(
			"Ячейки нельзя выключить, пока в них есть товар. Склады: %s%s. Уберите товар из ячеек документом «Перемещение по ячейкам»: оставьте в нём колонку «В ячейку» пустой",
			strings.Join(quoted, ", "), more))
	}
}
