package audit

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store writes and reads the chain in PostgreSQL. The service role can only insert and read.
type Store struct {
	Pool *pgxpool.Pool
	// LockKey serializes appends with a transaction advisory lock, so two replicas never fork the chain.
	LockKey int64
	Now     func() time.Time
}

const columns = `seq, event_id::text, topic, kafka_partition, kafka_offset, event_type, source, subject,
	correlation_id::text, actor_kind, actor_id, actor_name, action, coalesce(outcome, ''), occurred_at,
	recorded_at, content, prev_hash, hash`

const insertSQL = `INSERT INTO audit_entries (seq, event_id, topic, kafka_partition, kafka_offset, event_type, source,
	subject, correlation_id, actor_kind, actor_id, actor_name, action, outcome, occurred_at, recorded_at, content,
	prev_hash, hash)
	VALUES ($1, $2::uuid, $3, $4, $5, $6, $7, $8, $9::uuid, $10, $11, $12, $13, nullif($14, ''), $15, $16, $17, $18, $19)`

// Append adds the entries at the end of the chain, in order, in one transaction. An event already in
// the trail (a redelivery) is skipped. Returns how many entries were appended and how many skipped.
func (s *Store) Append(ctx context.Context, entries []Entry) (appended, duplicates int, err error) {
	if len(entries) == 0 {
		return 0, 0, nil
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, s.LockKey); err != nil {
		return 0, 0, err
	}
	ids := make([]string, len(entries))
	for i := range entries {
		ids[i] = entries[i].EventID
	}
	seen := map[string]bool{}
	rows, err := tx.Query(ctx, `SELECT event_id::text FROM audit_entries WHERE event_id = ANY($1::uuid[])`, ids)
	if err != nil {
		return 0, 0, err
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, 0, err
		}
		seen[id] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, 0, err
	}

	seq, prev := int64(0), Genesis
	err = tx.QueryRow(ctx, `SELECT seq, hash FROM audit_entries ORDER BY seq DESC LIMIT 1`).Scan(&seq, &prev)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return 0, 0, err
	}
	now := s.Now().UTC().Truncate(time.Millisecond)
	batch := &pgx.Batch{}
	for i := range entries {
		e := entries[i]
		if seen[e.EventID] {
			duplicates++
			continue
		}
		seen[e.EventID] = true
		e.Seq, e.PrevHash, e.RecordedAt = seq+1, prev, now
		e.OccurredAt = e.OccurredAt.UTC().Truncate(time.Millisecond)
		if e.Hash, err = e.ComputeHash(); err != nil {
			return 0, 0, fmt.Errorf("hash do evento %s: %w", e.EventID, err)
		}
		batch.Queue(insertSQL, e.Seq, e.EventID, e.Topic, e.Partition, e.Offset, e.Type, e.Source, e.Subject,
			e.CorrelationID, e.Actor.Kind, e.Actor.ID, e.Actor.Name, e.Action, e.Outcome, e.OccurredAt, e.RecordedAt,
			e.Content, e.PrevHash, e.Hash)
		seq, prev = e.Seq, e.Hash
		appended++
	}
	if batch.Len() > 0 {
		// Pipelined: one round trip for the whole batch.
		if err := tx.SendBatch(ctx, batch).Close(); err != nil {
			return 0, 0, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, 0, err
	}
	return appended, duplicates, nil
}

func scanEntry(row pgx.Row, e *Entry) error {
	return row.Scan(&e.Seq, &e.EventID, &e.Topic, &e.Partition, &e.Offset, &e.Type, &e.Source, &e.Subject,
		&e.CorrelationID, &e.Actor.Kind, &e.Actor.ID, &e.Actor.Name, &e.Action, &e.Outcome, &e.OccurredAt,
		&e.RecordedAt, &e.Content, &e.PrevHash, &e.Hash)
}

// Head returns the last record's sequence number and hash (0 and the genesis hash when empty).
func (s *Store) Head(ctx context.Context) (int64, string, error) {
	seq, hash := int64(0), Genesis
	err := s.Pool.QueryRow(ctx, `SELECT seq, hash FROM audit_entries ORDER BY seq DESC LIMIT 1`).Scan(&seq, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return seq, hash, err
}

// VerifyResult is the answer of GET /verify.
type VerifyResult struct {
	Valid       bool     `json:"valid"`
	Expected    int64    `json:"expected"` // records the chain should have (its last sequence number)
	Checked     int64    `json:"checked"`  // records found consistent before the first problem
	HeadSeq     int64    `json:"headSeq,omitempty"`
	HeadHash    string   `json:"headHash,omitempty"`
	FirstBroken *Problem `json:"firstBroken,omitempty"`
	DurationMs  int64    `json:"durationMs"`
	CheckedAt   string   `json:"checkedAt"`
}

// Verify walks the whole chain, up to the head it finds when it starts, in pages of 500 records.
func (s *Store) Verify(ctx context.Context) (VerifyResult, error) {
	started := time.Now()
	head, _, err := s.Head(ctx)
	if err != nil {
		return VerifyResult{}, err
	}
	w := NewWalker()
	var problem *Problem
	after := int64(0)
	for problem == nil && after < head {
		rows, err := s.Pool.Query(ctx, `SELECT `+columns+` FROM audit_entries WHERE seq > $1 AND seq <= $2
			ORDER BY seq LIMIT 500`, after, head)
		if err != nil {
			return VerifyResult{}, err
		}
		n := 0
		for rows.Next() {
			var e Entry
			if err := scanEntry(rows, &e); err != nil {
				rows.Close()
				return VerifyResult{}, err
			}
			n++
			after = e.Seq
			if problem, err = w.Step(&e); err != nil {
				rows.Close()
				return VerifyResult{}, err
			}
			if problem != nil {
				break
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return VerifyResult{}, err
		}
		if n == 0 {
			break
		}
	}
	res := VerifyResult{Valid: problem == nil, Expected: head, Checked: w.Checked(), FirstBroken: problem,
		DurationMs: time.Since(started).Milliseconds(), CheckedAt: Millis(time.Now())}
	if problem == nil {
		res.HeadSeq, res.HeadHash = w.Head()
	}
	return res, nil
}
