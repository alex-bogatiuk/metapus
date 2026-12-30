// Package item_series is the subordinate catalog of item series, batches and
// individual serial numbers (Серии и партии номенклатуры).
//
// Each series belongs to a goods item (owner_id) and optionally to one of its
// characteristics when characteristic tracking is enabled. origin_document is
// set automatically from the earliest posted receipt or surplus document so a
// batch can always be traced back to its entry into the store.
package item_series

import (
	"context"
	"strings"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Option is the functional option key enabling series and batch tracking.
const Option = "item_series"

// Error codes of the item series catalog.
const (
	CodeOwnerLocked          = "ITEM_SERIES_OWNER_LOCKED"
	CodeNotEnabled           = "ITEM_SERIES_NOT_ENABLED"
	CodeDuplicateSerial      = "ITEM_SERIES_DUPLICATE_SERIAL"
	CodeCharacteristicNeeded = "ITEM_SERIES_CHARACTERISTIC_REQUIRED"
)

// Definition is shared by persistence, service, registration and wire contracts.
var Definition = entity.Definition{
	Key: "item_series", Name: "ItemSeries", Route: "item-series", Table: "cat_item_series",
	Kind: entity.CatalogKind, Owner: item.Definition.Key, Code: entity.CodeRule{Prefix: "СР"},
}

// ItemSeries is one batch, lot or unique serial number of its owner item.
type ItemSeries struct {
	entity.Catalog
	entity.Owned
	// BatchNumber is the supplier/manufacturer batch or lot number (№ партии).
	BatchNumber string `db:"batch_number" json:"batchNumber" meta:"label:№ партии"`
	// CharacteristicID links the series to a specific item characteristic when
	// both options are enabled and the item uses characteristics.
	CharacteristicID *id.ID `db:"characteristic_id" json:"characteristicId,omitempty" meta:"label:Характеристика,ref:item_characteristic,ownedBy:ownerId,option:item_characteristics"`
	// ProductionDate is the manufacturing date of the batch, if applicable.
	ProductionDate *types.Date `db:"production_date" json:"productionDate,omitempty" meta:"label:Дата производства"`
	// ExpiryDate is the expiration date of the batch, if applicable.
	ExpiryDate *types.Date `db:"expiry_date" json:"expiryDate,omitempty" meta:"label:Срок годности"`
	// OriginDocument is the earliest posted receipt or surplus that brought this
	// batch into stock; maintained automatically on posting/unposting.
	OriginDocument entity.TypedRef `db:"origin_document" json:"originDocument,omitempty" meta:"label:Документ поступления,refs:goods_receipt|stock_surplus,readOnly:true,copy:false"`
}

func (ItemSeries) EntityDefinition() entity.Definition { return Definition }

func (s *ItemSeries) Validate(ctx context.Context) error {
	s.Name = strings.TrimSpace(s.Name)
	s.BatchNumber = strings.TrimSpace(s.BatchNumber)
	if err := s.Catalog.Validate(ctx); err != nil {
		return err
	}
	if len([]rune(s.BatchNumber)) > 100 {
		return apperror.NewValidation("Номер партии не может быть длиннее 100 символов").WithDetail("field", "batchNumber")
	}
	if id.IsNil(s.OwnerID) {
		return apperror.NewValidation("Выберите номенклатуру").WithDetail("field", "ownerId")
	}
	if s.CharacteristicID != nil && id.IsNil(*s.CharacteristicID) {
		s.CharacteristicID = nil
	}
	if s.ProductionDate != nil && s.ExpiryDate != nil && s.ExpiryDate.Before(*s.ProductionDate) {
		return apperror.NewValidation("Срок годности не может быть раньше даты производства").WithDetail("field", "expiryDate")
	}
	return nil
}

// Stored holds the immutable-after-movement identity of an existing series.
type Stored struct {
	OwnerID          id.ID
	CharacteristicID *id.ID
	OriginDocument   entity.TypedRef
}

// CharacteristicInfo is the minimal characteristic data needed to check ownership.
type CharacteristicInfo struct {
	OwnerID      id.ID
	Name         string
	DeletionMark bool
}

// Writer locks a series row, validates characteristic ownership, checks serial
// uniqueness and checks whether the series already has movements/references.
type Writer interface {
	Lock(ctx context.Context, key id.ID) (Stored, error)
	Referenced(ctx context.Context, key id.ID) (bool, error)
	Characteristic(ctx context.Context, key id.ID) (CharacteristicInfo, bool, error)
	SerialExists(ctx context.Context, ownerID id.ID, name string, excludeID id.ID) (bool, error)
}

// Enabled tells whether a functional option is enabled in the current transaction.
type Enabled func(context.Context) (bool, error)

// BeforeCreate validates owner item, characteristic compatibility and serial uniqueness.
func BeforeCreate(items item.Reader, writer Writer, charEnabled Enabled) func(context.Context, *ItemSeries) error {
	return func(ctx context.Context, s *ItemSeries) error {
		s.OriginDocument = entity.TypedRef{}
		return validateSeries(ctx, items, writer, charEnabled, s, nil)
	}
}

// BeforeUpdate preserves server-managed origin_document, forbids changing owner
// or characteristic after the series has been used, and validates changes.
func BeforeUpdate(items item.Reader, writer Writer, charEnabled Enabled) func(context.Context, *ItemSeries) error {
	return func(ctx context.Context, s *ItemSeries) error {
		stored, err := writer.Lock(ctx, s.ID)
		if err != nil {
			return err
		}
		// OriginDocument is maintained exclusively by posting hooks.
		s.OriginDocument = stored.OriginDocument
		ownerChanged := stored.OwnerID != s.OwnerID
		charChanged := !samePtr(stored.CharacteristicID, s.CharacteristicID)
		if ownerChanged || charChanged {
			used, err := writer.Referenced(ctx, s.ID)
			if err != nil {
				return err
			}
			if used {
				field := "ownerId"
				if !ownerChanged {
					field = "characteristicId"
				}
				return apperror.NewBusinessRule(CodeOwnerLocked, "Серия уже используется в документах или остатках — изменить номенклатуру или характеристику нельзя").WithDetail("field", field)
			}
		}
		return validateSeries(ctx, items, writer, charEnabled, s, &stored)
	}
}

func validateSeries(ctx context.Context, items item.Reader, writer Writer, charEnabled Enabled, s *ItemSeries, stored *Stored) error {
	found, err := items.Items(ctx, []id.ID{s.OwnerID})
	if err != nil {
		return err
	}
	info, ok := found[s.OwnerID]
	if !ok {
		return apperror.NewValidation("Выберите позицию номенклатуры, а не группу").WithDetail("field", "ownerId")
	}
	if info.Kind != item.Goods {
		return apperror.NewBusinessRule(item.CodeGoodsOnly, "Серии и партии доступны только для товаров").WithDetail("field", "ownerId")
	}
	if stored == nil || stored.OwnerID != s.OwnerID {
		if !info.UseSeries {
			return apperror.NewBusinessRule(CodeNotEnabled, "Для выбранной номенклатуры не включён учёт по сериям и партиям").WithDetail("field", "ownerId")
		}
	}
	charsOn, err := charEnabled(ctx)
	if err != nil {
		return err
	}
	if !charsOn {
		// Option OFF: preserve stored characteristic when owner did not change,
		// clear if owner changed (invisible field cannot point to old owner).
		if stored != nil && stored.OwnerID == s.OwnerID {
			s.CharacteristicID = stored.CharacteristicID
		} else {
			s.CharacteristicID = nil
		}
	} else {
		switch {
		case info.UseCharacteristics && s.CharacteristicID == nil:
			if stored == nil || stored.OwnerID != s.OwnerID || stored.CharacteristicID != nil {
				return apperror.NewBusinessRule(CodeCharacteristicNeeded, "Укажите характеристику номенклатуры для серии").WithDetail("field", "characteristicId")
			}
		case !info.UseCharacteristics && s.CharacteristicID != nil:
			return apperror.NewValidation("Для этой номенклатуры учёт по характеристикам не ведётся").WithDetail("field", "characteristicId")
		case s.CharacteristicID != nil:
			ch, exists, err := writer.Characteristic(ctx, *s.CharacteristicID)
			if err != nil {
				return err
			}
			if !exists {
				return apperror.NewValidation("Характеристика не найдена").WithDetail("field", "characteristicId")
			}
			if ch.OwnerID != s.OwnerID {
				return apperror.NewValidation("Выберите характеристику этой же номенклатуры").WithDetail("field", "characteristicId")
			}
			if ch.DeletionMark && (stored == nil || !samePtr(stored.CharacteristicID, s.CharacteristicID)) {
				return apperror.NewValidation("Характеристика «" + ch.Name + "» помечена на удаление").WithDetail("field", "characteristicId")
			}
		}
	}
	if info.SerialNumbers && !s.DeletionMark {
		exclude := id.Nil()
		if stored != nil {
			exclude = s.ID
		}
		dup, err := writer.SerialExists(ctx, s.OwnerID, s.Name, exclude)
		if err != nil {
			return err
		}
		if dup {
			return apperror.NewBusinessRule(CodeDuplicateSerial, "Серийный номер «"+s.Name+"» уже существует для этой номенклатуры").WithDetail("field", "name")
		}
	}
	return nil
}

func samePtr(a, b *id.ID) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}
