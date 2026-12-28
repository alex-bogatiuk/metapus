// Package parts imports one table of substitutions or fitments per atomic job.
package parts

import (
	"context"
	"errors"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/part_brand"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/parts"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/parts_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/importing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/operation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/information"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

type Params struct {
	File id.ID `json:"file" meta:"label:Файл правил,type:file" binding:"required"`
}

const (
	_crossHeader = "бренд;артикул;бренд аналога;артикул аналога;тип аналога;двусторонняя замена;источник;приоритет"
	_fitHeader   = "бренд;артикул;модель;комплектация;подходит;примечание"
	_limit       = 200_000
)

// A bulk upsert cannot authorize just the incoming row: it could overwrite
// a hidden record. Leave row-restricted edits to the optimistic editor.
func Validate(ctx context.Context, _ Params) error {
	reads, ok := readaccess.FromContext(ctx)
	user := appctx.GetUser(ctx)
	if !ok || user == nil {
		return apperror.NewForbidden("Нет доступа к загрузке правил")
	}
	for _, reg := range []information.Declared{parts.Crosses, parts.Fitments} {
		key := reg.Schema().Key
		if !user.IsAdmin && !slices.Contains(user.Permissions, "register:"+key+":update") {
			return apperror.NewForbidden("Нет права изменять кроссы и применяемость")
		}
		if len(security.GetApplicableRules(ctx, key, "read")) > 0 || len(security.GetApplicableRules(ctx, key, "update")) > 0 {
			return apperror.NewForbidden("При ограничениях на отдельные записи используйте редактор регистра")
		}
		if err := reads.CheckRegisterRecord(ctx, key, reg.Schema().RecordZero()); err != nil {
			return err
		}
	}
	return nil
}

func Check(ctx context.Context, run operation.Run[Params]) (processing.Result, error) {
	return process(ctx, run, false)
}

func Load(ctx context.Context, run operation.Run[Params]) (processing.Result, error) {
	return process(ctx, run, true)
}

func process(ctx context.Context, run operation.Run[Params], write bool) (processing.Result, error) {
	if err := Validate(ctx, run.Options); err != nil {
		return processing.Result{}, err
	}
	reads, _ := readaccess.FromContext(ctx)
	_, sheet, err := importing.OpenTemporary(ctx, run.Options.File, run.File)
	if err != nil {
		return processing.Result{}, err
	}
	defer func() { _ = sheet.Close() }()
	header := slices.Clone(sheet.Header())
	for i, h := range header {
		header[i] = strings.ToLower(strings.TrimSpace(h))
	}
	cross := slices.Equal(header, strings.Split(_crossHeader, ";"))
	if !cross && !slices.Equal(header, strings.Split(_fitHeader, ";")) {
		return processing.Result{}, apperror.NewValidation("Проверьте заголовки и порядок колонок по образцу")
	}
	refs := dictionary{}
	refs.brands, err = parts_repo.Brands(ctx, reads, "")
	if err != nil {
		return processing.Result{}, err
	}
	if cross {
		return importRows(ctx, run, sheet, write, parts.Crosses, refs.cross)
	}
	if err := refs.vehicles(ctx, reads); err != nil {
		return processing.Result{}, err
	}
	return importRows(ctx, run, sheet, write, parts.Fitments, refs.fitment)
}

func importRows[R any, K comparable](ctx context.Context, run operation.Run[Params], sheet importing.Sheet, write bool, reg *information.Register[R], parse func([]string) (R, K, error)) (processing.Result, error) {
	rows := make([]R, 0, 1024)
	seen := make(map[K]int)
	problems := &operation.RowErrors{Message: "Исправьте ошибки в файле. Записи не изменены"}
	total := 0
	run.Advance(func(p *operation.Progress) { p.Phase = "Проверка строк" })
	for {
		line, cells, err := sheet.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return processing.Result{}, err
		}
		total++
		if total > _limit {
			return processing.Result{}, apperror.NewValidation("Разделите файл на части по 200 000 строк или меньше")
		}
		if total%1000 == 0 {
			run.Advance(func(p *operation.Progress) { p.Rows = int64(total) })
			if err := ctx.Err(); err != nil {
				return processing.Result{}, err
			}
		}
		// Sheet supplies trimmed cells padded to the header width.
		var issue string
		row, key, err := parse(cells)
		if err != nil {
			app, ok := apperror.AsAppError(err)
			if !ok {
				return processing.Result{}, err
			}
			issue = app.Message
		} else if prev, ok := seen[key]; ok {
			issue = "Повтор ключа из строки " + strconv.Itoa(prev)
		} else {
			seen[key] = line
			if write {
				rows = append(rows, row)
			}
		}
		if issue != "" {
			problems.Count++
			if len(problems.Rows) < 1000 {
				problems.Rows = append(problems.Rows, operation.RowError{Line: line, Message: issue, Code: "INVALID_RULE"})
			}
		}
	}
	run.Advance(func(p *operation.Progress) { p.Rows = int64(total) })
	if problems.Count > 0 {
		return processing.Result{}, problems
	}
	if total == 0 {
		return processing.Result{}, apperror.NewValidation("Нет строк для загрузки")
	}
	action := "Проверено строк"
	if write {
		run.Advance(func(p *operation.Progress) { p.Phase = "Запись правил" })
		result, err := reg.Load(ctx, func(yield func(R, error) bool) {
			for _, r := range rows {
				if !yield(r, nil) {
					return
				}
			}
		})
		if err != nil {
			return processing.Result{}, err
		}
		run.Advance(func(p *operation.Progress) { p.Applied = result.Written })
		action = "Загружено строк"
	}
	return processing.Result{Message: reg.Schema().Label + ". " + action + " — " + strconv.Itoa(total)}, nil
}

type dictionary struct {
	brands        map[string]id.ID
	models, trims map[reference]id.ID
}
type reference struct {
	owner id.ID
	name  string
}

func (d *dictionary) vehicles(ctx context.Context, reads *readaccess.Service) error {
	d.models = map[reference]id.ID{}
	d.trims = map[reference]id.ID{}
	for _, catalog := range []string{"vehicle_model", "vehicle_trim"} {
		if err := reads.RequireFields(ctx, catalog, "name", "code", "owner_id"); err != nil {
			return err
		}
		records, err := parts_repo.Candidates(ctx, reads, catalog, "")
		if err != nil {
			return err
		}
		for _, r := range records {
			lookup := d.models
			owner := id.Nil()
			if catalog == "vehicle_trim" {
				lookup = d.trims
				owner, _ = r.Fields["ownerId"].(id.ID)
			}
			name, _ := r.Fields["name"].(string)
			code, _ := r.Fields["code"].(string)
			for _, value := range []string{name, code, r.ID.String()} {
				if value == "" {
					continue
				}
				key := reference{owner, strings.ToLower(value)}
				if old, ok := lookup[key]; ok && old != r.ID {
					lookup[key] = id.Nil()
				} else {
					lookup[key] = r.ID
				}
			}
		}
	}
	return nil
}

func flag(s string) (bool, error) {
	switch strings.ToLower(s) {
	case "да", "1":
		return true, nil
	case "нет", "0":
		return false, nil
	}
	return false, apperror.NewValidation("Укажите «Да» или «Нет» явно")
}

type crossKey struct {
	from, to parts.Part
	source   string
}

func (d dictionary) cross(c []string) (parts.Cross, crossKey, error) {
	row := parts.Cross{BrandID: d.brands[part_brand.Spelling(c[0])], Article: c[1], TargetBrandID: d.brands[part_brand.Spelling(c[2])], TargetArticle: c[3], Kind: c[4], Source: c[6]}
	if id.IsNil(row.BrandID) || id.IsNil(row.TargetBrandID) {
		return row, crossKey{}, apperror.NewValidation("Проверьте оба бренда и их синонимы")
	}
	both, err := flag(c[5])
	if err != nil {
		return row, crossKey{}, err
	}
	row.Bilateral = both
	value, err := strconv.ParseUint(c[7], 10, 16)
	if err == nil {
		row.Priority = types.Quantity(int64(value) * types.QuantityScale)
	}
	if err := row.Normalize(); err != nil {
		return row, crossKey{}, err
	}
	return row, crossKey{parts.Part{BrandID: row.BrandID, Article: row.Article}, parts.Part{BrandID: row.TargetBrandID, Article: row.TargetArticle}, row.Source}, nil
}

type fitKey struct {
	part        parts.Part
	model, trim id.ID
}

func (d dictionary) fitment(c []string) (parts.Fitment, fitKey, error) {
	row := parts.Fitment{BrandID: d.brands[part_brand.Spelling(c[0])], Article: c[1], ModelID: d.models[reference{name: strings.ToLower(c[2])}], Note: c[5]}
	if id.IsNil(row.BrandID) {
		return row, fitKey{}, apperror.NewValidation("Проверьте бренд и его синонимы")
	}
	if id.IsNil(row.ModelID) {
		return row, fitKey{}, apperror.NewValidation("Модель не найдена или неоднозначна. Укажите её уникальный код или UUID")
	}
	if c[3] != "" {
		row.TrimID = d.trims[reference{row.ModelID, strings.ToLower(c[3])}]
		if id.IsNil(row.TrimID) {
			return row, fitKey{}, apperror.NewValidation("Не найдена однозначная комплектация этой модели")
		}
	}
	fits, err := flag(c[4])
	if err != nil {
		return row, fitKey{}, err
	}
	row.Fits = fits
	if err := row.Normalize(); err != nil {
		return row, fitKey{}, err
	}
	return row, fitKey{parts.Part{BrandID: row.BrandID, Article: row.Article}, row.ModelID, row.TrimID}, nil
}
