package item

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Kind tells whether a position can be stocked and how it can be priced.
type Kind string

const (
	Goods   Kind = "goods"
	Service Kind = "service"
	Work    Kind = "work"
)

// Classification is the catalog data a document needs when selecting items.
type Classification struct {
	MarkingGroup, GTIN, OKEICode string
	MarkingCapacity              types.Quantity
	Kind                         Kind
	Unit                         string
	TimeNorm                     types.Quantity
	Hourly                       bool
	UseCharacteristics           bool
	UseSeries                    bool
	SerialNumbers                bool
}

// Reader looks up the positions of one document in a single batch.
type Reader interface {
	Items(ctx context.Context, ids []id.ID) (map[id.ID]Classification, error)
}

// Read resolves each item once. Folders and unknown positions do not qualify
// as goods even if the request supplies the default kind.
func Read(ctx context.Context, reader Reader, ids []id.ID) (map[id.ID]Classification, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	unique := make([]id.ID, 0, len(ids))
	seen := make(map[id.ID]bool, len(ids))
	for _, key := range ids {
		if !seen[key] {
			seen[key] = true
			unique = append(unique, key)
		}
	}
	found, err := reader.Items(ctx, unique)
	if err != nil {
		return nil, err
	}
	for i, key := range ids {
		if _, ok := found[key]; !ok {
			return nil, apperror.NewValidation(fmt.Sprintf("Строка %d: выберите позицию номенклатуры", i+1)).WithDetail("field", "itemId")
		}
	}
	return found, nil
}

// CheckPosition refuses a group of items as the owner of what only a position
// has: a package or a barcode.
func CheckPosition(ctx context.Context, reader Reader, key id.ID) error {
	found, err := reader.Items(ctx, []id.ID{key})
	if err != nil {
		return err
	}
	if _, ok := found[key]; !ok {
		return apperror.NewValidation("Выберите позицию номенклатуры, а не группу").WithDetail("field", "ownerId")
	}
	return nil
}

// CodeGoodsOnly refuses non-stock items in purchase and warehouse documents.
const CodeGoodsOnly = "TRADE_GOODS_ONLY"

// CheckGoods verifies every line before saving any document that handles
// physical stock only.
func CheckGoods(ctx context.Context, reader Reader, ids []id.ID) error {
	found, err := Read(ctx, reader, ids)
	if err != nil {
		return err
	}
	for i, key := range ids {
		if found[key].Kind != Goods {
			return apperror.NewBusinessRule(CodeGoodsOnly, fmt.Sprintf("Строка %d: выберите товар. Услуги и работы не учитываются на складе", i+1)).WithDetail("field", "goods.itemId")
		}
	}
	return nil
}

// CodeClassificationLocked prevents a change in the meaning of items already
// used in stock documents or prices.
const CodeClassificationLocked = "TRADE_ITEM_CLASSIFICATION_LOCKED"

// CodeAnalyticsPolicyLocked prevents switching characteristic or series flags
// while the item holds non-zero balances or open order commitments.
const CodeAnalyticsPolicyLocked = "TRADE_ITEM_ANALYTICS_POLICY_LOCKED"

// Writer serializes reclassification and tracking-policy edits with documents
// taking a snapshot.
type Writer interface {
	Lock(ctx context.Context, key id.ID) (Classification, error)
	Referenced(ctx context.Context, key id.ID) (bool, error)
	HasCharacteristicBalances(ctx context.Context, key id.ID) (bool, error)
	HasSeriesBalances(ctx context.Context, key id.ID) (bool, error)
}

// BeforeUpdate preserves the unit of pricing (piece vs standard hour),
// whether a document line belongs to stock, and characteristic/series policies
// while the item has active balances or open orders.
func BeforeUpdate(writer Writer) func(context.Context, *Item) error {
	return func(ctx context.Context, current *Item) error {
		stored, err := writer.Lock(ctx, current.ID)
		if err != nil {
			return err
		}
		if stored.MarkingGroup != current.MarkingGroup || stored.GTIN != current.GTIN || stored.MarkingCapacity != current.MarkingCapacity ||
			(stored.MarkingGroup != "" && (stored.Unit != current.Unit || stored.OKEICode != current.OKEICode || stored.SerialNumbers != current.SerialNumbers || stored.UseSeries != current.UseSeries || stored.UseCharacteristics != current.UseCharacteristics)) {
			used, err := writer.Referenced(ctx, current.ID)
			if err != nil {
				return err
			}
			if used {
				return apperror.NewBusinessRule(CodeClassificationLocked, "Для изменения маркировки используемого товара создайте новую карточку")
			}
		}
		if stored.Kind != current.Kind || stored.Hourly != current.Hourly {
			used, err := writer.Referenced(ctx, current.ID)
			if err != nil {
				return err
			}
			if used {
				field := "kind"
				if stored.Kind == current.Kind {
					field = "hourly"
				}
				return apperror.NewBusinessRule(CodeClassificationLocked, "Позиция уже используется в документах. Для смены вида или способа расчёта цены создайте новую позицию").WithDetail("field", field)
			}
		}
		if stored.UseCharacteristics != current.UseCharacteristics {
			busy, err := writer.HasCharacteristicBalances(ctx, current.ID)
			if err != nil {
				return err
			}
			if busy {
				return apperror.NewBusinessRule(CodeAnalyticsPolicyLocked, "Нельзя изменить учёт по характеристикам, пока по товару есть остатки на складах, в цехе или открытые заказы").WithDetail("field", "useCharacteristics")
			}
		}
		if stored.UseSeries != current.UseSeries || stored.SerialNumbers != current.SerialNumbers {
			busy, err := writer.HasSeriesBalances(ctx, current.ID)
			if err != nil {
				return err
			}
			if busy {
				field := "useSeries"
				if stored.UseSeries == current.UseSeries {
					field = "serialNumbers"
				}
				return apperror.NewBusinessRule(CodeAnalyticsPolicyLocked, "Нельзя изменить настройки учёта по сериям и серийным номерам, пока по товару есть остатки на складах или в цехе").WithDetail("field", field)
			}
		}
		return nil
	}
}
