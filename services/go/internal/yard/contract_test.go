package yard

// Contract test: what this service produces validates against contracts/events, the same JSON Schemas the
// consumers use. Runs in the image build (docker build --target test).

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"

	"torre.example/services/internal/contracttest"
	"torre.example/services/internal/platform"
)

func TestProducedEventsMatchContracts(t *testing.T) {
	c := contracttest.Load(t)
	arrived := time.Date(2026, 12, 31, 13, 0, 0, 0, time.UTC)
	late := arrived.Add(5*time.Hour + time.Second)
	id, sid := platform.NewUUID(), platform.NewUUID()
	manager := Actor{Kind: "user", ID: platform.NewUUID(), Name: "gestor.demo", Roles: []string{"manager"}}
	v := Visit{ID: id, Code: "VIS-000001", VehicleCode: "CAM-104", CapacityKg: 30000, ArrivedAt: arrived, ClockSpeed: 1,
		Rule: Rule{FreeMinutes: 300, CentsPerTonneHour: 250}}
	step := func(from, to, dock string, at time.Time, by Actor, note string) VisitStatusChanged {
		return VisitStatusChanged{
			VisitID: id, VisitCode: v.Code, VehicleCode: v.VehicleCode, VehicleType: "CARRETA", CapacityKg: v.CapacityKg,
			Operation: "LOAD", CarrierCode: "TRN-01", OwnerID: "DEP-ALFA", OrderNumber: opt("PED-000101"),
			From: opt(from), To: to, DockCode: opt(dock), At: ts(at), RecordedBy: by, Justification: opt(note), Wait: waitOf(v, at),
		}
	}
	alert := func(level string, at time.Time) WaitAlerted {
		return WaitAlerted{VisitID: id, VisitCode: v.Code, VehicleCode: v.VehicleCode, Level: level, RaisedAt: ts(at),
			DockBy: ts(arrived), LimitAt: ts(late), CentsPerHour: v.Rule.CentsPerHour(v.CapacityKg), Wait: waitOf(v, at)}
	}
	decided := func(decision string, by Actor, note string) SuggestionDecided {
		return SuggestionDecided{SuggestionID: sid, VisitID: id, VehicleCode: v.VehicleCode, DockCode: "DOCA-01",
			Decision: decision, DecidedAt: ts(arrived), DecidedBy: by, Justification: opt(note)}
	}
	dock := DockStatusChanged{DockCode: "DOCA-02", From: "AVAILABLE", To: "BLOCKED", ChangedAt: ts(arrived), ChangedBy: manager,
		Justification: opt("Niveladora em manutenção.")}
	why := "O leitor da doca não registrou."

	good := []struct {
		typ, subject string
		data         any
	}{
		{TypeVisitStatus, id, step("", Waiting, "", arrived, reader("portaria-01"), "")},
		{TypeVisitStatus, id, step(Waiting, Called, "DOCA-01", arrived, manager, "")},
		{TypeVisitStatus, id, step(Called, Waiting, "", arrived, manager, why)},
		{TypeVisitStatus, id, step(Called, Docked, "DOCA-01", arrived, reader("doca-01"), "")},
		{TypeVisitStatus, id, step(Docked, Released, "DOCA-01", late, system, why)},
		{TypeVisitStatus, id, step(Waiting, Departed, "", late, manager, why)},
		{TypeWaitAlerted, id, alert(LevelWarning, arrived.Add(4*time.Hour))},
		{TypeWaitAlerted, id, alert(LevelExceeded, late)},
		{TypeDockSuggested, id, DockSuggested{SuggestionID: sid, VisitID: id, VehicleCode: v.VehicleCode, DockCode: "DOCA-01",
			Reason: ReasonCostOfDelay, AvoidsCents: 7500, SuggestedAt: ts(arrived)}},
		{TypeSuggestionDecided, id, decided(Approved, manager, "")},
		{TypeSuggestionDecided, id, decided(Refused, manager, why)},
		{TypeSuggestionDecided, id, decided(Expired, system, "")},
		{TypeDockStatus, "DOCA-02", dock},
	}
	seen := map[string]bool{}
	for i, g := range good {
		env, err := platform.NewEnvelope(g.typ, Source, g.subject, id, arrived, g.data)
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Check(t, Topic, env); err != nil {
			t.Errorf("evento %d (%s): %v", i, g.typ, err)
		}
		seen[g.typ] = true
	}
	for _, typ := range c.Types(Topic) {
		if !seen[typ] {
			t.Errorf("tipo %s do catálogo nunca é produzido", typ)
		}
	}

	noNote := dock
	noNote.Justification = nil
	bad := []struct {
		why, typ, subject string
		data              any
	}{
		{"aprovação feita pelo serviço", TypeSuggestionDecided, id, decided(Approved, system, "")},
		{"recusa sem motivo", TypeSuggestionDecided, id, decided(Refused, manager, "")},
		{"veículo na doca sem doca", TypeVisitStatus, id, step(Waiting, Docked, "", arrived, manager, "")},
		{"primeiro passo que não é a chegada", TypeVisitStatus, id, step("", Docked, "DOCA-01", arrived, manager, "")},
		{"aviso de limite passado antes do limite", TypeWaitAlerted, id, alert(LevelExceeded, arrived)},
		{"doca bloqueada sem motivo", TypeDockStatus, "DOCA-02", noNote},
	}
	for _, b := range bad {
		env, err := platform.NewEnvelope(b.typ, Source, b.subject, id, arrived, b.data)
		if err != nil {
			t.Fatal(err)
		}
		if c.Check(t, Topic, env) == nil {
			t.Errorf("%s: o contrato aceitou", b.why)
		}
	}
}

func TestDeadLetterMatchesContract(t *testing.T) {
	c := contracttest.Load(t)
	// A key that PostgreSQL would refuse is left out: the consumer must get past the message.
	for key, want := range map[string]string{"PED-000101": `"key":"PED-000101"`, "a\x00b": `"key":null`, "\xff": `"key":null`} {
		r := &kgo.Record{Topic: OrdersTopic, Partition: 1, Offset: 7, Key: []byte(key), Value: []byte("\x00 not an event")}
		env, err := platform.NewDeadLetter(Source, "torre-yard", r, "SCHEMA_INVALID", "JSON inválido", time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Check(t, platform.DeadLetterTopic, env); err != nil {
			t.Error(err)
		}
		if raw, _ := json.Marshal(env); !bytes.Contains(raw, []byte(want)) {
			t.Errorf("chave %q: %s", key, raw)
		}
	}
}
