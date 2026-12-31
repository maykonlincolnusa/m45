package alerts

import (
	"encoding/json"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"torre.example/services/internal/contracttest"
	"torre.example/services/internal/platform"
)

var noon = time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)

func at(minutes float64) *time.Time {
	t := noon.Add(time.Duration(minutes * float64(time.Minute)))
	return &t
}

// Every rule is applied to the published examples of the event it reads: a renamed field breaks here.
func TestRulesReadTheContractExamples(t *testing.T) {
	read := map[string]bool{}
	for _, topic := range Topics {
		for _, raw := range contracttest.Examples(t, topic) {
			e, err := platform.ParseEvent(topic, raw)
			if err != nil {
				t.Fatalf("%s: %v", topic, err)
			}
			rule, ok := Rules[e.Type]
			if !ok {
				continue
			}
			r, err := rule(e)
			if err != nil {
				t.Fatalf("%s: %v", e.Type, err)
			}
			read[e.Type] = true
			if len(r.Signals)+len(r.Stages) == 0 && e.Type != "torre.yard.visit.status.changed.v1" {
				t.Errorf("%s: a regra não disse nada", e.Type)
			}
			for _, s := range r.Signals {
				kind, known := Kinds[s.Kind]
				if !known || kind.Domain == "" || s.Subject == "" || s.At.IsZero() {
					t.Errorf("%s: sinal incompleto: %+v", e.Type, s)
				}
				if _, ok := rank[s.Severity]; !s.Over && (!ok || s.Label == "" || s.CorrelationID == "") {
					t.Errorf("%s: sinal aberto sem gravidade, nome ou correlação: %+v", e.Type, s)
				}
				for _, k := range s.Keys {
					if name, value, ok := strings.Cut(k, ":"); !ok || name == "" || value == "" {
						t.Errorf("%s: chave vazia %q", e.Type, k)
					}
				}
			}
		}
	}
	for typ := range Rules {
		if !read[typ] {
			t.Errorf("%s: nenhum exemplo publicado exercita a regra", typ)
		}
	}
}

func event(t *testing.T, typ string, data map[string]any) platform.Event {
	t.Helper()
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	return platform.Event{ID: platform.NewUUID(), Type: typ, Subject: "x", CorrelationID: platform.NewUUID(), Time: noon, Data: raw}
}

func TestATruckAtTheDockIsOnlySafeBeforeTheLimit(t *testing.T) {
	step := func(from any, to string) Reading {
		r, err := truckStep(event(t, "torre.yard.visit.status.changed.v1", map[string]any{
			"visitId": "v1", "vehicleCode": "CAM-101", "vehicleType": "VUC", "operation": "LOAD", "orderNumber": "PED-000101",
			"from": from, "to": to, "at": "2026-12-31T12:00:00.000Z", "wait": map[string]any{"clockSpeed": 180}}))
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := step(nil, "WAITING"); len(r.Signals)+len(r.Stages) != 0 {
		t.Errorf("a chegada não é ocorrência: %+v", r)
	}
	docked := step("CALLED", "DOCKED")
	if len(docked.Signals) != 1 || !docked.Signals[0].Over || docked.Signals[0].OnlyUpTo != Attention {
		t.Errorf("encostar só encerra o aviso, não o limite passado: %+v", docked.Signals)
	}
	if len(docked.Stages) != 2 || docked.Stages[0].Begin || docked.Stages[0].Aborted || !docked.Stages[1].Begin {
		t.Errorf("encostar termina o caminho até a doca e começa a operação: %+v", docked.Stages)
	}
	if r := step("DOCKED", "RELEASED"); !r.Signals[0].Over || r.Signals[0].OnlyUpTo != "" {
		t.Errorf("a liberação encerra qualquer espera: %+v", r.Signals)
	}
	if r := step("CALLED", "WAITING"); len(r.Stages) != 1 || !r.Stages[0].Aborted {
		t.Errorf("uma chamada desfeita não é amostra: %+v", r.Stages)
	}
}

func TestShipmentsOfAZoneAreOneWarning(t *testing.T) {
	subject := func(order, lot string) string {
		r, err := shipmentFlagged(event(t, "torre.inventory.shipment.flagged.v1", map[string]any{
			"orderId": order, "lotNumber": lot, "zoneCode": "CF-01", "quantity": 2, "shippedAt": "2026-12-31T12:00:00.000Z"}))
		if err != nil {
			t.Fatal(err)
		}
		return r.Signals[0].Subject
	}
	if a, b := subject("o1", "L-1"), subject("o2", "L-2"); a != b || a != "CF-01" {
		t.Errorf("cem saídas não podem virar cem linhas na fila: %q e %q", a, b)
	}
}

func TestTheZoneItselfEndsAWarningWhoseEndWasLost(t *testing.T) {
	const mine, other = "7d9e2c1a-3b4f-4a6e-9c2d-1e5f8a7b6c01", "7d9e2c1a-3b4f-4a6e-9c2d-1e5f8a7b6c02"
	ends := func(openID any, minutes float64) bool {
		r, err := zoneSnapshot(event(t, zoneSnapshotType, map[string]any{
			"zoneCode": "CF-01", "at": platform.Timestamp(*at(minutes)), "status": "NORMAL", "openExcursionId": openID,
			"sensors": []map[string]any{{"sensorId": "cf01-s1", "status": "OK"}, {"sensorId": "cf01-s2", "status": "NO_SIGNAL"}}}))
		if err != nil {
			t.Fatal(err)
		}
		if len(r.Signals) != 2 || r.Signals[1].Subject != "cf01-s1" {
			t.Fatalf("só o sensor com sinal encerra o próprio aviso: %+v", r.Signals)
		}
		return r.Signals[0].When(&Occurrence{OpenedAt: noon, Facts: map[string]any{"excursionId": mine}})
	}
	for _, c := range []struct {
		name string
		open any
		at   float64
		want bool
	}{
		{"nenhuma excursão aberta", nil, 1, true}, {"a mesma ainda aberta", mine, 1, false},
		{"outra aberta", other, 1, true}, {"retrato anterior à excursão", nil, -1, false},
	} {
		if got := ends(c.open, c.at); got != c.want {
			t.Errorf("%s: encerra = %v, esperado %v", c.name, got, c.want)
		}
	}
}

func TestLossCountsOnlyTheTimeAfterTheDeadline(t *testing.T) {
	horizon := 2 * time.Hour
	for _, c := range []struct {
		name string
		o    Occurrence
		want int64
	}{
		{"já passou do limite", Occurrence{CentsPerHour: 7500, DueAt: at(-10), ClockSpeed: 1}, 15000},
		{"sem prazo: já está custando", Occurrence{CentsPerHour: 7500, ClockSpeed: 1}, 15000},
		{"faltam 90 minutos", Occurrence{CentsPerHour: 7500, DueAt: at(90), ClockSpeed: 1}, 3750},
		{"depois do horizonte", Occurrence{CentsPerHour: 7500, DueAt: at(121), ClockSpeed: 1}, 0},
		{"relógio de 180x: meio minuto são 90 minutos", Occurrence{CentsPerHour: 7500, DueAt: at(0.5), ClockSpeed: 180}, 3750},
		{"custo desconhecido não é inventado", Occurrence{DueAt: at(-10)}, 0},
	} {
		if got := c.o.Loss(noon, horizon); got != c.want {
			t.Errorf("%s: %d centavos, esperado %d", c.name, got, c.want)
		}
	}
}

func TestWhatToSolveFirst(t *testing.T) {
	list := []Occurrence{
		{Label: "aviso", Severity: Notice, Status: Open, OpenedAt: noon.Add(-time.Hour)},
		{Label: "atenção cara", Severity: Attention, Status: Open, CentsPerHour: 90000, OpenedAt: noon},
		{Label: "crítica assumida", Severity: Critical, Status: Acknowledged, CentsPerHour: 99999, OpenedAt: noon},
		{Label: "crítica sem custo", Severity: Critical, Status: Open, OpenedAt: noon},
		{Label: "crítica com prazo", Severity: Critical, Status: Open, DueAt: at(300), OpenedAt: noon},
		{Label: "crítica barata", Severity: Critical, Status: Open, CentsPerHour: 1000, OpenedAt: noon},
		{Label: "crítica cara", Severity: Critical, Status: Open, CentsPerHour: 9500, OpenedAt: noon},
		{Label: "crítica sem custo e mais antiga", Severity: Critical, Status: Open, OpenedAt: noon.Add(-time.Minute)},
	}
	want := []string{"crítica cara", "crítica barata", "crítica com prazo", "crítica sem custo e mais antiga", "crítica sem custo",
		"crítica assumida", "atenção cara", "aviso"}
	Sort(list, noon, 2*time.Hour)
	var got []string
	for _, o := range list {
		got = append(got, o.Label)
	}
	if !slices.Equal(got, want) {
		t.Errorf("ordem:\n  %s\nesperada:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func TestRelatedOccurrencesShareSomething(t *testing.T) {
	list := []Occurrence{
		{Keys: []string{"visit:1", "vehicle:CAM-101", "order:PED-000101"}},
		{Keys: []string{"order:PED-000101", "hold:h1"}},
		{Keys: []string{"hold:h1", "lot:L1", "zone:CF-01"}},
		{Keys: []string{"zone:CF-02"}},
		{},
	}
	got := Links(list)
	want := []Link{{0, 1, "order:PED-000101"}, {1, 2, "hold:h1"}}
	if !slices.Equal(got, want) {
		t.Errorf("ligações: %+v", got)
	}
	// A key shared by a thousand occurrences must not make a million links.
	many := make([]Occurrence, 1000)
	for i := range many {
		many[i].Keys = []string{"zone:CF-01"}
	}
	if n := len(Links(many)); n != 999 {
		t.Errorf("%d ligações para 1000 ocorrências da mesma zona", n)
	}
}

func TestUsualIgnoresAbsurdValuesAndFewSamples(t *testing.T) {
	if _, _, ok := Usual([]float64{40, 41, 42}, 8, 3); ok {
		t.Error("três amostras não dizem o que é normal")
	}
	ordinary := []float64{42, 45, 47, 44, 46, 43, 45, 48}
	median, limit, ok := Usual(ordinary, 8, 3)
	if !ok || median != 45 || limit < 45*1.4 || limit > 45*1.6 {
		t.Errorf("mediana %.1f, limite %.1f", median, limit)
	}
	// Two forgotten operations of ten hours: the mean would go to 153 minutes and hide the next problem.
	withAbsurd := append(slices.Clone(ordinary), 600, 640)
	m2, l2, _ := Usual(withAbsurd, 8, 3)
	if math.Abs(m2-median) > 1 || l2 > 80 {
		t.Errorf("valores absurdos mudaram o normal: mediana %.1f, limite %.1f", m2, l2)
	}
	if _, l, _ := Usual([]float64{0, 0, 0}, 3, 3); l < 1 {
		t.Errorf("etapas instantâneas precisam de folga, limite %.2f", l)
	}
	if !slices.Equal(ordinary, []float64{42, 45, 47, 44, 46, 43, 45, 48}) {
		t.Error("a conta mudou a lista recebida")
	}
}

func TestTargetsComeOnlyFromConfiguration(t *testing.T) {
	got, err := ParseTargets("yard=http://yard:8080, orders=http://orders:8080/ ,")
	if err != nil || len(got) != 2 || got[1] != (Target{"orders", "http://orders:8080/health/ready"}) {
		t.Errorf("%+v %v", got, err)
	}
	for _, bad := range []string{"yard", "yard=ftp://yard", "yard=http://", "Yard=http://yard", "a b=http://x", "yard=http://user:pw@yard", "yard=http://a,yard=http://b"} {
		if _, err := ParseTargets(bad); err == nil {
			t.Errorf("aceitou %q", bad)
		} else if strings.Contains(err.Error(), "pw") {
			t.Errorf("o erro repete a senha: %v", err)
		}
	}
}

func TestOnlyShortNamesComeFromAnotherService(t *testing.T) {
	got := down([]byte(`{"status":"DOWN","checks":{"kafka":"DOWN","database":"UP","<script>":"DOWN","mqtt":"DOWN","` + strings.Repeat("a", 60) + `":"DOWN"}}`))
	if !slices.Equal(got, []string{"kafka", "mqtt"}) {
		t.Errorf("%q", got)
	}
	if down([]byte("não é json")) != nil {
		t.Error("resposta ilegível não diz nada")
	}
}

func TestPolicyOfTheSite(t *testing.T) {
	path := filepath.Join("..", "..", "..", "..", "seed", "warehouse.json")
	real, err := LoadPolicy(path, "padrao")
	if err != nil {
		t.Skip("o seed não está nesta imagem de teste:", err)
	}
	demo, err := LoadPolicy(path, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if real.Acknowledge[Critical] <= demo.Acknowledge[Critical] || real.Acknowledge[Critical] >= real.Acknowledge[Attention] {
		t.Errorf("prazos: real %v, demonstração %v", real.Acknowledge, demo.Acknowledge)
	}
	if _, ok := real.Acknowledge[Notice]; ok {
		t.Error("um aviso não tem prazo para ser assumido")
	}
	if _, err := LoadPolicy(path, "outro"); err == nil {
		t.Error("aceitou um perfil que não existe")
	}
}

func TestProducedEventsMatchTheContract(t *testing.T) {
	c := contracttest.Load(t)
	id := platform.NewUUID()
	person := platform.Actor{Kind: "user", ID: platform.NewUUID(), Name: "operador.demo", Roles: []string{"operator"}}
	make := func(change, status, as string, by platform.Actor, note string) Changed {
		return Changed{
			OccurrenceID: id, OccurrenceCode: "OC-000001", Kind: "TRUCK_WAIT", Domain: Yard, Label: "CAM-101", Change: change, Severity: Critical,
			Status: status, ClosedAs: platform.Opt(as), Profile: "operator", OpenedAt: platform.Timestamp(noon), DueAt: platform.TimestampPtr(at(5)),
			CentsPerHour: 7500, ClockSpeed: 180, At: platform.Timestamp(noon), ChangedBy: by, Justification: platform.Opt(note),
		}
	}
	check := func(data Changed) error {
		env, err := platform.NewEnvelope(TypeChanged, Source, id, platform.NewUUID(), noon, data)
		if err != nil {
			t.Fatal(err)
		}
		return c.Check(t, Topic, env)
	}
	const why = "Leitor em manutenção, caminhão já saiu."
	for i, good := range []Changed{
		make(changeOpened, Open, "", system, ""), make(changeRaised, Open, "", system, ""), make(changeAck, Acknowledged, "", person, ""),
		make(changeEscalated, Open, "", system, ""), make(changeClosed, Closed, Resolved, system, ""), make(changeClosed, Closed, Dismissed, person, why),
	} {
		if err := check(good); err != nil {
			t.Errorf("evento %d: %v", i, err)
		}
	}
	for name, bad := range map[string]Changed{
		"a central assumiu por uma pessoa": make(changeAck, Acknowledged, "", system, ""),
		"descarte sem motivo":              make(changeClosed, Closed, Dismissed, person, ""),
		"descarte feito pela central":      make(changeClosed, Closed, Dismissed, system, why),
		"terminou sem dizer como":          make(changeClosed, Closed, "", system, ""),
		"aberta e terminada":               make(changeOpened, Closed, Resolved, system, ""),
		"aberta em nome de uma pessoa":     make(changeOpened, Open, "", person, ""),
	} {
		if check(bad) == nil {
			t.Errorf("%s: o contrato aceitou", name)
		}
	}
}
