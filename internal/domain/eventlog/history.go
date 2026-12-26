package eventlog

import (
	"context"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
)

// HistoryReader reads the records of one catalog item or document with their
// values. Its caller checks the right to read the object and its fields.
type HistoryReader interface {
	ObjectHistory(ctx context.Context, query HistoryQuery) (HistoryPage, error)
}

// HistoryQuery selects a page of the history, newest first.
type HistoryQuery struct {
	EntityType string
	EntityID   id.ID
	// Cursor is HistoryPage.NextCursor of the page before; empty for the first.
	Cursor string
	Limit  int
	// Track names a header column whose value the reader needs as it was right
	// after the newest record of the page.
	Track string
}

// HistoryPage is a page of the history. NextCursor is empty on the last one.
type HistoryPage struct {
	Records    []HistoryRecord
	NextCursor string
	// Tracked is the value of HistoryQuery.Track; nil when nothing newer than
	// the page changed it, so it is the one the object has now.
	Tracked json.RawMessage
}

// HistoryRecord is one write of the object.
type HistoryRecord struct {
	ID   id.ID
	Type EventType
	At   time.Time
	// Author is the user's name; empty for the system.
	Author string
	// Posting is what the write did to the posting of the document besides what
	// Type says.
	Posting Posting
	Changes ObjectChanges
}
