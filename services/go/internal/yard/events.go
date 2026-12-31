package yard

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"torre.example/services/internal/platform"
)

const (
	Topic  = "yard.events.v1"
	Source = "/torre/yard"

	TypeVisitStatus       = "torre.yard.visit.status.changed.v1"
	TypeWaitAlerted       = "torre.yard.wait.alerted.v1"
	TypeDockSuggested     = "torre.yard.dock.suggested.v1"
	TypeSuggestionDecided = "torre.yard.suggestion.decided.v1"
	TypeDockStatus        = "torre.yard.dock.status.changed.v1"
)

// Alert levels.
const (
	LevelWarning  = "WARNING"
	LevelExceeded = "EXCEEDED"
)

// Decisions on a suggestion.
const (
	Approved = "APPROVED"
	Refused  = "REFUSED"
	Expired  = "EXPIRED"
)

// Payloads of yard.events.v1 (contracts/events/yard.events.v1.schema.json).

// Actor is who did it: a person, a reader at the gate or dock, or the yard service itself.
type Actor struct {
	Kind  string   `json:"kind"`
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Roles []string `json:"roles,omitempty"`
}

var system = Actor{Kind: "system", ID: "yard", Name: "yard"}

func reader(id string) Actor { return Actor{Kind: "system", ID: id, Name: "leitor " + id} }

type Wait struct {
	ElapsedMinutes   int   `json:"elapsedMinutes"`
	FreeMinutes      int   `json:"freeMinutes"`
	ExcessHours      int64 `json:"excessHours"`
	ExcessCents      int64 `json:"excessCents"`
	FromArrivalHours int64 `json:"fromArrivalHours"`
	FromArrivalCents int64 `json:"fromArrivalCents"`
	ClockSpeed       int   `json:"clockSpeed"` // 1 in real use; above 1, the demonstration's fast clock
}

func waitOf(v Visit, now time.Time) Wait {
	e := v.Elapsed(now)
	c := v.Rule.Charge(e, v.CapacityKg)
	return Wait{
		ElapsedMinutes: e.Minutes(), FreeMinutes: v.Rule.FreeMinutes, ClockSpeed: v.ClockSpeed,
		ExcessHours: c.ExcessHours, ExcessCents: c.ExcessCents, FromArrivalHours: c.FromArrivalHours, FromArrivalCents: c.FromArrivalCents,
	}
}

type VisitStatusChanged struct {
	VisitID       string  `json:"visitId"`
	VisitCode     string  `json:"visitCode"`
	VehicleCode   string  `json:"vehicleCode"`
	VehicleType   string  `json:"vehicleType"`
	CapacityKg    int     `json:"capacityKg"`
	Refrigerated  bool    `json:"refrigerated"`
	Operation     string  `json:"operation"`
	CarrierCode   string  `json:"carrierCode"`
	OwnerID       string  `json:"ownerId"`
	OrderNumber   *string `json:"orderNumber"`
	From          *string `json:"from"`
	To            string  `json:"to"`
	DockCode      *string `json:"dockCode"`
	At            string  `json:"at"`
	RecordedBy    Actor   `json:"recordedBy"`
	Justification *string `json:"justification"`
	Wait          Wait    `json:"wait"`
}

type WaitAlerted struct {
	VisitID      string  `json:"visitId"`
	VisitCode    string  `json:"visitCode"`
	VehicleCode  string  `json:"vehicleCode"`
	DockCode     *string `json:"dockCode"`
	Level        string  `json:"level"`
	RaisedAt     string  `json:"raisedAt"`
	DockBy       string  `json:"dockBy"`
	LimitAt      string  `json:"limitAt"`
	CentsPerHour int64   `json:"centsPerHour"`
	Wait         Wait    `json:"wait"`
}

type DockSuggested struct {
	SuggestionID string `json:"suggestionId"`
	VisitID      string `json:"visitId"`
	VehicleCode  string `json:"vehicleCode"`
	DockCode     string `json:"dockCode"`
	Reason       string `json:"reason"`
	AvoidsCents  int64  `json:"avoidsCents"`
	SuggestedAt  string `json:"suggestedAt"`
}

type SuggestionDecided struct {
	SuggestionID  string  `json:"suggestionId"`
	VisitID       string  `json:"visitId"`
	VehicleCode   string  `json:"vehicleCode"`
	DockCode      string  `json:"dockCode"`
	Decision      string  `json:"decision"`
	DecidedAt     string  `json:"decidedAt"`
	DecidedBy     Actor   `json:"decidedBy"`
	Justification *string `json:"justification"`
}

type DockStatusChanged struct {
	DockCode      string  `json:"dockCode"`
	From          string  `json:"from"`
	To            string  `json:"to"`
	ChangedAt     string  `json:"changedAt"`
	ChangedBy     Actor   `json:"changedBy"`
	Justification *string `json:"justification"`
}

func ts(t time.Time) string { return platform.Timestamp(t) }

func tsPtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := ts(*t)
	return &s
}

// opt turns "" into null.
func opt(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// emit writes an event in the same transaction as the data. The correlation id of everything about a
// stay is the stay's own id, so the audit trail tells its whole story.
func emit(ctx context.Context, tx pgx.Tx, eventType, subject, correlation string, at time.Time, data any) error {
	env, err := platform.NewEnvelope(eventType, Source, subject, correlation, at, data)
	if err != nil {
		return err
	}
	return platform.OutboxInsert(ctx, tx, Topic, env)
}
