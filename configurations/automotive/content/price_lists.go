package content

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/part_brand"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/part_brand_synonym"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/price_list_load"
	core "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/price_list"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/supplier_offers"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/price_list"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/part_brand_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/audit"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/metadata"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

// registerPriceLists declares the brands, the suppliers' offers and the
// loading of price lists that writes them (docs/automotive/price-lists.md).
func registerPriceLists(reg *registry.Registry) {
	metadata.RegisterEnum[part_brand.Quality]([]metadata.EnumValue{
		{Value: string(part_brand.Premium), Label: "Премиум"},
		{Value: string(part_brand.Standard), Label: "Стандарт"},
		{Value: string(part_brand.Economy), Label: "Эконом"},
	})
	metadata.RegisterEnum[price_list_load.Mode]([]metadata.EnumValue{
		{Value: string(price_list_load.Replace), Label: "Заменить предложения поставщика"},
		{Value: string(price_list_load.Update), Label: "Обновить и добавить"},
	})
	metadata.RegisterEnum[core.Changes]([]metadata.EnumValue{
		{Value: string(core.Hold), Label: "Оставить прежние предложения"},
		{Value: string(core.Accept), Label: "Загрузить новые цены"},
	})
	brands := registry.Catalog[part_brand.PartBrand](registry.Presentation{
		Singular: "Бренд запчастей", Plural: "Бренды запчастей", NewLabel: "Новый бренд", Genitive: "бренд",
		GenitivePlural: "брендов запчастей",
		Description:    "Производители запчастей. По ним сопоставляются артикулы в прайс-листах поставщиков.",
	}).Configure(func(s *domain.CatalogService[*part_brand.PartBrand]) {
		hook := part_brand.BeforeSave(part_brand_repo.Spellings{})
		s.Hooks().OnBeforeCreate(hook)
		s.Hooks().OnBeforeUpdate(hook)
	}).MassEdit("country", "original", "quality")
	synonyms := registry.Catalog[part_brand_synonym.PartBrandSynonym](registry.Presentation{
		Singular: "Синоним бренда", Plural: "Синонимы брендов", NewLabel: "Новый синоним", Genitive: "синоним бренда",
		GenitivePlural: "синонимов брендов",
		Description:    "Как поставщики пишут название бренда в прайс-листах: по синониму находится нужный бренд.",
	}).Configure(func(s *domain.CatalogService[*part_brand_synonym.PartBrandSynonym]) {
		hook := part_brand_synonym.BeforeSave(part_brand_repo.Spellings{})
		s.Hooks().OnBeforeCreate(hook)
		s.Hooks().OnBeforeUpdate(hook)
	})
	reg.RegisterInformation(supplier_offers.Register)
	loads := registry.Document[price_list_load.PriceListLoad](registry.Presentation{
		Singular: "Загрузка прайс-листа", Plural: "Загрузки прайс-листов", NewLabel: "Новая загрузка прайс-листа", Genitive: "загрузку прайс-листа",
		GenitivePlural: "загрузок прайс-листов",
		Description:    "Загруженные прайс-листы поставщиков. Их создаёт обработка «Загрузка прайсов поставщиков».",
	}).ReadOnly().Configure(func(s *domain.BaseDocumentService[*price_list_load.PriceListLoad]) {
		s.GetHooks().OnBeforeCreate(func(ctx context.Context, doc *price_list_load.PriceListLoad) error {
			audit.EnrichCreatedByDirect(ctx, &doc.CreatedBy, &doc.UpdatedBy)
			return nil
		})
	})
	reg.RegisterCatalog(brands)
	reg.RegisterCatalog(synonyms)
	reg.RegisterDocument(loads)

	services := price_list.Services{Brands: brands.ServiceFor, Synonyms: synonyms.ServiceFor, Documents: loads.ServiceFor}

	queue := func(_ context.Context, p core.Params) string { return p.QueueKey() }
	reg.RegisterProcessing(registry.Processing[core.Params]{
		Key: core.Key, Label: "Загрузка прайсов поставщиков", Subsystem: "Склад и закупки",
		Description: "Загрузите файл поставщика, сопоставьте колонки, проверьте бренды и цены. После подтверждения предложения попадут в регистр.",
		Commands: []processing.Command[core.Params]{
			{Key: "columns", Label: "Прочитать колонки", Preview: price_list.Columns},
			{Key: "check", Label: "Проверить", Validate: price_list.Validate, Background: price_list.Check, QueueKey: queue},
			{Key: core.Load, Label: "Загрузить", Validate: price_list.Validate, Background: services.Load, QueueKey: queue},
		},
	})
	registerRoles(reg)
}
