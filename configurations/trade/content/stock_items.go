package content

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/item_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

// configureStockItems restricts purchase and warehouse documents to physical
// goods. Sales documents classify mixed lines in their own hooks.
func configureStockItems[T, L any, PT registry.DocumentModel[T]](
	s *domain.BaseDocumentService[PT], lines func(PT) []L, itemID func(*L) id.ID,
) {
	check := func(ctx context.Context, doc PT) error {
		goods := lines(doc)
		ids := make([]id.ID, len(goods))
		for i := range goods {
			ids[i] = itemID(&goods[i])
		}
		return item.CheckGoods(ctx, item_repo.Reader{}, ids)
	}
	s.GetHooks().OnBeforeCreate(check)
	s.GetHooks().OnBeforeUpdate(check)
}
