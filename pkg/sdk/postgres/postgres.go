// Package postgres is the platform's PostgreSQL storage a configuration's
// repositories use: the tenant's transaction manager, reference
// resolution, document locks, the event log, the outbox and the cards of
// platform users the configuration references.
package postgres

import (
	"context"
	"time"

	"github.com/Masterminds/squirrel"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
	core "github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

var (
	// ErrTenantDSNInvalid is returned when ConnectTenant cannot parse the DSN.
	ErrTenantDSNInvalid = core.ErrTenantDSNInvalid
)

type (
	// MarkedObjectsRepo implements domain.MarkedObjectsProcessor: it plans and
	// performs physical deletion of deletion-marked catalogs and documents.
	//
	// References come from two places. The metadata registry names reference
	// fields, including those without a foreign key. Foreign keys in the schema
	// name the rest: a key from a table the registry does not describe still
	// blocks deletion, since PostgreSQL would refuse the DELETE.
	MarkedObjectsRepo = core.MarkedObjectsRepo
	// NullableRawAmount is the PostgreSQL adapter for nullable NUMERIC(78,0)
	// raw amount columns. Domain value objects remain unaware of pgx nullable types.
	NullableRawAmount = core.NullableRawAmount
	// OutboxHandler processes outbox messages.
	OutboxHandler = core.OutboxHandler
	// OutboxMessage represents a message in the transactional outbox.
	OutboxMessage = core.OutboxMessage
	// Pool wraps pgxpool.Pool to provide a clean interface.
	Pool = core.Pool
	// GetConn returns transaction if in context, otherwise acquires from pool.
	// This allows repos to work both inside and outside transactions.
	Querier = core.Querier
	// RefDisplay is a lightweight representation of a referenced catalog entity.
	// Sent alongside the raw ID so the frontend can display human-readable names.
	RefDisplay = core.RefDisplay
	// RefFinderRepo scans all registered entity tables for references to a given object.
	// Uses metadata.Registry to discover TypedRef and FK reference fields,
	// then queries each relevant table dynamically.
	//
	// Analogous to 1C's "Найти ссылки на объект" processing.
	RefFinderRepo = core.RefFinderRepo
	// ReferenceResolver batch-resolves catalog IDs to display names.
	// It collects IDs per table, executes one SELECT per table, and returns a map.
	//
	// Usage:
	//
	//	resolver := NewReferenceResolver()
	//	resolver.Add("cat_counterparties", doc.CounterpartyID)
	//	resolver.Add("cat_merchants", doc.MerchantID)
	//	resolved, err := resolver.Resolve(ctx)
	//	supplierName := resolved["cat_counterparties"][doc.CounterpartyID.String()]
	ReferenceResolver = core.ReferenceResolver
	// ResolvedRefs maps table → id_string → RefDisplay.
	ResolvedRefs = core.ResolvedRefs
	// RetryPolicy controls retries for one outbox message without imposing
	// webhook-specific limits on unrelated outbox consumers.
	RetryPolicy = core.RetryPolicy
	// OutboxRecord is an outbox message whose payload and trace context the
	// caller has already fixed.
	OutboxRecord = core.OutboxRecord
	// UserCard is how a configuration shows a platform user its own rows
	// reference.
	UserCard = core.UserCard
	// DocumentStatusChange is one row of a document's status history
	// (sys_document_status_history).
	DocumentStatusChange = core.DocumentStatusChange
)

// ConnectTenant binds a tenant database and its transaction manager to a child
// of ctx. The caller closes the connection pool after its work completes.
func ConnectTenant(ctx context.Context, dsn string, maxConns int32) (context.Context, func(), error) {
	return core.ConnectTenant(ctx, dsn, maxConns)
}

// DefaultTxOptions returns production-safe defaults.
func DefaultTxOptions() core.TxOptions { return core.DefaultTxOptions() }

// ExtractDBColumns extracts all column names from struct "db" tags.
// It handles embedded structs (like entity.Catalog) recursively.
// This function is called once at initialization time, so reflection overhead is acceptable.
//
// Usage:
//
//	columns := ExtractDBColumns[currency.Currency]()
//	// Returns: ["id", "code", "name", "iso_code", "symbol", ...]
func ExtractDBColumns[T any]() []string { return core.ExtractDBColumns[T]() }

// ExtractFilterFields derives trusted filter storage semantics from actual Go
// types and db tags. An optional column whitelist restricts the exposed fields.
// It is used once when repositories are registered, never for each SQL row.
func ExtractFilterFields[T any](columns ...string) map[string]filter.FieldSpec {
	return core.ExtractFilterFields[T](columns...)
}

// FilterConditions selects the rows of a catalog's or document's table by the
// filters its panel offers: its fields and the fields behind its references.
// It is for a list whose query a configuration writes itself; rows is the name
// of the table in that query. A field the profile hides is refused.
func FilterConditions(ctx context.Context, table, rows string, items []filter.Item) ([]squirrel.Sqlizer, error) {
	return core.FilterConditions(ctx, table, rows, items)
}

// IsUniqueViolation checks whether the error is a Postgres unique constraint violation (23505).
func IsUniqueViolation(err error) bool { return core.IsUniqueViolation(err) }

// MustGetTxManager returns *postgres.TxManager from context.
// It is meant for infrastructure code that needs access to GetQuerier()/GetTx().
//
// Domain code should depend only on internal/core/tx.Manager.
func MustGetTxManager(ctx context.Context) *core.TxManager { return core.MustGetTxManager(ctx) }

// NewBatchInserter creates a new batch inserter.
func NewBatchInserter(txManager *core.TxManager) *core.BatchInserter {
	return core.NewBatchInserter(txManager)
}

func NewCommandRepository() *core.CommandRepository { return core.NewCommandRepository() }

// NewDocLocker creates a new DocLocker.
func NewDocLocker() *core.DocLocker { return core.NewDocLocker() }

// NewEventLogRepo creates a new event log repository.
func NewEventLogRepo() *core.EventLogRepo { return core.NewEventLogRepo() }

func NewNotificationRepo() *core.NotificationRepo { return core.NewNotificationRepo() }

// NewOutboxPublisher creates a new outbox publisher.
func NewOutboxPublisher() *core.OutboxPublisher { return core.NewOutboxPublisher() }

// NewReferenceResolver creates a new resolver.
func NewReferenceResolver() *core.ReferenceResolver { return core.NewReferenceResolver() }

func ReadSnapshot(ctx context.Context, read func(context.Context) error) error {
	return core.ReadSnapshot(ctx, read)
}

// SerializableTxOptions for critical operations requiring serializable isolation.
func SerializableTxOptions() core.TxOptions { return core.SerializableTxOptions() }

func WebhookRetryPolicy(msg *core.OutboxMessage) core.RetryPolicy {
	return core.WebhookRetryPolicy(msg)
}

// EnqueueOutbox writes pending messages in the caller's transaction, all or
// none.
func EnqueueOutbox(ctx context.Context, records ...OutboxRecord) error {
	return core.EnqueueOutbox(ctx, records...)
}

// PendingOutboxPayloadValues lists the payload field's values of the
// aggregate type's messages that are not yet delivered.
func PendingOutboxPayloadValues(ctx context.Context, aggregateType, field string) ([]string, error) {
	return core.PendingOutboxPayloadValues(ctx, aggregateType, field)
}

// UserCards returns the cards of the users among userIDs that are not marked
// for deletion.
func UserCards(ctx context.Context, userIDs []id.ID) (map[id.ID]UserCard, error) {
	return core.UserCards(ctx, userIDs)
}

// ActiveAdminIDs lists the active system administrators in ID order.
func ActiveAdminIDs(ctx context.Context) ([]id.ID, error) { return core.ActiveAdminIDs(ctx) }

// CurrencyCodes returns the ISO codes of the currencies among currencyIDs,
// including currencies marked for deletion.
func CurrencyCodes(ctx context.Context, currencyIDs []id.ID) (map[id.ID]string, error) {
	return core.CurrencyCodes(ctx, currencyIDs)
}

// CurrencyUnit is a currency's ISO code and minor-unit decimal places.
type CurrencyUnit = core.CurrencyUnit

// CurrencyUnits returns the codes and decimal places of the currencies among
// currencyIDs, including currencies marked for deletion.
func CurrencyUnits(ctx context.Context, currencyIDs []id.ID) (map[id.ID]core.CurrencyUnit, error) {
	return core.CurrencyUnits(ctx, currencyIDs)
}

// TenantLocation is the tenant's time zone, which names the day of a document.
func TenantLocation(ctx context.Context) (*time.Location, error) { return core.TenantLocation(ctx) }

// SequenceBoundaries returns, by partition, the boundaries of the sequence of
// documents key (entity.SequenceRule): what a closing calculated before the
// boundary still holds. A partition that was never closed is left out.
func SequenceBoundaries(ctx context.Context, key string) (map[id.ID]time.Time, error) {
	return core.SequenceBoundaries(ctx, key)
}

// DocumentStatusHistory lists the status history of a document, oldest first.
func DocumentStatusHistory(ctx context.Context, documentType string, documentID id.ID) ([]DocumentStatusChange, error) {
	return core.DocumentStatusHistory(ctx, documentType, documentID)
}

// DocumentStatusHistoryBatch lists the status history of many documents in
// chronological order per document.
func DocumentStatusHistoryBatch(ctx context.Context, documentType string, documentIDs []id.ID) (map[id.ID][]DocumentStatusChange, error) {
	return core.DocumentStatusHistoryBatch(ctx, documentType, documentIDs)
}

// DocumentStatusHistorySelect returns a SELECT over sys_document_status_history
// filtered to documentType for authorized report executors.
func DocumentStatusHistorySelect(documentType string) squirrel.SelectBuilder {
	return core.DocumentStatusHistorySelect(documentType)
}
