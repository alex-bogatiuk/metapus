// Package tempfile manages bounded, user-owned uploads without requiring a queued operation.
package tempfile

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

const ChunkSize = 4 << 20
const MaxSize = 1 << 30

type File struct {
	FileID id.ID
	Name   string
	Size   int64
	Hash   []byte
	Chunks int
}

type Store interface {
	CreateFile(context.Context, File, id.ID) error
	Put(ctx context.Context, uid id.ID, n int, hash, data []byte) error
	HasAllChunks(context.Context, File) (bool, error)
	Chunk(ctx context.Context, uid id.ID, n int) ([]byte, error)
}

type Repository interface {
	Store
	LockOwned(context.Context, id.ID, id.ID) (File, error)
	// FindOwned reads the owner's file without a lock, so a read-only
	// transaction can use it. The file may belong to an operation by now.
	FindOwned(context.Context, id.ID, id.ID) (File, error)
}

func Owner(ctx context.Context) (id.ID, error) {
	if u := appctx.GetUser(ctx); u != nil {
		if uid, err := id.Parse(u.UserID); err == nil && !id.IsNil(uid) {
			return uid, nil
		}
	}
	return id.ID{}, apperror.NewForbidden("Не удалось определить пользователя")
}

func Describe(name string, size int64, hash string, limit int64) (File, error) {
	if strings.TrimSpace(name) == "" || strings.ContainsRune(name, 0) || size <= 0 || size > min(limit, MaxSize) {
		return File{}, invalid("Недопустимый размер или имя файла")
	}
	sum, err := digest(hash)
	if err != nil {
		return File{}, err
	}
	return File{FileID: id.New(), Name: name, Size: size, Hash: sum, Chunks: int((size + ChunkSize - 1) / ChunkSize)}, nil
}

func invalid(message string) error { return apperror.NewBusinessRule(apperror.CodeValidation, message) }

func digest(value string) ([]byte, error) {
	hash, err := hex.DecodeString(value)
	if err != nil || len(hash) != sha256.Size {
		return nil, invalid("Некорректный SHA-256")
	}
	return hash, nil
}

func Put(ctx context.Context, store Store, file File, n int, content []byte, sha string) error {
	if n < 0 || n >= file.Chunks {
		return invalid("Номер части вне диапазона")
	}
	if int64(len(content)) != min(int64(ChunkSize), file.Size-int64(n)*ChunkSize) {
		return invalid("Неверный размер части")
	}
	expected, err := digest(sha)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(content)
	if !bytes.Equal(sum[:], expected) {
		return invalid("SHA-256 части не совпадает")
	}
	return store.Put(ctx, file.FileID, n, expected, content)
}

func Reader(ctx context.Context, store Store, file File) io.Reader {
	return &chunkReader{ctx: ctx, store: store, file: file}
}

// chunkReader keeps a single database chunk in memory and lends no
// connection to the parser between reads.
type chunkReader struct {
	ctx     context.Context
	store   Store
	file    File
	index   int
	pending []byte
}

func (r *chunkReader) Read(dst []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	if len(r.pending) == 0 {
		if r.index == r.file.Chunks {
			return 0, io.EOF
		}
		chunk, err := r.store.Chunk(r.ctx, r.file.FileID, r.index)
		if err != nil {
			return 0, fmt.Errorf("read temporary file chunk: %w", err)
		}
		r.index++
		r.pending = chunk
	}
	n := copy(dst, r.pending)
	r.pending = r.pending[n:]
	return n, nil
}
