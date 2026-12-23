package telemetry

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"torre.example/services/internal/platform"
)

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// evaluationWindow covers the open and close rules plus NO_SIGNAL with margin.
func evaluationWindow(p Profile) time.Duration {
	return 2*p.MaxOut + p.NoSignalAfter + time.Minute
}

func loadReadings(ctx context.Context, q querier, zone string, since time.Time) ([]Reading, error) {
	rows, err := q.Query(ctx, `
		SELECT sensor_id, sensor_time, received_at, celsius::float8
		  FROM readings WHERE zone_code = $1 AND sensor_time >= $2
		 ORDER BY sensor_time`, zone, since)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Reading, error) {
		var r Reading
		err := row.Scan(&r.SensorID, &r.SensorTime, &r.ReceivedAt, &r.Celsius)
		return r, err
	})
}

type openExcursion struct {
	ID                string
	FirstOutOfRangeAt time.Time
	OpenedAt          time.Time
	PeakC             float64
}

func loadOpenExcursion(ctx context.Context, q querier, zone string, forUpdate bool) (*openExcursion, error) {
	sql := `SELECT id::text, first_out_of_range_at, opened_at, peak_c::float8
	          FROM excursions WHERE zone_code = $1 AND status = 'OPEN'`
	if forUpdate {
		sql += ` FOR UPDATE`
	}
	var e openExcursion
	err := q.QueryRow(ctx, sql, zone).Scan(&e.ID, &e.FirstOutOfRangeAt, &e.OpenedAt, &e.PeakC)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &e, nil
}

// Engine evaluates every zone once per Interval. Each zone is one transaction holding an advisory
// lock, so two replicas never evaluate the same zone at once; the unique index on open excursions
// is the last line of defence.
type Engine struct {
	Pool          *pgxpool.Pool
	Reg           *Registry
	Log           *slog.Logger
	Interval      time.Duration
	SnapshotEvery time.Duration
	Now           func() time.Time

	lastSnapshot map[string]time.Time
	lastStatus   map[string]string
	calibration  map[string]bool
	calibAt      time.Time
	lastTick     atomic.Int64
}

func (e *Engine) Run(ctx context.Context) {
	e.lastSnapshot, e.lastStatus = map[string]time.Time{}, map[string]string{}
	t := time.NewTicker(e.Interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if time.Since(e.calibAt) > time.Minute {
				if c, err := CalibrationExpired(ctx, e.Pool); err == nil {
					e.calibration, e.calibAt = c, time.Now()
				} else if ctx.Err() == nil {
					e.Log.Warn("calibração: leitura falhou", "err", err)
				}
			}
			allOK := true
			for i := range e.Reg.Zones {
				if err := e.evaluateZone(ctx, &e.Reg.Zones[i]); err != nil && ctx.Err() == nil {
					allOK = false
					e.Log.Error("avaliação da zona falhou", "zone", e.Reg.Zones[i].Code, "err", err)
				}
			}
			if allOK {
				e.lastTick.Store(time.Now().UnixNano())
			}
		}
	}
}

// Healthy reports whether a full evaluation round finished recently.
func (e *Engine) Healthy(maxAge time.Duration) bool {
	last := e.lastTick.Load()
	return last != 0 && time.Since(time.Unix(0, last)) < maxAge
}

func (e *Engine) evaluateZone(ctx context.Context, z *Zone) error {
	p := e.Reg.Profile(z.Code)
	now := e.Now().UTC()

	tx, err := e.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background()) //nolint:errcheck

	var locked bool
	if err := tx.QueryRow(ctx,
		`SELECT pg_try_advisory_xact_lock(hashtextextended('torre.telemetry.zone:' || $1, 0))`, z.Code).Scan(&locked); err != nil {
		return err
	}
	if !locked {
		return nil
	}

	window := evaluationWindow(p)
	readings, err := loadReadings(ctx, tx, z.Code, now.Add(-window))
	if err != nil {
		return err
	}
	run := TrailingRun(readings, p)
	open, err := loadOpenExcursion(ctx, tx, z.Code, true)
	if err != nil {
		return err
	}
	decision := Decide(run, open != nil, p)

	// The run may have begun before the window (service down for a while): widen the window so
	// the first out-of-range instant and the peak are exact. Rare; capped at 24 hours.
	for decision != Keep && run.StartsAtFirstReading && window < 24*time.Hour {
		window = min(window*4, 24*time.Hour)
		if readings, err = loadReadings(ctx, tx, z.Code, now.Add(-window)); err != nil {
			return err
		}
		run = TrailingRun(readings, p)
	}

	changed := false
	switch decision {
	case OpenExcursion:
		id := platform.NewUUID()
		peak := round2(run.Peak)
		if _, err := tx.Exec(ctx, `
			INSERT INTO excursions (id, zone_code, status, profile_name, min_c, max_c, max_out_of_range_seconds,
			                        first_out_of_range_at, opened_at, peak_c, sensor_ids)
			VALUES ($1, $2, 'OPEN', $3, $4, $5, $6, $7, $8, $9, $10)`,
			id, z.Code, p.Name, p.MinC, p.MaxC, int(p.MaxOut/time.Second), run.Since, now, peak, run.OutSensors); err != nil {
			return err
		}
		if err := e.emit(ctx, tx, TypeExcursionOpened, z.Code, id, now, ExcursionOpened{
			ExcursionID: id, ZoneCode: z.Code, Profile: eventProfile(p),
			FirstOutOfRangeAt: ts(run.Since), OpenedAt: ts(now), PeakC: peak, SensorIDs: run.OutSensors,
		}); err != nil {
			return err
		}
		e.Log.Info("excursão aberta", "zone", z.Code, "excursionId", id, "firstOutOfRangeAt", ts(run.Since), "peakC", peak)
		open = &openExcursion{ID: id, FirstOutOfRangeAt: run.Since, OpenedAt: now, PeakC: peak}
		changed = true

	case CloseExcursion:
		if _, err := tx.Exec(ctx, `
			UPDATE excursions SET status = 'CLOSED', back_in_range_since = $2, closed_at = $3 WHERE id = $1`,
			open.ID, run.Since, now); err != nil {
			return err
		}
		dur := int64(math.Max(0, run.Since.Sub(open.FirstOutOfRangeAt).Seconds()))
		if err := e.emit(ctx, tx, TypeExcursionClosed, z.Code, open.ID, now, ExcursionClosed{
			ExcursionID: open.ID, ZoneCode: z.Code, OpenedAt: ts(open.OpenedAt), BackInRangeSince: ts(run.Since),
			ClosedAt: ts(now), PeakC: open.PeakC, DurationSeconds: dur,
		}); err != nil {
			return err
		}
		e.Log.Info("excursão encerrada (não libera lote)", "zone", z.Code, "excursionId", open.ID)
		open = nil
		changed = true

	case Keep:
		if open != nil && run.Out && !math.IsNaN(run.Peak) && p.deviation(run.Peak) > p.deviation(open.PeakC) {
			open.PeakC = round2(run.Peak)
			if _, err := tx.Exec(ctx, `UPDATE excursions SET peak_c = $2 WHERE id = $1`, open.ID, open.PeakC); err != nil {
				return err
			}
		}
	}

	correlation := func() string {
		if open != nil {
			return open.ID
		}
		return platform.NewUUID()
	}

	views := SensorsNow(z.SensorIDs, readings, p, now, e.calibration)
	sensorChanged, err := e.sensorTransitions(ctx, tx, z, views, now, correlation)
	if err != nil {
		return err
	}
	divChanged, err := e.divergence(ctx, tx, z, views, now, correlation)
	if err != nil {
		return err
	}
	changed = changed || sensorChanged || divChanged

	status := ZoneStatus(views, open != nil, p)
	snapshot := changed || status != e.lastStatus[z.Code] || now.Sub(e.lastSnapshot[z.Code]) >= e.SnapshotEvery
	if snapshot {
		var openID *string
		if open != nil {
			openID = &open.ID
		}
		if err := e.emit(ctx, tx, TypeZoneSnapshot, z.Code, correlation(), now, ZoneSnapshot{
			ZoneCode: z.Code, At: ts(now), Status: status, Sensors: snapshotSensors(views), OpenExcursionID: openID,
		}); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	if snapshot {
		e.lastSnapshot[z.Code], e.lastStatus[z.Code] = now, status
	}
	return nil
}

func (e *Engine) sensorTransitions(ctx context.Context, tx pgx.Tx, z *Zone, views []SensorView, now time.Time, corr func() string) (bool, error) {
	rows, err := tx.Query(ctx, `SELECT sensor_id, status FROM sensor_state WHERE sensor_id = ANY($1)`, z.SensorIDs)
	if err != nil {
		return false, err
	}
	stored := map[string]string{}
	for rows.Next() {
		var id, st string
		if err := rows.Scan(&id, &st); err != nil {
			rows.Close()
			return false, err
		}
		stored[id] = st
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return false, err
	}

	changed := false
	for _, v := range views {
		prev, ok := stored[v.SensorID]
		if !ok {
			prev = "UNKNOWN"
		}
		if prev == v.Status {
			continue
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO sensor_state (sensor_id, status, changed_at) VALUES ($1, $2, $3)
			ON CONFLICT (sensor_id) DO UPDATE SET status = EXCLUDED.status, changed_at = EXCLUDED.changed_at`,
			v.SensorID, v.Status, now); err != nil {
			return false, err
		}
		if err := e.emit(ctx, tx, TypeSensorStatus, z.Code, corr(), now, SensorStatusChanged{
			SensorID: v.SensorID, ZoneCode: z.Code, Status: v.Status, PreviousStatus: prev,
			LastReadingAt: tsPtr(v.LastSensorTime), ChangedAt: ts(now), CalibrationExpired: v.CalibrationExpired,
		}); err != nil {
			return false, err
		}
		e.Log.Info("sensor mudou de situação", "sensor", v.SensorID, "de", prev, "para", v.Status)
		changed = true
	}
	return changed, nil
}

func (e *Engine) divergence(ctx context.Context, tx pgx.Tx, z *Zone, views []SensorView, now time.Time, corr func() string) (bool, error) {
	var wasActive, exists bool
	err := tx.QueryRow(ctx, `SELECT active FROM divergence_state WHERE zone_code = $1`, z.Code).Scan(&wasActive)
	switch {
	case err == nil:
		exists = true
	case errors.Is(err, pgx.ErrNoRows):
	default:
		return false, err
	}
	active, delta, ok := Divergence(views, z.DivergenceLimitC, wasActive)
	if !ok {
		return false, nil // fewer than two sensors with signal: nothing to compare
	}
	if exists && active == wasActive {
		_, err := tx.Exec(ctx, `UPDATE divergence_state SET delta_c = $2 WHERE zone_code = $1`, z.Code, delta)
		return false, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO divergence_state (zone_code, active, delta_c, changed_at) VALUES ($1, $2, $3, $4)
		ON CONFLICT (zone_code) DO UPDATE SET active = EXCLUDED.active, delta_c = EXCLUDED.delta_c,
		    changed_at = EXCLUDED.changed_at`, z.Code, active, delta, now); err != nil {
		return false, err
	}
	if !exists && !active {
		return false, nil // first evaluation, nothing diverging: no event
	}
	state := "CLEARED"
	if active {
		state = "ACTIVE"
	}
	var rs []DivergenceReading
	for _, v := range views {
		if v.Status == "OK" {
			rs = append(rs, DivergenceReading{SensorID: v.SensorID, Celsius: round2(*v.Celsius)})
		}
	}
	if err := e.emit(ctx, tx, TypeDivergence, z.Code, corr(), now, DivergenceChanged{
		ZoneCode: z.Code, State: state, Readings: rs, DeltaC: delta, LimitC: z.DivergenceLimitC, ChangedAt: ts(now),
	}); err != nil {
		return false, err
	}
	e.Log.Info("divergência entre sensores", "zone", z.Code, "state", state, "deltaC", delta)
	return true, nil
}

func (e *Engine) emit(ctx context.Context, tx pgx.Tx, eventType, zone, correlation string, at time.Time, data any) error {
	env, err := platform.NewEnvelope(eventType, Source, zone, correlation, at, data)
	if err != nil {
		return err
	}
	return platform.OutboxInsert(ctx, tx, Topic, env)
}
