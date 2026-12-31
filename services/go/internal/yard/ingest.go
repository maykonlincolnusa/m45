package yard

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"

	"torre.example/services/internal/platform"
)

// MQTT topics of the yard. The broker ties each reader to its own topic (infra/mosquitto/acl).
const (
	GateTopic  = "torre/v1/gates/+/passage"
	DockTopic  = "torre/v1/docks/+/presence"
	BoardTopic = "torre/v1/yard/board/" // + dock code, or GATE

	maxFutureSkew = 60 * time.Second
	maxAge        = 24 * time.Hour
)

// Ingest applies what the gate and dock readers saw. A message that can never be valid is recorded and
// dropped; a database failure is returned, so the message stays in the broker and comes again.
type Ingest struct {
	Store *Store
	Log   *slog.Logger

	Received, Applied, Duplicates, Rejected atomic.Int64
}

type gateMessage struct {
	GateID    string   `json:"gateId"`
	EventID   string   `json:"eventId"`
	ReadAt    string   `json:"readAt"`
	Direction string   `json:"direction"` // IN or OUT
	Vehicle   string   `json:"vehicleCode"`
	Arrival   *Arrival `json:"arrival"` // only with IN
}

type dockMessage struct {
	ReaderID string `json:"readerId"`
	EventID  string `json:"eventId"`
	ReadAt   string `json:"readAt"`
	Event    string `json:"event"` // DOCKED or RELEASED
	Vehicle  string `json:"vehicleCode"`
}

// observation is a valid message, ready to apply.
type observation struct {
	device, eventID string
	at              time.Time
	kind            string // IN, OUT, DOCKED or RELEASED
	vehicle, dock   string
	arrival         Arrival
}

func rejected(format string, args ...any) error {
	return Problem{Status: 400, Msg: fmt.Sprintf(format, args...)}
}

// parse never trusts the payload: the device named in it must be the one of the topic, which the broker
// ties to the credential.
func (in *Ingest) parse(topic string, body []byte, now time.Time) (observation, error) {
	parts := strings.Split(topic, "/")
	if len(parts) != 5 || parts[0] != "torre" || parts[1] != "v1" {
		return observation{}, rejected("tópico inválido")
	}
	device := parts[3]
	switch parts[2] + "/" + parts[4] {
	case "gates/passage":
		var m gateMessage
		if err := platform.DecodeStrict(body, &m); err != nil {
			return observation{}, rejected("%s", err)
		}
		if m.GateID != device {
			return observation{}, rejected("gateId %q difere do tópico %q", clip(m.GateID), device)
		}
		if !in.Store.Site.Gates[device] {
			return observation{}, rejected("portaria desconhecida")
		}
		o := observation{device: device, eventID: m.EventID, kind: m.Direction, vehicle: m.Vehicle}
		switch m.Direction {
		case "IN":
			if m.Arrival == nil || m.Arrival.VehicleCode != m.Vehicle {
				return observation{}, rejected("entrada sem os dados do mesmo veículo")
			}
			if reason := in.Store.Site.Check(*m.Arrival); reason != "" {
				return observation{}, rejected("%s", reason)
			}
			o.arrival = *m.Arrival
		case "OUT":
			if m.Arrival != nil {
				return observation{}, rejected("saída com dados de entrada")
			}
		default:
			return observation{}, rejected("direção inválida (IN ou OUT)")
		}
		return in.finish(o, m.ReadAt, now)
	case "docks/presence":
		var m dockMessage
		if err := platform.DecodeStrict(body, &m); err != nil {
			return observation{}, rejected("%s", err)
		}
		if m.ReaderID != device {
			return observation{}, rejected("readerId %q difere do tópico %q", clip(m.ReaderID), device)
		}
		dock := in.Store.Site.ReaderDock[device]
		if dock == "" {
			return observation{}, rejected("leitor de doca desconhecido")
		}
		if m.Event != Docked && m.Event != Released {
			return observation{}, rejected("evento inválido (DOCKED ou RELEASED)")
		}
		return in.finish(observation{device: device, eventID: m.EventID, kind: m.Event, vehicle: m.Vehicle, dock: dock}, m.ReadAt, now)
	}
	return observation{}, rejected("tópico inválido")
}

func (in *Ingest) finish(o observation, readAt string, now time.Time) (observation, error) {
	if !uuidRe.MatchString(o.eventID) {
		return observation{}, rejected("eventId inválido")
	}
	if !vehicleRe.MatchString(o.vehicle) {
		return observation{}, rejected("código do veículo inválido")
	}
	if !strings.HasSuffix(readAt, "Z") {
		return observation{}, rejected("readAt precisa estar em UTC (sufixo Z)")
	}
	at, err := time.Parse(time.RFC3339Nano, readAt)
	switch {
	case err != nil:
		return observation{}, rejected("readAt inválido")
	case at.After(now.Add(maxFutureSkew)):
		return observation{}, rejected("readAt no futuro (relógio do leitor adiantado)")
	case at.Before(now.Add(-maxAge)):
		return observation{}, rejected("readAt com mais de 24 horas")
	}
	// A reader slightly ahead does not start a clock in the future.
	if at.After(now) {
		at = now
	}
	o.at = at.UTC().Truncate(time.Millisecond)
	return o, nil
}

func clip(s string) string {
	if r := []rune(s); len(r) > 40 {
		return string(r[:40]) + "…"
	}
	return s
}

// Handle applies one message. The error is transient: the caller tries again and does not acknowledge.
func (in *Ingest) Handle(ctx context.Context, topic string, body []byte) error {
	in.Received.Add(1)
	o, err := in.parse(topic, body, in.Store.Now().UTC())
	if err == nil {
		duplicate := false
		err = in.Store.Change(ctx, func(ctx context.Context, tx pgx.Tx, _ time.Time) error {
			tag, err := tx.Exec(ctx, `
				INSERT INTO device_events (event_id, device_id, read_at) VALUES ($1::text::uuid, $2, $3) ON CONFLICT DO NOTHING`,
				o.eventID, o.device, o.at)
			if err != nil {
				return err
			}
			if duplicate = tag.RowsAffected() == 0; duplicate {
				return nil
			}
			return in.apply(ctx, tx, o)
		})
		if err == nil {
			if duplicate {
				in.Duplicates.Add(1)
			} else {
				in.Applied.Add(1)
			}
			return nil
		}
	}
	var p Problem
	if !errors.As(err, &p) {
		return err
	}
	in.Rejected.Add(1)
	in.Log.Warn("leitura do pátio recusada", "topic", topic, "reason", p.Msg)
	_, dbErr := in.Store.Pool.Exec(ctx, `INSERT INTO rejected_messages (topic, reason, payload) VALUES ($1, $2, $3)`,
		platform.Printable([]byte(topic), 256), platform.Printable([]byte(p.Msg), 300), platform.Printable(body, 1024))
	return dbErr
}

func (in *Ingest) apply(ctx context.Context, tx pgx.Tx, o observation) error {
	s, by := in.Store, reader(o.device)
	if o.kind == "IN" {
		_, err := s.Arrive(ctx, tx, o.arrival, o.at, by, "")
		return err
	}
	v, err := inYard(ctx, tx, o.vehicle)
	if err != nil {
		return err
	}
	if v == nil {
		return rejected("o veículo %s não está no pátio", o.vehicle)
	}
	switch o.kind {
	case "OUT":
		return s.Depart(ctx, tx, v, o.at, by, "")
	case Docked:
		return s.Dock(ctx, tx, v, o.dock, o.at, by, "")
	default:
		if v.Status == Docked && v.DockCode != o.dock {
			return rejected("o veículo %s está na %s, não na %s", o.vehicle, v.DockCode, o.dock)
		}
		return s.Release(ctx, tx, v, o.at, by, "")
	}
}
