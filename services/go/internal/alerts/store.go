package alerts

import (
	"context"
	"encoding/json"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"torre.example/services/internal/platform"
)

const (
	Topic       = "alerts.events.v1"
	Source      = "/torre/alerts"
	TypeChanged = "torre.alerts.occurrence.changed.v1"
)

// Changes of an occurrence, as they go to the event and to its history.
const (
	changeOpened    = "OPENED"
	changeRaised    = "RAISED"
	changeAck       = "ACKNOWLEDGED"
	changeEscalated = "ESCALATED"
	changeClosed    = "CLOSED"
)

var system = platform.ServiceActor("alerts")

// Policy is the site's configuration (seed/warehouse.json, "alerts").
type Policy struct {
	Horizon     time.Duration            // how far ahead the loss is counted, in site time
	Acknowledge map[string]time.Duration // how long somebody has to take it, in real time; absent: no deadline
	MinSamples  int                      // finished stages needed before "usual" means something
	Deviations  float64
}

// Changed is the payload of alerts.events.v1 (contracts/events/alerts.events.v1.schema.json).
type Changed struct {
	OccurrenceID   string         `json:"occurrenceId"`
	OccurrenceCode string         `json:"occurrenceCode"`
	Kind           string         `json:"kind"`
	Domain         string         `json:"domain"`
	Label          string         `json:"label"`
	Change         string         `json:"change"`
	Severity       string         `json:"severity"`
	Status         string         `json:"status"`
	ClosedAs       *string        `json:"closedAs"`
	Profile        string         `json:"profile"`
	OpenedAt       string         `json:"openedAt"`
	DueAt          *string        `json:"dueAt"`
	CentsPerHour   int64          `json:"centsPerHour"`
	ClockSpeed     int            `json:"clockSpeed"`
	At             string         `json:"at"`
	ChangedBy      platform.Actor `json:"changedBy"`
	Justification  *string        `json:"justification"`
}

// Store keeps the occurrences. Every write runs in the service's single queue of writers.
type Store struct {
	Policy Policy
	Log    *slog.Logger
	Now    func() time.Time
	// Since is when this installation started to watch. What happened before is read to know the situation
	// now, without announcing old news.
	Since time.Time
}

const columns = `o.occurrence_id::text, o.occurrence_no, o.occurrence_code, o.kind, o.domain, o.subject, o.label, o.severity, o.status, o.profile,
	o.correlation_id::text, o.opened_at, o.last_seen_at, o.repeats, o.due_at, o.cents_per_hour, o.clock_speed, o.facts, o.ack_due_at,
	o.escalated_at, coalesce(o.assignee_id, ''), coalesce(o.assignee_name, ''), o.acknowledged_at, o.closed_at, coalesce(o.closed_as, ''), o.keys`

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func (s *Store) list(ctx context.Context, q querier, where string, args ...any) ([]Occurrence, error) {
	rows, err := q.Query(ctx, `SELECT `+columns+` FROM occurrences o `+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Occurrence, error) {
		var o Occurrence
		var facts []byte
		err := row.Scan(&o.ID, &o.No, &o.Code, &o.Kind, &o.Domain, &o.Subject, &o.Label, &o.Severity, &o.Status, &o.Profile,
			&o.CorrelationID, &o.OpenedAt, &o.LastSeenAt, &o.Repeats, &o.DueAt, &o.CentsPerHour, &o.ClockSpeed, &facts, &o.AckDueAt,
			&o.EscalatedAt, &o.AssigneeID, &o.AssigneeName, &o.AckAt, &o.ClosedAt, &o.ClosedAs, &o.Keys)
		if err == nil {
			err = json.Unmarshal(facts, &o.Facts)
		}
		return o, err
	})
}

func (s *Store) open(ctx context.Context, q querier, kind, subject string) (*Occurrence, error) {
	found, err := s.list(ctx, q, `WHERE o.kind = $1 AND o.subject = $2 AND o.status <> 'CLOSED'`, kind, subject)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0], nil
}

// Apply is the handler of every event in Rules.
func (s *Store) Apply(ctx context.Context, tx pgx.Tx, e platform.Event) error {
	r, err := Rules[e.Type](e)
	if err != nil {
		return err
	}
	for _, g := range r.Signals {
		if err := s.Signal(ctx, tx, g); err != nil {
			return err
		}
	}
	for _, g := range r.Stages {
		if err := s.stage(ctx, tx, g); err != nil {
			return err
		}
	}
	return nil
}

// Signal opens, updates or ends the occurrence of one situation.
func (s *Store) Signal(ctx context.Context, tx pgx.Tx, g Signal) error {
	o, err := s.open(ctx, tx, g.Kind, g.Subject)
	if err != nil {
		return err
	}
	if g.Over {
		if o == nil || (g.OnlyUpTo != "" && rank[o.Severity] < rank[g.OnlyUpTo]) || (g.When != nil && !g.When(o)) {
			return nil
		}
		return s.close(ctx, tx, o, Resolved, g.At, system, "")
	}
	if o != nil {
		return s.again(ctx, tx, o, g)
	}
	kind := Kinds[g.Kind]
	if kind.Manual && g.At.Before(s.Since) {
		return nil // no event ends it, and nobody could tell today whether it was dealt with back then
	}
	if g.Domain != "" {
		kind.Domain, kind.Profile = g.Domain, g.Profile
	}
	n := &Occurrence{
		ID: platform.NewUUID(), Kind: g.Kind, Domain: kind.Domain, Subject: g.Subject, Label: g.Label, Severity: g.Severity, Status: Open,
		Profile: kind.Profile, CorrelationID: g.CorrelationID, OpenedAt: g.At, LastSeenAt: g.At, Repeats: 1, DueAt: g.DueAt,
		CentsPerHour: g.CentsPerHour, ClockSpeed: max(g.ClockSpeed, 1), Facts: g.Facts, AckDueAt: s.ackDue(g.Severity), Keys: g.Keys,
	}
	if n.Keys == nil {
		n.Keys = []string{}
	}
	if n.Facts == nil {
		n.Facts = map[string]any{}
	}
	facts, err := json.Marshal(n.Facts)
	if err != nil {
		return err
	}
	if err := tx.QueryRow(ctx, `
		INSERT INTO occurrences (occurrence_id, kind, domain, subject, label, severity, status, profile, correlation_id, opened_at, last_seen_at,
		                         due_at, cents_per_hour, clock_speed, facts, ack_due_at, keys)
		VALUES ($1::text::uuid, $2, $3, $4, $5, $6, 'OPEN', $7, $8::text::uuid, $9, $9, $10, $11, $12, $13, $14, $15)
		RETURNING occurrence_no, occurrence_code`,
		n.ID, n.Kind, n.Domain, n.Subject, n.Label, n.Severity, n.Profile, n.CorrelationID, n.OpenedAt,
		n.DueAt, n.CentsPerHour, n.ClockSpeed, facts, n.AckDueAt, n.Keys).Scan(&n.No, &n.Code); err != nil {
		return err
	}
	return s.record(ctx, tx, n, changeOpened, g.At, system, "")
}

// ackDue counts from now, not from when the situation began: after an hour out of the air, the central does
// not blame people for what it had not shown them.
func (s *Store) ackDue(severity string) *time.Time {
	limit, ok := s.Policy.Acknowledge[severity]
	if !ok {
		return nil
	}
	due := s.Now().UTC().Add(limit)
	return &due
}

// again: the same situation reported once more. It is the same occurrence, now with the newest facts; only
// a higher severity is news.
func (s *Store) again(ctx context.Context, tx pgx.Tx, o *Occurrence, g Signal) error {
	raised := rank[g.Severity] < rank[o.Severity]
	if raised {
		o.Severity = g.Severity
		if o.Status == Open && o.EscalatedAt == nil {
			o.AckDueAt = s.ackDue(g.Severity)
		}
	}
	o.DueAt, o.CentsPerHour, o.ClockSpeed = g.DueAt, g.CentsPerHour, max(g.ClockSpeed, 1)
	facts, err := json.Marshal(g.Facts)
	if err != nil {
		return err
	}
	if g.Facts == nil {
		facts = []byte("{}")
	}
	if _, err := tx.Exec(ctx, `
		UPDATE occurrences SET severity = $2, ack_due_at = $3, due_at = $4, cents_per_hour = $5, clock_speed = $6, facts = $7,
		       last_seen_at = greatest(last_seen_at, $8), repeats = repeats + 1
		 WHERE occurrence_id = $1::text::uuid`, o.ID, o.Severity, o.AckDueAt, o.DueAt, o.CentsPerHour, o.ClockSpeed, facts, g.At); err != nil {
		return err
	}
	if !raised {
		return nil
	}
	return s.record(ctx, tx, o, changeRaised, g.At, system, "")
}

func (s *Store) close(ctx context.Context, tx pgx.Tx, o *Occurrence, as string, at time.Time, by platform.Actor, note string) error {
	if at.Before(o.OpenedAt) {
		at = o.OpenedAt // clocks of two services may differ by a little
	}
	if _, err := tx.Exec(ctx, `
		UPDATE occurrences SET status = 'CLOSED', closed_at = $2, closed_as = $3 WHERE occurrence_id = $1::text::uuid`, o.ID, at, as); err != nil {
		return err
	}
	o.Status, o.ClosedAt, o.ClosedAs = Closed, &at, as
	return s.record(ctx, tx, o, changeClosed, at, by, note)
}

// record writes the change in the history of the occurrence and announces it.
func (s *Store) record(ctx context.Context, tx pgx.Tx, o *Occurrence, change string, at time.Time, by platform.Actor, note string) error {
	if _, err := tx.Exec(ctx, `
		INSERT INTO occurrence_steps (occurrence_id, step_no, change, severity, at, by_kind, by_id, by_name, justification)
		SELECT $1::text::uuid, coalesce(max(step_no), 0) + 1, $2, $3, $4, $5, $6, $7, $8 FROM occurrence_steps WHERE occurrence_id = $1::text::uuid`,
		o.ID, change, o.Severity, at, by.Kind, by.ID, by.Name, platform.Opt(note)); err != nil {
		return err
	}
	if at.Before(s.Since) {
		return nil // old news: known, not announced
	}
	s.Log.Info("ocorrência mudou", "occurrence", o.Code, "kind", o.Kind, "label", o.Label, "change", change, "severity", o.Severity)
	env, err := platform.NewEnvelope(TypeChanged, Source, o.ID, o.CorrelationID, at, Changed{
		OccurrenceID: o.ID, OccurrenceCode: o.Code, Kind: o.Kind, Domain: o.Domain, Label: o.Label, Change: change, Severity: o.Severity,
		Status: o.Status, ClosedAs: platform.Opt(o.ClosedAs), Profile: o.Profile, OpenedAt: platform.Timestamp(o.OpenedAt),
		DueAt: platform.TimestampPtr(o.DueAt), CentsPerHour: o.CentsPerHour, ClockSpeed: o.ClockSpeed, At: platform.Timestamp(at),
		ChangedBy: by, Justification: platform.Opt(note),
	})
	if err != nil {
		return err
	}
	return platform.OutboxInsert(ctx, tx, Topic, env)
}

// People -------------------------------------------------------------------------------------------

func (s *Store) byID(ctx context.Context, q querier, id string) (*Occurrence, error) {
	found, err := s.list(ctx, q, `WHERE o.occurrence_id = $1::text::uuid`, id)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, platform.Refuse(http.StatusNotFound, "ocorrência não encontrada")
	}
	return &found[0], nil
}

// Acknowledge: "I saw it and I am on it". It does not touch the truck, the lot or the order.
func (s *Store) Acknowledge(ctx context.Context, tx pgx.Tx, id string, now time.Time, by platform.Actor) (*Occurrence, error) {
	o, err := s.byID(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	switch {
	case o.Status == Closed:
		return nil, platform.Refuse(http.StatusConflict, "a ocorrência %s já terminou", o.Code)
	case o.Status == Acknowledged && o.AssigneeID == by.ID:
		return nil, platform.Refuse(http.StatusConflict, "a ocorrência %s já está com você", o.Code)
	case o.Status == Acknowledged:
		return nil, platform.Refuse(http.StatusConflict, "a ocorrência %s já está com %s", o.Code, o.AssigneeName)
	}
	if now.Before(o.OpenedAt) {
		now = o.OpenedAt
	}
	if _, err := tx.Exec(ctx, `
		UPDATE occurrences SET status = 'ACKNOWLEDGED', assignee_id = $2, assignee_name = $3, acknowledged_at = $4
		 WHERE occurrence_id = $1::text::uuid`, id, by.ID, by.Name, now); err != nil {
		return nil, err
	}
	o.Status, o.AssigneeID, o.AssigneeName, o.AckAt = Acknowledged, by.ID, by.Name, &now
	return o, s.record(ctx, tx, o, changeAck, now, by, "")
}

// CloseByPerson ends what no event ends. A situation that still exists cannot be hidden by one click: only
// management dismisses it, saying why, and it comes back if it is reported again.
func (s *Store) CloseByPerson(ctx context.Context, tx pgx.Tx, id, as string, now time.Time, by platform.Actor, manager bool, note string) (*Occurrence, error) {
	o, err := s.byID(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if o.Status == Closed {
		return nil, platform.Refuse(http.StatusConflict, "a ocorrência %s já terminou", o.Code)
	}
	if !Kinds[o.Kind].Manual {
		if as == Resolved {
			return nil, platform.Refuse(http.StatusConflict, "a ocorrência %s termina sozinha quando a situação se resolve", o.Code)
		}
		if !manager {
			return nil, platform.Refuse(http.StatusForbidden, "só a gestão pode descartar uma situação que ainda existe")
		}
	}
	return o, s.close(ctx, tx, o, as, now, by, note)
}

// Rounds -------------------------------------------------------------------------------------------

// Escalate sends to management what nobody took in time. Once per occurrence: the mark is written in the
// same transaction as the event, so a restart in the middle does not repeat it.
func (s *Store) Escalate(ctx context.Context, tx pgx.Tx, now time.Time) error {
	late, err := s.list(ctx, tx, `WHERE o.status = 'OPEN' AND o.escalated_at IS NULL AND o.ack_due_at <= $1 ORDER BY o.occurrence_no LIMIT 200`, now)
	if err != nil {
		return err
	}
	for i := range late {
		o := &late[i]
		if _, err := tx.Exec(ctx, `UPDATE occurrences SET escalated_at = $2, profile = 'manager' WHERE occurrence_id = $1::text::uuid`, o.ID, now); err != nil {
			return err
		}
		o.EscalatedAt, o.Profile = &now, "manager"
		if err := s.record(ctx, tx, o, changeEscalated, now, system, ""); err != nil {
			return err
		}
	}
	return nil
}

// stage begins or ends the watch of a piece of work.
func (s *Store) stage(ctx context.Context, tx pgx.Tx, g Stage) error {
	if g.Begin {
		usual, limit, err := s.usual(ctx, tx, g.Name)
		if err != nil {
			return err
		}
		var due *time.Time
		if limit > 0 {
			t := g.At.Add(time.Duration(limit * float64(time.Minute) / float64(max(g.ClockSpeed, 1))))
			due = &t
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO stage_watches (stage, subject, label, correlation_id, started_at, clock_speed, usual_minutes, due_at, keys)
			VALUES ($1, $2, $3, $4::text::uuid, $5, $6, $7, $8, $9)
			ON CONFLICT (stage, subject) DO UPDATE SET started_at = EXCLUDED.started_at, usual_minutes = EXCLUDED.usual_minutes, due_at = EXCLUDED.due_at, raised = false`,
			g.Name, g.Subject, g.Label, g.CorrelationID, g.At, max(g.ClockSpeed, 1), usual, due, g.Keys)
		return err
	}
	var started time.Time
	var speed int
	err := tx.QueryRow(ctx, `DELETE FROM stage_watches WHERE stage = $1 AND subject = $2 RETURNING started_at, clock_speed`, g.Name, g.Subject).Scan(&started, &speed)
	if err == pgx.ErrNoRows {
		return nil // the beginning was not seen: nothing to measure
	}
	if err != nil {
		return err
	}
	// Learns only from what it watched: the history may hold bulk corrections and tests of the installation.
	if !g.Aborted && g.At.After(started) && !started.Before(s.Since) {
		if _, err := tx.Exec(ctx, `INSERT INTO stage_durations (stage, minutes, ended_at) VALUES ($1, $2, $3)`,
			g.Name, g.At.Sub(started).Minutes()*float64(speed), g.At); err != nil {
			return err
		}
	}
	return s.Signal(ctx, tx, Signal{Kind: "STAGE_SLOW", Subject: g.Name + "/" + g.Subject, At: g.At, Over: true})
}

const samplesKept = 200

// usual: the ordinary length of this stage and the limit, in site minutes; 0 when there is too little to say.
func (s *Store) usual(ctx context.Context, tx pgx.Tx, stage string) (*float64, float64, error) {
	rows, err := tx.Query(ctx, `SELECT minutes FROM stage_durations WHERE stage = $1 ORDER BY ended_at DESC LIMIT $2`, stage, samplesKept)
	if err != nil {
		return nil, 0, err
	}
	minutes, err := pgx.CollectRows(rows, pgx.RowTo[float64])
	if err != nil {
		return nil, 0, err
	}
	median, limit, ok := Usual(minutes, s.Policy.MinSamples, s.Policy.Deviations)
	if !ok {
		return nil, 0, nil
	}
	return &median, limit, nil
}

// Slow raises the stages that passed the limit learned from the finished ones.
func (s *Store) Slow(ctx context.Context, tx pgx.Tx, now time.Time) error {
	rows, err := tx.Query(ctx, `
		UPDATE stage_watches SET raised = true WHERE due_at <= $1 AND NOT raised
		RETURNING stage, subject, label, correlation_id::text, started_at, clock_speed, usual_minutes, due_at, keys`, now)
	if err != nil {
		return err
	}
	late, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Signal, error) {
		var stage, subject string
		var started, due time.Time
		var usual float64
		g := Signal{Kind: "STAGE_SLOW", Severity: Attention}
		err := row.Scan(&stage, &subject, &g.Label, &g.CorrelationID, &started, &g.ClockSpeed, &usual, &due, &g.Keys)
		g.Subject, g.At = stage+"/"+subject, due
		g.Domain, _, _ = strings.Cut(stage, ".")
		g.Profile = "operator"
		if g.Domain == Inventory {
			g.Profile = "quality"
		}
		g.Facts = map[string]any{
			"stage": stage, "startedAt": platform.Timestamp(started), "usualMinutes": math.Round(usual),
			"limitMinutes": math.Round(due.Sub(started).Minutes() * float64(g.ClockSpeed)),
		}
		return g, err
	})
	if err != nil {
		return err
	}
	for _, g := range late {
		if err := s.Signal(ctx, tx, g); err != nil {
			return err
		}
	}
	return nil
}
