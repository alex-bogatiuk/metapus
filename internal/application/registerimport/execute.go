package registerimport

import (
	"context"
	"crypto/sha256"
	"errors"
	"hash"
	"io"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
)

func (w *Worker) runData(ctx context.Context, job Job, p *attemptProgress, stopMonitor func()) (Outcome, error) {
	principal, err := w.Principal(ctx, job.Author)
	if err != nil || !Allowed(principal, job.Key) {
		return Outcome{}, apperror.NewForbidden("У автора нет права на загрузку регистра")
	}
	if w.FieldOptions != nil {
		principal, err = w.FieldOptions.Rebind(principal)
		if err != nil {
			return Outcome{}, err
		}
	}
	plan, err := w.Service.plan(principal, job)
	if err != nil {
		return Outcome{}, err
	}
	var out Outcome
	err = w.Service.transaction(principal, func(txCtx context.Context) error {
		stage, err := w.Stage(txCtx, plan)
		if err != nil {
			return err
		}
		checkpoint := func() error { return p.publish(ctx) }
		positions, err := w.load(txCtx, job, plan, stage, p)
		if err != nil {
			return err
		}
		p.advance(func(p *Progress) { p.Phase = "resolving" })
		if err := checkpoint(); err != nil {
			return err
		}
		if err := stage.Resolve(txCtx, checkpoint); err != nil {
			return err
		}
		if err := w.barrier(txCtx, job, AfterResolve); err != nil {
			return err
		}
		p.advance(func(p *Progress) { p.Phase = "checking" })
		if err := checkpoint(); err != nil {
			return err
		}
		if err := stage.Check(txCtx); err != nil {
			return err
		}
		invalid, err := collectErrors(txCtx, stage, positions, &out, p)
		if invalid || err != nil {
			return err
		}
		if err := w.barrier(txCtx, job, BeforeApply); err != nil {
			return err
		}
		if err := checkpoint(); err != nil {
			return err
		}
		if job.Options.DryRun {
			out = Outcome{Status: Checked}
			out.Result, err = stage.Forecast(txCtx)
			if err != nil {
				return err
			}
			if err := w.barrier(txCtx, job, BeforeFinish); err != nil {
				return err
			}
			return rollbackData{}
		}
		p.advance(func(p *Progress) { p.Phase = "applying" })
		if err := checkpoint(); err != nil {
			return err
		}
		if err := stage.Lock(txCtx); err != nil {
			return err
		}
		if w.FieldOptions != nil {
			applyCtx, err := w.FieldOptions.Rebind(txCtx)
			if err != nil {
				return err
			}
			if _, err := w.Service.schema(applyCtx, job.Key); err != nil {
				return err
			}
			txCtx = applyCtx
		}
		if err := stage.Recheck(txCtx, checkpoint); err != nil {
			return err
		}
		if invalid, err := collectErrors(txCtx, stage, positions, &out, p); invalid || err != nil {
			return err
		}
		out = Outcome{Status: Completed}
		out.Result, err = stage.Apply(txCtx, BatchSize, func(written int64) error {
			p.advance(func(p *Progress) { p.Applied += written })
			if err := checkpoint(); err != nil {
				return err
			}
			return w.barrier(txCtx, job, AfterBatch)
		})
		if err != nil {
			return err
		}
		if err := w.barrier(txCtx, job, BeforeFinish); err != nil {
			return err
		}
		stopMonitor()
		out.Progress = p.snapshot()
		ok, err := w.Attempts.Finish(txCtx, job, out)
		if err != nil {
			return err
		}
		if !ok {
			return ErrOwnership
		}
		return w.barrier(txCtx, job, AfterFinish)
	})
	if err != nil && p.snapshot().Phase == "applying" && w.ClassifyApplyError != nil {
		err = w.ClassifyApplyError(err)
	}
	return out, err
}

func collectErrors(ctx context.Context, stage Stage, positions []int, out *Outcome, p *attemptProgress) (bool, error) {
	count, rows, err := stage.Errors(ctx, positions)
	if err != nil || count == 0 {
		return false, err
	}
	p.advance(func(p *Progress) { p.ErrorCount = count })
	*out = Outcome{Status: Failed, Code: "ROW_ERRORS", Message: "В файле есть ошибки", Errors: rows}
	return true, rollbackData{}
}

type meteredReader struct {
	source   io.Reader
	hash     hash.Hash
	progress *attemptProgress
}

func (r meteredReader) Read(dst []byte) (int, error) {
	n, err := r.source.Read(dst)
	_, _ = r.hash.Write(dst[:n])
	r.progress.bytes.Add(int64(n))
	return n, err
}

func (w *Worker) openVerified(ctx context.Context, job Job, p *attemptProgress) (File, error) {
	open := func() io.Reader { return &chunkReader{ctx: ctx, jobs: w.Service.jobs, job: job} }
	source := meteredReader{source: open(), hash: sha256.New(), progress: p}
	verify := func() error {
		if p.bytes.Load() != job.Size || !equalHash(source.hash.Sum(nil), job.Hash) {
			return apperror.NewBusinessRule("FILE_HASH_MISMATCH", "SHA-256 файла не совпадает")
		}
		return nil
	}
	file, err := w.Open(ctx, job.Name, source, func() (io.Reader, error) {
		if err := verify(); err != nil {
			return nil, err
		}
		return open(), nil
	})
	if err != nil {
		return nil, err
	}
	if err := verify(); err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}

func (w *Worker) load(ctx context.Context, job Job, plan Plan, stage Stage, p *attemptProgress) ([]int, error) {
	file, err := w.openVerified(ctx, job, p)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	line, cells, err := file.Next()
	if errors.Is(err, io.EOF) {
		return nil, apperror.NewBusinessRule("EMPTY_FILE", "В файле нет строк данных")
	}
	if err != nil {
		return nil, err
	}
	positions, err := plan.positions(file.Header())
	if err != nil {
		return nil, err
	}
	batch := make([]Row, 0, BatchSize)
	var rowErrors []RowError
	var count int64
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		if err := stage.Copy(ctx, batch, rowErrors); err != nil {
			return err
		}
		count += int64(len(batch))
		p.advance(func(p *Progress) {
			p.Rows = count
			p.ErrorCount += int64(len(rowErrors))
		})
		if err := p.publish(p.ctx); err != nil {
			return err
		}
		batch, rowErrors = batch[:0], rowErrors[:0]
		return w.barrier(ctx, job, AfterBatch)
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		row, issues := plan.parseRow(line, cells, positions)
		batch = append(batch, row)
		rowErrors = append(rowErrors, issues...)
		if len(batch) == cap(batch) {
			if err := flush(); err != nil {
				return nil, err
			}
		}
		line, cells, err = file.Next()
		if errors.Is(err, io.EOF) {
			return positions, flush()
		}
		if err != nil {
			return nil, err
		}
	}
}
