// Package analytics validates item characteristics and series/batches across
// all trade documents, enforces serial-number uniqueness (quantity = 1 and at
// most one physical unit in stock + workshop WIP), guards functional option
// enable/disable transitions against races with document posting, and maintains
// the origin_document link on item_series.
package analytics

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item_characteristic"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item_series"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Domain business rule codes for characteristics and series.
const (
	CodeCharacteristicRequired = "TRADE_CHARACTERISTIC_REQUIRED"
	CodeCharacteristicMismatch = "TRADE_CHARACTERISTIC_MISMATCH"
	CodeCharacteristicNotUsed  = "TRADE_CHARACTERISTIC_NOT_USED"
	CodeCharacteristicsDisabled = "ITEM_CHARACTERISTICS_DISABLED"
	CodeCharacteristicsInUse   = "ITEM_CHARACTERISTICS_IN_USE"

	CodeSeriesRequired       = "TRADE_SERIES_REQUIRED"
	CodeSeriesMismatch       = "TRADE_SERIES_MISMATCH"
	CodeSeriesNotUsed        = "TRADE_SERIES_NOT_USED"
	CodeSeriesDisabled       = "ITEM_SERIES_DISABLED"
	CodeSeriesInUse          = "ITEM_SERIES_IN_USE"
	CodeSerialQuantity       = "TRADE_SERIAL_QUANTITY_ONE"
	CodeSerialDuplicate      = "TRADE_SERIAL_DUPLICATE"
	CodeSerialAlreadyInStock = "TRADE_SERIAL_ALREADY_IN_STOCK"
)

const _maxNamed = 5

// Line points to one goods line of a document whose characteristic and series
// must be validated against the item's tracking settings and enabled options.
type Line struct {
	LineNo         int
	ItemID         id.ID
	ItemKind       item.Kind // empty means goods (stock-only documents)
	Quantity       types.Quantity
	Characteristic **id.ID // nil if the document line has no characteristic field
	Series         **id.ID // nil if the document line has no series field
	// RequireSeries overrides the default requirement for this line: true on
	// physical stock movements (or customer_order lines with Reserve > 0), false
	// on orders where the batch is chosen later at receipt/issue.
	RequireSeries bool
	// CheckSerialQty enforces Quantity == 1 (1.0000) when the item uses unique
	// serial numbers and Series is set. False for stock_count (where actual can be 0 or 1).
	CheckSerialQty bool
	// AllowZeroOrOneSerial permits 0 or 1 quantity (e.g. stock_count actual).
	AllowZeroOrOneSerial bool
}

// Document exposes lines that carry item characteristics and/or series.
type Document interface {
	GetID() id.ID
	AnalyticsLines() []Line
}

// Characteristic is stored characteristic metadata locked FOR SHARE during save/post.
type Characteristic struct {
	OwnerID      id.ID
	Name         string
	DeletionMark bool
}

// Series is stored series metadata locked FOR SHARE during save/post.
type Series struct {
	OwnerID          id.ID
	CharacteristicID *id.ID
	Name             string
	DeletionMark     bool
}

// Reader loads and locks characteristics, series and serial balances.
type Reader interface {
	Characteristics(ctx context.Context, ids []id.ID) (map[id.ID]Characteristic, error)
	Series(ctx context.Context, ids []id.ID) (map[id.ID]Series, error)
	// SerialHoldings returns total quantity (stock + work_in_progress) across
	// all organizations, warehouses, orders and work orders for each series ID
	// belonging to an item with serial_numbers = TRUE.
	SerialHoldings(ctx context.Context, seriesIDs []id.ID) (map[id.ID]SerialHolding, error)
}

// SerialHolding describes the current tenant-wide quantity of one serial number.
type SerialHolding struct {
	SeriesName string
	ItemName   string
	Total      types.Quantity
}

// StoredSet reads the characteristic and series IDs previously saved on a document
// so already-referenced deletion-marked values remain valid on re-save, and
// invisible fields are cleanly cleared when the line's item changed while the
// option was disabled.
type StoredSet struct {
	Characteristics map[id.ID]bool
	Series          map[id.ID]bool
}

// Stored loads StoredSet for a document ID.
type Stored func(ctx context.Context, documentID id.ID) (StoredSet, error)

// Enabled reports whether a functional option is enabled in the current transaction
// (backed by registry.HoldOption to serialize against disabling).
type Enabled func(context.Context) (bool, error)

// Save validates and normalizes characteristics and series on document create/update.
func Save(
	ctx context.Context,
	items item.Reader,
	reader Reader,
	stored Stored,
	charEnabled Enabled,
	seriesEnabled Enabled,
	doc Document,
) error {
	return checkDocument(ctx, items, reader, stored, charEnabled, seriesEnabled, doc, true)
}

// Check validates characteristics and series on document post (before movements).
func Check(
	ctx context.Context,
	items item.Reader,
	reader Reader,
	charEnabled Enabled,
	seriesEnabled Enabled,
	doc Document,
) error {
	return checkDocument(ctx, items, reader, nil, charEnabled, seriesEnabled, doc, false)
}

func checkDocument(
	ctx context.Context,
	items item.Reader,
	reader Reader,
	storedFn Stored,
	charEnabled Enabled,
	seriesEnabled Enabled,
	doc Document,
	saving bool,
) error {
	lines := doc.AnalyticsLines()
	if len(lines) == 0 {
		return nil
	}
	itemIDs := make([]id.ID, 0, len(lines))
	charIDs := make([]id.ID, 0, len(lines))
	seriesIDs := make([]id.ID, 0, len(lines))
	for _, l := range lines {
		if !id.IsNil(l.ItemID) {
			itemIDs = append(itemIDs, l.ItemID)
		}
		if l.Characteristic != nil && *l.Characteristic != nil {
			if id.IsNil(**l.Characteristic) {
				*l.Characteristic = nil
			} else {
				charIDs = append(charIDs, **l.Characteristic)
			}
		}
		if l.Series != nil && *l.Series != nil {
			if id.IsNil(**l.Series) {
				*l.Series = nil
			} else {
				seriesIDs = append(seriesIDs, **l.Series)
			}
		}
	}

	itemMap, err := items.Items(ctx, uniqueIDs(itemIDs))
	if err != nil {
		return err
	}
	charOn, err := charEnabled(ctx)
	if err != nil {
		return err
	}
	seriesOn, err := seriesEnabled(ctx)
	if err != nil {
		return err
	}

	var charMap map[id.ID]Characteristic
	if len(charIDs) > 0 {
		if charMap, err = reader.Characteristics(ctx, uniqueIDs(charIDs)); err != nil {
			return err
		}
	}
	var seriesMap map[id.ID]Series
	if len(seriesIDs) > 0 {
		if seriesMap, err = reader.Series(ctx, uniqueIDs(seriesIDs)); err != nil {
			return err
		}
	}

	var prev *StoredSet
	loadPrev := func() (StoredSet, error) {
		if prev != nil {
			return *prev, nil
		}
		if storedFn == nil {
			empty := StoredSet{}
			prev = &empty
			return empty, nil
		}
		s, err := storedFn(ctx, doc.GetID())
		if err != nil {
			return StoredSet{}, err
		}
		prev = &s
		return s, nil
	}

	seenSerials := make(map[id.ID]int)
	for _, l := range lines {
		info, ok := itemMap[l.ItemID]
		if !ok {
			continue
		}
		isGoods := info.Kind == item.Goods && (l.ItemKind == "" || l.ItemKind == item.Goods)

		// 1. Validate / normalize characteristic.
		if l.Characteristic != nil {
			chPtr := *l.Characteristic
			if !charOn {
				// Option is OFF: user cannot see or edit characteristic.
				// If the item changed (foreign or non-goods), clear the stale invisible value on save.
				if chPtr != nil {
					ch, exists := charMap[*chPtr]
					if !exists || !isGoods || ch.OwnerID != l.ItemID {
						if saving {
							*l.Characteristic = nil
						} else {
							return apperror.NewBusinessRule(CodeCharacteristicMismatch,
								fmt.Sprintf("Строка %d: характеристика не относится к выбранной номенклатуре", l.LineNo))
						}
					}
				}
			} else {
				switch {
				case !isGoods || !info.UseCharacteristics:
					if chPtr != nil {
						return apperror.NewBusinessRule(CodeCharacteristicNotUsed,
							fmt.Sprintf("Строка %d: для этой номенклатуры учёт по характеристикам не ведётся", l.LineNo)).WithDetail("field", "characteristicId")
					}
				case chPtr == nil:
					return apperror.NewBusinessRule(CodeCharacteristicRequired,
						fmt.Sprintf("Строка %d: укажите характеристику номенклатуры", l.LineNo)).WithDetail("field", "characteristicId")
				default:
					ch, exists := charMap[*chPtr]
					if !exists {
						return apperror.NewValidation(fmt.Sprintf("Строка %d: характеристика не найдена", l.LineNo)).WithDetail("field", "characteristicId")
					}
					if ch.OwnerID != l.ItemID {
						return apperror.NewBusinessRule(CodeCharacteristicMismatch,
							fmt.Sprintf("Строка %d: характеристика «%s» относится к другой номенклатуре", l.LineNo, ch.Name)).WithDetail("field", "characteristicId")
					}
					if saving && ch.DeletionMark {
						s, err := loadPrev()
						if err != nil {
							return err
						}
						if !s.Characteristics[*chPtr] {
							return apperror.NewValidation(fmt.Sprintf("Строка %d: характеристика «%s» помечена на удаление", l.LineNo, ch.Name)).WithDetail("field", "characteristicId")
						}
					}
				}
			}
		}

		// 2. Validate / normalize series.
		if l.Series != nil {
			srPtr := *l.Series
			var effectiveChar *id.ID
			if l.Characteristic != nil {
				effectiveChar = *l.Characteristic
			}
			if !seriesOn {
				if srPtr != nil {
					sr, exists := seriesMap[*srPtr]
					if !exists || !isGoods || sr.OwnerID != l.ItemID || (charOn && !sameIDPtr(sr.CharacteristicID, effectiveChar)) {
						if saving {
							*l.Series = nil
						} else {
							return apperror.NewBusinessRule(CodeSeriesMismatch,
								fmt.Sprintf("Строка %d: серия не относится к выбранной номенклатуре или характеристике", l.LineNo))
						}
					}
				}
			} else {
				switch {
				case !isGoods || !info.UseSeries:
					if srPtr != nil {
						return apperror.NewBusinessRule(CodeSeriesNotUsed,
							fmt.Sprintf("Строка %d: для этой номенклатуры учёт по сериям и партиям не ведётся", l.LineNo)).WithDetail("field", "seriesId")
					}
				case srPtr == nil:
					if l.RequireSeries {
						return apperror.NewBusinessRule(CodeSeriesRequired,
							fmt.Sprintf("Строка %d: укажите серию (партию) номенклатуры", l.LineNo)).WithDetail("field", "seriesId")
					}
				default:
					sr, exists := seriesMap[*srPtr]
					if !exists {
						return apperror.NewValidation(fmt.Sprintf("Строка %d: серия (партия) не найдена", l.LineNo)).WithDetail("field", "seriesId")
					}
					if sr.OwnerID != l.ItemID {
						return apperror.NewBusinessRule(CodeSeriesMismatch,
							fmt.Sprintf("Строка %d: серия «%s» относится к другой номенклатуре", l.LineNo, sr.Name)).WithDetail("field", "seriesId")
					}
					if charOn && info.UseCharacteristics {
						if !sameIDPtr(sr.CharacteristicID, effectiveChar) {
							return apperror.NewBusinessRule(CodeSeriesMismatch,
								fmt.Sprintf("Строка %d: серия «%s» не соответствует выбранной характеристике", l.LineNo, sr.Name)).WithDetail("field", "seriesId")
						}
					} else if !charOn && effectiveChar != nil && sr.CharacteristicID != nil && *effectiveChar != *sr.CharacteristicID {
						return apperror.NewBusinessRule(CodeSeriesMismatch,
							fmt.Sprintf("Строка %d: серия «%s» не соответствует характеристике строки", l.LineNo, sr.Name)).WithDetail("field", "seriesId")
					}
					if saving && sr.DeletionMark {
						s, err := loadPrev()
						if err != nil {
							return err
						}
						if !s.Series[*srPtr] {
							return apperror.NewValidation(fmt.Sprintf("Строка %d: серия «%s» помечена на удаление", l.LineNo, sr.Name)).WithDetail("field", "seriesId")
						}
					}
					if info.SerialNumbers {
						if l.CheckSerialQty && l.Quantity != types.Quantity(types.QuantityScale) {
							return apperror.NewBusinessRule(CodeSerialQuantity,
								fmt.Sprintf("Строка %d: для уникального серийного номера «%s» количество должно быть равно 1", l.LineNo, sr.Name)).WithDetail("field", "quantity")
						}
						if l.AllowZeroOrOneSerial && l.Quantity != 0 && l.Quantity != types.Quantity(types.QuantityScale) {
							return apperror.NewBusinessRule(CodeSerialQuantity,
								fmt.Sprintf("Строка %d: для уникального серийного номера «%s» фактическое количество может быть только 0 или 1", l.LineNo, sr.Name)).WithDetail("field", "actual")
						}
						if first, dup := seenSerials[*srPtr]; dup {
							return apperror.NewBusinessRule(CodeSerialDuplicate,
								fmt.Sprintf("Строка %d: серийный номер «%s» уже указан в строке %d", l.LineNo, sr.Name, first)).WithDetail("field", "seriesId")
						}
						seenSerials[*srPtr] = l.LineNo
					}
				}
			}
		}
	}
	return nil
}

// BalanceRow is the minimal projection of a register balance row needed by
// option-enabled and serial-uniqueness controls.
type BalanceRow struct {
	CharacteristicID id.ID
	SeriesID         id.ID
	Quantity         types.Quantity
}

// CheckBalances enforces two posting invariants across stock/bin_stock/WIP/orders:
//  1. A disabled option cannot leave non-zero balances with its dimension populated
//     (holds the option read lock via enabled() until tx commit, preventing races
//     with OptionCanDisable).
//  2. For unique serial numbers, total physical quantity across all warehouses,
//     reserves and workshop WIP cannot exceed 1.
func CheckBalances(
	ctx context.Context,
	charEnabled Enabled,
	seriesEnabled Enabled,
	reader Reader,
	rows []BalanceRow,
	checkSerials bool,
) error {
	hasChar := false
	hasSeries := false
	var positiveSeries []id.ID
	for _, r := range rows {
		if r.Quantity.IsZero() {
			continue
		}
		if !id.IsNil(r.CharacteristicID) {
			hasChar = true
		}
		if !id.IsNil(r.SeriesID) {
			hasSeries = true
			if r.Quantity.IsPositive() {
				positiveSeries = append(positiveSeries, r.SeriesID)
			}
		}
	}
	if hasChar && charEnabled != nil {
		on, err := charEnabled(ctx)
		if err != nil {
			return err
		}
		if !on {
			return apperror.NewBusinessRule(CodeCharacteristicsDisabled,
				"Учёт по характеристикам выключен. Включите опцию в настройках, чтобы проводить документы с характеристиками")
		}
	}
	if hasSeries && seriesEnabled != nil {
		on, err := seriesEnabled(ctx)
		if err != nil {
			return err
		}
		if !on {
			return apperror.NewBusinessRule(CodeSeriesDisabled,
				"Учёт по сериям и партиям выключен. Включите опцию в настройках, чтобы проводить документы с сериями")
		}
	}
	if checkSerials && len(positiveSeries) > 0 && reader != nil {
		holdings, err := reader.SerialHoldings(ctx, uniqueIDs(positiveSeries))
		if err != nil {
			return err
		}
		for _, sid := range uniqueIDs(positiveSeries) {
			h, ok := holdings[sid]
			if !ok {
				continue
			}
			if h.Total > types.Quantity(types.QuantityScale) {
				return apperror.NewBusinessRule(CodeSerialAlreadyInStock,
					fmt.Sprintf("Серийный номер «%s» (%s) уже числится в остатках или в цехе — одна физическая единица не может находиться в двух местах одновременно", h.SeriesName, h.ItemName))
			}
		}
	}
	return nil
}

// OccupiedItem names an item holding non-zero balances under characteristics or series.
type OccupiedItem struct {
	ItemName string
	Reason   string // e.g. "склад", "цех", "заказы"
}

// Occupied reads items currently holding non-zero balances for an option, up to limit.
type Occupied func(ctx context.Context, limit int) ([]OccupiedItem, error)

// CanDisableCharacteristics blocks disabling item_characteristics while any
// stock, bin, workshop WIP or customer/supplier order holds a characteristic balance.
func CanDisableCharacteristics(occupied Occupied) func(context.Context) error {
	return func(ctx context.Context) error {
		items, err := occupied(ctx, _maxNamed+1)
		if err != nil || len(items) == 0 {
			return err
		}
		return apperror.NewBusinessRule(CodeCharacteristicsInUse, formatBlocked(
			"Характеристики номенклатуры нельзя выключить, пока есть остатки на складах, в цехе или открытые заказы с характеристиками",
			items,
			"Спишите или отгрузите остатки и закройте заказы по характеристикам перед выключением опции",
		))
	}
}

// CanDisableSeries blocks disabling item_series while any stock, bin or
// workshop WIP holds a series/batch balance.
func CanDisableSeries(occupied Occupied) func(context.Context) error {
	return func(ctx context.Context) error {
		items, err := occupied(ctx, _maxNamed+1)
		if err != nil || len(items) == 0 {
			return err
		}
		return apperror.NewBusinessRule(CodeSeriesInUse, formatBlocked(
			"Серии и партии номенклатуры нельзя выключить, пока на складах, в резервах или в цехе есть остатки по сериям",
			items,
			"Спишите, отгрузите или верните из цеха остатки по сериям перед выключением опции",
		))
	}
}

func formatBlocked(head string, items []OccupiedItem, hint string) string {
	more := ""
	if len(items) > _maxNamed {
		items, more = items[:_maxNamed], " и другие"
	}
	parts := make([]string, len(items))
	for i, it := range items {
		if it.Reason != "" {
			parts[i] = fmt.Sprintf("«%s» (%s)", it.ItemName, it.Reason)
		} else {
			parts[i] = fmt.Sprintf("«%s»", it.ItemName)
		}
	}
	return fmt.Sprintf("%s. Позиции: %s%s. %s", head, strings.Join(parts, ", "), more, hint)
}

// OriginUpdater maintains cat_item_series.origin_document on receipt/surplus
// posting and unposting.
type OriginUpdater interface {
	SyncOrigin(ctx context.Context, seriesIDs []id.ID) error
}

// SyncOrigins updates origin_document for every non-nil series referenced by a
// receipt or surplus document.
func SyncOrigins(ctx context.Context, updater OriginUpdater, seriesIDs []id.ID) error {
	if updater == nil || len(seriesIDs) == 0 {
		return nil
	}
	return updater.SyncOrigin(ctx, uniqueIDs(seriesIDs))
}

// RefOf returns id.Nil() when ptr is nil, otherwise *ptr.
func RefOf(ptr *id.ID) id.ID {
	if ptr == nil {
		return id.Nil()
	}
	return *ptr
}

// PtrOf returns nil when val is id.Nil(), otherwise a copy pointer to val.
func PtrOf(val id.ID) *id.ID {
	if id.IsNil(val) {
		return nil
	}
	v := val
	return &v
}

// CopyPtr returns a defensive copy of a nullable ID pointer.
func CopyPtr(ptr *id.ID) *id.ID {
	if ptr == nil || id.IsNil(*ptr) {
		return nil
	}
	v := *ptr
	return &v
}

// TypedRefFor builds the typed reference for origin_document.
func TypedRefFor(docType string, docID id.ID) entity.TypedRef {
	return entity.NewTypedRef(docType, docID)
}

func sameIDPtr(a, b *id.ID) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func uniqueIDs(in []id.ID) []id.ID {
	if len(in) <= 1 {
		return in
	}
	out := slices.Clone(in)
	slices.SortFunc(out, func(a, b id.ID) int { return strings.Compare(a.String(), b.String()) })
	return slices.Compact(out)
}

// Keep unused imports guard satisfied.
var _ = item_characteristic.Option
var _ = item_series.Option
