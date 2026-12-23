package registerimport

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/application/processing"
	"github.com/alex-bogatiuk/metapus/internal/application/tempfile"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
)

// execute stages the file and checks it. A load then writes the rows, or
// nothing if any of them has an error; a check only counts them.
func (l *Loader) execute(ctx context.Context, run operation.Run[Params], write bool) (processing.Result, error) {
	plan, err := l.plan(ctx, run.Options)
	if err != nil {
		return processing.Result{}, err
	}
	file, sheet, err := l.Open(ctx, run.Options.File, run.File)
	if err != nil {
		return processing.Result{}, err
	}
	defer func() { _ = sheet.Close() }()
	subject := fmt.Sprintf("«%s», %s", plan.Schema.Label, file.Name)
	stage, err := l.Stage(ctx, plan)
	if err != nil {
		return processing.Result{}, err
	}
	positions, err := read(ctx, run, plan, sheet, stage)
	if err != nil {
		return processing.Result{}, err
	}
	phase(run, "Поиск ссылок")
	if err := stage.Resolve(ctx, ctx.Err); err != nil {
		return processing.Result{}, err
	}
	phase(run, "Проверка")
	if err := stage.Check(ctx); err != nil {
		return processing.Result{}, err
	}
	if err := rowErrors(ctx, stage, positions, subject); err != nil {
		return processing.Result{}, err
	}
	if !write {
		result, err := stage.Forecast(ctx)
		if err != nil {
			return processing.Result{}, err
		}
		return processing.Output(fmt.Sprintf("%s: будет записано %d, удалено %d", subject, result.WouldWrite, result.WouldDelete), result)
	}
	phase(run, "Запись")
	if err := stage.Lock(ctx); err != nil {
		return processing.Result{}, err
	}
	// What the check relied on may have changed before the lock.
	ctx, err = l.Rebind(ctx)
	if err != nil {
		return processing.Result{}, err
	}
	if _, err := l.schema(ctx, plan.Schema.Key); err != nil {
		return processing.Result{}, err
	}
	if err := stage.Recheck(ctx, ctx.Err); err != nil {
		return processing.Result{}, err
	}
	if err := rowErrors(ctx, stage, positions, subject); err != nil {
		return processing.Result{}, err
	}
	result, err := stage.Apply(ctx, BatchSize, func(written int64) error {
		run.Advance(func(p *operation.Progress) { p.Applied += written })
		return ctx.Err()
	})
	if err != nil {
		return processing.Result{}, err
	}
	return processing.Output(fmt.Sprintf("%s: записано %d, удалено %d", subject, result.Written, result.Deleted), result)
}

func phase(run operation.Run[Params], name string) {
	run.Advance(func(p *operation.Progress) { p.Phase = name })
}

func rowErrors(ctx context.Context, stage Stage, positions []int, subject string) error {
	count, rows, err := stage.Errors(ctx, positions)
	if err != nil || count == 0 {
		return err
	}
	return &operation.RowErrors{Rows: rows, Count: count, Message: subject + ": в файле есть ошибки"}
}

// read stages the rows and answers where the file has the plan's fields.
func read(ctx context.Context, run operation.Run[Params], plan Plan, sheet tempfile.Sheet, stage Stage) ([]int, error) {
	phase(run, "Чтение файла")
	line, cells, err := sheet.Next()
	if errors.Is(err, io.EOF) {
		return nil, apperror.NewBusinessRule("EMPTY_FILE", "В файле нет строк данных")
	}
	if err != nil {
		return nil, err
	}
	positions, err := plan.positions(sheet.Header())
	if err != nil {
		return nil, err
	}
	batch := make([]Row, 0, BatchSize)
	var issues []operation.RowError
	flush := func() error {
		if err := stage.Copy(ctx, batch, issues); err != nil {
			return err
		}
		run.Advance(func(p *operation.Progress) {
			p.Rows += int64(len(batch))
			p.ErrorCount += int64(len(issues))
		})
		batch, issues = batch[:0], issues[:0]
		return ctx.Err()
	}
	for {
		row, found := plan.parseRow(line, cells, positions)
		batch = append(batch, row)
		issues = append(issues, found...)
		if len(batch) == cap(batch) {
			if err := flush(); err != nil {
				return nil, err
			}
		}
		line, cells, err = sheet.Next()
		if errors.Is(err, io.EOF) {
			if len(batch) > 0 {
				err = flush()
			} else {
				err = nil
			}
			return positions, err
		}
		if err != nil {
			return nil, err
		}
	}
}
