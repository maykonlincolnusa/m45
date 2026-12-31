// Command alerts is the central of occurrences: it reads the events of every domain, looks for services
// that went silent and for work slower than usual, and keeps one queue of what needs a person.
//
//	alerts              run the service
//	alerts healthcheck  container healthcheck (the image has no shell)
package main

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"torre.example/services/internal/alerts"
	"torre.example/services/internal/platform"
)

func main() { platform.Main("alerts", build) }

func build(s *platform.Service) error {
	policy, err := alerts.LoadPolicy(s.Env.Optional("SEED_PATH", "/seed/warehouse.json"), s.Env.Optional("ALERTS_PROFILE", "padrao"))
	if err != nil {
		return err
	}
	targets, err := alerts.ParseTargets(s.Env.Optional("WATCH_SERVICES", ""))
	if err != nil {
		return err
	}
	every := s.Env.Duration("WATCH_INTERVAL", 5*time.Second)
	if err := s.Env.Err(); err != nil {
		return err
	}

	store := &alerts.Store{Policy: policy, Log: s.Log, Now: time.Now}
	watcher := &alerts.Watcher{
		Pool: s.Pool, Store: store, Targets: targets, Every: every, Change: s.Change,
		Client: &http.Client{Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
	if err := s.Seed("central de alertas", func(ctx context.Context) error {
		if err := s.Pool.QueryRow(ctx, `
			INSERT INTO installation (id) VALUES (true) ON CONFLICT (id) DO UPDATE SET id = true RETURNING watching_since`).Scan(&store.Since); err != nil {
			return err
		}
		return watcher.Register(ctx)
	}); err != nil {
		return err
	}

	handlers := map[string]platform.Handler{}
	for eventType := range alerts.Rules {
		handlers[eventType] = store.Apply
	}
	if err := s.Consume(alerts.Topics, handlers); err != nil {
		return err
	}
	s.OnlyNewRefusals(store.Since)
	s.Repeat(alerts.Repeatable)
	s.Loop("evaluation", time.Second, func(ctx context.Context) error {
		return s.Change(ctx, func(ctx context.Context, tx pgx.Tx, now time.Time) error {
			if err := store.Slow(ctx, tx, now); err != nil {
				return err
			}
			return store.Escalate(ctx, tx, now)
		})
	})
	if len(targets) > 0 {
		s.Loop("watch", every, watcher.Round)
	}
	(&alerts.API{Store: store, Service: s, Now: time.Now}).Register(s.Mux)
	s.Log.Info("central de alertas pronta", "services", len(targets), "since", store.Since)
	return nil
}
