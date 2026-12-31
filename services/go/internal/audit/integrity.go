package audit

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

// Integrity walks the whole chain at a fixed interval and remembers the last answer. Nobody has to press a
// button to find out that a record was changed. The walk is always complete: checking only the new records
// would never see an old one being rewritten.
type Integrity struct {
	Verify func(ctx context.Context) (VerifyResult, error)
	Log    *slog.Logger

	mu     sync.Mutex
	broken bool
}

var errBroken = errors.New("a cadeia de auditoria tem um registro que não confere")

// Check is the readiness condition "chain". A failed walk (database out of reach) says nothing about the
// chain, so the last answer stays.
func (i *Integrity) Check(context.Context) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.broken {
		return errBroken
	}
	return nil
}

// Round walks the chain once.
func (i *Integrity) Round(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	res, err := i.Verify(ctx)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			i.Log.Warn("conferência da cadeia não terminou", "err", err)
		}
		return
	}
	i.mu.Lock()
	changed := i.broken == res.Valid
	i.broken = !res.Valid
	i.mu.Unlock()
	switch {
	case !res.Valid && changed:
		i.Log.Error("cadeia de auditoria quebrada", "seq", res.FirstBroken.Seq, "kind", res.FirstBroken.Kind)
	case changed:
		i.Log.Info("cadeia de auditoria íntegra de novo", "checked", res.Checked)
	}
}

// Run walks at the start and then at every interval, counted from the end of the previous walk.
func (i *Integrity) Run(ctx context.Context, every time.Duration) {
	for {
		i.Round(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}
