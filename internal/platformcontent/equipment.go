package platformcontent

import (
	"context"

	"github.com/alex-bogatiuk/metapus/internal/domain/equipment"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/secretbox"
)

// EquipmentOption is opt-in. Listing options and disabling dispatch must
// continue to work even on an installation without an encryption key.
func EquipmentOption() *options.Option {
	return options.NewOption(equipment.OptionKey, "Подключаемое оборудование", options.CanEnable(func(context.Context) error {
		return secretbox.Ready()
	}))
}
