package attachment

import (
	"context"
	"fmt"
	"io"

	"github.com/alex-bogatiuk/metapus/internal/application/tempfile"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// Repository keeps the files in the database of the tenant.
type Repository interface {
	// LockObject keeps the object from being deleted, and its files from being
	// changed by others, until the transaction ends.
	LockObject(ctx context.Context, table string, object id.ID) error
	// Add makes an upload a file of the object under the ID of the upload,
	// which is gone afterwards.
	Add(ctx context.Context, object ObjectRef, file File, author id.ID) error
	// List gives the files in use, then the removed ones that can be restored.
	List(ctx context.Context, object ObjectRef) ([]File, error)
	Find(ctx context.Context, object ObjectRef, file id.ID) (File, error)
	CountInUse(ctx context.Context, object ObjectRef) (int, error)
	Remove(ctx context.Context, file, by id.ID) error
	Restore(ctx context.Context, file id.ID) error
	Chunk(ctx context.Context, file id.ID, n int) ([]byte, error)
}

// Owner is an entity whose objects have files.
type Owner struct {
	// Key and Table are those of the entity's Definition.
	Key, Table string
	// Read fails for whoever the card of the object does not open to.
	Read func(ctx context.Context, object id.ID) error
	// Change gives the object to whoever may update it.
	Change func(ctx context.Context, object id.ID) (any, error)
	// Protect, when set, names those of the files the object must keep, each
	// with the reason a person reads. It is asked under the lock of the object.
	Protect func(ctx context.Context, object any, files []id.ID) (map[id.ID]string, error)
}

// Service is the files of the objects of one entity.
type Service struct {
	owner   Owner
	repo    Repository
	uploads tempfile.Repository
	journal eventlog.Writer
}

func NewService(owner Owner, repo Repository, uploads tempfile.Repository, journal eventlog.Writer) *Service {
	return &Service{owner: owner, repo: repo, uploads: uploads, journal: journal}
}

// List is what a person sees of the files of an object.
type List struct {
	Files []File
	// Removed can be restored; only whoever may change the files sees them.
	Removed   []File
	CanChange bool
	// Protected files cannot be removed; the value is the reason. Filled for
	// whoever may change the files.
	Protected map[id.ID]string
}

// List reads the files of an object. mayUpdate tells whether the person has
// the permission to update objects of the entity.
func (s *Service) List(ctx context.Context, object id.ID, mayUpdate bool) (List, error) {
	if err := s.readable(ctx, object); err != nil {
		return List{}, err
	}
	var (
		list   List
		target any
	)
	if mayUpdate {
		var err error
		target, err = s.changeable(ctx, object)
		if err != nil && !apperror.IsForbidden(err) {
			return List{}, err
		}
		list.CanChange = err == nil && !markedForDeletion(target)
	}
	files, err := s.repo.List(ctx, s.ref(object))
	if err != nil {
		return List{}, err
	}
	for _, file := range files {
		switch {
		case file.RemovedAt == nil:
			list.Files = append(list.Files, file)
		case list.CanChange:
			list.Removed = append(list.Removed, file)
		}
	}
	if list.CanChange && len(list.Files) > 0 {
		ids := make([]id.ID, len(list.Files))
		for i, file := range list.Files {
			ids[i] = file.ID
		}
		if list.Protected, err = s.protected(ctx, target, ids); err != nil {
			return List{}, err
		}
	}
	return list, nil
}

func (s *Service) protected(ctx context.Context, target any, files []id.ID) (map[id.ID]string, error) {
	if s.owner.Protect == nil {
		return nil, nil
	}
	return s.owner.Protect(ctx, target, files)
}

// Open gives the content of a file. A removed one opens only to whoever may
// restore it.
func (s *Service) Open(ctx context.Context, object, file id.ID, mayUpdate bool) (File, io.Reader, error) {
	if err := s.readable(ctx, object); err != nil {
		return File{}, nil, err
	}
	found, err := s.repo.Find(ctx, s.ref(object), file)
	if err != nil {
		return File{}, nil, err
	}
	if found.RemovedAt != nil {
		if !mayUpdate {
			return File{}, nil, apperror.NewNotFound("file", file)
		}
		if _, err := s.changeable(ctx, object); err != nil {
			return File{}, nil, err
		}
	}
	return found, &contentReader{ctx: ctx, repo: s.repo, file: found}, nil
}

// BeginUpload starts the upload of a file the person is about to attach.
func (s *Service) BeginUpload(ctx context.Context, object id.ID, name string, size int64, sha string) (tempfile.File, error) {
	target, err := s.changeable(ctx, object)
	if err != nil {
		return tempfile.File{}, err
	}
	if err := refuseMarked(target); err != nil {
		return tempfile.File{}, err
	}
	name, err = checkFile(name, size)
	if err != nil {
		return tempfile.File{}, err
	}
	return tempfile.New(s.uploads).Create(ctx, name, size, sha)
}

// PutChunk stores a part of the person's own upload.
func (s *Service) PutChunk(ctx context.Context, upload id.ID, n int, data []byte, sha string) error {
	return tempfile.New(s.uploads).Put(ctx, upload, n, data, sha)
}

// Attach makes a finished upload a file of the object. A repeated request
// gives the file the first one attached.
func (s *Service) Attach(ctx context.Context, object, upload id.ID) (File, error) {
	author, err := tempfile.Owner(ctx)
	if err != nil {
		return File{}, err
	}
	// Reading a large upload is only worth it for whoever may attach it.
	if _, err := s.changeable(ctx, object); err != nil {
		return File{}, err
	}
	var attached File
	err = tenant.ContextTxManager{}.RunInTransaction(ctx, func(ctx context.Context) error {
		source, err := s.uploads.LockOwned(ctx, upload, author)
		if apperror.IsNotFound(err) {
			attached, err = s.repo.Find(ctx, s.ref(object), upload)
		} else if err == nil {
			attached, err = s.attach(ctx, object, source, author)
		}
		return err
	})
	return attached, err
}

func (s *Service) attach(ctx context.Context, object id.ID, source tempfile.File, author id.ID) (File, error) {
	// The upload may have been started for something else, a processing.
	name, err := checkFile(source.Name, source.Size)
	if err != nil {
		return File{}, err
	}
	file := File{ID: source.FileID, Name: name, Size: source.Size, SHA256: source.Hash, Chunks: source.Chunks}
	if err := tempfile.ReadVerified(ctx, s.uploads, source, func(content io.Reader) error {
		file.MediaType, err = mediaTypeOf(content)
		return err
	}); err != nil {
		return File{}, err
	}
	// The content is copied before the object is locked: whoever saves the
	// object meanwhile does not wait for it.
	if err := s.repo.Add(ctx, s.ref(object), file, author); err != nil {
		return File{}, err
	}
	target, err := s.lockChangeable(ctx, object)
	if err != nil {
		return File{}, err
	}
	if err := s.checkCount(ctx, object); err != nil {
		return File{}, err
	}
	if err := s.record(ctx, eventlog.EventFileAdd, object, target, file.Name); err != nil {
		return File{}, err
	}
	return s.repo.Find(ctx, s.ref(object), file.ID)
}

// Remove takes a file away from the object; until the retention ends it can be
// restored.
func (s *Service) Remove(ctx context.Context, object, file id.ID) (File, error) {
	return s.change(ctx, object, file, eventlog.EventFileRemove)
}

// Restore brings a removed file back.
func (s *Service) Restore(ctx context.Context, object, file id.ID) (File, error) {
	return s.change(ctx, object, file, eventlog.EventFileRestore)
}

func (s *Service) change(ctx context.Context, object, file id.ID, kind eventlog.EventType) (File, error) {
	author, err := tempfile.Owner(ctx)
	if err != nil {
		return File{}, err
	}
	var changed File
	err = tenant.ContextTxManager{}.RunInTransaction(ctx, func(ctx context.Context) error {
		target, err := s.lockChangeable(ctx, object)
		if err != nil {
			return err
		}
		if changed, err = s.repo.Find(ctx, s.ref(object), file); err != nil {
			return err
		}
		remove := kind == eventlog.EventFileRemove
		if remove == (changed.RemovedAt != nil) {
			return nil // a repeated request
		}
		if remove {
			reasons, err := s.protected(ctx, target, []id.ID{file})
			if err != nil {
				return err
			}
			if reason := reasons[file]; reason != "" {
				return apperror.NewBusinessRule(CodeProtected, reason)
			}
		}
		if remove {
			err = s.repo.Remove(ctx, file, author)
		} else if err = s.repo.Restore(ctx, file); err == nil {
			err = s.checkCount(ctx, object)
		}
		if err != nil {
			return err
		}
		if err := s.record(ctx, kind, object, target, changed.Name); err != nil {
			return err
		}
		changed, err = s.repo.Find(ctx, s.ref(object), file)
		return err
	})
	return changed, err
}

func (s *Service) ref(object id.ID) ObjectRef { return ObjectRef{Type: s.owner.Key, ID: object} }

// readable lets through whoever may see the files of the object: its card
// opens to the person and no field policy hides the files.
func (s *Service) readable(ctx context.Context, object id.ID) error {
	if err := s.allowed(ctx, "read"); err != nil {
		return err
	}
	return s.owner.Read(ctx, object)
}

func (s *Service) changeable(ctx context.Context, object id.ID) (any, error) {
	for _, action := range []string{"read", "write"} {
		if err := s.allowed(ctx, action); err != nil {
			return nil, err
		}
	}
	return s.owner.Change(ctx, object)
}

func (s *Service) allowed(ctx context.Context, action string) error {
	if policy := security.GetFieldPolicy(ctx, s.owner.Key, action); policy != nil && !policy.IsFieldAllowed(metadata.AttachmentsField) {
		return apperror.NewForbidden("Нет доступа к файлам этого объекта")
	}
	return nil
}

// lockChangeable reads the object once nobody else can change or delete it.
func (s *Service) lockChangeable(ctx context.Context, object id.ID) (any, error) {
	if err := s.repo.LockObject(ctx, s.owner.Table, object); err != nil {
		return nil, err
	}
	target, err := s.changeable(ctx, object)
	if err != nil {
		return nil, err
	}
	return target, refuseMarked(target)
}

func (s *Service) checkCount(ctx context.Context, object id.ID) error {
	count, err := s.repo.CountInUse(ctx, s.ref(object))
	if err != nil {
		return err
	}
	if count > MaxFiles {
		return invalid(fmt.Sprintf("К одному объекту можно прикрепить не больше %d файлов", MaxFiles))
	}
	return nil
}

func (s *Service) record(ctx context.Context, kind eventlog.EventType, object id.ID, target any, name string) error {
	if s.journal == nil {
		return nil
	}
	number := ""
	if numbered, ok := target.(interface{ GetNumber() string }); ok {
		number = numbered.GetNumber()
	}
	event, err := eventlog.FileEvent(kind, s.owner.Key, object, number, metadata.AttachmentsField, name)
	if err != nil {
		return err
	}
	if err := s.journal.Write(ctx, event); err != nil {
		return fmt.Errorf("record %s of %s: %w", kind, s.owner.Key, err)
	}
	return nil
}

func markedForDeletion(target any) bool {
	marked, ok := target.(interface{ IsDeletionMarked() bool })
	return ok && marked.IsDeletionMarked()
}

func refuseMarked(target any) error {
	if markedForDeletion(target) {
		return apperror.NewBusinessRule(apperror.CodeDocumentDeletionMarked, "Объект помечен на удаление. Снимите пометку, чтобы изменить его файлы")
	}
	return nil
}
