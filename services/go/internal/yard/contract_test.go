package yard

// Contract test: what this service produces validates against contracts/events, the same JSON Schemas the
// consumers use. Runs in the image build (docker build --target test).

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/twmb/franz-go/pkg/kgo"

	"torre.example/services/internal/platform"
)

const schemaBase = "https://torre.example/contracts/events/"

type catalogEntry struct {
	Type, Topic, Schema, SubjectField string
}

func contractsDir() string {
	if d := os.Getenv("CONTRACTS_DIR"); d != "" {
		return d
	}
	return filepath.Join("..", "..", "..", "..", "contracts", "events")
}

func loadContracts(t *testing.T) (*jsonschema.Compiler, map[string]catalogEntry) {
	t.Helper()
	dir := contractsDir()
	files, err := filepath.Glob(filepath.Join(dir, "*.schema.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("contratos não encontrados em %s", dir)
	}
	c := jsonschema.NewCompiler()
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if err := c.AddResource(doc.(map[string]any)["$id"].(string), doc); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(filepath.Join(dir, "catalog.v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cat struct{ Types []catalogEntry }
	if err := json.Unmarshal(raw, &cat); err != nil {
		t.Fatal(err)
	}
	byType := map[string]catalogEntry{}
	for _, e := range cat.Types {
		byType[e.Type] = e
	}
	return c, byType
}

// check returns the reason an event breaks its contract, or nil.
func check(t *testing.T, c *jsonschema.Compiler, cat map[string]catalogEntry, topic string, env platform.Envelope) error {
	t.Helper()
	entry, ok := cat[env.Type]
	if !ok || entry.Topic != topic {
		t.Fatalf("tipo %s fora do catálogo de %s", env.Type, topic)
	}
	raw, _ := json.Marshal(env)
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	envSchema, err := c.Compile(schemaBase + "envelope.v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := envSchema.Validate(inst); err != nil {
		return err
	}
	dataSchema, err := c.Compile(schemaBase + entry.Schema)
	if err != nil {
		t.Fatal(err)
	}
	data := inst.(map[string]any)["data"].(map[string]any)
	if err := dataSchema.Validate(data); err != nil {
		return err
	}
	if data[entry.SubjectField] != env.Subject {
		t.Fatalf("%s: subject %q difere de data.%s", env.Type, env.Subject, entry.SubjectField)
	}
	return nil
}

func TestProducedEventsMatchContracts(t *testing.T) {
	c, cat := loadContracts(t)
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
		if err := check(t, c, cat, Topic, env); err != nil {
			t.Errorf("evento %d (%s): %v", i, g.typ, err)
		}
		seen[g.typ] = true
	}
	for typ, e := range cat {
		if e.Topic == Topic && !seen[typ] {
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
		if check(t, c, cat, Topic, env) == nil {
			t.Errorf("%s: o contrato aceitou", b.why)
		}
	}
}

func TestDeadLetterMatchesContract(t *testing.T) {
	c, cat := loadContracts(t)
	// A key that PostgreSQL would refuse is left out: the consumer must get past the message.
	for key, want := range map[string]string{"PED-000101": `"key":"PED-000101"`, "a\x00b": `"key":null`, "\xff": `"key":null`} {
		r := &kgo.Record{Topic: OrdersTopic, Partition: 1, Offset: 7, Key: []byte(key), Value: []byte("\x00 not an event")}
		env, err := platform.NewDeadLetter(Source, "torre-yard", r, "SCHEMA_INVALID", "JSON inválido", time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if err := check(t, c, cat, platform.DeadLetterTopic, env); err != nil {
			t.Error(err)
		}
		if raw, _ := json.Marshal(env); !bytes.Contains(raw, []byte(want)) {
			t.Errorf("chave %q: %s", key, raw)
		}
	}
}
