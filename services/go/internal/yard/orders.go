package yard

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"

	"torre.example/services/internal/platform"
)

// OrdersTopic tells whether the cargo of a truck can be loaded. An order blocked by a quarantine keeps
// its truck away from the docks: a problem in the cold room shows up in the yard.
const OrdersTopic = "orders.events.v1"

const typeOrderStatus = "torre.orders.order.status.changed.v1"

// Orders keeps the last known status of each order.
type Orders struct {
	Client *kgo.Client
	Store  *Store
	Group  string
	Log    *slog.Logger

	lastPoll atomic.Int64
}

type orderChange struct {
	number, status string
	at             time.Time
}

// parseOrder returns nil for an event of another type, and an error for a message that is not a valid event.
func parseOrder(value []byte) (*orderChange, error) {
	var env struct {
		SpecVersion string `json:"specversion"`
		Type        string `json:"type"`
		Data        struct {
			OrderNumber string `json:"orderNumber"`
			To          string `json:"to"`
			ChangedAt   string `json:"changedAt"`
		} `json:"data"`
	}
	if err := json.Unmarshal(value, &env); err != nil {
		return nil, errors.New("JSON inválido")
	}
	if env.SpecVersion != "1.0" || env.Type == "" {
		return nil, errors.New("não é um evento CloudEvents 1.0")
	}
	if env.Type != typeOrderStatus {
		return nil, nil
	}
	at, err := time.Parse(time.RFC3339Nano, env.Data.ChangedAt)
	if err != nil || !orderRe.MatchString(env.Data.OrderNumber) || env.Data.To == "" || len(env.Data.To) > 32 {
		return nil, errors.New("mudança de pedido sem número, situação ou horário válidos")
	}
	return &orderChange{number: env.Data.OrderNumber, status: env.Data.To, at: at}, nil
}

// Run reads until ctx is cancelled. An offset is marked only after its message is stored.
func (o *Orders) Run(ctx context.Context) {
	o.lastPoll.Store(time.Now().UnixNano())
	for ctx.Err() == nil {
		pollCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		fetches := o.Client.PollRecords(pollCtx, 200)
		cancel()
		if ctx.Err() != nil {
			return
		}
		o.lastPoll.Store(time.Now().UnixNano())
		fetches.EachError(func(topic string, partition int32, err error) {
			if !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
				o.Log.Warn("erro ao buscar mensagens", "topic", topic, "partition", partition, "err", err)
			}
		})
		records := fetches.Records()
		if len(records) == 0 {
			continue
		}
		backoff := 500 * time.Millisecond
		for {
			writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			err := o.apply(writeCtx, records)
			cancel()
			if err == nil {
				break
			}
			o.Log.Warn("situação dos pedidos não gravada; nova tentativa", "err", err, "espera", backoff)
			select {
			case <-ctx.Done():
				return // not stored and not marked: read again on the next start
			case <-time.After(backoff):
			}
			backoff = min(backoff*2, 10*time.Second)
			o.lastPoll.Store(time.Now().UnixNano())
		}
		o.Client.MarkCommitRecords(records...)
	}
}

// apply is idempotent and tolerates any order: an older change never overwrites a newer one.
func (o *Orders) apply(ctx context.Context, records []*kgo.Record) error {
	tx, err := o.Store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background()) //nolint:errcheck
	for _, r := range records {
		c, err := parseOrder(r.Value)
		if err != nil {
			o.Log.Warn("mensagem inválida enviada para dlq.v1", "topic", r.Topic, "partition", r.Partition, "offset", r.Offset, "reason", err)
			env, err := platform.NewDeadLetter(Source, o.Group, r, "SCHEMA_INVALID", err.Error(), o.Store.Now())
			if err != nil {
				return err
			}
			if err := platform.OutboxInsert(ctx, tx, platform.DeadLetterTopic, env); err != nil {
				return err
			}
			continue
		}
		if c == nil {
			continue
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO order_status (order_number, status, changed_at) VALUES ($1, $2, $3)
			ON CONFLICT (order_number) DO UPDATE SET status = EXCLUDED.status, changed_at = EXCLUDED.changed_at
			 WHERE order_status.changed_at <= EXCLUDED.changed_at`, c.number, c.status, c.at); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// Healthy reports whether the loop completed a poll recently.
func (o *Orders) Healthy(maxAge time.Duration) bool {
	return time.Since(time.Unix(0, o.lastPoll.Load())) < maxAge
}
