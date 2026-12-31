package yard

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"torre.example/services/internal/platform"
)

// Problem is a refusal that the person or the reader can understand; everything else is a failure.
type Problem struct {
	Status int // HTTP status
	Msg    string
}

func (p Problem) Error() string { return p.Msg }

func refuse(status int, format string, args ...any) error {
	return Problem{Status: status, Msg: fmt.Sprintf(format, args...)}
}

// changeLock serializes every change of the yard. One yard changes a few times per second at most, and a
// single queue removes whole families of races; the database constraints stay as the last line of defence.
const changeLock int64 = 0x746f7272652d7964

// Store applies the changes. Each one is a single transaction: data, step, event.
type Store struct {
	Pool *pgxpool.Pool
	Site *Site
	Log  *slog.Logger
	Now  func() time.Time
}

type change func(ctx context.Context, tx pgx.Tx, now time.Time) error

// Change waits its turn and runs fn. The instant is taken after the lock, so changes are in time order.
func (s *Store) Change(ctx context.Context, fn change) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background()) //nolint:errcheck
	if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '3s'`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, changeLock); err != nil {
		return err
	}
	if err := fn(ctx, tx, s.Now().UTC()); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func sqlState(err error) string {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return pg.Code
	}
	return ""
}

// PostgreSQL error codes the yard understands.
const (
	exclusionViolation = "23P01"
	lockTimeout        = "55P03"
)

const visitColumns = `v.visit_id::text, v.visit_no, v.visit_code, v.vehicle_code, v.vehicle_type, v.capacity_kg, v.refrigerated,
	v.operation, v.carrier_code, v.owner_id, coalesce(v.order_number, ''), v.status, coalesce(v.dock_code, ''),
	coalesce(v.outcome, ''), v.arrived_at, v.called_at, v.docked_at, v.released_at, v.departed_at,
	v.expected_minutes, v.clock_speed, r.valid_from::text, r.free_minutes, r.cents_per_tonne_hour, r.source,
	coalesce(o.status, '')`

const visitTables = ` FROM visits v JOIN waiting_rules r ON r.valid_from = v.rule_valid_from
	LEFT JOIN order_status o ON o.order_number = v.order_number `

func scanVisit(row pgx.CollectableRow) (Visit, error) {
	var v Visit
	err := row.Scan(&v.ID, &v.No, &v.Code, &v.VehicleCode, &v.VehicleType, &v.CapacityKg, &v.Refrigerated,
		&v.Operation, &v.CarrierCode, &v.OwnerID, &v.OrderNumber, &v.Status, &v.DockCode,
		&v.Outcome, &v.ArrivedAt, &v.CalledAt, &v.DockedAt, &v.ReleasedAt, &v.DepartedAt,
		&v.ExpectedMinutes, &v.ClockSpeed, &v.Rule.ValidFrom, &v.Rule.FreeMinutes, &v.Rule.CentsPerTonneHour, &v.Rule.Source,
		&v.OrderStatus)
	return v, err
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func selectVisits(ctx context.Context, q querier, where string, args ...any) ([]Visit, error) {
	rows, err := q.Query(ctx, `SELECT `+visitColumns+visitTables+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanVisit)
}

func selectVisit(ctx context.Context, q querier, where string, args ...any) (*Visit, error) {
	vs, err := selectVisits(ctx, q, where, args...)
	if err != nil || len(vs) == 0 {
		return nil, err
	}
	return &vs[0], nil
}

// VisitByID finds a stay, or refuses with 404.
func VisitByID(ctx context.Context, q querier, id string) (*Visit, error) {
	v, err := selectVisit(ctx, q, `WHERE v.visit_id = $1::text::uuid`, id)
	if err != nil {
		return nil, err
	}
	if v == nil {
		return nil, refuse(404, "permanência não encontrada")
	}
	return v, nil
}

// inYard finds the current stay of a vehicle (nil when it is not in the yard).
func inYard(ctx context.Context, q querier, vehicle string) (*Visit, error) {
	return selectVisit(ctx, q, `WHERE v.vehicle_code = $1 AND v.status <> 'DEPARTED'`, vehicle)
}

// lastStep is the instant of the latest step: a reader with a slow clock never makes the story go backwards.
func (v *Visit) lastStep() time.Time {
	last := v.ArrivedAt
	for _, t := range []*time.Time{v.CalledAt, v.DockedAt, v.ReleasedAt, v.DepartedAt} {
		if t != nil && t.After(last) {
			last = *t
		}
	}
	return last
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// Arrive opens a stay: the legal clock starts at the arrival, with the rule in force on that day.
func (s *Store) Arrive(ctx context.Context, tx pgx.Tx, a Arrival, at time.Time, by Actor, note string) (*Visit, error) {
	if reason := s.Site.Check(a); reason != "" {
		return nil, refuse(400, "%s", reason)
	}
	rule, ok := RuleFor(s.Site.Rules, at, s.Site.Location)
	if !ok {
		return nil, refuse(409, "nenhuma regra de tempo de espera cadastrada para %s", at.In(s.Site.Location).Format("02/01/2006"))
	}
	if other, err := inYard(ctx, tx, a.VehicleCode); err != nil {
		return nil, err
	} else if other != nil {
		return nil, refuse(409, "o veículo %s já está no pátio (%s)", a.VehicleCode, other.Code)
	}
	v := &Visit{
		ID: platform.NewUUID(), VehicleCode: a.VehicleCode, VehicleType: a.VehicleType, CapacityKg: a.CapacityKg,
		Refrigerated: a.Refrigerated, Operation: a.Operation, CarrierCode: a.CarrierCode, OwnerID: a.OwnerID,
		OrderNumber: a.OrderNumber, Status: Waiting, ArrivedAt: at,
		ExpectedMinutes: s.Site.types[a.VehicleType].OperationMinutes, ClockSpeed: s.Site.Clock.Speed, Rule: rule,
	}
	if err := tx.QueryRow(ctx, `
		INSERT INTO visits (visit_id, vehicle_code, vehicle_type, capacity_kg, refrigerated, operation,
		                    carrier_code, owner_id, order_number, status, arrived_at, expected_minutes, clock_speed, rule_valid_from)
		VALUES ($1::text::uuid, $2, $3, $4, $5, $6, $7, $8, $9, 'WAITING', $10, $11, $12, $13::text::date)
		RETURNING visit_no, visit_code`,
		v.ID, v.VehicleCode, v.VehicleType, v.CapacityKg, v.Refrigerated, v.Operation, v.CarrierCode, v.OwnerID,
		opt(v.OrderNumber), v.ArrivedAt, v.ExpectedMinutes, v.ClockSpeed, rule.ValidFrom).Scan(&v.No, &v.Code); err != nil {
		return nil, err
	}
	return v, s.record(ctx, tx, *v, "", at, by, note)
}

// record writes the step and the event of a change already applied to v.
func (s *Store) record(ctx context.Context, tx pgx.Tx, v Visit, from string, at time.Time, by Actor, note string) error {
	if _, err := tx.Exec(ctx, `
		INSERT INTO visit_steps (visit_id, step_no, from_status, to_status, dock_code, at, recorded_kind, recorded_id, recorded_name, justification)
		SELECT $1::text::uuid, coalesce(max(step_no), 0) + 1, $2, $3, $4, $5, $6, $7, $8, $9 FROM visit_steps WHERE visit_id = $1::text::uuid`,
		v.ID, opt(from), v.Status, opt(v.DockCode), at, by.Kind, by.ID, by.Name, opt(note)); err != nil {
		return err
	}
	s.Log.Info("permanência mudou", "visit", v.Code, "vehicle", v.VehicleCode, "de", from, "para", v.Status, "dock", v.DockCode)
	return emit(ctx, tx, TypeVisitStatus, v.ID, v.ID, at, VisitStatusChanged{
		VisitID: v.ID, VisitCode: v.Code, VehicleCode: v.VehicleCode, VehicleType: v.VehicleType, CapacityKg: v.CapacityKg,
		Refrigerated: v.Refrigerated, Operation: v.Operation, CarrierCode: v.CarrierCode, OwnerID: v.OwnerID,
		OrderNumber: opt(v.OrderNumber), From: opt(from), To: v.Status, DockCode: opt(v.DockCode), At: ts(at),
		RecordedBy: by, Justification: opt(note), Wait: waitOf(v, at),
	})
}

// occupy reserves the dock from this instant on. The exclusion constraint decides: if the dock has another
// truck, whoever asked second is refused.
func occupy(ctx context.Context, tx pgx.Tx, dock, visitID string, from time.Time) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO dock_occupancies (occupancy_id, dock_code, visit_id, during)
		SELECT $1::text::uuid, $2, $3::text::uuid, tstzrange(greatest($4::timestamptz,
		       (SELECT max(upper(during)) FROM dock_occupancies WHERE dock_code = $2 AND NOT upper_inf(during))), NULL)`,
		platform.NewUUID(), dock, visitID, from)
	if sqlState(err) == exclusionViolation {
		return refuse(409, "a doca %s já tem um veículo", dock)
	}
	return err
}

func vacate(ctx context.Context, tx pgx.Tx, visitID string, at time.Time) error {
	_, err := tx.Exec(ctx, `
		UPDATE dock_occupancies
		   SET during = tstzrange(lower(during), greatest($2::timestamptz, lower(during) + interval '1 millisecond'))
		 WHERE visit_id = $1::text::uuid AND upper_inf(during)`, visitID, at)
	return err
}

type dockRow struct {
	Code, Name   string
	Refrigerated bool
	Status       string
	Reason       string
	StatusAt     time.Time
	StatusBy     string
}

func selectDocks(ctx context.Context, q querier) ([]dockRow, error) {
	rows, err := q.Query(ctx, `
		SELECT code, name, refrigerated, status, coalesce(status_reason, ''), status_at, coalesce(status_by, '')
		  FROM docks ORDER BY code`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (dockRow, error) {
		var d dockRow
		err := row.Scan(&d.Code, &d.Name, &d.Refrigerated, &d.Status, &d.Reason, &d.StatusAt, &d.StatusBy)
		return d, err
	})
}

func dockByCode(ctx context.Context, q querier, code string) (dockRow, error) {
	docks, err := selectDocks(ctx, q)
	if err != nil {
		return dockRow{}, err
	}
	for _, d := range docks {
		if d.Code == code {
			return d, nil
		}
	}
	return dockRow{}, refuse(404, "doca não encontrada")
}

var statusName = map[string]string{
	Waiting: "aguardando doca", Called: "chamado para a doca", Docked: "na doca", Released: "liberado", Departed: "fora do pátio",
}

func cannot(v *Visit, to string) error {
	return refuse(409, "o veículo %s está %s e não pode passar para %s", v.VehicleCode, statusName[v.Status], statusName[to])
}

// Call sends a waiting truck to a dock: the dock is reserved from now on. This is always a person's
// decision, so the checks are strict.
func (s *Store) Call(ctx context.Context, tx pgx.Tx, v *Visit, dockCode string, now time.Time, by Actor, note string) error {
	if !canGo(v.Status, Called) {
		return cannot(v, Called)
	}
	d, err := dockByCode(ctx, tx, dockCode)
	if err != nil {
		return err
	}
	switch {
	case d.Status == "BLOCKED":
		return refuse(409, "a doca %s está bloqueada: %s", d.Code, d.Reason)
	case !compatible(*v, Dock{Code: d.Code, Refrigerated: d.Refrigerated}):
		return refuse(409, "a carga do veículo %s é refrigerada e a doca %s não é", v.VehicleCode, d.Code)
	case v.CargoHeld():
		return refuse(409, "a carga do veículo %s está retida: o pedido %s está bloqueado", v.VehicleCode, v.OrderNumber)
	}
	at := later(now, v.lastStep())
	if err := occupy(ctx, tx, dockCode, v.ID, at); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE visits SET status = 'CALLED', dock_code = $2, called_at = $3 WHERE visit_id = $1::text::uuid`,
		v.ID, dockCode, at); err != nil {
		return err
	}
	v.Status, v.DockCode, v.CalledAt = Called, dockCode, &at
	if err := s.record(ctx, tx, *v, Waiting, at, by, note); err != nil {
		return err
	}
	return s.expireOpen(ctx, tx, now, v.ID, dockCode)
}

// Requeue undoes a call: the truck did not show up at the dock, or the call was a mistake.
func (s *Store) Requeue(ctx context.Context, tx pgx.Tx, v *Visit, now time.Time, by Actor, note string) error {
	if v.Status != Called {
		return cannot(v, Waiting)
	}
	at := later(now, v.lastStep())
	if err := vacate(ctx, tx, v.ID, at); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE visits SET status = 'WAITING', dock_code = NULL, called_at = NULL WHERE visit_id = $1::text::uuid`, v.ID); err != nil {
		return err
	}
	v.Status, v.DockCode, v.CalledAt = Waiting, "", nil
	return s.record(ctx, tx, *v, Called, at, by, note)
}

// Dock records that the truck is at a dock. It accepts what happened, even if it is not what was planned
// (another dock, no call), as long as the dock has no other truck.
func (s *Store) Dock(ctx context.Context, tx pgx.Tx, v *Visit, dockCode string, at time.Time, by Actor, note string) error {
	if !canGo(v.Status, Docked) {
		return cannot(v, Docked)
	}
	if _, err := dockByCode(ctx, tx, dockCode); err != nil {
		return err
	}
	at = later(at, v.lastStep())
	from := v.Status
	if from != Called || v.DockCode != dockCode {
		if from == Called {
			if err := vacate(ctx, tx, v.ID, at); err != nil {
				return err
			}
			at = at.Add(time.Millisecond) // the reservation of the other dock ends before this one starts
		}
		if err := occupy(ctx, tx, dockCode, v.ID, at); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE visits SET status = 'DOCKED', dock_code = $2, docked_at = $3 WHERE visit_id = $1::text::uuid`,
		v.ID, dockCode, at); err != nil {
		return err
	}
	v.Status, v.DockCode, v.DockedAt = Docked, dockCode, &at
	if err := s.record(ctx, tx, *v, from, at, by, note); err != nil {
		return err
	}
	return s.expireOpen(ctx, tx, at, v.ID, dockCode)
}

// Release ends the operation: the legal clock stops, the amount is fixed and the dock is free.
func (s *Store) Release(ctx context.Context, tx pgx.Tx, v *Visit, at time.Time, by Actor, note string) error {
	if !canGo(v.Status, Released) {
		return cannot(v, Released)
	}
	at = later(at, v.lastStep())
	if err := vacate(ctx, tx, v.ID, at); err != nil {
		return err
	}
	if err := closeClock(ctx, tx, v, at, Released, Completed); err != nil {
		return err
	}
	return s.record(ctx, tx, *v, Docked, at, by, note)
}

// closeClock fixes the length and the amount of the stay.
func closeClock(ctx context.Context, tx pgx.Tx, v *Visit, at time.Time, status, outcome string) error {
	v.ReleasedAt, v.Outcome = &at, outcome
	w := waitOf(*v, at)
	var departed *time.Time
	if status == Departed {
		departed = &at
	}
	if _, err := tx.Exec(ctx, `
		UPDATE visits SET status = $2, released_at = $3, departed_at = $4, outcome = $5, stay_minutes = $6,
		       excess_hours = $7, excess_cents = $8, from_arrival_cents = $9
		 WHERE visit_id = $1::text::uuid`,
		v.ID, status, at, departed, outcome, w.ElapsedMinutes, w.ExcessHours, w.ExcessCents, w.FromArrivalCents); err != nil {
		return err
	}
	v.Status, v.DepartedAt = status, departed
	return nil
}

// Depart records the exit through the gate. A truck that leaves straight from the dock is released at
// the same instant (the dock reader missed the end); one that never docked left without service.
func (s *Store) Depart(ctx context.Context, tx pgx.Tx, v *Visit, at time.Time, by Actor, note string) error {
	if !canGo(v.Status, Departed) {
		return cannot(v, Departed)
	}
	at = later(at, v.lastStep())
	switch v.Status {
	case Waiting, Called:
		from := v.Status
		if err := vacate(ctx, tx, v.ID, at); err != nil {
			return err
		}
		if err := closeClock(ctx, tx, v, at, Departed, LeftWithoutService); err != nil {
			return err
		}
		if err := s.record(ctx, tx, *v, from, at, by, note); err != nil {
			return err
		}
		return s.expireOpen(ctx, tx, at, v.ID, "")
	case Docked:
		if err := s.Release(ctx, tx, v, at, system, "Fim da operação deduzido da saída pela portaria."); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE visits SET status = 'DEPARTED', departed_at = $2 WHERE visit_id = $1::text::uuid`, v.ID, at); err != nil {
		return err
	}
	v.Status, v.DepartedAt = Departed, &at
	return s.record(ctx, tx, *v, Released, at, by, note)
}

// SetDock blocks a dock (maintenance, spill) or makes it available again. A truck already there finishes.
func (s *Store) SetDock(ctx context.Context, tx pgx.Tx, code, status string, now time.Time, by Actor, note string) error {
	d, err := dockByCode(ctx, tx, code)
	if err != nil {
		return err
	}
	if d.Status == status {
		if status == "BLOCKED" {
			return refuse(409, "a doca %s já está bloqueada", code)
		}
		return refuse(409, "a doca %s já está disponível", code)
	}
	if _, err := tx.Exec(ctx, `UPDATE docks SET status = $2, status_reason = $3, status_at = $4, status_by = $5 WHERE code = $1`,
		code, status, note, now, by.Name); err != nil {
		return err
	}
	if err := emit(ctx, tx, TypeDockStatus, code, platform.NewUUID(), now, DockStatusChanged{
		DockCode: code, From: d.Status, To: status, ChangedAt: ts(now), ChangedBy: by, Justification: opt(note),
	}); err != nil {
		return err
	}
	s.Log.Info("doca mudou de situação", "dock", code, "para", status)
	if status == "BLOCKED" {
		return s.expireOpen(ctx, tx, now, "", code)
	}
	return nil
}

// Suggestions --------------------------------------------------------------------------------------

type suggestionRow struct {
	Open
	Status      string
	CreatedAt   time.Time
	DecidedName string
}

func selectOpen(ctx context.Context, q querier) ([]suggestionRow, error) {
	return selectSuggestions(ctx, q, `WHERE status = 'OPEN' ORDER BY dock_code`)
}

func selectSuggestions(ctx context.Context, q querier, where string, args ...any) ([]suggestionRow, error) {
	rows, err := q.Query(ctx, `
		SELECT suggestion_id::text, dock_code, visit_id::text, reason, avoids_cents, status, created_at, coalesce(decided_name, '')
		  FROM suggestions `+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (suggestionRow, error) {
		var r suggestionRow
		err := row.Scan(&r.ID, &r.DockCode, &r.VisitID, &r.Reason, &r.AvoidsCents, &r.Status, &r.CreatedAt, &r.DecidedName)
		return r, err
	})
}

func (s *Store) suggest(ctx context.Context, tx pgx.Tx, p Proposal, vehicle string, now time.Time) error {
	id := platform.NewUUID()
	if _, err := tx.Exec(ctx, `
		INSERT INTO suggestions (suggestion_id, visit_id, dock_code, reason, avoids_cents, created_at)
		VALUES ($1::text::uuid, $2::text::uuid, $3, $4, $5, $6)`, id, p.VisitID, p.DockCode, p.Reason, p.AvoidsCents, now); err != nil {
		return err
	}
	return emit(ctx, tx, TypeDockSuggested, p.VisitID, p.VisitID, now, DockSuggested{
		SuggestionID: id, VisitID: p.VisitID, VehicleCode: vehicle, DockCode: p.DockCode, Reason: p.Reason,
		AvoidsCents: p.AvoidsCents, SuggestedAt: ts(now),
	})
}

// closeSuggestion ends an open suggestion with a decision.
func (s *Store) closeSuggestion(ctx context.Context, tx pgx.Tx, o Open, vehicle, decision string, now time.Time, by Actor, note string) error {
	if _, err := tx.Exec(ctx, `
		UPDATE suggestions SET status = $2, decided_at = $3, decided_id = $4, decided_name = $5, justification = $6
		 WHERE suggestion_id = $1::text::uuid AND status = 'OPEN'`,
		o.ID, decision, now, by.ID, by.Name, opt(note)); err != nil {
		return err
	}
	return emit(ctx, tx, TypeSuggestionDecided, o.VisitID, o.VisitID, now, SuggestionDecided{
		SuggestionID: o.ID, VisitID: o.VisitID, VehicleCode: vehicle, DockCode: o.DockCode, Decision: decision,
		DecidedAt: ts(now), DecidedBy: by, Justification: opt(note),
	})
}

// expireOpen closes the open suggestions of this truck or dock: the situation they described is gone.
func (s *Store) expireOpen(ctx context.Context, tx pgx.Tx, now time.Time, visitID, dock string) error {
	open, err := selectSuggestions(ctx, tx, `WHERE status = 'OPEN' AND (visit_id::text = $1 OR dock_code = $2)`, visitID, dock)
	if err != nil {
		return err
	}
	for _, o := range open {
		v, err := VisitByID(ctx, tx, o.VisitID)
		if err != nil {
			return err
		}
		if err := s.closeSuggestion(ctx, tx, o.Open, v.VehicleCode, Expired, now, system, ""); err != nil {
			return err
		}
	}
	return nil
}

// Decide applies a person's answer. Approving calls the truck to the dock in the same transaction.
func (s *Store) Decide(ctx context.Context, tx pgx.Tx, id, decision string, now time.Time, by Actor, note string) (*Visit, error) {
	found, err := selectSuggestions(ctx, tx, `WHERE suggestion_id = $1::text::uuid`, id)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, refuse(404, "sugestão não encontrada")
	}
	o := found[0]
	switch o.Status {
	case Approved, Refused:
		return nil, refuse(409, "a sugestão já foi decidida por %s", o.DecidedName)
	case Expired:
		return nil, refuse(409, "a situação mudou e a sugestão não vale mais")
	}
	v, err := VisitByID(ctx, tx, o.VisitID)
	if err != nil {
		return nil, err
	}
	if err := s.closeSuggestion(ctx, tx, o.Open, v.VehicleCode, decision, now, by, note); err != nil {
		return nil, err
	}
	if decision == Approved {
		return v, s.Call(ctx, tx, v, o.DockCode, now, by, note)
	}
	return v, nil
}
