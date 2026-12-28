package work_order_automotive

// GoodsLineAutomotive records the originally requested article, fitment check
// flag, and origin line code for a work-order goods line.
type GoodsLineAutomotive struct {
	RequestedArticle string `db:"requested_article" json:"requestedArticle" meta:"label:Запрошенный артикул" binding:"omitempty,max=120"`
	FitmentChecked   bool   `db:"fitment_checked" json:"fitmentChecked" meta:"label:Применимость проверена"`
	OriginLineCode   int    `db:"origin_line_code" json:"originLineCode,omitempty" meta:"label:Исходная строка,readOnly:true,total:false,copy:false"`
}

// MaterialLineAutomotive records the originally requested article, fitment
// check flag, and origin line code for a work-order included material line.
type MaterialLineAutomotive struct {
	RequestedArticle string `db:"requested_article" json:"requestedArticle" meta:"label:Запрошенный артикул" binding:"omitempty,max=120"`
	FitmentChecked   bool   `db:"fitment_checked" json:"fitmentChecked" meta:"label:Применимость проверена"`
	OriginLineCode   int    `db:"origin_line_code" json:"originLineCode,omitempty" meta:"label:Исходная строка,readOnly:true,total:false,copy:false"`
}
