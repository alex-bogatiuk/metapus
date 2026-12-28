package content

import (
	"context"
	"strconv"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/part_brand"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/parts"
	loaders "github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/parts"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/parts_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/information"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

func registerPartRules(reg *registry.Registry) {
	reg.RegisterInformation(partRules{parts.Crosses})
	reg.RegisterInformation(partRules{parts.Fitments})
	reg.RegisterProcessing(registry.Processing[partQuery]{
		Key: "part_lookup", Label: "Проверка замен", Subsystem: "Продажи",
		Description: "Введите бренд или его синоним и артикул. Для проверки применяемости выберите модель и комплектацию.",
		Commands:    []processing.Command[partQuery]{{Key: "find", Label: "Проверить замены", Preview: findParts}},
	})
	reg.RegisterProcessing(registry.Processing[loaders.Params]{
		Key: "load_part_rules", Label: "Загрузка кроссов и применяемости", Subsystem: "Закупки и склад",
		Description: "Загрузите один файл с кроссами или применяемостью. Совпадающие записи будут обновлены. Ошибка в любой строке отменяет загрузку всего файла.",
		Commands: []processing.Command[loaders.Params]{
			{Key: "check", Label: "Проверить файл", Validate: loaders.Validate, Background: loaders.Check},
			{Key: "load", Label: "Загрузить", Restricted: true, Validate: loaders.Validate, Background: loaders.Load},
		},
	})
}

type partRules struct{ information.Declared }

func (r partRules) Edit(ctx context.Context, original, record information.Record) error {
	if record != nil {
		reads, ok := readaccess.FromContext(ctx)
		if !ok {
			return apperror.NewForbidden("Нет доступа к правилам замен")
		}
		switch row := record.(type) {
		case *parts.Cross:
			if err := row.Normalize(); err != nil {
				return err
			}
		case *parts.Fitment:
			if err := row.Normalize(); err != nil {
				return err
			}
			if err := checkModel(ctx, reads, row.ModelID, row.TrimID); err != nil {
				return err
			}
		}
		if err := reads.CheckRegisterRecord(ctx, r.Schema().Key, record); err != nil {
			return err
		}
	}
	return r.Declared.Edit(ctx, original, record)
}

func checkModel(ctx context.Context, reads *readaccess.Service, model, trim id.ID) error {
	if !id.IsNil(model) {
		if _, err := reads.ReadOne(ctx, "vehicle_model", model); err != nil {
			return err
		}
	}
	if id.IsNil(trim) {
		return nil
	}
	if err := reads.RequireFields(ctx, "vehicle_trim", "owner_id"); err != nil {
		return err
	}
	row, err := reads.ReadOne(ctx, "vehicle_trim", trim)
	if err != nil {
		return err
	}
	if row.Fields["ownerId"] != model {
		return apperror.NewValidation("Выберите модель этой комплектации")
	}
	return nil
}

type partQuery struct {
	Brand   string `json:"brand" meta:"label:Бренд" binding:"required,max=200"`
	Article string `json:"article" meta:"label:Артикул" binding:"required,max=500"`
	ModelID id.ID  `json:"modelId,omitempty" meta:"label:Модель,ref:vehicle_model"`
	TrimID  id.ID  `json:"trimId,omitempty" meta:"label:Комплектация,ref:vehicle_trim"`
}

type partRow struct {
	Brand     string           `json:"brand"`
	Article   string           `json:"article"`
	Kind      string           `json:"kind"`
	Source    string           `json:"source"`
	Priority  int              `json:"priority"`
	Bilateral bool             `json:"bilateral"`
	Reverse   bool             `json:"reverse"`
	Fitment   parts.Assessment `json:"fitment"`
}

func findParts(ctx context.Context, q partQuery) (processing.Result, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return processing.Result{}, apperror.NewForbidden("Нет доступа к правилам замен")
	}
	if err := checkModel(ctx, reads, q.ModelID, q.TrimID); err != nil {
		return processing.Result{}, err
	}
	article, err := parts.Article(q.Article)
	if err != nil {
		return processing.Result{}, err
	}
	spelling := part_brand.Spelling(q.Brand)
	if spelling == "" {
		return processing.Result{}, apperror.NewValidation("Укажите бренд")
	}
	brands, err := parts_repo.Brands(ctx, reads, spelling)
	if err != nil {
		return processing.Result{}, err
	}
	from := parts.Part{BrandID: brands[spelling], Article: article}
	if id.IsNil(from.BrandID) {
		return processing.Result{}, apperror.NewValidation("Бренд не найден. Проверьте название или синоним")
	}
	rules, err := parts_repo.Crosses(ctx, reads, from)
	if err != nil {
		return processing.Result{}, err
	}
	matches := parts.Matches(from, rules)
	keys := make([]parts.Part, 1, len(matches)+1)
	ids := make([]id.ID, 1, len(matches)+1)
	keys[0], ids[0] = from, from.BrandID
	for _, m := range matches {
		keys = append(keys, m.Part)
		ids = append(ids, m.BrandID)
	}
	visible, err := reads.ReadIDs(ctx, "part_brand", ids)
	if err != nil {
		return processing.Result{}, err
	}
	names := make(map[id.ID]string, len(visible))
	for _, b := range visible {
		names[b.ID], _ = b.Fields["name"].(string)
	}
	if names[from.BrandID] == "" {
		return processing.Result{}, apperror.NewForbidden("Бренд недоступен")
	}
	fits, err := parts_repo.Fitments(ctx, reads, keys, q.ModelID, q.TrimID)
	if err != nil {
		return processing.Result{}, err
	}
	view := func(k parts.Part) partRow {
		return partRow{Brand: names[k.BrandID], Article: k.Article, Fitment: parts.Assess(k, q.ModelID, q.TrimID, fits[k])}
	}
	rows := make([]partRow, 1, len(keys))
	rows[0] = view(from)
	for _, m := range matches {
		if names[m.BrandID] == "" {
			continue
		}
		r := view(m.Part)
		r.Kind, r.Source, r.Priority, r.Bilateral, r.Reverse = m.Kind, m.Source, m.Priority, m.Bilateral, m.Reverse
		rows = append(rows, r)
	}
	return processing.Output("Найдено замен — "+strconv.Itoa(len(rows)-1), rows)
}
