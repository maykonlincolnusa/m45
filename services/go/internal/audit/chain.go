package audit

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// Genesis is the previous hash of the first record.
var Genesis = strings.Repeat("0", 64)

// Actor is who did it: a person (kind user) or a service (kind system).
type Actor struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Entry is one record of the trail. Every field except Hash is covered by Hash.
type Entry struct {
	Seq           int64
	EventID       string
	Topic         string
	Partition     int32
	Offset        int64
	Type          string
	Source        string // origin: the service that produced the event
	Subject       string
	CorrelationID string
	Actor         Actor     // who
	Action        string    // what
	Outcome       string    // ALLOWED, DENIED or FAILED for user actions; empty otherwise
	OccurredAt    time.Time // when it happened (event time)
	RecordedAt    time.Time // when the trail stored it
	Content       string    // the whole event in canonical JSON (RFC 8785)
	PrevHash      string
	Hash          string
}

// Record is the canonical JSON of the entry without the two hashes.
func (e *Entry) Record() ([]byte, error) {
	var outcome any
	if e.Outcome != "" {
		outcome = e.Outcome
	}
	return Canonical(map[string]any{
		"seq":           e.Seq,
		"eventId":       e.EventID,
		"topic":         e.Topic,
		"partition":     e.Partition,
		"offset":        e.Offset,
		"type":          e.Type,
		"source":        e.Source,
		"subject":       e.Subject,
		"correlationId": e.CorrelationID,
		"actor":         map[string]any{"kind": e.Actor.Kind, "id": e.Actor.ID, "name": e.Actor.Name},
		"action":        e.Action,
		"outcome":       outcome,
		"occurredAt":    Millis(e.OccurredAt),
		"recordedAt":    Millis(e.RecordedAt),
		"event":         Raw(e.Content),
	})
}

// ComputeHash returns hex(SHA-256(PrevHash || Record)): the hash of the previous record followed by
// this record's own content in canonical JSON.
func (e *Entry) ComputeHash() (string, error) {
	rec, err := e.Record()
	if err != nil {
		return "", err
	}
	h := sha256.New()
	h.Write([]byte(e.PrevHash))
	h.Write(rec)
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Millis formats an instant in UTC with millisecond precision, the precision kept in the database.
func Millis(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

// Problem kinds reported by the verification.
const (
	ProblemMissing       = "MISSING"        // a sequence number is absent: a record was deleted
	ProblemAltered       = "ALTERED"        // the record no longer matches its own hash
	ProblemHashRewritten = "HASH_REWRITTEN" // altered and re-hashed; the next record keeps the original hash
	ProblemBrokenLink    = "BROKEN_LINK"    // the record does not point to the hash before it
)

// Problem is the first broken point of the chain.
type Problem struct {
	Seq     int64  `json:"seq"`
	EventID string `json:"eventId,omitempty"`
	Kind    string `json:"kind"`
	Detail  string `json:"detail"`
}

// Walker checks the chain one record at a time, in sequence order, with constant memory.
type Walker struct {
	next        int64 // sequence number expected next
	prevSeq     int64
	prevEventID string
	prevHash    string
	checked     int64
}

func NewWalker() *Walker { return &Walker{next: 1, prevHash: Genesis} }

// Checked is how many records were found consistent.
func (w *Walker) Checked() int64 { return w.checked }

// Head is the last consistent record (sequence 0 and the genesis hash for an empty chain).
func (w *Walker) Head() (int64, string) { return w.prevSeq, w.prevHash }

// Step checks one record and returns the first problem, if any. After a problem the walk stops.
func (w *Walker) Step(e *Entry) (*Problem, error) {
	if e.Seq != w.next {
		return &Problem{Seq: w.next, Kind: ProblemMissing,
			Detail: fmt.Sprintf("o registro %d não existe: a sequência pula de %d para %d", w.next, w.next-1, e.Seq)}, nil
	}
	got, err := e.ComputeHash()
	if err != nil {
		return nil, err
	}
	if got != e.Hash {
		return &Problem{Seq: e.Seq, EventID: e.EventID, Kind: ProblemAltered,
			Detail: "o conteúdo do registro foi alterado: o hash recalculado não confere com o hash guardado"}, nil
	}
	if e.PrevHash != w.prevHash {
		if w.prevSeq == 0 {
			return &Problem{Seq: e.Seq, EventID: e.EventID, Kind: ProblemBrokenLink,
				Detail: "o primeiro registro não parte da origem da cadeia"}, nil
		}
		// This record is consistent with the hash it stores for its predecessor, so that stored value
		// is the original one: the predecessor was altered and its hash recalculated.
		return &Problem{Seq: w.prevSeq, EventID: w.prevEventID, Kind: ProblemHashRewritten,
			Detail: fmt.Sprintf("o registro foi alterado e o hash dele recalculado; o registro %d guarda o hash original", e.Seq)}, nil
	}
	w.prevSeq, w.prevEventID, w.prevHash = e.Seq, e.EventID, e.Hash
	w.next = e.Seq + 1
	w.checked++
	return nil, nil
}
