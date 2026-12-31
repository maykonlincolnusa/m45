package yard

import (
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"
)

const siteJSON = `{
  "site": {"timezone": "America/Sao_Paulo"},
  "owners": [{"id": "DEP-ALFA", "name": "Exemplo Alfa (fictício)"}],
  "docks": [
    {"code": "DOCA-02", "name": "Doca 2", "refrigerated": false, "readerId": "doca-02"},
    {"code": "DOCA-01", "name": "Doca 1", "refrigerated": true, "readerId": "doca-01"}
  ],
  "yard": {
    "gates": [{"id": "portaria-01"}],
    "vehicleTypes": [{"code": "CARRETA", "name": "Carreta", "capacityKg": 30000, "operationMinutes": 90}],
    "carriers": [{"code": "TRN-01", "name": "Transportadora Exemplo (fictícia)"}],
    "waitingRules": [
      {"validFrom": "2025-04-14", "freeMinutes": 300, "centsPerTonneHour": 241, "source": "regra de teste"},
      {"validFrom": "2026-04-14", "freeMinutes": 300, "centsPerTonneHour": 250, "source": "regra de teste"}
    ],
    "policy": {"warnBeforeMinutes": 60, "costHorizonMinutes": 60, "refusalCooldownMinutes": 30, "callOverdueMinutes": 20}
  }
}`

func testSite(t *testing.T) *Site {
	t.Helper()
	s, err := ParseSite([]byte(siteJSON), Clock{Speed: 1})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func testIngest(t *testing.T) *Ingest {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return &Ingest{Store: &Store{Site: testSite(t), Log: log, Now: time.Now}, Log: log}
}

var readNow = time.Date(2026, 12, 31, 15, 0, 0, 0, time.UTC)

const (
	gateTopic = "torre/v1/gates/portaria-01/passage"
	dockTopic = "torre/v1/docks/doca-01/presence"
	eventID   = `"eventId":"0b6f3a1e-8c2d-4e5f-9a10-111111111101"`
	arrivalOK = `{"vehicleCode":"CAM-104","vehicleType":"CARRETA","capacityKg":30000,"refrigerated":true,"operation":"LOAD","carrierCode":"TRN-01","ownerId":"DEP-ALFA","orderNumber":"PED-000101"}`
	gateIn    = `{"gateId":"portaria-01",` + eventID + `,"readAt":"2026-12-31T14:59:58.123456Z","direction":"IN","vehicleCode":"CAM-104","arrival":` + arrivalOK + `}`
	dockIn    = `{"readerId":"doca-01",` + eventID + `,"readAt":"2026-12-31T14:59:58Z","event":"DOCKED","vehicleCode":"CAM-104"}`
)

func TestReadersMessages(t *testing.T) {
	in := testIngest(t)
	gate, err := in.parse(gateTopic, []byte(gateIn), readNow)
	if err != nil || gate.kind != "IN" || gate.device != "portaria-01" || gate.arrival.OrderNumber != "PED-000101" {
		t.Fatalf("entrada: %+v, %v", gate, err)
	}
	if want := time.Date(2026, 12, 31, 14, 59, 58, 123_000_000, time.UTC); !gate.at.Equal(want) {
		t.Errorf("horário da entrada: %s", gate.at)
	}
	dock, err := in.parse(dockTopic, []byte(dockIn), readNow)
	if err != nil || dock.kind != Docked || dock.dock != "DOCA-01" || dock.vehicle != "CAM-104" {
		t.Fatalf("doca: %+v, %v", dock, err)
	}
	// A reader a few seconds ahead does not start a clock in the future.
	ahead := strings.Replace(dockIn, "14:59:58Z", "15:00:30Z", 1)
	if o, err := in.parse(dockTopic, []byte(ahead), readNow); err != nil || !o.at.Equal(readNow) {
		t.Errorf("leitor adiantado: %s, %v", o.at, err)
	}
}

func TestReadersMessagesRefused(t *testing.T) {
	in := testIngest(t)
	swap := func(base, old, new string) string {
		if !strings.Contains(base, old) {
			t.Fatalf("%q não está na mensagem de base", old)
		}
		return strings.Replace(base, old, new, 1)
	}
	cases := []struct{ name, topic, body, want string }{
		{"outra portaria no conteúdo", gateTopic, swap(gateIn, `"gateId":"portaria-01"`, `"gateId":"portaria-02"`), "difere do tópico"},
		{"portaria fora do cadastro", "torre/v1/gates/portaria-09/passage", swap(gateIn, "portaria-01", "portaria-09"), "portaria desconhecida"},
		{"leitor de outra doca", dockTopic, swap(dockIn, "doca-01", "doca-02"), "difere do tópico"},
		{"leitor fora do cadastro", "torre/v1/docks/doca-09/presence", swap(dockIn, "doca-01", "doca-09"), "leitor de doca desconhecido"},
		{"tópico de outro assunto", "torre/v1/sensors/cf01-s1/reading", dockIn, "tópico inválido"},
		{"tópico com partes trocadas", "torre/v1/gates/portaria-01/presence", gateIn, "tópico inválido"},
		{"placa no lugar do código", dockTopic, swap(dockIn, "CAM-104", "ABC1D23"), "código do veículo inválido"},
		{"placa na chegada", gateTopic, strings.ReplaceAll(gateIn, "CAM-104", "ABC1D23"), "placa não entra"},
		{"nome de motorista", gateTopic, swap(gateIn, `"direction"`, `"driver":"Fulano","direction"`), "campo desconhecido"},
		{"chegada de outro veículo", gateTopic, swap(gateIn, `"direction":"IN","vehicleCode":"CAM-104"`, `"direction":"IN","vehicleCode":"CAM-105"`), "mesmo veículo"},
		{"entrada sem dados", gateTopic, swap(gateIn, arrivalOK, "null"), "mesmo veículo"},
		{"saída com dados de entrada", gateTopic, swap(gateIn, `"IN"`, `"OUT"`), "saída com dados"},
		{"direção inventada", gateTopic, swap(gateIn, `"IN"`, `"SIDE"`), "direção inválida"},
		{"evento inventado", dockTopic, swap(dockIn, "DOCKED", "PARKED"), "evento inválido"},
		{"eventId fora do formato", dockTopic, swap(dockIn, "0b6f3a1e-8c2d", "x"), "eventId inválido"},
		{"sem fuso UTC", dockTopic, swap(dockIn, "14:59:58Z", "11:59:58-03:00"), "UTC"},
		{"horário no futuro", dockTopic, swap(dockIn, "14:59:58Z", "15:01:01Z"), "no futuro"},
		{"horário de anteontem", dockTopic, swap(dockIn, "12-31T14", "12-29T14"), "24 horas"},
		{"depositante fora do cadastro", gateTopic, swap(gateIn, "DEP-ALFA", "DEP-ZETA"), "depositante desconhecido"},
		{"transportadora fora do cadastro", gateTopic, swap(gateIn, "TRN-01", "TRN-99"), "transportadora desconhecida"},
		{"tipo fora do cadastro", gateTopic, swap(gateIn, "CARRETA", "NAVIO"), "tipo de veículo desconhecido"},
		{"capacidade absurda", gateTopic, swap(gateIn, "30000", "3000000"), "capacidade fora"},
		{"pedido em quem descarrega", gateTopic, swap(gateIn, "LOAD", "UNLOAD"), "só um veículo que vem carregar"},
		{"dois objetos", dockTopic, dockIn + dockIn, "depois do objeto"},
		{"não é JSON", dockTopic, "{", "JSON inválido"},
		{"não é UTF-8", dockTopic, "\xff\xfe", "UTF-8"},
		{"vazio", dockTopic, "", "JSON inválido"},
	}
	for _, c := range cases {
		_, err := in.parse(c.topic, []byte(c.body), readNow)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v (esperado %q)", c.name, err, c.want)
		}
	}
}

func TestSeedOfTheYardIsChecked(t *testing.T) {
	bad := []struct{ name, old, new string }{
		{"fuso inventado", "America/Sao_Paulo", "Lua/Cratera"},
		{"sem fuso", "America/Sao_Paulo", ""},
		{"leitor repetido", `"readerId": "doca-01"`, `"readerId": "doca-02"`},
		{"tempo livre zerado", `"freeMinutes": 300, "centsPerTonneHour": 250`, `"freeMinutes": 0, "centsPerTonneHour": 250`},
		{"data que não existe", "2026-04-14", "2026-02-30"},
		{"regra sem fonte", `"centsPerTonneHour": 250, "source": "regra de teste"`, `"centsPerTonneHour": 250, "source": ""`},
		{"política zerada", `"warnBeforeMinutes": 60`, `"warnBeforeMinutes": 0`},
		{"veículo sem capacidade", `"capacityKg": 30000`, `"capacityKg": 0`},
	}
	for _, c := range bad {
		if !strings.Contains(siteJSON, c.old) {
			t.Fatalf("%s: %q não está no cadastro de base", c.name, c.old)
		}
		if _, err := ParseSite([]byte(strings.Replace(siteJSON, c.old, c.new, 1)), Clock{Speed: 1}); err == nil {
			t.Errorf("%s: aceito", c.name)
		}
	}
	if got := testSite(t).Docks[0].Code; got != "DOCA-01" {
		t.Errorf("docas fora de ordem: %s primeiro", got)
	}
}

func TestBoardsFitTheBrokerLimit(t *testing.T) {
	now := readNow
	visits := make([]Visit, 0, 502)
	add := func(code, status, dock string) {
		v := Visit{ID: code, VehicleCode: code, Status: status, DockCode: dock, ArrivedAt: now, ExpectedMinutes: 90, ClockSpeed: 1}
		if status == Docked {
			v.DockedAt = &now
		}
		visits = append(visits, v)
	}
	add("CAM-900001", Docked, "DOCA-01")
	add("CAM-900002", Called, "DOCA-02")
	for i := range 500 {
		status := Waiting
		if i%2 == 0 {
			status = Released
		}
		add("CAM-"+strings.Repeat("9", 3)+string(rune('0'+i/100))+string(rune('0'+i/10%10))+string(rune('0'+i%10)), status, "")
	}
	got := boards(testSite(t).Docks, visits)
	if len(got) != 3 {
		t.Fatalf("%d painéis", len(got))
	}
	for _, b := range got {
		payload, err := json.Marshal(b.set(ts(now)))
		if err != nil {
			t.Fatal(err)
		}
		// infra/mosquitto/mosquitto.conf: message_size_limit 4096
		if len(payload) > 4096 {
			t.Errorf("%s: %d bytes", b.topic, len(payload))
		}
		var m map[string]any
		if err := json.Unmarshal(payload, &m); err != nil {
			t.Fatal(err)
		}
		switch b.topic {
		case BoardTopic + "DOCA-01":
			if m["vehicleCode"] != "CAM-900001" || m["status"] != Docked || m["expectedEndAt"] != ts(now.Add(90*time.Minute)) {
				t.Errorf("doca 1: %s", payload)
			}
		case BoardTopic + "DOCA-02":
			if m["vehicleCode"] != "CAM-900002" || m["status"] != Called || m["expectedEndAt"] != nil {
				t.Errorf("doca 2: %s", payload)
			}
		case BoardTopic + "GATE":
			if len(m["inYard"].([]any)) != boardInYard || len(m["released"].([]any)) != boardOut {
				t.Errorf("portaria: %d e %d", len(m["inYard"].([]any)), len(m["released"].([]any)))
			}
		}
	}
	for _, b := range boards(testSite(t).Docks, nil) {
		payload, _ := json.Marshal(b.set(ts(now)))
		if strings.HasSuffix(b.topic, "GATE") {
			if !strings.Contains(string(payload), `"inYard":[],"released":[]`) {
				t.Errorf("pátio vazio: %s", payload)
			}
		} else if !strings.Contains(string(payload), `"vehicleCode":null`) {
			t.Errorf("doca vazia: %s", payload)
		}
	}
}

func TestOrderChangesFromTheOrdersService(t *testing.T) {
	event := func(typ, number, to, at string) []byte {
		return []byte(`{"specversion":"1.0","type":"` + typ + `","data":{"orderNumber":"` + number + `","to":"` + to + `","changedAt":"` + at + `"}}`)
	}
	c, err := parseOrder(event(typeOrderStatus, "PED-000101", "BLOCKED", "2026-12-31T15:00:00.000Z"))
	if err != nil || c == nil || c.number != "PED-000101" || c.status != "BLOCKED" {
		t.Fatalf("%+v, %v", c, err)
	}
	if c, err := parseOrder(event("torre.orders.order.reallocated.v1", "PED-000101", "", "")); c != nil || err != nil {
		t.Errorf("evento de outro tipo: %+v, %v", c, err)
	}
	for name, raw := range map[string][]byte{
		"não é JSON":      []byte("x"),
		"não é evento":    []byte(`{}`),
		"pedido inválido": event(typeOrderStatus, "'; DROP TABLE visits", "BLOCKED", "2026-12-31T15:00:00Z"),
		"sem horário":     event(typeOrderStatus, "PED-000101", "BLOCKED", ""),
		"sem situação":    event(typeOrderStatus, "PED-000101", "", "2026-12-31T15:00:00Z"),
	} {
		if c, err := parseOrder(raw); err == nil {
			t.Errorf("%s: aceito como %+v", name, c)
		}
	}
}
