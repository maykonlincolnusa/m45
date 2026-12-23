package telemetry

// Contract test: the events this service produces validate against contracts/events (the same
// JSON Schemas the consumers use). Runs in the image build (docker build --target test).

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"torre.example/services/internal/platform"
)

func contractsDir(t *testing.T) string {
	if d := os.Getenv("CONTRACTS_DIR"); d != "" {
		return d
	}
	return filepath.Join("..", "..", "..", "..", "contracts", "events")
}

type catalogEntry struct {
	Type, Topic, Schema, SubjectField string
}

func loadContracts(t *testing.T) (*jsonschema.Compiler, map[string]catalogEntry) {
	t.Helper()
	dir := contractsDir(t)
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
		id := doc.(map[string]any)["$id"].(string)
		if err := c.AddResource(id, doc); err != nil {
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

func validate(t *testing.T, c *jsonschema.Compiler, cat map[string]catalogEntry, env platform.Envelope) {
	t.Helper()
	const base = "https://torre.example/contracts/events/"
	entry, ok := cat[env.Type]
	if !ok {
		t.Fatalf("tipo %s fora do catálogo", env.Type)
	}
	if entry.Topic != Topic {
		t.Fatalf("tipo %s pertence ao tópico %s", env.Type, entry.Topic)
	}
	raw, _ := json.Marshal(env)
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	envSchema, err := c.Compile(base + "envelope.v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := envSchema.Validate(inst); err != nil {
		t.Fatalf("%s: envelope inválido: %v", env.Type, err)
	}
	dataSchema, err := c.Compile(base + entry.Schema)
	if err != nil {
		t.Fatal(err)
	}
	data := inst.(map[string]any)["data"]
	if err := dataSchema.Validate(data); err != nil {
		t.Fatalf("%s: data inválido: %v\n%s", env.Type, err, raw)
	}
	if got := data.(map[string]any)[entry.SubjectField]; got != env.Subject {
		t.Fatalf("%s: subject %q difere de data.%s %v", env.Type, env.Subject, entry.SubjectField, got)
	}
}

func TestProducedEventsMatchContracts(t *testing.T) {
	c, cat := loadContracts(t)
	now := time.Date(2026, 12, 23, 13, 5, 30, 120_000_000, time.UTC)
	exID := platform.NewUUID()
	c5, c9 := 5.12, 9.4
	sensorTime := now.Add(-time.Second)

	// Events built through the same code the engine uses.
	views := []SensorView{
		{SensorID: "cf01-s1", Status: "OK", Celsius: &c9, SensorTime: &sensorTime},
		{SensorID: "cf01-s2", Status: "NO_SIGNAL", LastSensorTime: &sensorTime, CalibrationExpired: true},
	}
	cases := []struct {
		typ, corr string
		data      any
	}{
		{TypeExcursionOpened, exID, ExcursionOpened{
			ExcursionID: exID, ZoneCode: "CF-01", Profile: eventProfile(demo),
			FirstOutOfRangeAt: ts(now.Add(-30 * time.Second)), OpenedAt: ts(now), PeakC: c9, SensorIDs: []string{"cf01-s1"},
		}},
		{TypeExcursionClosed, exID, ExcursionClosed{
			ExcursionID: exID, ZoneCode: "CF-01", OpenedAt: ts(now), BackInRangeSince: ts(now.Add(time.Minute)),
			ClosedAt: ts(now.Add(90 * time.Second)), PeakC: c9, DurationSeconds: 90,
		}},
		{TypeSensorStatus, platform.NewUUID(), SensorStatusChanged{
			SensorID: "cf01-s2", ZoneCode: "CF-01", Status: "NO_SIGNAL", PreviousStatus: "UNKNOWN",
			LastReadingAt: nil, ChangedAt: ts(now), CalibrationExpired: false,
		}},
		{TypeDivergence, platform.NewUUID(), DivergenceChanged{
			ZoneCode: "CF-01", State: "ACTIVE",
			Readings: []DivergenceReading{{SensorID: "cf01-s1", Celsius: c5}, {SensorID: "cf01-s2", Celsius: 7.62}},
			DeltaC:   2.5, LimitC: 1.5, ChangedAt: ts(now),
		}},
		{TypeZoneSnapshot, exID, ZoneSnapshot{
			ZoneCode: "CF-01", At: ts(now), Status: "EXCURSION", Sensors: snapshotSensors(views), OpenExcursionID: &exID,
		}},
		{TypeZoneSnapshot, platform.NewUUID(), ZoneSnapshot{
			ZoneCode: "SECA", At: ts(now), Status: "NO_SIGNAL", Sensors: snapshotSensors(views[1:]), OpenExcursionID: nil,
		}},
	}
	for _, tc := range cases {
		env, err := platform.NewEnvelope(tc.typ, Source, zoneOf(tc.data), tc.corr, now, tc.data)
		if err != nil {
			t.Fatal(err)
		}
		validate(t, c, cat, env)
	}
}

// A snapshot that showed a NO_SIGNAL sensor with a temperature must be refused by the contract.
func TestContractRefusesNoSignalWithTemperature(t *testing.T) {
	c, _ := loadContracts(t)
	s, err := c.Compile("https://torre.example/contracts/events/telemetry.events.v1.schema.json#/$defs/ZoneSnapshot")
	if err != nil {
		t.Fatal(err)
	}
	c5 := 5.0
	bad := ZoneSnapshot{ZoneCode: "CF-01", At: ts(time.Now()), Status: "NORMAL",
		Sensors: []SnapshotSensor{{SensorID: "cf01-s1", Status: "NO_SIGNAL", Celsius: &c5}}}
	raw, _ := json.Marshal(bad)
	inst, _ := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if s.Validate(inst) == nil {
		t.Fatal("o contrato aceitou NO_SIGNAL com temperatura")
	}
}

func zoneOf(data any) string {
	raw, _ := json.Marshal(data)
	var z struct{ ZoneCode string }
	_ = json.Unmarshal(raw, &z)
	return z.ZoneCode
}
