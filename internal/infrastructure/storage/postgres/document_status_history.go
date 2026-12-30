package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/Masterminds/squirrel"

	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

// DocumentStatusChange is one row of a document's status history
// (sys_document_status_history): the status the document was written in,
// the one it had before (empty for a new document), when and by whom.
type DocumentStatusChange struct {
	Status         string
	PreviousStatus string
	ChangedAt      time.Time
	// ChangedBy is the user who wrote the document; nil for the system.
	ChangedBy *id.ID
}

// RecordDocumentStatus adds a row to the status history of the document of
// type documentType (its entity key): it is now in status, after previous.
// The user of ctx is its author.
func RecordDocumentStatus(ctx context.Context, documentType string, documentID any, status, previous string) error {
	var author *id.ID
	if user, err := id.Parse(appctx.GetUserID(ctx)); err == nil && !id.IsNil(user) {
		author = &user
	}
	var before *string
	if previous != "" {
		before = &previous
	}
	_, err := MustGetTxManager(ctx).GetQuerier(ctx).Exec(ctx, `
		INSERT INTO sys_document_status_history (document_type, document_id, status, previous_status, changed_by)
		VALUES ($1, $2, $3, $4, $5)
	`, documentType, documentID, status, before, author)
	if err != nil {
		return fmt.Errorf("record document status: %w", err)
	}
	return nil
}

// DocumentStatusHistory lists the status history of a document, oldest
// first.
func DocumentStatusHistory(ctx context.Context, documentType string, documentID id.ID) ([]DocumentStatusChange, error) {
	rows, err := MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT status, COALESCE(previous_status, ''), changed_at, changed_by
		FROM sys_document_status_history
		WHERE document_type = $1 AND document_id = $2
		ORDER BY changed_at, id
	`, documentType, documentID)
	if err != nil {
		return nil, fmt.Errorf("read document status history: %w", err)
	}
	defer rows.Close()
	history := []DocumentStatusChange{}
	for rows.Next() {
		var change DocumentStatusChange
		if err := rows.Scan(&change.Status, &change.PreviousStatus, &change.ChangedAt, &change.ChangedBy); err != nil {
			return nil, fmt.Errorf("scan document status history: %w", err)
		}
		history = append(history, change)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read document status history: %w", err)
	}
	return history, nil
}

// DocumentStatusHistoryBatch lists the status history of many documents of
// documentType in chronological order per document.
func DocumentStatusHistoryBatch(ctx context.Context, documentType string, documentIDs []id.ID) (map[id.ID][]DocumentStatusChange, error) {
	result := make(map[id.ID][]DocumentStatusChange, len(documentIDs))
	if len(documentIDs) == 0 {
		return result, nil
	}
	rows, err := MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT document_id, status, COALESCE(previous_status, ''), changed_at, changed_by
		FROM sys_document_status_history
		WHERE document_type = $1 AND document_id = ANY($2)
		ORDER BY document_id, changed_at, id
	`, documentType, documentIDs)
	if err != nil {
		return nil, fmt.Errorf("read document status history batch: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var docID id.ID
		var change DocumentStatusChange
		if err := rows.Scan(&docID, &change.Status, &change.PreviousStatus, &change.ChangedAt, &change.ChangedBy); err != nil {
			return nil, fmt.Errorf("scan document status history batch: %w", err)
		}
		result[docID] = append(result[docID], change)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read document status history batch: %w", err)
	}
	return result, nil
}

// DocumentStatusHistorySelect returns a SELECT over sys_document_status_history
// filtered to documentType, projecting (id, document_id, status, previous_status,
// changed_at, changed_by) for authorized report executors.
func DocumentStatusHistorySelect(documentType string) squirrel.SelectBuilder {
	return squirrel.Select("id", "document_id", "status", "previous_status", "changed_at", "changed_by").
		From("sys_document_status_history").
		Where(squirrel.Eq{"document_type": documentType})
}
