package alerts

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"torre.example/services/internal/platform"
)

// Target is a service whose readiness the central asks for. The list is configuration, never input.
type Target struct{ Name, URL string }

var targetName = regexp.MustCompile(`^[a-z][a-z0-9-]{1,31}$`)

// ParseTargets reads "yard=http://yard:8080,orders=http://orders:8080".
func ParseTargets(s string) ([]Target, error) {
	var out []Target
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		name, raw, ok := strings.Cut(part, "=")
		u, err := url.Parse(raw)
		if !ok || err != nil || !targetName.MatchString(name) || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
			return nil, fmt.Errorf("WATCH_SERVICES: item inválido (use nome=http://host:porta)")
		}
		if slices.ContainsFunc(out, func(t Target) bool { return t.Name == name }) {
			return nil, fmt.Errorf("WATCH_SERVICES: %s repetido", name)
		}
		out = append(out, Target{Name: name, URL: strings.TrimSuffix(raw, "/") + "/health/ready"})
	}
	return out, nil
}

const (
	failuresToDown  = 3  // one lost answer is not an outage
	failuresAtStart = 24 // a service never seen working may still be starting
	answersToUp     = 2
)

// Watcher asks every service whether it is ready. A service that is down sends no event: silence has to be
// looked for. With several replicas, each round of a service is claimed by one of them.
type Watcher struct {
	Pool    *pgxpool.Pool
	Store   *Store
	Targets []Target
	Every   time.Duration
	Client  *http.Client
	Change  func(ctx context.Context, fn platform.Change) error
}

type answer struct {
	name    string
	up      bool
	latency time.Duration
	missing []string // what the service itself reports as down
}

// Reported maps a problem that a service reports about itself, while it keeps answering, to its occurrence.
// It is announced when it appears, not at every round: after a person closes it, it stays closed.
var Reported = map[string]string{"audit/chain": "AUDIT_BROKEN"}

// Register keeps one row per service in the configuration.
func (w *Watcher) Register(ctx context.Context) error {
	names := make([]string, len(w.Targets))
	for i, t := range w.Targets {
		names[i] = t.Name
	}
	return w.Change(ctx, func(ctx context.Context, tx pgx.Tx, now time.Time) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO service_status (name, status, since, checked_at) SELECT n, 'UNKNOWN', $2, 'epoch' FROM unnest($1::text[]) n
			ON CONFLICT (name) DO NOTHING`, names, now); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `DELETE FROM service_status WHERE name <> ALL($1::text[]) RETURNING name`, names)
		if err != nil {
			return err
		}
		gone, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, name := range gone { // no longer watched: nobody would ever end its occurrence
			if err := w.Store.Signal(ctx, tx, Signal{Kind: "SERVICE_DOWN", Subject: name, At: now, Over: true}); err != nil {
				return err
			}
		}
		return nil
	})
}

// Round asks the services whose turn it is and applies the answers.
func (w *Watcher) Round(ctx context.Context) error {
	rows, err := w.Pool.Query(ctx, `
		UPDATE service_status SET checked_at = now() WHERE checked_at < now() - make_interval(secs => $1) RETURNING name`, w.Every.Seconds()*0.9)
	if err != nil {
		return err
	}
	mine, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(mine) == 0 {
		return err
	}
	answers := make([]answer, 0, len(mine))
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, t := range w.Targets {
		if !slices.Contains(mine, t.Name) {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			a := w.ask(ctx, t)
			mu.Lock()
			answers = append(answers, a)
			mu.Unlock()
		}()
	}
	wg.Wait()
	if ctx.Err() != nil {
		return nil // stopping: an interrupted question is not an outage
	}
	return w.Change(ctx, func(ctx context.Context, tx pgx.Tx, now time.Time) error {
		for _, a := range answers {
			if err := w.apply(ctx, tx, a, now); err != nil {
				return err
			}
		}
		return nil
	})
}

func (w *Watcher) ask(ctx context.Context, t Target) answer {
	a := answer{name: t.Name}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.URL, nil)
	if err != nil {
		return a
	}
	begin := time.Now()
	resp, err := w.Client.Do(req)
	if err != nil {
		return a
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
	a.latency = time.Since(begin)
	a.up = resp.StatusCode == http.StatusOK
	a.missing = down(body)
	return a
}

var checkName = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9 _-]{0,31}$`)

// down reads which dependencies the service reports as missing. The answer comes from another process: only
// short names are kept.
func down(body []byte) []string {
	var r struct {
		Checks map[string]string `json:"checks"`
	}
	if json.Unmarshal(body, &r) != nil {
		return nil
	}
	var out []string
	for name, status := range r.Checks {
		if status != "UP" && checkName.MatchString(name) && len(out) < 8 {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

func (w *Watcher) apply(ctx context.Context, tx pgx.Tx, a answer, now time.Time) error {
	var status string
	var failures, answers int
	var before []string
	if err := tx.QueryRow(ctx, `SELECT coalesce(missing, '{}') FROM service_status WHERE name = $1`, a.name).Scan(&before); err != nil {
		return err
	}
	err := tx.QueryRow(ctx, `
		UPDATE service_status SET failures = CASE WHEN $2 THEN 0 ELSE failures + 1 END, answers = CASE WHEN $2 THEN answers + 1 ELSE 0 END,
		       latency_ms = CASE WHEN $2 THEN $3::int ELSE NULL END,
		       missing = CASE WHEN $5 THEN $4 ELSE missing END
		 WHERE name = $1 RETURNING status, failures, answers`, a.name, a.up, a.latency.Milliseconds(), a.missing, a.latency > 0).Scan(&status, &failures, &answers)
	if err != nil {
		return err
	}
	if a.up {
		if err := w.report(ctx, tx, a, before, now); err != nil {
			return err
		}
	}
	next := status
	switch {
	case a.up && (answers >= answersToUp || status == "UNKNOWN"):
		next = "UP"
	case !a.up && (failures >= failuresAtStart || status == "UP" && failures >= failuresToDown):
		next = "DOWN"
	}
	if next != status {
		if _, err := tx.Exec(ctx, `UPDATE service_status SET status = $2, since = $3 WHERE name = $1`, a.name, next, now); err != nil {
			return err
		}
	}
	if next == "DOWN" && status == "DOWN" || next == "UNKNOWN" {
		return nil
	}
	return w.Store.Signal(ctx, tx, Signal{
		Kind: "SERVICE_DOWN", Subject: a.name, Label: a.name, CorrelationID: platform.NewUUID(), At: now, Over: next == "UP", Severity: Critical,
		Keys: []string{"service:" + a.name}, Facts: map[string]any{"missing": a.missing},
	})
}

// report announces the problems that appeared since the last answer.
func (w *Watcher) report(ctx context.Context, tx pgx.Tx, a answer, before []string, now time.Time) error {
	for _, name := range a.missing {
		kind, known := Reported[a.name+"/"+name]
		if !known || slices.Contains(before, name) {
			continue
		}
		if err := w.Store.Signal(ctx, tx, Signal{
			Kind: kind, Subject: a.name + "/" + name, Label: a.name, CorrelationID: platform.NewUUID(), At: now, Severity: Critical,
			Keys: []string{"service:" + a.name},
		}); err != nil {
			return err
		}
	}
	return nil
}
