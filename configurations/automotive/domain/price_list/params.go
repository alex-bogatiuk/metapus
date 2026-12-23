// Package price_list is the loading of suppliers' price lists: its
// parameters, how a line of a file becomes an offer, and what the user is
// shown before and after (docs/automotive/price-lists.md).
package price_list

import (
	"context"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/part_brand"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/price_list_load"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

// Key is the key of the processing; Load is its command that writes.
const (
	Key  = "load_price_list"
	Load = "load"
)

// Changes is what to do with prices that moved more than MaxChange percent.
type Changes string

const (
	// Hold leaves the supplier's present offer as it is.
	Hold Changes = "hold"
	// Accept writes the new price.
	Accept Changes = "accept"
)

// Params are shared by the commands. Columns are named by the file's headers;
// an empty name means the price list has no such column.
type Params struct {
	File       id.ID `json:"file" meta:"label:Файл прайса,type:file" binding:"required"`
	SupplierID id.ID `json:"supplierId" meta:"label:Поставщик,ref:counterparty"`
	CurrencyID id.ID `json:"currencyId" meta:"label:Валюта прайса,ref:currency"`
	// Rate overrides the platform's rate to the accounting currency.
	Rate *decimal.Decimal     `json:"rate" meta:"label:Курс к валюте учёта"`
	Mode price_list_load.Mode `json:"mode" meta:"label:Режим,default:replace" binding:"omitempty,oneof=replace update"`

	ArticleColumn      string `json:"articleColumn" meta:"label:Колонка артикула"`
	BrandColumn        string `json:"brandColumn" meta:"label:Колонка бренда"`
	NameColumn         string `json:"nameColumn" meta:"label:Колонка наименования"`
	PriceColumn        string `json:"priceColumn" meta:"label:Колонка цены"`
	StockColumn        string `json:"stockColumn" meta:"label:Колонка остатка"`
	DeliveryColumn     string `json:"deliveryColumn" meta:"label:Колонка срока поставки"`
	MultiplicityColumn string `json:"multiplicityColumn" meta:"label:Колонка кратности"`
	ProbabilityColumn  string `json:"probabilityColumn" meta:"label:Колонка вероятности"`

	// BrandID is the brand of every line of a price list without its column.
	BrandID      *id.ID `json:"brandId" meta:"label:Бренд всего прайса,ref:part_brand"`
	DeliveryDays int    `json:"deliveryDays" meta:"label:Срок поставки в днях" binding:"min=0,max=3650"`

	MaxChange int             `json:"maxChange" meta:"label:Порог отклонения цены в процентах,default:30" binding:"min=0,max=100000"`
	Changes   Changes         `json:"changes" meta:"label:Цены с отклонением,default:hold" binding:"omitempty,oneof=hold accept"`
	Brands    []BrandDecision `json:"brands" meta:"label:Неизвестные бренды" binding:"max=1000"`
}

// BrandDecision says what an unknown spelling is: another way to write
// BrandID, or a new brand. Lines of a spelling without a decision are skipped.
type BrandDecision struct {
	Name    string `json:"name" meta:"label:Бренд в прайсе" binding:"required,max=200"`
	BrandID *id.ID `json:"brandId" meta:"label:Бренд,ref:part_brand"`
	Create  bool   `json:"create" meta:"label:Создать новый"`
}

// CheckLoad checks what check and load need and reading the columns does not.
func (p Params) CheckLoad(context.Context) error {
	if id.IsNil(p.SupplierID) {
		return field("supplierId", "Укажите поставщика")
	}
	if id.IsNil(p.CurrencyID) {
		return field("currencyId", "Укажите валюту прайса")
	}
	if p.Rate != nil && (!p.Rate.IsPositive() || p.Rate.Exponent() < -18 || p.Rate.GreaterThanOrEqual(decimal.New(1, 18))) {
		return field("rate", "Курс должен быть больше нуля и содержать не больше 18 знаков после запятой")
	}
	if p.ArticleColumn == "" {
		return field("articleColumn", "Укажите колонку артикула")
	}
	if p.PriceColumn == "" {
		return field("priceColumn", "Укажите колонку цены")
	}
	if (p.BrandColumn == "") == (p.BrandID == nil) {
		return field("brandColumn", "Укажите колонку бренда или один бренд на весь прайс")
	}
	used := map[string]bool{}
	for _, name := range p.columns() {
		if name != "" && used[name] {
			return apperror.NewValidation("Колонка «" + name + "» выбрана дважды")
		}
		used[name] = true
	}
	spellings := map[string]bool{}
	for _, decision := range p.Brands {
		spelling := part_brand.Spelling(decision.Name)
		if spelling == "" || spellings[spelling] {
			return field("brands", "Для бренда «"+strings.TrimSpace(decision.Name)+"» нужно одно решение")
		}
		if decision.Create == (decision.BrandID != nil) {
			return field("brands", "Для бренда «"+decision.Name+"» выберите существующий бренд или создание нового")
		}
		spellings[spelling] = true
	}
	return nil
}

// QueueKey loads the price lists of one supplier one after another.
func (p Params) QueueKey() string { return Key + ":" + p.SupplierID.String() }

// LoadMode is the chosen mode, replacing by default.
func (p Params) LoadMode() price_list_load.Mode {
	if p.Mode == "" {
		return price_list_load.Replace
	}
	return p.Mode
}

func (p Params) columns() [8]string {
	return [8]string{p.ArticleColumn, p.BrandColumn, p.NameColumn, p.PriceColumn, p.StockColumn, p.DeliveryColumn, p.MultiplicityColumn, p.ProbabilityColumn}
}

func field(name, message string) error {
	return apperror.NewValidation(message).WithDetail("field", name)
}
