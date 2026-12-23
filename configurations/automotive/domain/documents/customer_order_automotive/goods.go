package customer_order_automotive

// GoodsLineAutomotive records the part the customer asked for and whether
// its fitment was checked, independently of the item being sold.
type GoodsLineAutomotive struct {
	RequestedArticle string `db:"requested_article" json:"requestedArticle" meta:"label:Запрошенный артикул"`
	FitmentChecked   bool   `db:"fitment_checked" json:"fitmentChecked" meta:"label:Применимость проверена"`
}
