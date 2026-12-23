package audit

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

// Consumer reads every topic and appends each message to the chain. An offset is marked for commit
// only after the transaction that stored its message commits: at least once, deduplicated by event id.
type Consumer struct {
	Client *kgo.Client
	Store  *Store
	Log    *slog.Logger

	lastPoll atomic.Int64 // unix nanoseconds of the last completed poll
	stored   atomic.Int64
}

// Run polls until ctx is cancelled. The batch in progress is finished (stored or left unmarked) before
// it returns.
func (c *Consumer) Run(ctx context.Context) {
	c.lastPoll.Store(time.Now().UnixNano())
	for ctx.Err() == nil {
		pollCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		fetches := c.Client.PollRecords(pollCtx, 500)
		cancel()
		if ctx.Err() != nil {
			return
		}
		c.lastPoll.Store(time.Now().UnixNano())
		fetches.EachError(func(topic string, partition int32, err error) {
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
				return
			}
			c.Log.Warn("erro ao buscar mensagens", "topic", topic, "partition", partition, "err", err)
		})
		records := fetches.Records()
		if len(records) == 0 {
			continue
		}
		entries := make([]Entry, len(records))
		for i, r := range records {
			entries[i] = FromMessage(r.Topic, r.Partition, r.Offset, r.Timestamp, r.Value)
			if entries[i].Type == TypeInvalidMessage {
				c.Log.Warn("mensagem inválida guardada na trilha", "topic", r.Topic, "partition", r.Partition, "offset", r.Offset)
			}
		}
		if !c.store(ctx, entries) {
			return // not stored and not marked: read again on the next start
		}
		c.Client.MarkCommitRecords(records...)
	}
}

// store retries the same batch until it is written or the service stops. A batch already being
// written when SIGTERM arrives is allowed to finish.
func (c *Consumer) store(ctx context.Context, entries []Entry) bool {
	backoff := 500 * time.Millisecond
	for attempt := 1; ; attempt++ {
		writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		appended, dups, err := c.Store.Append(writeCtx, entries)
		cancel()
		if err == nil {
			c.stored.Add(int64(appended))
			if dups > 0 {
				c.Log.Info("eventos repetidos ignorados", "duplicates", dups)
			}
			return true
		}
		c.Log.Warn("falha ao gravar na trilha; nova tentativa", "attempt", attempt, "err", err)
		select {
		case <-ctx.Done():
			return false
		case <-time.After(backoff):
		}
		if backoff < 10*time.Second {
			backoff *= 2
		}
	}
}

// Healthy reports whether the loop completed a poll recently.
func (c *Consumer) Healthy(maxAge time.Duration) bool {
	return time.Since(time.Unix(0, c.lastPoll.Load())) < maxAge
}

// Stored is how many entries this process appended.
func (c *Consumer) Stored() int64 { return c.stored.Load() }
