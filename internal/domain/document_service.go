package domain

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/numerator"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/core/tx"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
	"github.com/alex-bogatiuk/metapus/internal/domain/posting"
)

// BaseDocumentServiceConfig configures the BaseDocumentService.
type BaseDocumentServiceConfig[T DocumentEntity] struct {
	Definition    *entity.Definition
	Repo          DocumentRepository[T]
	PostingEngine *posting.Engine
	Numerator     numerator.Generator
	TxManager     tx.Manager             // Optional for Database-per-Tenant
	PolicyEngine  *security.PolicyEngine // Optional — CEL policy evaluation
	EntityName    string                 // for logging (e.g., "crypto_invoice")
	// Parts persists the document's table parts with it; nil for a
	// document whose data lives in the header alone.
	Parts DocumentParts[T]
	// PartNames are registered table parts for list filter field policies.
	PartNames []string
}

// DocumentParts loads and stores the table parts of a document together with
// its header. SaveParts replaces the stored rows with the document's own and
// runs inside the transaction that writes the header.
type DocumentParts[T any] interface {
	LoadParts(ctx context.Context, doc T) error
	SaveParts(ctx context.Context, doc T) error
}

// DocumentPartsRestorer fills absent parts of a stored document before any
// write hooks run. A part already present on the document is left as supplied.
type DocumentPartsRestorer[T any] interface {
	RestoreMissingParts(ctx context.Context, doc T) error
}

// BaseDocumentService provides generic business logic for documents. The
// header is one row; table parts, any number of them, are loaded and stored
// with it through Parts.
//
// Implements DocumentService[T], which handlers and decorators depend on.
type BaseDocumentService[T DocumentEntity] struct {
	typedRefs     TypedReferenceGuard
	Repo          DocumentRepository[T]
	PostingEngine *posting.Engine
	Numerator     numerator.Generator
	TxManager     tx.Manager
	PolicyEngine  *security.PolicyEngine
	hooks         *HookRegistry[T]
	journal       *objectJournal
	EntityName    string
	// numberSeries numbers the document; nil without a Definition.
	numberSeries *numerator.Config
	parts        DocumentParts[T]
	partNames    []string
}

// NewBaseDocumentService creates a new BaseDocumentService.
func NewBaseDocumentService[T DocumentEntity](cfg BaseDocumentServiceConfig[T]) *BaseDocumentService[T] {
	if cfg.Definition != nil {
		if err := cfg.Definition.Validate(); err != nil {
			panic(err)
		}
		if cfg.Definition.Kind != entity.DocumentKind {
			panic("document service requires a document definition")
		}
		cfg.EntityName = cfg.Definition.Key
	}
	var series *numerator.Config
	if cfg.Definition != nil {
		documentSeries := numerator.DocumentSeries(*cfg.Definition)
		series = &documentSeries
	}

	return &BaseDocumentService[T]{
		typedRefs:     serviceGuard[T](),
		Repo:          cfg.Repo,
		PostingEngine: cfg.PostingEngine,
		Numerator:     cfg.Numerator,
		TxManager:     cfg.TxManager,
		PolicyEngine:  cfg.PolicyEngine,
		hooks:         NewHookRegistry[T](),
		numberSeries:  series,
		EntityName:    cfg.EntityName,
		parts:         cfg.Parts,
		partNames:     slices.Clone(cfg.PartNames),
	}
}

// loadParts fills the table parts of a document read from the repository.
func (s *BaseDocumentService[T]) loadParts(ctx context.Context, doc T) error {
	if s.parts == nil {
		return nil
	}
	return s.parts.LoadParts(ctx, doc)
}

func (s *BaseDocumentService[T]) restoreMissingParts(ctx context.Context, doc T) error {
	if restorer, ok := s.parts.(DocumentPartsRestorer[T]); ok {
		return restorer.RestoreMissingParts(ctx, doc)
	}
	return nil
}

// saveParts stores the table parts of a document whose header was written.
func (s *BaseDocumentService[T]) saveParts(ctx context.Context, doc T) error {
	if s.parts == nil {
		return nil
	}
	return s.parts.SaveParts(ctx, doc)
}

// getStored reads a document with its table parts, without access checks.
func (s *BaseDocumentService[T]) getStored(ctx context.Context, docID id.ID) (T, error) {
	doc, err := s.Repo.GetByID(ctx, docID)
	if err != nil {
		return doc, err
	}
	if err := s.loadParts(ctx, doc); err != nil {
		var zero T
		return zero, err
	}
	return doc, nil
}

// GetHooks returns the hook registry for external registration.
func (s *BaseDocumentService[T]) GetHooks() *HookRegistry[T] {
	return s.hooks
}

// RecordEvents makes the service record every write in the event log, in the
// transaction of the write. diff adds what an update changed; nil records the
// event alone. A nil writer records nothing. WithFailureLog adds the commands
// that failed.
func (s *BaseDocumentService[T]) RecordEvents(writer eventlog.Writer, diff ChangeDiff) {
	s.journal = newObjectJournal(writer, diff)
}

// SetPolicyEngine sets the CEL policy engine after construction.
func (s *BaseDocumentService[T]) SetPolicyEngine(engine *security.PolicyEngine) {
	s.PolicyEngine = engine
}

// GetTxManager returns TxManager from config or context.
func (s *BaseDocumentService[T]) GetTxManager(ctx context.Context) (tx.Manager, error) {
	if s.TxManager != nil {
		return s.TxManager, nil
	}
	return tenant.GetTxManager(ctx)
}

// GenerateNumber gives a document without a number the next one of the
// series its Definition declares (see numerator.DocumentSeries).
func (s *BaseDocumentService[T]) GenerateNumber(ctx context.Context, doc T) error {
	if doc.GetNumber() != "" {
		return nil
	}
	if s.numberSeries == nil {
		return fmt.Errorf("document %s has no Definition to number it by", s.EntityName)
	}
	number, err := s.Numerator.GetNextNumber(ctx, *s.numberSeries, numberPeriod(doc))
	if err != nil {
		return fmt.Errorf("generate number: %w", err)
	}
	doc.SetNumber(number)
	return nil
}

// checkRLSAccess delegates to security.CheckRLSAccess.
func (s *BaseDocumentService[T]) checkRLSAccess(ctx context.Context, doc T) error {
	return security.CheckRLSAccess(ctx, s.EntityName, doc)
}

// checkCELPolicy delegates to security.CheckCELPolicy.
func (s *BaseDocumentService[T]) checkCELPolicy(ctx context.Context, action string, doc T) error {
	return security.CheckCELPolicy(ctx, s.PolicyEngine, s.EntityName, action, doc)
}

// Create creates a new document and its table parts in a transaction.
func (s *BaseDocumentService[T]) Create(ctx context.Context, doc T) error {
	started := time.Now()
	return runDocumentMutation(ctx, s.GetTxManager, func(ctx context.Context) error {
		if err := security.GetDataScope(ctx).CanMutate(); err != nil {
			return err
		}
		if writePolicy := security.GetFieldPolicy(ctx, s.EntityName, "write"); writePolicy != nil {
			if err := security.ValidateCreate(doc, writePolicy); err != nil {
				return err
			}
		}
		if err := s.hooks.RunBeforeCreate(ctx, doc); err != nil {
			return err
		}
		if s.typedRefs != nil {
			if err := s.typedRefs.CheckWrite(ctx, doc, false); err != nil {
				return err
			}
		}
		if err := s.checkRLSAccess(ctx, doc); err != nil {
			return err
		}
		if err := doc.Validate(ctx); err != nil {
			return err
		}
		if err := s.checkCELPolicy(ctx, "create", doc); err != nil {
			return err
		}
		if err := s.GenerateNumber(ctx, doc); err != nil {
			return err
		}

		if err := s.Repo.Create(ctx, doc); err != nil {
			return err
		}
		if err := s.saveParts(ctx, doc); err != nil {
			return err
		}
		if err := s.hooks.Run(ctx, TransactionCreate, doc); err != nil {
			return err
		}
		return s.record(ctx, doc, documentWrite{kind: eventlog.EventDocumentCreate, started: started})
	})
}

// GetByID retrieves a document by ID with its table parts.
func (s *BaseDocumentService[T]) GetByID(ctx context.Context, docID id.ID) (T, error) {
	doc, err := s.Repo.GetByID(ctx, docID)
	if err != nil {
		return doc, err
	}
	if err := s.checkRLSAccess(ctx, doc); err != nil {
		var zero T
		return zero, err
	}
	if err := s.loadParts(ctx, doc); err != nil {
		var zero T
		return zero, err
	}
	if err := s.checkCELPolicy(ctx, "read", doc); err != nil {
		var zero T
		return zero, err
	}
	return doc, nil
}

func (s *BaseDocumentService[T]) GetByIDForUpdate(ctx context.Context, docID id.ID) (T, error) {
	doc, err := s.Repo.GetByIDForUpdate(ctx, docID)
	if err != nil {
		return doc, err
	}
	if err := s.checkRLSAccess(ctx, doc); err != nil {
		var zero T
		return zero, err
	}
	if err := s.loadParts(ctx, doc); err != nil {
		var zero T
		return zero, err
	}
	if err := s.checkCELPolicy(ctx, "read", doc); err != nil {
		var zero T
		return zero, err
	}
	return doc, nil
}

// AuthorizeUpdate reads a document for a change of what is kept with it, such
// as its files, with the rights an update of the document needs. Whether the
// document is posted or its period is closed does not matter: neither its
// fields nor its movements change.
func (s *BaseDocumentService[T]) AuthorizeUpdate(ctx context.Context, docID id.ID) (T, error) {
	var zero T
	if err := security.GetDataScope(ctx).CanMutate(); err != nil {
		return zero, err
	}
	doc, err := s.GetByID(ctx, docID)
	if err != nil {
		return zero, err
	}
	if err := s.checkCELPolicy(ctx, "update", doc); err != nil {
		return zero, err
	}
	return doc, nil
}

// Update updates a document and replaces its table parts (must be unposted).
func (s *BaseDocumentService[T]) Update(ctx context.Context, doc T) error {
	started := time.Now()
	return runDocumentMutation(ctx, s.GetTxManager, func(ctx context.Context) error {
		if err := security.GetDataScope(ctx).CanMutate(); err != nil {
			return err
		}
		if err := s.checkRLSAccess(ctx, doc); err != nil {
			return err
		}

		oldDoc, err := s.getStored(ctx, doc.GetID())
		if err != nil {
			return fmt.Errorf("fetch existing document: %w", err)
		}
		if err := s.checkRLSAccess(ctx, oldDoc); err != nil {
			return err
		}
		if writePolicy := security.GetFieldPolicy(ctx, s.EntityName, "write"); writePolicy != nil {
			if err := validateFieldWrite(ctx, s.EntityName, oldDoc, doc, writePolicy); err != nil {
				return err
			}
		}
		if err := s.checkCELPolicy(ctx, "update", oldDoc); err != nil {
			return err
		}

		if oldDoc.IsPosted() {
			doc.MarkPosted()
		} else {
			doc.MarkUnposted()
		}

		if err := s.restoreMissingParts(ctx, doc); err != nil {
			return err
		}
		if err := s.hooks.RunBeforeUpdate(ctx, doc); err != nil {
			return err
		}
		if s.typedRefs != nil {
			if err := s.typedRefs.CheckWrite(ctx, doc, true); err != nil {
				return err
			}
		}
		if err := s.checkRLSAccess(ctx, doc); err != nil {
			return err
		}
		if err := s.checkCELPolicy(ctx, "update", doc); err != nil {
			return err
		}
		if err := doc.CanModify(); err != nil {
			return err
		}
		if err := doc.Validate(ctx); err != nil {
			return err
		}

		if err := s.Repo.Update(ctx, doc); err != nil {
			return err
		}
		if err := s.saveParts(ctx, doc); err != nil {
			return err
		}
		if err := s.hooks.Run(ctx, TransactionUpdate, doc); err != nil {
			return err
		}
		return s.recordUpdate(ctx, oldDoc, doc, started, "")
	})
}

// Delete soft-deletes a document (must be unposted).
func (s *BaseDocumentService[T]) Delete(ctx context.Context, docID id.ID) error {
	started := time.Now()
	return runDocumentMutation(ctx, s.GetTxManager, func(ctx context.Context) error {
		if err := security.GetDataScope(ctx).CanMutate(); err != nil {
			return err
		}
		doc, err := s.getStored(ctx, docID)
		if err != nil {
			return err
		}
		if err := s.checkRLSAccess(ctx, doc); err != nil {
			return err
		}
		if err := s.checkCELPolicy(ctx, "delete", doc); err != nil {
			return err
		}
		if err := doc.State().CanDelete(); err != nil {
			return err
		}
		if err := s.hooks.RunBeforeDelete(ctx, doc); err != nil {
			return err
		}
		if err := s.Repo.Delete(ctx, docID); err != nil {
			return err
		}
		if err := s.hooks.Run(ctx, TransactionDelete, doc); err != nil {
			return err
		}
		return s.record(ctx, doc, documentWrite{kind: eventlog.EventDocumentDelete, started: started})
	})
}

// SetDeletionMark sets or clears the deletion mark on a document.
func (s *BaseDocumentService[T]) SetDeletionMark(ctx context.Context, docID id.ID, marked bool) error {
	started := time.Now()
	return runDocumentMutation(ctx, s.GetTxManager, func(ctx context.Context) error {
		if err := security.GetDataScope(ctx).CanMutate(); err != nil {
			return err
		}
		doc, err := s.GetByID(ctx, docID)
		if err != nil {
			return err
		}
		if err := s.checkRLSAccess(ctx, doc); err != nil {
			return err
		}
		if err := s.checkCELPolicy(ctx, "delete", doc); err != nil {
			return err
		}
		if doc.IsDeletionMarked() == marked {
			return nil
		}
		unposting := marked && doc.IsPosted()
		persist := func(ctx context.Context) error {
			phase, write := TransactionClearDeletionMark, documentWrite{kind: eventlog.EventDocumentClearDeletionMark, started: started}
			if marked {
				doc.MarkDeleted()
				phase, write.kind = TransactionSetDeletionMark, eventlog.EventDocumentSetDeletionMark
				if unposting {
					write.posting = eventlog.PostingUnposted
				}
			} else {
				doc.Undelete()
			}
			if err := s.Repo.Update(ctx, doc); err != nil {
				return err
			}
			if err := s.hooks.Run(ctx, phase, doc); err != nil {
				return err
			}
			if unposting {
				if err := s.hooks.Run(ctx, TransactionUnpost, doc); err != nil {
					return err
				}
			}
			return s.record(ctx, doc, write)
		}
		if unposting {
			if err := s.checkCELPolicy(ctx, "unpost", doc); err != nil {
				return err
			}
			return s.PostingEngine.Unpost(ctx, doc, persist)
		}
		return persist(ctx)
	})
}

// Post records document movements to registers.
func (s *BaseDocumentService[T]) Post(ctx context.Context, docID id.ID) error {
	started := time.Now()
	if err := security.GetDataScope(ctx).CanMutate(); err != nil {
		return err
	}
	doc, err := s.GetByID(ctx, docID)
	if err != nil {
		return err
	}
	if err := s.checkRLSAccess(ctx, doc); err != nil {
		return err
	}
	if err := s.checkCELPolicy(ctx, "post", doc); err != nil {
		return err
	}

	write := documentWrite{kind: eventlog.EventDocumentPost, started: started}
	if doc.IsPosted() {
		write.posting = eventlog.PostingReposted
	}
	updateDoc := func(ctx context.Context) error {
		if err := s.Repo.Update(ctx, doc); err != nil {
			return err
		}
		if err := s.hooks.Run(ctx, TransactionPost, doc); err != nil {
			return err
		}
		return s.record(ctx, doc, write)
	}
	return s.post(ctx, doc, false, updateDoc)
}

// Unpost reverses document movements.
func (s *BaseDocumentService[T]) Unpost(ctx context.Context, docID id.ID) error {
	started := time.Now()
	if err := security.GetDataScope(ctx).CanMutate(); err != nil {
		return err
	}
	doc, err := s.GetByID(ctx, docID)
	if err != nil {
		return err
	}
	if err := s.checkRLSAccess(ctx, doc); err != nil {
		return err
	}
	if err := s.checkCELPolicy(ctx, "unpost", doc); err != nil {
		return err
	}

	updateDoc := func(ctx context.Context) error {
		if err := s.Repo.Update(ctx, doc); err != nil {
			return err
		}
		if err := s.hooks.Run(ctx, TransactionUnpost, doc); err != nil {
			return err
		}
		return s.record(ctx, doc, documentWrite{kind: eventlog.EventDocumentUnpost, started: started})
	}
	return s.PostingEngine.Unpost(ctx, doc, updateDoc)
}

// CreateAndPost saves a new document and posts it, both or neither. A stored
// one is refused: it is written by Update or UpdateAndRepost and posted by
// Post, whose hooks and checks compare it with what is stored.
func (s *BaseDocumentService[T]) CreateAndPost(ctx context.Context, doc T) error {
	started := time.Now()
	return runDocumentMutation(ctx, s.GetTxManager, func(ctx context.Context) error {
		if err := security.GetDataScope(ctx).CanMutate(); err != nil {
			return err
		}
		if doc.GetVersion() > 1 {
			return errDocumentStored()
		}
		if writePolicy := security.GetFieldPolicy(ctx, s.EntityName, "write"); writePolicy != nil {
			if err := security.ValidateCreate(doc, writePolicy); err != nil {
				return err
			}
		}
		if err := s.hooks.RunBeforeCreate(ctx, doc); err != nil {
			return err
		}
		if err := s.checkRLSAccess(ctx, doc); err != nil {
			return err
		}
		if err := s.checkCELPolicy(ctx, "create", doc); err != nil {
			return err
		}
		if err := s.checkCELPolicy(ctx, "post", doc); err != nil {
			return err
		}

		// The engine writes the document after its movements, so the number
		// is taken here: the series counter stays locked only from this write
		// to commit, not for the whole posting.
		create := func(ctx context.Context) error {
			if err := s.GenerateNumber(ctx, doc); err != nil {
				return err
			}
			if err := s.Repo.Create(ctx, doc); err != nil {
				return err
			}
			if err := s.saveParts(ctx, doc); err != nil {
				return err
			}
			if err := s.hooks.Run(ctx, TransactionCreate, doc); err != nil {
				return err
			}
			if err := s.hooks.Run(ctx, TransactionPost, doc); err != nil {
				return err
			}
			return s.record(ctx, doc, documentWrite{kind: eventlog.EventDocumentCreate, started: started, posting: eventlog.PostingPosted})
		}
		return s.post(ctx, doc, true, create)
	})
}

func errDocumentStored() error {
	return apperror.NewConflict("Документ уже записан")
}

// UpdateAndRepost atomically updates a posted document and re-posts it.
func (s *BaseDocumentService[T]) UpdateAndRepost(ctx context.Context, doc T) error {
	started := time.Now()
	return runDocumentMutation(ctx, s.GetTxManager, func(ctx context.Context) error {
		if err := security.GetDataScope(ctx).CanMutate(); err != nil {
			return err
		}
		if err := s.checkRLSAccess(ctx, doc); err != nil {
			return err
		}

		oldDoc, err := s.getStored(ctx, doc.GetID())
		if err != nil {
			return fmt.Errorf("fetch existing document: %w", err)
		}
		if err := s.checkRLSAccess(ctx, oldDoc); err != nil {
			return err
		}
		if err := s.checkCELPolicy(ctx, "update", oldDoc); err != nil {
			return err
		}
		if writePolicy := security.GetFieldPolicy(ctx, s.EntityName, "write"); writePolicy != nil {
			if err := validateFieldWrite(ctx, s.EntityName, oldDoc, doc, writePolicy); err != nil {
				return err
			}
		}

		if oldDoc.IsPosted() {
			doc.MarkPosted()
		} else {
			doc.MarkUnposted()
		}

		if err := s.restoreMissingParts(ctx, doc); err != nil {
			return err
		}
		if err := s.hooks.RunBeforeUpdate(ctx, doc); err != nil {
			return err
		}
		if err := s.checkRLSAccess(ctx, doc); err != nil {
			return err
		}
		if err := s.checkCELPolicy(ctx, "update", doc); err != nil {
			return err
		}
		if err := s.checkCELPolicy(ctx, "post", doc); err != nil {
			return err
		}

		updateDoc := func(ctx context.Context) error {
			if err := s.Repo.Update(ctx, doc); err != nil {
				return err
			}
			if err := s.saveParts(ctx, doc); err != nil {
				return err
			}
			if err := s.hooks.Run(ctx, TransactionUpdate, doc); err != nil {
				return err
			}
			if err := s.hooks.Run(ctx, TransactionPost, doc); err != nil {
				return err
			}
			return s.recordUpdate(ctx, oldDoc, doc, started, postingOf(oldDoc.IsPosted()))
		}
		return s.post(ctx, doc, false, updateDoc)
	})
}

// List retrieves documents with cursor-based pagination.
func (s *BaseDocumentService[T]) List(ctx context.Context, filter ListFilter) (CursorListResult[T], error) {
	if err := s.prepareList(ctx, &filter); err != nil {
		return CursorListResult[T]{}, err
	}
	return readList(ctx, filter, s.EntityName, s.PolicyEngine, s.Repo.List)
}

func (s *BaseDocumentService[T]) prepareList(ctx context.Context, filter *ListFilter) error {
	if readPolicy := security.GetFieldPolicy(ctx, s.EntityName, "read"); readPolicy != nil {
		if err := security.ValidateListQueryReadPolicy[T](readPolicy, filter.OrderBy, "date", filter.Search, []string{"number"}, filterFieldNames[T](*filter), s.partNames...); err != nil {
			return err
		}
	}
	if filter.DataScope == nil {
		filter.DataScope = security.GetDataScope(ctx)
	}
	return filter.DataScope.CheckGranted()
}

// ListIDs returns all document IDs matching the filter.
func (s *BaseDocumentService[T]) ListIDs(ctx context.Context, filter ListFilter, maxIDs int) ([]id.ID, error) {
	if err := s.prepareList(ctx, &filter); err != nil {
		return nil, err
	}
	return listReadableDocumentIDs[T](ctx, s.Repo, s.PolicyEngine, s.EntityName, filter, maxIDs)
}

func (s *BaseDocumentService[T]) post(ctx context.Context, doc T, creating bool, save func(context.Context) error) error {
	var checkWrite func(context.Context, bool, []posting.PlannedTypedRef) (context.Context, error)
	if s.typedRefs != nil {
		checkWrite = func(ctx context.Context, existing bool, extra []posting.PlannedTypedRef) (context.Context, error) {
			return s.typedRefs.CheckWriteWithRefs(ctx, doc, existing, extra)
		}
	}
	load := func(ctx context.Context) (posting.Postable, error) { return s.getStored(ctx, doc.GetID()) }
	loadState := func(ctx context.Context) (*posting.StoredState, error) {
		if reader, ok := s.Repo.(posting.StateReader); ok {
			return reader.ReadPostingState(ctx, doc.GetID())
		}
		stored, err := load(ctx)
		if err != nil {
			return nil, err
		}
		return posting.StateOf(stored), nil
	}
	if creating {
		// The engine reads the state under the document's lock: a draft saved
		// before, still at version 1, is found here.
		read := loadState
		loadState = func(ctx context.Context) (*posting.StoredState, error) {
			state, err := read(ctx)
			if err == nil && state != nil {
				return nil, errDocumentStored()
			}
			return state, err
		}
	}
	return s.PostingEngine.PostStoredWithState(ctx, doc, save, loadState, load, checkWrite)
}

// numberPeriod is the date whose year (or month) numbers a document: its
// business date, so a document dated 30 December takes a number of that
// year's series even when it is entered in January. A document without a
// date is numbered by today.
func numberPeriod(doc any) time.Time {
	if dated, ok := doc.(interface{ GetDate() time.Time }); ok && !dated.GetDate().IsZero() {
		return dated.GetDate()
	}
	return time.Now()
}

func filterFieldNames[T any](f ListFilter) []string {
	if len(f.AdvancedFilters) == 0 {
		return nil
	}
	names := make([]string, len(f.AdvancedFilters))
	for i, item := range f.AdvancedFilters {
		names[i] = filterPolicyName[T](item.Field)
	}
	return names
}
