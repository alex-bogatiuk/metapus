// Package item_characteristic is the subordinate catalog of item
// characteristics (Характеристики номенклатуры): variants/executions of a goods
// item (tire dimension, color, size, execution) tracked independently in stock,
// reserves, orders, workshop WIP and cost calculation.
package item_characteristic

import (
	"context"
	"strings"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

// Option is the functional option key enabling item characteristics.
const Option = "item_characteristics"

// Error codes of the item characteristic catalog.
const (
	CodeOwnerLocked = "ITEM_CHARACTERISTIC_OWNER_LOCKED"
	CodeNotEnabled  = "ITEM_CHARACTERISTIC_NOT_ENABLED"
)

// Definition is shared by persistence, service, registration and wire contracts.
var Definition = entity.Definition{
	Key: "item_characteristic", Name: "ItemCharacteristic", Route: "item-characteristics", Table: "cat_item_characteristics",
	Kind: entity.CatalogKind, Owner: item.Definition.Key, Code: entity.CodeRule{Prefix: "ХР"},
}

// ItemCharacteristic is one variant/execution of its owner item.
type ItemCharacteristic struct {
	entity.Catalog
	entity.Owned
}

func (ItemCharacteristic) EntityDefinition() entity.Definition { return Definition }

func (c *ItemCharacteristic) Validate(ctx context.Context) error {
	c.Name = strings.TrimSpace(c.Name)
	if err := c.Catalog.Validate(ctx); err != nil {
		return err
	}
	if id.IsNil(c.OwnerID) {
		return apperror.NewValidation("Выберите номенклатуру").WithDetail("field", "ownerId")
	}
	return nil
}

// Writer locks a characteristic on update and checks whether it is already
// referenced in stock, orders, series, barcodes or documents.
type Writer interface {
	Lock(ctx context.Context, key id.ID) (owner id.ID, err error)
	Referenced(ctx context.Context, key id.ID) (bool, error)
}

// BeforeCreate ensures the owner is a goods item with characteristic tracking enabled.
func BeforeCreate(items item.Reader) func(context.Context, *ItemCharacteristic) error {
	return func(ctx context.Context, ch *ItemCharacteristic) error {
		return checkOwner(ctx, items, ch.OwnerID)
	}
}

// BeforeUpdate forbids moving a characteristic to another item once referenced,
// and ensures a new owner is a goods item with characteristic tracking enabled.
func BeforeUpdate(items item.Reader, writer Writer) func(context.Context, *ItemCharacteristic) error {
	return func(ctx context.Context, ch *ItemCharacteristic) error {
		storedOwner, err := writer.Lock(ctx, ch.ID)
		if err != nil {
			return err
		}
		if storedOwner == ch.OwnerID {
			return nil
		}
		used, err := writer.Referenced(ctx, ch.ID)
		if err != nil {
			return err
		}
		if used {
			return apperror.NewBusinessRule(CodeOwnerLocked, "Характеристика уже используется в документах, остатках, сериях или штрихкодах — сменить номенклатуру нельзя").WithDetail("field", "ownerId")
		}
		return checkOwner(ctx, items, ch.OwnerID)
	}
}

func checkOwner(ctx context.Context, items item.Reader, ownerID id.ID) error {
	found, err := items.Items(ctx, []id.ID{ownerID})
	if err != nil {
		return err
	}
	info, ok := found[ownerID]
	if !ok {
		return apperror.NewValidation("Выберите позицию номенклатуры, а не группу").WithDetail("field", "ownerId")
	}
	if info.Kind != item.Goods {
		return apperror.NewBusinessRule(item.CodeGoodsOnly, "Характеристики доступны только для товаров").WithDetail("field", "ownerId")
	}
	if !info.UseCharacteristics {
		return apperror.NewBusinessRule(CodeNotEnabled, "Для выбранной номенклатуры не включён учёт по характеристикам").WithDetail("field", "ownerId")
	}
	return nil
}
