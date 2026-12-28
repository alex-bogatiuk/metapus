package customer_order_automotive

// GoodsLineAutomotive records the part the customer asked for, whether its
// fitment was checked, and the original line code when the line was split by
// a partial article substitution.
type GoodsLineAutomotive struct {
	RequestedArticle string `db:"requested_article" json:"requestedArticle" meta:"label:Запрошенный артикул"`
	FitmentChecked   bool   `db:"fitment_checked" json:"fitmentChecked" meta:"label:Применимость проверена"`
	OriginLineCode   int    `db:"origin_line_code" json:"originLineCode,omitempty" meta:"label:Исходная строка,readOnly:true,total:false,copy:false"`
}
