package registerimport

import (
	"cmp"
	"context"
	"errors"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/application/tempfile"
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
	file, err := tempfile.Describe(name, size, hash, limit)
	if err != nil {
		return Job{}, err
	}
	author, err := tempfile.Owner(ctx)
	if err != nil {
		return Job{}, err
	}
	job := Job{ID: file.FileID, Key: key, Author: author, File: file, Status: Uploading}
	return job, s.transaction(ctx, func(ctx context.Context) error {
		if err := s.jobs.CreateFile(ctx, file, author); err != nil {
			return err
		}
		return s.jobs.Create(ctx, job)
	})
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
		return tempfile.Put(ctx, s.jobs, job.File, n, content, sha)
	})
}

func (s *Service) requireChunks(ctx context.Context, job Job) error {
	ok, err := s.jobs.HasAllChunks(ctx, job.File)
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
		file, err := s.open(ctx, job.Name, tempfile.Reader(ctx, s.jobs, job.File))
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
	// The upload ID is the stable key of the one allowed start. Authorize
	// every request, including a replay after the chunks have been removed.
	job, err := s.job(ctx, uid, false, true)
	if err != nil {
		return err
	}
	if _, err = s.schema(ctx, job.Key); err != nil {
		return err
	}
	_, err = operation.Submit(ctx, s.jobs.Commands(), job.Author, Kind, uid.String(), opts, func(tx context.Context) (id.ID, error) {
		current, err := s.uploading(tx, uid, true)
		if err != nil {
			return id.ID{}, err
		}
		current.Options = opts
		if _, err := s.plan(tx, current); err != nil {
			return id.ID{}, err
		}
		if err := s.requireChunks(tx, current); err != nil {
			return id.ID{}, err
		}
		return uid, s.jobs.Start(tx, current)
	})
	return err
}

func (s *Service) Cancel(ctx context.Context, uid id.ID) error {
	return s.transaction(ctx, func(ctx context.Context) error {
		job, err := s.job(ctx, uid, true, true)
		if err != nil {
			return err
		}
		switch job.Status {
		case Uploading, Queued, Running:
			return s.jobs.Cancel(ctx, job, job.Author)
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
