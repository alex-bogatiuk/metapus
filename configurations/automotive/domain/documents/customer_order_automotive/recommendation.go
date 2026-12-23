package customer_order_automotive

import (
	"context"
	"strings"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Recommendation is a line of the add-on's recommendations part of a customer order.
type Recommendation struct {
	LineID      id.ID          `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo      int            `db:"line_no" json:"lineNo" meta:"label:№"`
	ItemID      *id.ID         `db:"item_id" json:"itemId,omitempty" meta:"label:Номенклатура,ref:item"`
	Description string         `db:"description" json:"description" meta:"label:Рекомендация" binding:"max=500"`
	Quantity    types.Quantity `db:"quantity" json:"quantity" meta:"label:Количество"`
	Urgent      bool           `db:"urgent" json:"urgent" meta:"label:Срочно"`
}

func (r *Recommendation) Validate(context.Context) error {
	r.Description = strings.TrimSpace(r.Description)
	if r.ItemID == nil && r.Description == "" {
		return apperror.NewValidation("Укажите номенклатуру или опишите рекомендацию")
	}
	if r.Quantity < 0 {
		return apperror.NewValidation("Количество в рекомендации не может быть отрицательным")
	}
	return nil
}
