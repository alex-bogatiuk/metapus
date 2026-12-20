package tempfile

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
)

type Service struct{ repo Repository }

func New(repo Repository) *Service { return &Service{repo: repo} }

func (s *Service) Create(ctx context.Context, name string, size int64, sha string) (File, error) {
	owner, err := Owner(ctx)
	if err != nil {
		return File{}, err
	}
	file, err := Describe(name, size, sha, MaxSize)
	if err != nil {
		return File{}, err
	}
	return file, s.repo.CreateFile(ctx, file, owner)
}

func (s *Service) withFile(ctx context.Context, uid id.ID, fn func(context.Context, File) error) error {
	owner, err := Owner(ctx)
	if err != nil {
		return err
	}
	return tenant.ContextTxManager{}.RunInTransaction(ctx, func(ctx context.Context) error {
		file, err := s.repo.LockOwned(ctx, uid, owner)
		if err != nil {
			return err
		}
		return fn(ctx, file)
	})
}

func (s *Service) Put(ctx context.Context, uid id.ID, n int, data []byte, sha string) error {
	return s.withFile(ctx, uid, func(ctx context.Context, file File) error {
		return Put(ctx, s.repo, file, n, data, sha)
	})
}

// Read streams an unattached file under the owner's lock. Only use the reader
// inside consume. The transaction rolls back on incomplete or corrupt data.
func (s *Service) Read(ctx context.Context, uid id.ID, consume func(context.Context, File, io.Reader) error) error {
	return s.withFile(ctx, uid, func(ctx context.Context, file File) error {
		return ReadVerified(ctx, s.repo, file, func(r io.Reader) error { return consume(ctx, file, r) })
	})
}

func ReadVerified(ctx context.Context, store Store, file File, consume func(io.Reader) error) error {
	ok, err := store.HasAllChunks(ctx, file)
	if err != nil {
		return err
	}
	if !ok {
		return invalid("Загружены не все части файла")
	}
	hash := sha256.New()
	stream := io.TeeReader(Reader(ctx, store, file), hash)
	if err := consume(stream); err != nil {
		return err
	}
	if _, err := io.Copy(io.Discard, stream); err != nil {
		return err
	}
	if !bytes.Equal(hash.Sum(nil), file.Hash) {
		return apperror.NewBusinessRule("FILE_HASH_MISMATCH", "SHA-256 файла не совпадает")
	}
	return nil
}
