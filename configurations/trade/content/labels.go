package content

import (
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/printforms"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/metadata"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

// registerLabels declares the printing of price tags and labels. It only
// reads, so its one command shows the page to print and stores nothing.
func registerLabels(reg *registry.Registry) {
	metadata.RegisterEnum[printforms.LabelTemplate]([]metadata.EnumValue{
		{Value: string(printforms.PriceTag), Label: "Ценник, лист A4"},
		{Value: string(printforms.ItemLabel), Label: "Этикетка 58 × 40 мм"},
	})
	reg.RegisterProcessing(registry.Processing[printforms.LabelParams]{
		Key: "print_labels", Label: "Печать ценников и этикеток", Subsystem: "Закупки и склад",
		Description: "Подберите товары, укажите количество экземпляров, проверьте макет и отправьте его на печать.",
		Validate:    printforms.CheckLabels,
		Commands: []processing.Command[printforms.LabelParams]{
			{Key: "layout", Label: "Показать макет", Preview: printforms.Labels},
		},
	})
}
