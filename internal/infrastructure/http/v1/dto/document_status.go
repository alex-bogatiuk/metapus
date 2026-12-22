package dto

import (
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/types"
)

// DocumentStatusChange is one row of a document's status history: the
// status the document was written in and the one it had before (empty for a
// new document), with their names, when, and who wrote it (empty for the
// system). DurationSeconds is the time the document stayed in Status: until
// the next change, or until now for the current status. A document closed
// now (entity.StatusValue.Closed) has none.
type DocumentStatusChange struct {
	Status              string    `json:"status"`
	StatusLabel         string    `json:"statusLabel"`
	PreviousStatus      string    `json:"previousStatus,omitempty"`
	PreviousStatusLabel string    `json:"previousStatusLabel,omitempty"`
	ChangedAt           time.Time `json:"changedAt"`
	ChangedBy           string    `json:"changedBy,omitempty"`
	ChangedByName       string    `json:"changedByName,omitempty"`
	DurationSeconds     *int64    `json:"durationSeconds,omitempty"`
}

// DocumentStatusDuration is the time a document spent in one status over all
// its visits. Ongoing marks the current status while its time still grows.
type DocumentStatusDuration struct {
	Status       string `json:"status"`
	StatusLabel  string `json:"statusLabel"`
	TotalSeconds int64  `json:"totalSeconds"`
	Visits       int    `json:"visits"`
	Ongoing      bool   `json:"ongoing"`
}

// DocumentStatusHistoryResponse is GET /document/<route>/:id/status-history:
// the document's status changes, oldest first, and the time in each status in
// the order the document reached them. WorkSeconds is the time in the statuses
// that are not closed.
type DocumentStatusHistoryResponse struct {
	Items       []DocumentStatusChange   `json:"items"`
	Summary     []DocumentStatusDuration `json:"summary"`
	WorkSeconds int64                    `json:"workSeconds"`
}

// SequenceStateResponse is GET /document/<route>/:id/sequence of a document
// that closes a period: the sequence it restores, the period [periodFrom,
// periodTo) it closes, the moment up to which the sequence is restored
// (absent when no closing was posted yet), whether the posted document is
// outdated (documents before its period's end changed after it), and
// whether an earlier period is to be closed again before it can be posted.
type SequenceStateResponse struct {
	Sequence   string     `json:"sequence"`
	PeriodFrom time.Time  `json:"periodFrom"`
	PeriodTo   time.Time  `json:"periodTo"`
	Boundary   *time.Time `json:"boundary,omitempty"`
	// BoundaryDate is the boundary's day in the tenant's time zone.
	BoundaryDate  *types.Date `json:"boundaryDate,omitempty"`
	Outdated      bool        `json:"outdated"`
	EarlierBroken bool        `json:"earlierBroken"`
}
