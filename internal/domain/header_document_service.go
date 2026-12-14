package domain

import (
	"context"
	"fmt"
	"slices"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/numerator"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/core/tx"
	"github.com/alex-bogatiuk/metapus/internal/domain/posting"
)

// BaseHeaderDocumentServiceConfig configures the BaseHeaderDocumentService.
type BaseHeaderDocumentServiceConfig[T HeaderDocumentEntity] struct {
	Definition       *entity.Definition
	Repo             HeaderDocumentRepository[T]
	PostingEngine    *posting.Engine
	Numerator        numerator.Generator
	TxManager        tx.Manager // Optional for Database-per-Tenant
	CurrencyResolver CurrencyResolveStrategy
	PolicyEngine     *security.PolicyEngine // Optional — CEL policy evaluation
	EntityName       string                 // for logging (e.g., "crypto_invoice")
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

// BaseHeaderDocumentService provides generic business logic for documents
// whose header is one row (e.g., CryptoInvoice, CryptoPayment). Unlike
// BaseDocumentService it is not generic over one line type: table parts, any
// number of them, are loaded and stored with the header through Parts.
//
// Implements DocumentService[T] — handlers and decorators are agnostic to this distinction.
type BaseHeaderDocumentService[T HeaderDocumentEntity] struct {
	typedRefs        TypedReferenceGuard
	Repo             HeaderDocumentRepository[T]
	PostingEngine    *posting.Engine
	Numerator        numerator.Generator
	TxManager        tx.Manager
	CurrencyResolver CurrencyResolveStrategy
	PolicyEngine     *security.PolicyEngine
	hooks            *HookRegistry[T]
	EntityName       string
	// numberSeries numbers the document; nil without a Definition.
	numberSeries *numerator.Config
	parts        DocumentParts[T]
	partNames    []string
}

// NewBaseHeaderDocumentService creates a new BaseHeaderDocumentService.
func NewBaseHeaderDocumentService[T HeaderDocumentEntity](cfg BaseHeaderDocumentServiceConfig[T]) *BaseHeaderDocumentService[T] {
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

	return &BaseHeaderDocumentService[T]{
		typedRefs:        serviceGuard[T](),
		Repo:             cfg.Repo,
		PostingEngine:    cfg.PostingEngine,
		Numerator:        cfg.Numerator,
		TxManager:        cfg.TxManager,
		CurrencyResolver: cfg.CurrencyResolver,
		PolicyEngine:     cfg.PolicyEngine,
		hooks:            NewHookRegistry[T](),
		numberSeries:     series,
		EntityName:       cfg.EntityName,
		parts:            cfg.Parts,
		partNames:        slices.Clone(cfg.PartNames),
	}
}

// loadParts fills the table parts of a document read from the repository.
func (s *BaseHeaderDocumentService[T]) loadParts(ctx context.Context, doc T) error {
	if s.parts == nil {
		return nil
	}
	return s.parts.LoadParts(ctx, doc)
}

func (s *BaseHeaderDocumentService[T]) restoreMissingParts(ctx context.Context, doc T) error {
	if restorer, ok := s.parts.(DocumentPartsRestorer[T]); ok {
		return restorer.RestoreMissingParts(ctx, doc)
	}
	return nil
}

// saveParts stores the table parts of a document whose header was written.
func (s *BaseHeaderDocumentService[T]) saveParts(ctx context.Context, doc T) error {
	if s.parts == nil {
		return nil
	}
	return s.parts.SaveParts(ctx, doc)
}

// getStored reads a document with its table parts, without access checks.
func (s *BaseHeaderDocumentService[T]) getStored(ctx context.Context, docID id.ID) (T, error) {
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
func (s *BaseHeaderDocumentService[T]) GetHooks() *HookRegistry[T] {
	return s.hooks
}

// SetPolicyEngine sets the CEL policy engine after construction.
func (s *BaseHeaderDocumentService[T]) SetPolicyEngine(engine *security.PolicyEngine) {
	s.PolicyEngine = engine
}

// GetTxManager returns TxManager from config or context.
func (s *BaseHeaderDocumentService[T]) GetTxManager(ctx context.Context) (tx.Manager, error) {
	if s.TxManager != nil {
		return s.TxManager, nil
	}
	return tenant.GetTxManager(ctx)
}

// ResolveCurrency resolves the document currency using the resolution chain.
// No-op without a resolver or when the document does not implement CurrencyAwareDoc.
func (s *BaseHeaderDocumentService[T]) ResolveCurrency(ctx context.Context, doc T) error {
	return resolveDocumentCurrency(ctx, doc, s.CurrencyResolver)
}

// GenerateNumber gives a document without a number the next one of the
// series its Definition declares (see numerator.DocumentSeries).
func (s *BaseHeaderDocumentService[T]) GenerateNumber(ctx context.Context, doc T) error {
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
func (s *BaseHeaderDocumentService[T]) checkRLSAccess(ctx context.Context, doc T) error {
	return security.CheckRLSAccess(ctx, s.EntityName, doc)
}

// checkCELPolicy delegates to security.CheckCELPolicy.
func (s *BaseHeaderDocumentService[T]) checkCELPolicy(ctx context.Context, action string, doc T) error {
	return security.CheckCELPolicy(ctx, s.PolicyEngine, s.EntityName, action, doc)
}

// Create creates a new document and its table parts in a transaction.
func (s *BaseHeaderDocumentService[T]) Create(ctx context.Context, doc T) error {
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
		if err := s.ResolveCurrency(ctx, doc); err != nil {
			return err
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
		return completeDocumentMutation(ctx, s.hooks, doc, TransactionCreate, AfterCreate)
	})
}

// GetByID retrieves a document by ID with its table parts.
func (s *BaseHeaderDocumentService[T]) GetByID(ctx context.Context, docID id.ID) (T, error) {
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

func (s *BaseHeaderDocumentService[T]) GetByIDForUpdate(ctx context.Context, docID id.ID) (T, error) {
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

// Update updates a document and replaces its table parts (must be unposted).
func (s *BaseHeaderDocumentService[T]) Update(ctx context.Context, doc T) error {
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
		return completeDocumentMutation(ctx, s.hooks, doc, TransactionUpdate, AfterUpdate)
	})
}

// Delete soft-deletes a document (must be unposted).
func (s *BaseHeaderDocumentService[T]) Delete(ctx context.Context, docID id.ID) error {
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
		return completeDocumentMutation(ctx, s.hooks, doc, TransactionDelete, AfterDelete)
	})
}

// SetDeletionMark sets or clears the deletion mark on a document.
func (s *BaseHeaderDocumentService[T]) SetDeletionMark(ctx context.Context, docID id.ID, marked bool) error {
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
		persist := func(ctx context.Context) error {
			phase := TransactionClearDeletionMark
			if marked {
				doc.MarkDeleted()
				phase = TransactionSetDeletionMark
			} else {
				doc.Undelete()
			}
			if err := s.Repo.Update(ctx, doc); err != nil {
				return err
			}
			return completeDocumentMutation(ctx, s.hooks, doc, phase, "")
		}
		if marked && doc.IsPosted() {
			if err := s.checkCELPolicy(ctx, "unpost", doc); err != nil {
				return err
			}
			return s.PostingEngine.Unpost(ctx, doc, persist)
		}
		return persist(ctx)
	})
}

// Post records document movements to registers.
func (s *BaseHeaderDocumentService[T]) Post(ctx context.Context, docID id.ID) error {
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

	updateDoc := func(ctx context.Context) error {
		return s.Repo.Update(ctx, doc)
	}
	return s.postStored(ctx, doc, updateDoc)
}

// Unpost reverses document movements.
func (s *BaseHeaderDocumentService[T]) Unpost(ctx context.Context, docID id.ID) error {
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
		return s.Repo.Update(ctx, doc)
	}
	return s.PostingEngine.Unpost(ctx, doc, updateDoc)
}

// PostAndSave posts document and saves changes atomically.
func (s *BaseHeaderDocumentService[T]) PostAndSave(ctx context.Context, doc T) error {
	return runDocumentMutation(ctx, s.GetTxManager, func(ctx context.Context) error {
		if err := security.GetDataScope(ctx).CanMutate(); err != nil {
			return err
		}
		if writePolicy := security.GetFieldPolicy(ctx, s.EntityName, "write"); writePolicy != nil {
			if doc.GetVersion() <= 1 {
				if err := security.ValidateCreate(doc, writePolicy); err != nil {
					return err
				}
			} else {
				oldDoc, err := s.getStored(ctx, doc.GetID())
				if err != nil {
					return fmt.Errorf("fetch existing document: %w", err)
				}
				if err := validateFieldWrite(ctx, s.EntityName, oldDoc, doc, writePolicy); err != nil {
					return err
				}
			}
		}
		if doc.GetVersion() > 1 {
			if err := s.restoreMissingParts(ctx, doc); err != nil {
				return err
			}
		}
		if err := s.hooks.RunBeforeCreate(ctx, doc); err != nil {
			return err
		}
		if err := s.ResolveCurrency(ctx, doc); err != nil {
			return err
		}
		if err := s.checkRLSAccess(ctx, doc); err != nil {
			return err
		}
		saveAction := "create"
		if doc.GetVersion() > 1 {
			saveAction = "update"
		}
		if err := s.checkCELPolicy(ctx, saveAction, doc); err != nil {
			return err
		}
		if err := s.checkCELPolicy(ctx, "post", doc); err != nil {
			return err
		}

		// The engine writes the document after its movements, so the number
		// is taken here: the series counter stays locked only from this write
		// to commit, not for the whole posting.
		updateDoc := func(ctx context.Context) error {
			if err := s.GenerateNumber(ctx, doc); err != nil {
				return err
			}
			if doc.GetVersion() == 1 {
				if err := s.Repo.Create(ctx, doc); err != nil {
					return err
				}
				if err := s.saveParts(ctx, doc); err != nil {
					return err
				}
				return completeDocumentMutation(ctx, s.hooks, doc, TransactionCreate, AfterCreate)
			}
			if err := s.Repo.Update(ctx, doc); err != nil {
				return err
			}
			if err := s.saveParts(ctx, doc); err != nil {
				return err
			}
			return completeDocumentMutation(ctx, s.hooks, doc, TransactionUpdate, AfterUpdate)
		}
		return s.postStored(ctx, doc, updateDoc)
	})
}

// UpdateAndRepost atomically updates a posted document and re-posts it.
func (s *BaseHeaderDocumentService[T]) UpdateAndRepost(ctx context.Context, doc T) error {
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
		if err := s.ResolveCurrency(ctx, doc); err != nil {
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
			return completeDocumentMutation(ctx, s.hooks, doc, TransactionUpdate, AfterUpdate)
		}
		return s.postStored(ctx, doc, updateDoc)
	})
}

// List retrieves documents with cursor-based pagination.
func (s *BaseHeaderDocumentService[T]) List(ctx context.Context, filter ListFilter) (CursorListResult[T], error) {
	if readPolicy := security.GetFieldPolicy(ctx, s.EntityName, "read"); readPolicy != nil {
		if err := security.ValidateListQueryReadPolicy[T](readPolicy, filter.OrderBy, "date", filter.Search, []string{"number"}, filterFieldNames[T](filter), s.partNames...); err != nil {
			return CursorListResult[T]{}, err
		}
	}
	if filter.DataScope == nil {
		filter.DataScope = security.GetDataScope(ctx)
	}
	result, err := s.Repo.List(ctx, filter)
	if err != nil {
		return result, err
	}

	filtered, removed := security.FilterByReadPolicy(ctx, s.PolicyEngine, s.EntityName, result.Items)
	result.Items = filtered
	if result.TotalCount != nil && removed > 0 {
		adjusted := *result.TotalCount - int64(removed)
		result.TotalCount = &adjusted
	}
	return result, nil
}

// ListIDs returns all document IDs matching the filter.
func (s *BaseHeaderDocumentService[T]) ListIDs(ctx context.Context, filter ListFilter, maxIDs int) ([]id.ID, error) {
	if readPolicy := security.GetFieldPolicy(ctx, s.EntityName, "read"); readPolicy != nil {
		if err := security.ValidateListQueryReadPolicy[T](readPolicy, filter.OrderBy, "date", filter.Search, []string{"number"}, filterFieldNames[T](filter), s.partNames...); err != nil {
			return nil, err
		}
	}
	if filter.DataScope == nil {
		filter.DataScope = security.GetDataScope(ctx)
	}
	return s.Repo.ListIDs(ctx, filter, maxIDs)
}

func (s *BaseHeaderDocumentService[T]) postStored(ctx context.Context, doc T, save func(context.Context) error) error {
	return s.PostingEngine.PostStored(ctx, doc, save, func(ctx context.Context) (posting.Postable, error) { return s.getStored(ctx, doc.GetID()) }, func(ctx context.Context, existing bool) error {
		if s.typedRefs == nil {
			return nil
		}
		return s.typedRefs.CheckWrite(ctx, doc, existing)
	})
}
