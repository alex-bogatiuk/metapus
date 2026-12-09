package registerimport

import (
	"bytes"
	"context"
	"fmt"
	"io"
)

func equalHash(left, right []byte) bool { return bytes.Equal(left, right) }

// chunkReader keeps a single database chunk in memory and lends no
// connection to the parser between reads.
type chunkReader struct {
	ctx     context.Context
	jobs    Jobs
	job     Job
	index   int
	pending []byte
}

func (r *chunkReader) Read(dst []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	if len(r.pending) == 0 {
		if r.index == r.job.Chunks {
			return 0, io.EOF
		}
		chunk, err := r.jobs.Chunk(r.ctx, r.job.ID, r.index)
		if err != nil {
			return 0, fmt.Errorf("read import chunk: %w", err)
		}
		r.index++
		r.pending = chunk
	}
	n := copy(dst, r.pending)
	r.pending = r.pending[n:]
	return n, nil
}
