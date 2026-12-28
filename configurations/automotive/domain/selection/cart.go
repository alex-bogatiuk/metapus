package selection

import (
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/parts"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Choice retains the origin independently from the item the seller picked.
type Choice struct {
	Query       string           `json:"query" meta:"label:Исходный запрос" binding:"max=500"`
	FromBrand   id.ID            `json:"fromBrand" meta:"label:Исходный бренд,ref:part_brand"`
	FromArticle string           `json:"fromArticle" meta:"label:Исходный артикул" binding:"max=120"`
	BrandID     id.ID            `json:"brandId" meta:"label:Бренд,ref:part_brand"`
	Article     string           `json:"article" meta:"label:Артикул" binding:"max=120"`
	SupplierID  id.ID            `json:"supplierId,omitempty" meta:"label:Поставщик,ref:counterparty"`
	Quantity    types.Quantity   `json:"quantity" meta:"label:Количество"`
	Price       types.MinorUnits `json:"price" meta:"label:Цена"`
	Checked     bool             `json:"checked" meta:"label:Проверено"`
}

func (c Choice) Part() parts.Part { return parts.Part{BrandID: c.BrandID, Article: c.Article} }
func (c Choice) ValidateMaterial(fit parts.Assessment, multiple, stock, prior types.Quantity, known bool) error {
	if fit.Status == parts.Excluded {
		return apperror.NewValidation("Деталь не подходит к автомобилю")
	}
	if fit.Status != parts.Fits && !c.Checked {
		return apperror.NewValidation("Проверьте применяемость детали и подтвердите проверку")
	}
	if c.Quantity <= 0 || prior < 0 || prior+c.Quantity < prior || multiple > 0 && c.Quantity%multiple != 0 {
		return apperror.NewValidation("Проверьте количество и кратность поставки")
	}
	if known && prior+c.Quantity > stock {
		return apperror.NewConflict("Количество превышает доступный остаток. Повторите подбор")
	}
	return nil
}
func (c Choice) Validate(fit parts.Assessment, price types.MinorUnits, multiple, stock, prior types.Quantity, known bool) error {
	if err := c.ValidateMaterial(fit, multiple, stock, prior, known); err != nil {
		return err
	}
	if price <= 0 || c.Price != price {
		return apperror.NewConflict("Цена недоступна или изменилась. Повторите подбор")
	}
	return nil
}
