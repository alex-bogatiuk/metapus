// Package parts relates branded articles independently of stock, suppliers and item cards.
package parts

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/item_automotive"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/information"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

const _unit = types.Quantity(types.QuantityScale)

type Part struct {
	BrandID id.ID
	Article string
}

type Cross struct {
	information.RecordBase
	BrandID       id.ID          `db:"brand_id" json:"brandId" meta:"label:Бренд,ref:part_brand" register:"dimension"`
	Article       string         `db:"article" json:"article" meta:"label:Артикул" register:"dimension"`
	TargetBrandID id.ID          `db:"target_brand_id" json:"targetBrandId" meta:"label:Бренд аналога,ref:part_brand" register:"dimension"`
	TargetArticle string         `db:"target_article" json:"targetArticle" meta:"label:Артикул аналога" register:"dimension"`
	Source        string         `db:"source" json:"source" meta:"label:Источник" register:"dimension"`
	Kind          string         `db:"kind" json:"kind" meta:"label:Тип аналога" register:"resource"`
	Bilateral     bool           `db:"bilateral" json:"bilateral" meta:"label:Двусторонняя замена" register:"resource"`
	Priority      types.Quantity `db:"priority" json:"priority" meta:"label:Приоритет" register:"resource"`
}

type Fitment struct {
	information.RecordBase
	BrandID id.ID  `db:"brand_id" json:"brandId" meta:"label:Бренд,ref:part_brand" register:"dimension"`
	Article string `db:"article" json:"article" meta:"label:Артикул" register:"dimension"`
	ModelID id.ID  `db:"model_id" json:"modelId" meta:"label:Модель,ref:vehicle_model" register:"dimension"`
	TrimID  id.ID  `db:"trim_id" json:"trimId" meta:"label:Комплектация,ref:vehicle_trim" register:"dimension,optional"`
	Fits    bool   `db:"fits" json:"fits" meta:"label:Подходит" register:"resource"`
	Note    string `db:"note" json:"note" meta:"label:Примечание" register:"resource"`
}

var (
	Crosses  = information.New[Cross](information.Definition{Key: "part_crosses", Label: "Кроссы артикулов", Table: "reg_part_crosses", Periodicity: information.NonPeriodic, Mode: information.Independent, Editable: true})
	Fitments = information.New[Fitment](information.Definition{Key: "part_fitments", Label: "Применяемость запчастей", Table: "reg_part_fitments", Periodicity: information.NonPeriodic, Mode: information.Independent, Editable: true})
)

func Article(raw string) (string, error) {
	value := item_automotive.NormalizeArticle(raw)
	if value == "" || utf8.RuneCountInString(value) > 120 || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return "", apperror.NewValidation("Укажите артикул длиной от 1 до 120 символов без разделителей")
	}
	return value, nil
}

func (c *Cross) Normalize() error {
	var err error
	if c.Article, err = Article(c.Article); err != nil {
		return err
	}
	if c.TargetArticle, err = Article(c.TargetArticle); err != nil {
		return err
	}
	if c.BrandID == c.TargetBrandID && c.Article == c.TargetArticle {
		return apperror.NewValidation("Деталь не может заменять саму себя")
	}
	c.Source = strings.TrimSpace(c.Source)
	if c.Source == "" || utf8.RuneCountInString(c.Source) > 100 || strings.IndexFunc(c.Source, unicode.IsControl) >= 0 {
		return apperror.NewValidation("Укажите источник длиной до 100 символов")
	}
	switch strings.ToLower(strings.TrimSpace(c.Kind)) {
	case "оригинал":
		c.Kind = "Оригинал"
	case "прямой дубликат":
		c.Kind = "Прямой дубликат"
	case "эконом":
		c.Kind = "Эконом"
	case "устаревший":
		c.Kind = "Устаревший"
	default:
		return apperror.NewValidation("Укажите тип аналога «Оригинал», «Прямой дубликат», «Эконом» или «Устаревший»")
	}
	if c.Priority < _unit || c.Priority > 9999*_unit || c.Priority%_unit != 0 {
		return apperror.NewValidation("Приоритет должен быть целым числом от 1 до 9999")
	}
	return nil
}

func (f *Fitment) Normalize() error {
	f.Note = strings.TrimSpace(f.Note)
	if utf8.RuneCountInString(f.Note) > 500 || strings.ContainsRune(f.Note, 0) {
		return apperror.NewValidation("Сократите примечание до 500 символов")
	}
	var err error
	f.Article, err = Article(f.Article)
	return err
}
