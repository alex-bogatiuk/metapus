package postgres

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/posting"
)

// Sequences of documents (entity.SequenceRule) keep their boundaries in
// sys_sequence_boundaries. A write of a document in a sequence holds the
// sequence's shared advisory lock and a closing its exclusive one, taken
// before the closing reads what it closes: a closing never misses a
// document posted while it is calculated, and the boundary moves back for
// one posted after it. A sequence split by a column (SequenceRule.By) has a
// boundary and a lock per value of it.

// SequencePartition is the part of its sequences a document with the column
// values belongs to: the value of rule.By, zero for a sequence not split.
func SequencePartition(rule entity.SequenceRule, values map[string]any) (id.ID, error) {
	if rule.By == "" {
		return id.Nil(), nil
	}
	switch value := values[rule.By].(type) {
	case id.ID:
		return value, nil
	case *id.ID:
		if value == nil {
			return id.Nil(), nil
		}
		return *value, nil
	default:
		return id.Nil(), fmt.Errorf("a sequence is split by %s, which is not a reference of the document", rule.By)
	}
}

func lockSequence(ctx context.Context, key string, partition id.ID, exclusive bool) error {
	statement := "SELECT pg_advisory_xact_lock_shared(hashtext($1))"
	if exclusive {
		statement = "SELECT pg_advisory_xact_lock(hashtext($1))"
	}
	if _, err := MustGetTxManager(ctx).GetQuerier(ctx).Exec(ctx, statement, "sequence:"+key+":"+partition.String()); err != nil {
		return fmt.Errorf("lock sequence %s: %w", key, err)
	}
	return nil
}

// SequenceBoundary returns the boundary of the partition of the sequence key;
// ok is false for one that was never closed.
func SequenceBoundary(ctx context.Context, key string, partition id.ID) (boundary time.Time, ok bool, err error) {
	err = MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx,
		"SELECT boundary FROM sys_sequence_boundaries WHERE sequence = $1 AND partition = $2", key, partition).Scan(&boundary)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, fmt.Errorf("read sequence boundary: %w", err)
	}
	return boundary, true, nil
}

// SequenceBoundaries returns the boundaries of every partition of the sequence
// key that was ever closed.
func SequenceBoundaries(ctx context.Context, key string) (map[id.ID]time.Time, error) {
	rows, err := MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, "SELECT partition, boundary FROM sys_sequence_boundaries WHERE sequence = $1", key)
	if err != nil {
		return nil, fmt.Errorf("read sequence boundaries: %w", err)
	}
	boundaries := map[id.ID]time.Time{}
	var partition id.ID
	var boundary time.Time
	if _, err := pgx.ForEachRow(rows, []any{&partition, &boundary}, func() error {
		boundaries[partition] = boundary
		return nil
	}); err != nil {
		return nil, fmt.Errorf("read sequence boundaries: %w", err)
	}
	return boundaries, nil
}

// moveSequenceBack moves the boundary of the sequence key back to at when it
// is later.
func moveSequenceBack(ctx context.Context, key string, partition id.ID, at time.Time) error {
	_, err := MustGetTxManager(ctx).GetQuerier(ctx).Exec(ctx,
		"UPDATE sys_sequence_boundaries SET boundary = $3, updated_at = now() WHERE sequence = $1 AND partition = $2 AND boundary > $3", key, partition, at)
	if err != nil {
		return fmt.Errorf("move sequence boundary: %w", err)
	}
	return nil
}

// setSequenceBoundary sets the boundary of the sequence key to at.
func setSequenceBoundary(ctx context.Context, key string, partition id.ID, at time.Time) error {
	_, err := MustGetTxManager(ctx).GetQuerier(ctx).Exec(ctx, `
		INSERT INTO sys_sequence_boundaries (sequence, partition, boundary) VALUES ($1, $2, $3)
		ON CONFLICT (sequence, partition) DO UPDATE SET boundary = EXCLUDED.boundary, updated_at = now()
	`, key, partition, at)
	if err != nil {
		return fmt.Errorf("set sequence boundary: %w", err)
	}
	return nil
}

// SequenceWrite is a document write as its sequences see it: the document's
// date, partition and whether it is posted, before (Stored, for a stored
// document) and after the write.
type SequenceWrite struct {
	Stored          bool
	StoredDate      time.Time
	StoredPosted    bool
	StoredPartition id.ID
	Date            time.Time
	Posted          bool
	Partition       id.ID
}

// KeepSequences keeps the boundaries of the sequences of def after a write
// of doc (entity.SequenceRule): a posted document of a sequence, before or
// after the write, moves its boundary back to the earlier date; a closing
// posts only while its sequence's boundary is not before its period's
// start, and moves the boundary to the period's end, or back to its start
// when it is unposted. A posted closing moved to another period or partition
// leaves the one it closed.
func KeepSequences(ctx context.Context, def entity.Definition, doc any, write SequenceWrite) error {
	rule := def.Sequence
	storedPosted := write.Stored && write.StoredPosted
	if len(rule.In) > 0 && (write.Posted || storedPosted) {
		moves := map[id.ID]time.Time{}
		if write.Posted {
			moves[write.Partition] = write.Date
		}
		if at, ok := moves[write.StoredPartition]; storedPosted && (!ok || write.StoredDate.Before(at)) {
			moves[write.StoredPartition] = write.StoredDate
		}
		for _, key := range rule.In {
			for _, partition := range sortedPartitions(moves) {
				if err := lockSequence(ctx, key, partition, false); err != nil {
					return err
				}
				if err := moveSequenceBack(ctx, key, partition, moves[partition]); err != nil {
					return err
				}
			}
		}
	}
	if rule.Restores == "" || !write.Posted && !storedPosted {
		return nil
	}
	closing, ok := doc.(entity.SequencePeriod)
	if !ok {
		return fmt.Errorf("document %s restores sequence %s but has no period", def.Name, rule.Restores)
	}
	loc, err := TenantLocation(ctx)
	if err != nil {
		return err
	}
	from, to := closing.SequencePeriod(loc)
	partitions := map[id.ID]time.Time{write.Partition: from}
	if storedPosted {
		partitions[write.StoredPartition] = from
	}
	for _, partition := range sortedPartitions(partitions) {
		if err := lockSequence(ctx, rule.Restores, partition, true); err != nil {
			return err
		}
	}
	if storedPosted && (write.StoredPartition != write.Partition || write.StoredDate.Before(from) || !write.StoredDate.Before(to)) {
		if err := moveSequenceBack(ctx, rule.Restores, write.StoredPartition, write.StoredDate); err != nil {
			return err
		}
	}
	if !write.Posted {
		return moveSequenceBack(ctx, rule.Restores, write.Partition, from)
	}
	boundary, closed, err := SequenceBoundary(ctx, rule.Restores, write.Partition)
	if err != nil {
		return err
	}
	if closed && boundary.Before(from) {
		return posting.NewSequenceNotRestored(types.DateOf(boundary, loc))
	}
	return setSequenceBoundary(ctx, rule.Restores, write.Partition, to)
}

// sortedPartitions orders partitions, so writes lock them in one order.
func sortedPartitions(partitions map[id.ID]time.Time) []id.ID {
	return slices.SortedFunc(maps.Keys(partitions), func(a, b id.ID) int { return bytes.Compare(a[:], b[:]) })
}

// SequenceLocker is the posting engine's recorder that takes the locks of
// sequences before a document is posted: the exclusive lock of the
// sequence a closing restores, before it reads what it closes, and the
// shared lock of the sequences a document is in.
type SequenceLocker struct{}

// NewSequenceLocker returns the sequence locker.
func NewSequenceLocker() *SequenceLocker { return &SequenceLocker{} }

func (*SequenceLocker) Name() string { return "sequences" }

func (*SequenceLocker) RecordFromSet(context.Context, *posting.MovementSet) error { return nil }

func (*SequenceLocker) ReverseMovements(context.Context, id.ID, int) error { return nil }

func (*SequenceLocker) LockPostingResources(ctx context.Context, doc posting.Postable) error {
	provider, ok := doc.(entity.DefinitionProvider)
	if !ok {
		return nil
	}
	rule := provider.EntityDefinition().Sequence
	if !rule.Declared() {
		return nil
	}
	partition, err := SequencePartition(rule, StructToMap(doc))
	if err != nil {
		return err
	}
	if rule.Restores != "" {
		if err := lockSequence(ctx, rule.Restores, partition, true); err != nil {
			return err
		}
	}
	for _, key := range rule.In {
		if err := lockSequence(ctx, key, partition, false); err != nil {
			return err
		}
	}
	return nil
}

func (*SequenceLocker) LockReversalResources(context.Context, id.ID) error { return nil }
