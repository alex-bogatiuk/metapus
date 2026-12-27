package vehicle

import (
	"context"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
)

// Selection checks the same relationships for direct writes as the form
// enforces in the make → model → trim selectors.
type Selection interface {
	Check(ctx context.Context, car *Vehicle) (Checks, error)
}

type Checks struct {
	VINInUse                                          bool
	ValidMake, ValidModel, ValidTrim, ValidProprietor bool
}

func BeforeSave(reader Selection) func(context.Context, *Vehicle) error {
	return func(ctx context.Context, car *Vehicle) error {
		if car.DeletionMark {
			return nil
		}
		check, err := reader.Check(ctx, car)
		if err != nil {
			return err
		}
		switch {
		case check.VINInUse:
			return apperror.NewConflict("Автомобиль с таким VIN уже есть").WithDetail("field", "vin")
		case !check.ValidMake:
			return apperror.NewValidation("Выберите доступную марку").WithDetail("field", "makeId")
		case !check.ValidModel:
			return apperror.NewValidation("Выберите модель этой марки").WithDetail("field", "modelId")
		case !check.ValidTrim:
			return apperror.NewValidation("Выберите комплектацию этой модели").WithDetail("field", "trimId")
		case !check.ValidProprietor:
			return apperror.NewValidation("Выберите доступного владельца").WithDetail("field", "proprietorId")
		}
		return nil
	}
}
