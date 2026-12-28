package work_order_automotive

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/customer_order_automotive"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Recommendation is work the workshop suggests for a later visit.
type Recommendation struct {
	LineID      id.ID          `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo      int            `db:"line_no" json:"lineNo" meta:"label:№"`
	ItemID      *id.ID         `db:"item_id" json:"itemId,omitempty" meta:"label:Номенклатура,ref:item,option:auto_service"`
	Description string         `db:"description" json:"description" meta:"label:Рекомендация,option:auto_service" binding:"max=500"`
	Quantity    types.Quantity `db:"quantity" json:"quantity" meta:"label:Количество,option:auto_service"`
	Urgent      bool           `db:"urgent" json:"urgent" meta:"label:Срочно,option:auto_service"`
}

func (r *Recommendation) Validate(ctx context.Context) error {
	line := customer_order_automotive.Recommendation(*r)
	err := line.Validate(ctx)
	*r = Recommendation(line)
	return err
}
