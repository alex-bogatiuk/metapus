package work_order_state

import (
	"context"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

var Definition = entity.Definition{
	Key: "work_order_state", Name: "WorkOrderState", Route: "work-order-states", Table: "cat_work_order_states",
	Kind: entity.CatalogKind, Code: entity.CodeRule{Prefix: "WS"},
}

type State struct {
	entity.Catalog
	Status Status `db:"status" json:"status" meta:"label:Этап" binding:"required"`
}

func (State) EntityDefinition() entity.Definition { return Definition }

// Status determines what is allowed. A shop may have several named states per status.
type Status string

const (
	Draft     Status = "draft"
	Working   Status = "in_progress"
	Completed Status = "completed"
	Closed    Status = "closed"
	Cancelled Status = "cancelled"
)

var Values = []entity.StatusValue{
	{Value: string(Draft), Label: "Заявка"},
	{Value: string(Working), Label: "В работе"},
	{Value: string(Completed), Label: "Выполнен"},
	{Value: string(Closed), Label: "Закрыт", Closed: true},
	{Value: string(Cancelled), Label: "Отменён", Closed: true},
}
var Initial = id.MustParse("01960000-0000-7000-8000-000000000101")

func (e *State) Validate(ctx context.Context) error {
	if err := e.Catalog.Validate(ctx); err != nil {
		return err
	}
	for _, v := range Values {
		if string(e.Status) == v.Value {
			return nil
		}
	}
	return apperror.NewValidation("Выберите этап заказ-наряда").WithDetail("field", "status")
}
