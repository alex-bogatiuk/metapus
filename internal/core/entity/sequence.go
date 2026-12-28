package entity

import (
	"fmt"
	"slices"
	"time"
)

// SequenceRule places a document in sequences of documents
// (последовательности документов): the order in which their posting must be
// processed by a period's closing, such as the month closing that costs the
// stock. Each sequence has a boundary, the moment up to which it is
// restored: every document before it was taken into account by a posted
// closing.
//
// The document repository keeps the boundary on every write. Posting,
// reposting or unposting a document of In dated before the boundary moves
// the boundary back to its date, so the closings from there on are to be
// posted again. A document that Restores a sequence closes a period
// (SequencePeriod): it posts only while the boundary is not before the
// period's start, and its posting moves the boundary to the period's end.
type SequenceRule struct {
	// In are the keys of the sequences the document belongs to.
	In []string
	// Restores is the key of the sequence the document closes; its model
	// implements SequencePeriod.
	Restores string
	// By is a column of the document, a reference such as organization_id,
	// that splits the sequence: each value has its own boundary and is closed
	// on its own. Every document of the sequence names the same split.
	By string
	// Statuses are the statuses of Definition.Statuses the document is in its
	// sequences In with, for one that moves registers only in some of them: a
	// write that neither leaves nor enters them moves no boundary. Empty means any.
	Statuses []string
}

// Counts reports whether a posted document with the status is in the sequences
// of the rule.
func (r SequenceRule) Counts(status string) bool {
	return len(r.Statuses) == 0 || slices.Contains(r.Statuses, status)
}

// SequencePeriod is the period [From, To) a document restoring a sequence
// closes. Its days and months are those of loc, the tenant's time zone, as in
// reports and the period lock (types.DateOf, types.Date.Start).
type SequencePeriod interface {
	SequencePeriod(loc *time.Location) (from, to time.Time)
}

// Declared reports whether the rule places the document in any sequence.
func (r SequenceRule) Declared() bool { return len(r.In) > 0 || r.Restores != "" }

// SplitsLike reports whether the rules agree on how the sequences they share
// are split.
func (r SequenceRule) SplitsLike(other SequenceRule) bool {
	if r.By == other.By {
		return true
	}
	shared := func(key string) bool { return key != "" && (key == other.Restores || slices.Contains(other.In, key)) }
	return !shared(r.Restores) && !slices.ContainsFunc(r.In, shared)
}

func (r SequenceRule) validate(entityName string) error {
	if r.By != "" && (!r.Declared() || !definitionKey.MatchString(r.By)) {
		return fmt.Errorf("entity %q: a sequence is split by a column of its documents, not %q", entityName, r.By)
	}
	for i, key := range r.In {
		if !definitionKey.MatchString(key) || slices.Contains(r.In[:i], key) {
			return fmt.Errorf("entity %q: sequence %q must be a snake_case key listed once", entityName, key)
		}
	}
	if r.Restores != "" && (!definitionKey.MatchString(r.Restores) || slices.Contains(r.In, r.Restores)) {
		return fmt.Errorf("entity %q: a document restores a sequence %q it is not in, by a snake_case key", entityName, r.Restores)
	}
	return nil
}
