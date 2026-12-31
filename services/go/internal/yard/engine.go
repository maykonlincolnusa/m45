package yard

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
)

// Engine runs the waiting clocks and keeps the dock suggestions, once per Interval. The whole yard is one
// transaction under the same lock as the changes, so a second replica simply skips the round.
type Engine struct {
	Store    *Store
	Log      *slog.Logger
	Interval time.Duration
	// Publish sends a retained message to a display of the yard. Nil: no displays.
	Publish func(topic string, payload []byte) error

	boardState map[string]string
	boardsAt   time.Time
	cleanedAt  time.Time
	lastTick   atomic.Int64
}

func (e *Engine) Run(ctx context.Context) {
	e.boardState = map[string]string{}
	t := time.NewTicker(e.Interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := e.round(ctx); err != nil {
				if ctx.Err() == nil {
					e.Log.Error("avaliação do pátio falhou", "err", err)
				}
				continue
			}
			e.lastTick.Store(time.Now().UnixNano())
			if err := e.publishBoards(ctx); err != nil && ctx.Err() == nil {
				e.Log.Warn("painéis do pátio não publicados; nova tentativa", "err", err)
			}
			if time.Since(e.cleanedAt) > time.Hour {
				e.clean(ctx)
			}
		}
	}
}

// Healthy reports whether a round finished recently.
func (e *Engine) Healthy(maxAge time.Duration) bool {
	last := e.lastTick.Load()
	return last != 0 && time.Since(time.Unix(0, last)) < maxAge
}

func (e *Engine) round(ctx context.Context) error {
	tx, err := e.Store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background()) //nolint:errcheck
	var locked bool
	if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock($1)`, changeLock).Scan(&locked); err != nil {
		return err
	}
	if !locked {
		return nil // a change is being written, or another replica is evaluating: next round
	}
	now := e.Store.Now().UTC()
	visits, err := selectVisits(ctx, tx, `WHERE v.status IN ('WAITING', 'CALLED', 'DOCKED') ORDER BY v.arrived_at, v.visit_id`)
	if err != nil {
		return err
	}
	if err := e.alerts(ctx, tx, visits, now); err != nil {
		return err
	}
	if err := e.suggestions(ctx, tx, visits, now); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// alerts raises each level at most once per stay (primary key of wait_alerts).
func (e *Engine) alerts(ctx context.Context, tx pgx.Tx, visits []Visit, now time.Time) error {
	rows, err := tx.Query(ctx, `
		SELECT a.visit_id::text, a.level FROM wait_alerts a JOIN visits v USING (visit_id)
		 WHERE v.status IN ('WAITING', 'CALLED', 'DOCKED')`)
	if err != nil {
		return err
	}
	raised := map[string]bool{}
	for rows.Next() {
		var id, level string
		if err := rows.Scan(&id, &level); err != nil {
			rows.Close()
			return err
		}
		raised[id+level] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, v := range visits {
		a := v.Assess(now, e.Store.Site.Policy)
		level := alertLevel(a.Risk)
		if level == "" || raised[v.ID+level] {
			continue
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO wait_alerts (visit_id, level, raised_at, elapsed_minutes) VALUES ($1::text::uuid, $2, $3, $4)`,
			v.ID, level, now, a.Elapsed.Minutes()); err != nil {
			return err
		}
		if err := emit(ctx, tx, TypeWaitAlerted, v.ID, v.ID, now, WaitAlerted{
			VisitID: v.ID, VisitCode: v.Code, VehicleCode: v.VehicleCode, DockCode: opt(v.DockCode), Level: level,
			RaisedAt: ts(now), DockBy: ts(a.DockBy), LimitAt: ts(a.LimitAt),
			CentsPerHour: v.Rule.CentsPerHour(v.CapacityKg), Wait: waitOf(v, now),
		}); err != nil {
			return err
		}
		e.Log.Info("alerta de espera", "visit", v.Code, "vehicle", v.VehicleCode, "level", level, "minutes", a.Elapsed.Minutes())
	}
	return nil
}

// alertLevel: past the limit only EXCEEDED is raised. A warning that came late would say nothing.
func alertLevel(risk string) string {
	switch risk {
	case RiskAttention, RiskLate:
		return LevelWarning
	case RiskExceeded:
		return LevelExceeded
	}
	return ""
}

func (e *Engine) suggestions(ctx context.Context, tx pgx.Tx, visits []Visit, now time.Time) error {
	s := e.Store
	free, err := freeDocks(ctx, tx)
	if err != nil {
		return err
	}
	rows, err := selectOpen(ctx, tx)
	if err != nil {
		return err
	}
	open := make([]Open, len(rows))
	for i, r := range rows {
		open[i] = r.Open
	}
	refused, err := e.refusedPairs(ctx, tx, now)
	if err != nil {
		return err
	}
	plan := Replan(now, free, visits, open, refused, s.Site.Policy)
	vehicle := map[string]string{}
	for _, v := range visits {
		vehicle[v.ID] = v.VehicleCode
	}
	for _, o := range plan.Expire {
		code := vehicle[o.VisitID]
		if code == "" {
			v, err := VisitByID(ctx, tx, o.VisitID)
			if err != nil {
				return err
			}
			code = v.VehicleCode
		}
		if err := s.closeSuggestion(ctx, tx, o, code, Expired, now, system, ""); err != nil {
			return err
		}
	}
	for _, o := range plan.Update {
		if _, err := tx.Exec(ctx, `UPDATE suggestions SET reason = $2, avoids_cents = $3 WHERE suggestion_id = $1::text::uuid`,
			o.ID, o.Reason, o.AvoidsCents); err != nil {
			return err
		}
	}
	for _, p := range plan.Create {
		if err := s.suggest(ctx, tx, p, vehicle[p.VisitID], now); err != nil {
			return err
		}
	}
	return nil
}

// freeDocks: available and with no truck, reserved or docked.
func freeDocks(ctx context.Context, q querier) ([]Dock, error) {
	rows, err := q.Query(ctx, `
		SELECT d.code, d.refrigerated FROM docks d
		 WHERE d.status = 'AVAILABLE'
		   AND NOT EXISTS (SELECT 1 FROM dock_occupancies o WHERE o.dock_code = d.code AND upper_inf(o.during))
		 ORDER BY d.code`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Dock, error) {
		var d Dock
		err := row.Scan(&d.Code, &d.Refrigerated)
		return d, err
	})
}

func (e *Engine) refusedPairs(ctx context.Context, q querier, now time.Time) (map[string]bool, error) {
	site := e.Store.Site
	rows, err := q.Query(ctx, `
		SELECT dock_code, visit_id::text FROM suggestions WHERE status = 'REFUSED' AND decided_at > $1`,
		now.Add(-site.Clock.Real(site.Policy.RefusalCooldown)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var dock, visit string
		if err := rows.Scan(&dock, &visit); err != nil {
			return nil, err
		}
		out[pair(dock, visit)] = true
	}
	return out, rows.Err()
}

// Boards. Each display in the yard has its own small message with the whole state it shows, retained by
// the broker: a display that restarts, or loses a message, is right again with the next one. The size does
// not grow with the yard (the broker refuses messages over 4 KiB).

// DockBoard is what the display of a dock shows.
type DockBoard struct {
	At          string  `json:"at"`
	DockCode    string  `json:"dockCode"`
	VehicleCode *string `json:"vehicleCode"`
	Status      *string `json:"status"`
	Since       *string `json:"since"`
	// ExpectedEndAt is when the operation in progress should end (null when nothing is docked).
	ExpectedEndAt *string `json:"expectedEndAt"`
}

// GateBoard is what the gate knows: who is inside, and who may leave.
type GateBoard struct {
	At       string   `json:"at"`
	InYard   []string `json:"inYard"`
	Released []string `json:"released"`
}

const (
	boardEvery  = 10 * time.Second
	boardInYard = 200 // a longer list is cut: the panel, not the display, is the place for it
	boardOut    = 50
)

type board struct {
	topic string
	set   func(at string) any
}

func boards(docks []SiteDock, visits []Visit) []board {
	atDock := map[string]Visit{}
	gate := GateBoard{InYard: []string{}, Released: []string{}}
	for _, v := range visits {
		if v.Status == Called || v.Status == Docked {
			atDock[v.DockCode] = v
		}
		if len(gate.InYard) < boardInYard {
			gate.InYard = append(gate.InYard, v.VehicleCode)
		}
		if v.Status == Released && len(gate.Released) < boardOut {
			gate.Released = append(gate.Released, v.VehicleCode)
		}
	}
	out := make([]board, 0, len(docks)+1)
	for _, d := range docks {
		b := DockBoard{DockCode: d.Code}
		if v, ok := atDock[d.Code]; ok {
			since := ts(v.lastStep())
			b.VehicleCode, b.Status, b.Since = &v.VehicleCode, &v.Status, &since
			if v.Status == Docked && v.DockedAt != nil {
				end := ts(v.DockedAt.Add(v.clock().Real(v.expected())))
				b.ExpectedEndAt = &end
			}
		}
		out = append(out, board{topic: BoardTopic + d.Code, set: func(at string) any { b.At = at; return b }})
	}
	return append(out, board{topic: BoardTopic + "GATE", set: func(at string) any { gate.At = at; return gate }})
}

func (e *Engine) publishBoards(ctx context.Context) error {
	if e.Publish == nil {
		return nil
	}
	visits, err := selectVisits(ctx, e.Store.Pool, `WHERE v.status <> 'DEPARTED' ORDER BY v.arrived_at, v.visit_id`)
	if err != nil {
		return err
	}
	again := time.Since(e.boardsAt) >= boardEvery // the broker may have restarted and lost the retained ones
	at := ts(e.Store.Now())
	for _, b := range boards(e.Store.Site.Docks, visits) {
		state, err := json.Marshal(b.set(""))
		if err != nil {
			return err
		}
		if !again && e.boardState[b.topic] == string(state) {
			continue
		}
		payload, err := json.Marshal(b.set(at))
		if err != nil {
			return err
		}
		if err := e.Publish(b.topic, payload); err != nil {
			return err
		}
		e.boardState[b.topic] = string(state)
	}
	if again {
		e.boardsAt = time.Now()
	}
	return nil
}

// clean removes what only serves to recognize a repeated message, or to look at a refused one.
func (e *Engine) clean(ctx context.Context) {
	for _, sql := range []string{
		`DELETE FROM device_events WHERE received_at < now() - interval '7 days'`,
		`DELETE FROM rejected_messages WHERE received_at < now() - interval '30 days'`,
	} {
		if _, err := e.Store.Pool.Exec(ctx, sql); err != nil {
			if ctx.Err() == nil {
				e.Log.Warn("limpeza do pátio falhou; nova tentativa em uma hora", "err", err)
			}
			break
		}
	}
	e.cleanedAt = time.Now()
}
