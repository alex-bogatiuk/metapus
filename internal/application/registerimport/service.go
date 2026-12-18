package registerimport

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
)

type Service struct {
	jobs        Jobs
	transaction Transaction
	open        OpenFile
	catalog     CatalogLookup
	schemas     map[string]*information.Schema
}

func NewService(jobs Jobs, transaction Transaction, open OpenFile, catalog CatalogLookup, registers []information.Declared) *Service {
	schemas := make(map[string]*information.Schema, len(registers))
	for _, register := range registers {
		if schema := register.Schema(); schema.Import {
			schemas[schema.Key] = schema
		}
	}
	return &Service{jobs: jobs, transaction: transaction, open: open, catalog: catalog, schemas: schemas}
}

func Allowed(ctx context.Context, key string) bool {
	user := appctx.GetUser(ctx)
	if user == nil {
		return false
	}
	if user.IsAdmin {
		return true
	}
	permission := Permission(key)
	for _, code := range user.Permissions {
		if code == permission {
			return true
		}
	}
	return false
}

func IsAuthor(ctx context.Context, job Job) bool {
	user := appctx.GetUser(ctx)
	return user != nil && user.UserID == job.Author.String()
}

func CanSeeDetails(ctx context.Context, job Job) bool {
	user := appctx.GetUser(ctx)
	return user != nil && (user.IsAdmin || IsAuthor(ctx, job))
}

// Registers lists the importable registers the user may load, by label.
func (s *Service) Registers(ctx context.Context) []Register {
	registers := make([]Register, 0, len(s.schemas))
	for key, schema := range s.schemas {
		if Allowed(ctx, key) && !options.HasHidden(ctx, key) {
			registers = append(registers, Register{Key: key, Label: schema.Label, Periodicity: schema.Periodicity})
		}
	}
	slices.SortFunc(registers, func(a, b Register) int {
		return cmp.Or(strings.Compare(a.Label, b.Label), strings.Compare(a.Key, b.Key))
	})
	return registers
}

func (s *Service) schema(ctx context.Context, key string) (*information.Schema, error) {
	if !Allowed(ctx, key) {
		return nil, apperror.NewForbidden("Нет права на загрузку регистра")
	}
	schema, ok := s.schemas[key]
	if !ok {
		return nil, apperror.NewNotFound("register", key)
	}
	// Every dimension is part of the import key. Never infer a missing key component.
	if options.HasHidden(ctx, key) {
		return nil, apperror.NewValidation("Для загрузки нужны все измерения регистра")
	}
	return schema, nil
}

func (s *Service) Fields(ctx context.Context, key string) (Fields, error) {
	schema, err := s.schema(ctx, key)
	if err != nil {
		return Fields{}, err
	}
	return s.fields(schema), nil
}

func digest(value string) ([]byte, error) {
	hash, err := hex.DecodeString(value)
	if err != nil || len(hash) != sha256.Size {
		return nil, invalid("Некорректный SHA-256")
	}
	return hash, nil
}

func (s *Service) Create(ctx context.Context, key, name string, size int64, hash string) (Job, error) {
	if _, err := s.schema(ctx, key); err != nil {
		return Job{}, err
	}
	limit := int64(MaxFileSize)
	switch strings.ToLower(filepath.Ext(name)) {
	case ".xlsx":
		limit = MaxWorkbookSize
	case ".csv", ".txt":
	default:
		return Job{}, invalid("Загрузить можно файл XLSX или CSV")
	}
	if strings.TrimSpace(name) == "" || strings.ContainsRune(name, 0) || size <= 0 || size > limit {
		return Job{}, invalid("Недопустимый размер или имя файла")
	}
	sum, err := digest(hash)
	if err != nil {
		return Job{}, err
	}
	author, err := id.Parse(appctx.GetUser(ctx).UserID)
	if err != nil {
		return Job{}, apperror.NewForbidden("Нет автора загрузки")
	}
	job := Job{ID: id.New(), Key: key, Author: author, Name: name, Size: size,
		Hash: sum, Chunks: int((size + ChunkSize - 1) / ChunkSize), Status: Uploading}
	return job, s.jobs.Create(ctx, job)
}

func (s *Service) job(ctx context.Context, uid id.ID, lock, author bool) (Job, error) {
	job, err := s.jobs.Get(ctx, uid, lock)
	if err != nil {
		return Job{}, err
	}
	if !Allowed(ctx, job.Key) || (author && !IsAuthor(ctx, job)) {
		return Job{}, apperror.NewForbidden("Нет доступа к загрузке")
	}
	return job, nil
}

func (s *Service) uploading(ctx context.Context, uid id.ID, lock bool) (Job, error) {
	job, err := s.job(ctx, uid, lock, true)
	if err == nil {
		_, err = s.schema(ctx, job.Key)
	}
	if err == nil && job.Status != Uploading {
		err = apperror.NewConflict("Приём частей файла завершён")
	}
	return job, err
}

func (s *Service) Put(ctx context.Context, uid id.ID, n int, content []byte, sha string) error {
	return s.transaction(ctx, func(ctx context.Context) error {
		job, err := s.uploading(ctx, uid, true)
		if err != nil {
			return err
		}
		if n < 0 || n >= job.Chunks {
			return invalid("Номер части вне диапазона")
		}
		if int64(len(content)) != min(int64(ChunkSize), job.Size-int64(n)*ChunkSize) {
			return invalid("Неверный размер части")
		}
		expected, err := digest(sha)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(content)
		if !equalHash(sum[:], expected) {
			return invalid("SHA-256 части не совпадает")
		}
		return s.jobs.Put(ctx, uid, n, expected, content)
	})
}

func (s *Service) requireChunks(ctx context.Context, job Job) error {
	ok, err := s.jobs.HasAllChunks(ctx, job)
	if err == nil && !ok {
		return invalid("Загружены не все части файла")
	}
	return err
}

func (s *Service) Preview(ctx context.Context, uid id.ID) (Preview, error) {
	var preview Preview
	err := s.transaction(ctx, func(ctx context.Context) error {
		job, err := s.uploading(ctx, uid, true)
		if err != nil {
			return err
		}
		if err := s.requireChunks(ctx, job); err != nil {
			return err
		}
		file, err := s.open(ctx, job.Name, &chunkReader{ctx: ctx, jobs: s.jobs, job: job})
		if err != nil {
			return err
		}
		defer func() { _ = file.Close() }()
		preview = Preview{Headers: file.Header(), Mapping: suggest(file.Header(), s.fields(s.schemas[job.Key]).Columns)}
		for range 10 {
			_, cells, err := file.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return err
			}
			preview.Rows = append(preview.Rows, cells)
		}
		return nil
	})
	return preview, err
}

func (s *Service) Start(ctx context.Context, uid id.ID, opts Options) error {
	return s.transaction(ctx, func(ctx context.Context) error {
		job, err := s.uploading(ctx, uid, true)
		if err != nil {
			return err
		}
		job.Options = opts
		if _, err := s.plan(ctx, job); err != nil {
			return err
		}
		if err := s.requireChunks(ctx, job); err != nil {
			return err
		}
		return s.jobs.Start(ctx, job)
	})
}

func (s *Service) Cancel(ctx context.Context, uid id.ID) error {
	return s.transaction(ctx, func(ctx context.Context) error {
		job, err := s.job(ctx, uid, true, true)
		if err != nil {
			return err
		}
		switch job.Status {
		case Uploading, Queued, Running:
			return s.jobs.Cancel(ctx, job)
		default:
			return apperror.NewConflict("Загрузку уже нельзя отменить")
		}
	})
}

func (s *Service) Get(ctx context.Context, uid id.ID) (Job, error) {
	return s.job(ctx, uid, false, false)
}

func (s *Service) List(ctx context.Context, key string, offset, limit uint64) ([]Job, error) {
	if _, err := s.schema(ctx, key); err != nil {
		return nil, err
	}
	return s.jobs.List(ctx, key, offset, limit)
}

func (s *Service) Errors(ctx context.Context, uid id.ID, after, limit int) ([]RowError, error) {
	job, err := s.Get(ctx, uid)
	if err != nil {
		return nil, err
	}
	if !CanSeeDetails(ctx, job) {
		return nil, apperror.NewForbidden("Нет доступа к ошибкам загрузки")
	}
	return s.jobs.Errors(ctx, uid, after, limit)
}

func invalid(message string) *apperror.AppError {
	return apperror.NewBusinessRule(apperror.CodeValidation, message)
}
