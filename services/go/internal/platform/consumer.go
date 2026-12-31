package platform

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"regexp"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kgo"
)

// Event is a CloudEvents message read from a topic.
type Event struct {
	ID            string
	Type          string
	Topic         string
	Subject       string
	CorrelationID string
	Time          time.Time
	Data          json.RawMessage
}

// Into reads the event's data. An unknown field is accepted: a producer may add one.
func (e Event) Into(out any) error {
	if err := json.Unmarshal(e.Data, out); err != nil {
		return BadInput("conteúdo do evento fora do formato esperado")
	}
	return nil
}

// Handler applies one event. A BadInput sends the message to dlq.v1; any other error is tried again.
type Handler func(ctx context.Context, tx pgx.Tx, e Event) error

// UUIDRe is the canonical form of an identifier.
var UUIDRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// ParseEvent reads the envelope. The error never repeats the content.
func ParseEvent(topic string, value []byte) (Event, error) {
	var env Envelope
	if err := json.Unmarshal(value, &env); err != nil {
		return Event{}, BadInput("JSON inválido")
	}
	if env.SpecVersion != "1.0" || env.Type == "" {
		return Event{}, BadInput("não é um evento CloudEvents 1.0")
	}
	at, err := time.Parse(time.RFC3339Nano, env.Time)
	if err != nil || !UUIDRe.MatchString(env.ID) || !UUIDRe.MatchString(env.CorrelationID) || env.Subject == "" {
		return Event{}, BadInput("envelope sem identificador, assunto ou horário válidos")
	}
	return Event{ID: env.ID, Type: env.Type, Topic: topic, Subject: env.Subject, CorrelationID: env.CorrelationID, Time: at, Data: env.Data}, nil
}

// dataAttempts: content refused by the database is tried this many times before it goes to dlq.v1. A
// constraint can also refuse because of something being written at the same moment.
const dataAttempts = 3

// Consumer reads topics and applies each event exactly once: the change, the mark of the event as done and
// the events it causes are one transaction, and the offset is confirmed only after it. A message that
// cannot be applied goes to dlq.v1 with the reason, and never stops the ones behind it.
type Consumer struct {
	Client   *kgo.Client
	Pool     *pgxpool.Pool
	Source   string
	Group    string
	Handlers map[string]Handler
	Log      *slog.Logger

	lastPoll atomic.Int64
	// Since: a service installed later reads the history. What was unreadable before it existed is not news.
	Since time.Time
	// Repeatable: types that say how things are. Applying one again changes nothing, so it is not remembered.
	Repeatable map[string]bool
}

// Run reads until ctx is cancelled.
func (c *Consumer) Run(ctx context.Context) {
	c.lastPoll.Store(time.Now().UnixNano())
	for ctx.Err() == nil {
		pollCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		fetches := c.Client.PollRecords(pollCtx, 200)
		cancel()
		if ctx.Err() != nil {
			return
		}
		c.lastPoll.Store(time.Now().UnixNano())
		fetches.EachError(func(topic string, partition int32, err error) {
			if !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
				c.Log.Warn("erro ao buscar mensagens", "topic", topic, "partition", partition, "err", err)
			}
		})
		records := fetches.Records()
		if len(records) == 0 {
			continue
		}
		backoff := 500 * time.Millisecond
		for attempt := 1; ; attempt++ {
			writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
			err := c.apply(writeCtx, records, attempt)
			cancel()
			if err == nil {
				break
			}
			c.Log.Warn("eventos não aplicados; nova tentativa", "attempt", attempt, "err", err, "espera", backoff)
			select {
			case <-ctx.Done():
				return // not applied and not marked: read again on the next start
			case <-time.After(backoff):
			}
			backoff = min(backoff*2, 10*time.Second)
			c.lastPoll.Store(time.Now().UnixNano())
		}
		c.Client.MarkCommitRecords(records...)
	}
}

func (c *Consumer) apply(ctx context.Context, records []*kgo.Record, attempt int) error {
	type work struct {
		record *kgo.Record
		event  Event
		bad    error
	}
	var todo []work
	for _, r := range records {
		e, err := ParseEvent(r.Topic, r.Value)
		if err != nil {
			todo = append(todo, work{record: r, bad: err})
		} else if c.Handlers[e.Type] != nil {
			todo = append(todo, work{record: r, event: e})
		}
	}
	if len(todo) == 0 {
		return nil // nothing here is of interest: the database is not touched
	}
	return OneAtATime(ctx, c.Pool, WriterLock, time.Now, func(ctx context.Context, tx pgx.Tx, now time.Time) error {
		for _, w := range todo {
			err := w.bad
			if err == nil {
				err = c.one(ctx, tx, w.event)
			}
			var bad BadInput
			switch {
			case err == nil:
			case errors.As(err, &bad):
				if err := c.deadLetter(ctx, tx, w.record, "SCHEMA_INVALID", bad.Error(), now); err != nil {
					return err
				}
			case refusedByData(err) && attempt >= dataAttempts:
				c.Log.Error("evento recusado pelo banco", "type", w.event.Type, "event", w.event.ID, "err", err)
				if err := c.deadLetter(ctx, tx, w.record, "PROCESSING_FAILED", "o conteúdo do evento foi recusado pelo banco", now); err != nil {
					return err
				}
			default:
				return err
			}
		}
		return nil
	})
}

// one applies an event inside a savepoint: what a failed one wrote is undone without losing the others.
func (c *Consumer) one(ctx context.Context, tx pgx.Tx, e Event) error {
	sp, err := tx.Begin(ctx)
	if err != nil {
		return err
	}
	defer sp.Rollback(context.Background()) //nolint:errcheck
	if !c.Repeatable[e.Type] {
		done, err := sp.Exec(ctx, `INSERT INTO processed_events (event_id) VALUES ($1::text::uuid) ON CONFLICT DO NOTHING`, e.ID)
		if err != nil {
			return err
		}
		if done.RowsAffected() == 0 {
			return nil // the same event again: at least once on the wire, once in the data
		}
	}
	if err := c.Handlers[e.Type](ctx, sp, e); err != nil {
		return err
	}
	return sp.Commit(ctx)
}

func (c *Consumer) deadLetter(ctx context.Context, tx pgx.Tx, r *kgo.Record, kind, reason string, now time.Time) error {
	if r.Timestamp.Before(c.Since) {
		c.Log.Info("mensagem antiga ilegível ignorada", "topic", r.Topic, "partition", r.Partition, "offset", r.Offset)
		return nil
	}
	c.Log.Warn("mensagem enviada para dlq.v1", "topic", r.Topic, "partition", r.Partition, "offset", r.Offset, "reason", reason)
	if r.Topic == DeadLetterTopic {
		return nil // it is already there
	}
	env, err := NewDeadLetter(c.Source, c.Group, r, kind, reason, now)
	if err != nil {
		return err
	}
	return OutboxInsert(ctx, tx, DeadLetterTopic, env)
}

// Healthy reports whether the loop completed a poll recently.
func (c *Consumer) Healthy(maxAge time.Duration) bool {
	return time.Since(time.Unix(0, c.lastPoll.Load())) < maxAge
}
