package content

import (
	"context"
	"fmt"
	"slices"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/analog_group"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item_barcode"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item_characteristic"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item_package"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/price_group"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/packaging"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/analytics_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/item_code_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/item_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/packaging_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/metadata"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// registerItemCodes declares what an item is found, counted and grouped by.
func registerItemCodes(reg *registry.Registry) {
	metadata.RegisterEnum[item_barcode.Format]([]metadata.EnumValue{
		{Value: string(item_barcode.EAN13), Label: "EAN-13"},
		{Value: string(item_barcode.EAN8), Label: "EAN-8"},
		{Value: string(item_barcode.UPCA), Label: "UPC-A"},
		{Value: string(item_barcode.GTIN14), Label: "GTIN-14"},
		{Value: string(item_barcode.Other), Label: "Другой"},
		{Value: string(item_barcode.WrongCheck), Label: "Контрольная цифра не сходится"},
	})
	reg.RegisterCatalog(registry.Catalog[price_group.PriceGroup](registry.Presentation{
		Singular: "Ценовая группа", Plural: "Ценовые группы", NewLabel: "Новая ценовая группа", Genitive: "ценовую группу",
		GenitivePlural: "ценовых групп",
		Description:    "Товары, для которых цены назначают одинаково. По группе отбирают номенклатуру.",
	}))
	reg.RegisterCatalog(registry.Catalog[analog_group.AnalogGroup](registry.Presentation{
		Singular: "Группа аналогов", Plural: "Группы аналогов", NewLabel: "Новая группа аналогов", Genitive: "группу аналогов",
		GenitivePlural: "групп аналогов",
		Description:    "Товары одной группы заменяют друг друга. Группу указывают в карточке номенклатуры.",
	}))
	reg.RegisterCatalog(registry.Catalog[item_package.ItemPackage](registry.Presentation{
		Singular: "Упаковка", Plural: "Упаковки", NewLabel: "Новая упаковка", Genitive: "упаковку",
		GenitivePlural: "упаковок",
		Description:    "Сколько единиц товара в коробке, канистре или другой упаковке. Остатки и цены остаются в единице товара.",
	}).Configure(func(s *domain.CatalogService[*item_package.ItemPackage]) {
		s.Hooks().OnBeforeCreate(item_package.BeforeCreate(item_repo.Reader{}))
		s.Hooks().OnBeforeUpdate(item_package.BeforeUpdate(packaging_repo.Reader{}))
	}))
	reg.RegisterCatalog(registry.Catalog[item_barcode.ItemBarcode](registry.Presentation{
		Singular: "Штрихкод", Plural: "Штрихкоды", NewLabel: "Новый штрихкод", Genitive: "штрихкод",
		GenitivePlural: "штрихкодов",
		Description:    "Коды, по которым сканер находит товар. У товара их может быть несколько, в том числе на упаковках.",
	}).Configure(func(s *domain.CatalogService[*item_barcode.ItemBarcode]) {
		hook := item_barcode.BeforeSave(item_repo.Reader{}, packaging_repo.Reader{}, analytics_repo.BarcodeCharacteristicReader{})
		s.Hooks().OnBeforeCreate(hook)
		s.Hooks().OnBeforeUpdate(hook)
	}))
}

// itemBarcodeSearch finds an item by its whole barcode in lists and pickers.
var itemBarcodeSearch = registry.ListSearchField{Owned: item_barcode.Definition.Key, Path: "scanKey", Normalize: item_barcode.Key}

// scanItem finds what a scanned code may mean: the barcodes first, then the
// codes of the items, then the articles. What the user may not read is not
// found, and the other ways are still tried.
func scanItem(ctx context.Context, code string) ([]registry.ScanMatch, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return nil, apperror.NewInternal(fmt.Errorf("scan item: no read access in the request"))
	}
	matches, err := scanBarcodes(ctx, reads, code)
	if err != nil || len(matches) > 0 {
		return matches, err
	}
	for _, column := range []string{item_code_repo.Code, item_code_repo.Article} {
		if allowed, err := readAllowed(reads.RequireFields(ctx, item.Definition.Key, column)); err != nil {
			return nil, err
		} else if !allowed {
			continue
		}
		found, err := item_code_repo.ItemsBy(ctx, column, code)
		if err != nil {
			return nil, err
		}
		for _, key := range found {
			matches = append(matches, registry.ScanMatch{ItemID: key})
		}
		if len(matches) > 0 {
			break
		}
	}
	return matches, nil
}

// scanBarcodes finds the barcodes the user may read. The code of a package the
// user may not read is not found: without the package its quantity would be wrong.
func scanBarcodes(ctx context.Context, reads *readaccess.Service, code string) ([]registry.ScanMatch, error) {
	if allowed, err := readAllowed(reads.RequireFields(ctx, item_barcode.Definition.Key, "name", "owner_id", "package_id")); err != nil || !allowed {
		return nil, err
	}
	found, err := item_code_repo.Barcodes(ctx, code)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	var barcodes, packages, chars []id.ID
	for _, barcode := range found {
		barcodes = append(barcodes, barcode.ID)
		if barcode.PackageID != nil {
			packages = append(packages, *barcode.PackageID)
		}
		if barcode.CharacteristicID != nil {
			chars = append(chars, *barcode.CharacteristicID)
		}
	}
	readable, err := readableIDs(ctx, reads, item_barcode.Definition.Key, barcodes)
	if err != nil {
		return nil, err
	}
	var packs []id.ID
	if len(packages) > 0 {
		allowed, err := readAllowed(reads.RequireFields(ctx, item_package.Definition.Key, "name", "ratio", "owner_id"))
		if err != nil {
			return nil, err
		}
		if allowed {
			if packs, err = readableIDs(ctx, reads, item_package.Definition.Key, packages); err != nil {
				return nil, err
			}
		}
	}
	charFieldAllowed, err := readAllowed(reads.RequireFields(ctx, item_barcode.Definition.Key, "characteristic_id"))
	if err != nil {
		return nil, err
	}
	var readableChars []id.ID
	if charFieldAllowed && len(chars) > 0 {
		allowed, err := readAllowed(reads.RequireFields(ctx, item_characteristic.Definition.Key, "name", "owner_id"))
		if err != nil {
			return nil, err
		}
		if allowed {
			if readableChars, err = readableIDs(ctx, reads, item_characteristic.Definition.Key, chars); err != nil {
				return nil, err
			}
		}
	}
	var matches []registry.ScanMatch
	for _, barcode := range found {
		if !slices.Contains(readable, barcode.ID) {
			continue
		}
		match := registry.ScanMatch{ItemID: barcode.ItemID}
		if barcode.CharacteristicID != nil && charFieldAllowed {
			if !slices.Contains(readableChars, *barcode.CharacteristicID) {
				continue
			}
			match.Cells = append(match.Cells, registry.ScanCell{
				Column: "characteristicId", Value: barcode.CharacteristicID.String(), Name: barcode.CharacteristicName,
			})
			match.Note = barcode.CharacteristicName
		}
		if barcode.PackageID != nil {
			if !slices.Contains(packs, *barcode.PackageID) {
				continue
			}
			match.Quantity = barcode.Ratio
			if match.Note != "" {
				match.Note += " · " + barcode.PackageName
			} else {
				match.Note = barcode.PackageName
			}
			match.Cells = append(match.Cells,
				registry.ScanCell{Column: "packageId", Value: barcode.PackageID.String(), Name: barcode.PackageName},
				registry.ScanCell{Column: "packages", Value: types.Quantity(types.QuantityScale).String()},
				registry.ScanCell{Column: "packageRatio", Value: barcode.Ratio.String()},
			)
		}
		matches = append(matches, match)
	}
	return matches, nil
}

func readableIDs(ctx context.Context, reads *readaccess.Service, key string, ids []id.ID) ([]id.ID, error) {
	rows, err := reads.ReadIDs(ctx, key, ids)
	if err != nil {
		return nil, err
	}
	readable := make([]id.ID, len(rows))
	for i, row := range rows {
		readable[i] = row.ID
	}
	return readable, nil
}

// readAllowed turns a refusal into false.
func readAllowed(err error) (bool, error) {
	if apperror.IsForbidden(err) {
		return false, nil
	}
	return err == nil, err
}

// configurePackages completes the packages of a document's lines
// (packaging.Fill). It runs before anything reads their quantity.
func configurePackages[T any, PT interface {
	registry.DocumentModel[T]
	packaging.Document
}](s *domain.BaseDocumentService[PT], table string) {
	stored := packaging_repo.StoredIn(table)
	fill := func(ctx context.Context, doc PT) error {
		return packaging.Fill(ctx, packaging_repo.Reader{}, stored, doc)
	}
	s.GetHooks().OnBeforeCreate(fill)
	s.GetHooks().OnBeforeUpdate(fill)
}
