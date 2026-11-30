package customer_order_automotive

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/item_automotive"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
)

// GoodsLineAutomotive records the part the customer asked for and whether
// its fitment was checked, independently of the item being sold.
type GoodsLineAutomotive struct {
	RequestedArticle           string `db:"requested_article" json:"requestedArticle" meta:"label:Запрошенный артикул"`
	RequestedArticleNormalized string `db:"requested_article_normalized" json:"requestedArticleNormalized" meta:"label:Запрошенный артикул (норм.),readOnly:true"`
	FitmentChecked             bool   `db:"fitment_checked" json:"fitmentChecked" meta:"label:Применимость проверена"`
}

func BeforeWriteLine(_ context.Context, _ *customer_order.CustomerOrder, _ *customer_order.GoodsLine, ext *GoodsLineAutomotive) error {
	ext.RequestedArticleNormalized = item_automotive.NormalizeArticle(ext.RequestedArticle)
	return nil
}
