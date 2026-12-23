package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kgo"
)

// OutboxInsert writes an event in the caller's transaction (same transaction as the data).
func OutboxInsert(ctx context.Context, tx pgx.Tx, topic string, env Envelope) error {
	payload, err := json.Marshal(env)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO outbox (topic, message_key, payload) VALUES ($1, $2, $3)`,
		topic, env.Subject, payload)
	return err
}

// OutboxPublisher sends pending outbox rows to Kafka in sequence order.
// Delivery is at-least-once: a row is marked published only after the broker acknowledged it,
// so a crash in between re-sends it and consumers deduplicate by event id.
type OutboxPublisher struct {
	Pool     *pgxpool.Pool
	Client   *kgo.Client
	LockKey  int64 // advisory lock: one publisher at a time keeps per-key order across replicas
	Batch    int
	Interval time.Duration
	Log      *slog.Logger

	lastOK atomic.Int64 // unix nanos of the last successful round trip to the broker
}

// Run publishes until ctx is cancelled, then makes a final attempt to drain what is pending.
func (p *OutboxPublisher) Run(ctx context.Context) {
	ticker := time.NewTicker(p.Interval)
	defer ticker.Stop()
	cleanup := time.NewTicker(time.Minute)
	defer cleanup.Stop()
	backoff := p.Interval
	for {
		select {
		case <-ctx.Done():
			drainCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			for {
				n, err := p.publishOnce(drainCtx)
				if err != nil || n == 0 {
					if err != nil {
						p.Log.Warn("outbox: pendências ficam para a próxima subida", "err", err)
					}
					break
				}
			}
			cancel()
			return
		case <-cleanup.C:
			if _, err := p.Pool.Exec(ctx,
				`DELETE FROM outbox WHERE published_at < now() - interval '1 hour'`); err != nil && ctx.Err() == nil {
				p.Log.Warn("outbox: limpeza falhou", "err", err)
			}
		case <-ticker.C:
			for {
				n, err := p.publishOnce(ctx)
				if err != nil {
					if ctx.Err() == nil {
						p.Log.Warn("outbox: envio falhou; nova tentativa", "err", err, "espera", backoff)
						select {
						case <-ctx.Done():
						case <-time.After(backoff):
						}
						backoff = min(backoff*2, 10*time.Second)
					}
					break
				}
				backoff = p.Interval
				if n < p.Batch {
					break
				}
			}
		}
	}
}

// Healthy reports whether the broker acknowledged a request recently.
func (p *OutboxPublisher) Healthy(maxAge time.Duration) bool {
	last := p.lastOK.Load()
	return last != 0 && time.Since(time.Unix(0, last)) < maxAge
}

func (p *OutboxPublisher) publishOnce(ctx context.Context) (int, error) {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(context.Background()) //nolint:errcheck

	var locked bool
	if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock($1)`, p.LockKey).Scan(&locked); err != nil {
		return 0, err
	}
	if !locked {
		return 0, nil // another replica is publishing
	}
	rows, err := tx.Query(ctx,
		`SELECT seq, topic, message_key, payload::text FROM outbox
		  WHERE published_at IS NULL ORDER BY seq LIMIT $1`, p.Batch)
	if err != nil {
		return 0, err
	}
	var seqs []int64
	var records []*kgo.Record
	for rows.Next() {
		var seq int64
		var topic, key, payload string
		if err := rows.Scan(&seq, &topic, &key, &payload); err != nil {
			rows.Close()
			return 0, err
		}
		seqs = append(seqs, seq)
		records = append(records, &kgo.Record{Topic: topic, Key: []byte(key), Value: []byte(payload)})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(records) == 0 {
		if err := p.ping(ctx); err != nil {
			return 0, err
		}
		return 0, nil
	}
	if err := p.Client.ProduceSync(ctx, records...).FirstErr(); err != nil {
		return 0, fmt.Errorf("produce: %w", err)
	}
	p.lastOK.Store(time.Now().UnixNano())
	if _, err := tx.Exec(ctx, `UPDATE outbox SET published_at = now() WHERE seq = ANY($1)`, seqs); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return len(records), nil
}

// ping checks the broker when there is nothing to send, at most every 5 seconds.
func (p *OutboxPublisher) ping(ctx context.Context) error {
	if p.Healthy(5 * time.Second) {
		return nil
	}
	pctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := p.Client.Ping(pctx); err != nil {
		if errors.Is(err, context.Canceled) {
			return nil
		}
		return fmt.Errorf("ping: %w", err)
	}
	p.lastOK.Store(time.Now().UnixNano())
	return nil
}
