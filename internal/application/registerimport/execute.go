package registerimport

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"hash"
	"io"

	"github.com/alex-bogatiuk/metapus/internal/application/tempfile"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
)

func (w *Worker) runData(ctx context.Context, job Job, p *progress) (Outcome, error) {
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
		checkpoint := func() error { return p.Publish() }
		positions, err := w.load(txCtx, job, plan, stage, p)
		if err != nil {
			return err
		}
		p.Advance(func(p *Progress) { p.Phase = "resolving" })
		if err := checkpoint(); err != nil {
			return err
		}
		if err := stage.Resolve(txCtx, checkpoint); err != nil {
			return err
		}
		if err := w.barrier(txCtx, job, AfterResolve); err != nil {
			return err
		}
		p.Advance(func(p *Progress) { p.Phase = "checking" })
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
		p.Advance(func(p *Progress) { p.Phase = "applying" })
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
			p.Advance(func(p *Progress) { p.Applied += written })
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
		if err := p.Complete(txCtx, out.Result); err != nil {
			return err
		}
		return w.barrier(txCtx, job, AfterFinish)
	})
	if errors.Is(err, rollbackData{}) {
		return out, nil
	}
	if err != nil && p.Snapshot().Phase == "applying" && w.ClassifyApplyError != nil {
		err = w.ClassifyApplyError(err)
	}
	return out, err
}

func collectErrors(ctx context.Context, stage Stage, positions []int, out *Outcome, p *progress) (bool, error) {
	count, rows, err := stage.Errors(ctx, positions)
	if err != nil || count == 0 {
		return false, err
	}
	p.Advance(func(p *Progress) { p.ErrorCount = count })
	*out = Outcome{Status: Failed, Code: "ROW_ERRORS", Message: "В файле есть ошибки", Errors: rows}
	return true, rollbackData{}
}

type meteredReader struct {
	source   io.Reader
	hash     hash.Hash
	progress *progress
}

func (r meteredReader) Read(dst []byte) (int, error) {
	n, err := r.source.Read(dst)
	_, _ = r.hash.Write(dst[:n])
	r.progress.AddBytes(int64(n))
	return n, err
}

func (w *Worker) openVerified(ctx context.Context, job Job, p *progress) (File, error) {
	open := func() io.Reader { return tempfile.Reader(ctx, w.Service.jobs, job.File) }
	source := meteredReader{source: open(), hash: sha256.New(), progress: p}
	verify := func() error {
		if p.Snapshot().Bytes != job.Size || !bytes.Equal(source.hash.Sum(nil), job.Hash) {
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

func (w *Worker) load(ctx context.Context, job Job, plan Plan, stage Stage, p *progress) ([]int, error) {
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
		p.Advance(func(p *Progress) {
			p.Rows = count
			p.ErrorCount += int64(len(rowErrors))
		})
		if err := p.Publish(); err != nil {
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
