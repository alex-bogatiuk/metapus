package workshop

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/work_supply"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

// Save completes an issue or a return before it is written: it takes the
// organization of its work order and names the work order's lines the user left
// without a code. stored is the document as it is stored, nil for a new one.
// Whether there is enough of anything is the posting's check (Prepare).
func Save(ctx context.Context, reader Reader, access Access, doc, stored Document) error {
	op := doc.Operation()
	if op.WorkOrder == nil || id.IsNil(*op.WorkOrder) {
		return apperror.NewValidation("Выберите заказ-наряд").WithDetail("field", "workOrderId")
	}
	if stored != nil && *stored.Operation().WorkOrder != *op.WorkOrder {
		return apperror.NewValidation("Заказ-наряд выбирают при создании документа. Для другого наряда создайте новый документ").WithDetail("field", "workOrderId")
	}
	need, err := reader.LockWorkOrder(ctx, *op.WorkOrder)
	if err != nil {
		return err
	}
	if need == nil {
		return unknownWorkOrder()
	}
	may, err := access.MayReadWorkOrder(ctx, *op.WorkOrder)
	if err != nil {
		return err
	}
	if stored == nil {
		if !may {
			return unknownWorkOrder()
		}
		if err := NotInWork(need); err != nil {
			return err
		}
	}
	switch organization := *op.Organization; {
	case organization == nil || id.IsNil(*organization):
		*op.Organization = &need.OrganizationID
	case *organization != need.OrganizationID:
		return otherOrganization()
	}
	if err := checkPerson(ctx, reader, doc, stored); err != nil {
		return err
	}
	return pickLines(need, op, may)
}

// checkPerson lets an old document keep an employee who has left since.
func checkPerson(ctx context.Context, reader Reader, doc, stored Document) error {
	person := doc.Person()
	employee := *person.Employee
	if employee == nil {
		return nil
	}
	if stored != nil {
		if before := *stored.Person().Employee; before != nil && *before == *employee {
			return nil
		}
	}
	works, err := reader.EmployeeWorks(ctx, *employee)
	if err != nil {
		return err
	}
	if !works {
		return apperror.NewValidation("«"+person.Label+"»: выберите действующего сотрудника").WithDetail("field", person.Field)
	}
	return nil
}

// pickLines names the line of the work order for each line without one when the
// item is in one of them only. The pick shows what the work order needs, so it
// is for those who may read it.
func pickLines(need *work_supply.Need, op Operation, may bool) error {
	known := byCode(need.Lines)
	for _, line := range op.Lines {
		lineChar := analytics.RefOf(line.CharacteristicID)
		if *line.Code == nil && may {
			var fits []int
			for _, needed := range need.Lines {
				if needed.ItemID == line.ItemID && analytics.RefOf(needed.CharacteristicID) == lineChar {
					fits = append(fits, needed.Code)
				}
			}
			if len(fits) == 1 {
				*line.Code = &fits[0]
			}
		}
		if *line.Code == nil {
			return noCode(line)
		}
		// A line that has left the work order stays in an old document: whatever
		// it gave was returned before.
		if needed, ok := known[**line.Code]; ok {
			if needed.ItemID != line.ItemID {
				return anotherItem(line)
			}
			if analytics.RefOf(needed.CharacteristicID) != lineChar {
				return anotherCharacteristic(line)
			}
		}
	}
	return nil
}

func unknownWorkOrder() error {
	return apperror.NewValidation("Выберите заказ-наряд, который вам доступен").WithDetail("field", "workOrderId")
}

func otherOrganization() error {
	return apperror.NewValidation("Организация должна быть такой же, как в заказ-наряде").WithDetail("field", "organizationId")
}

func noCode(line Line) error {
	return apperror.NewValidation(fmt.Sprintf("Строка %d: укажите код строки товара или материала из заказ-наряда", line.LineNo)).
		WithDetail("field", fmt.Sprintf("goods[%d].workOrderLine", line.LineNo-1))
}

func anotherItem(line Line) error {
	return apperror.NewValidation(fmt.Sprintf("Строка %d: в строке наряда %d другая номенклатура", line.LineNo, **line.Code)).
		WithDetail("field", fmt.Sprintf("goods[%d].itemId", line.LineNo-1))
}

func anotherCharacteristic(line Line) error {
	return apperror.NewValidation(fmt.Sprintf("Строка %d: в строке наряда %d другая характеристика", line.LineNo, **line.Code)).
		WithDetail("field", fmt.Sprintf("goods[%d].characteristicId", line.LineNo-1))
}
