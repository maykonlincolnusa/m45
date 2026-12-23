package audit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Every example of every topic in contracts/events/examples must become a valid entry, with who,
// what, when, origin and content filled in.
func TestContractExamplesBecomeEntries(t *testing.T) {
	files, err := filepath.Glob("../../../../contracts/events/examples/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("exemplos não encontrados: %v", err)
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var events []json.RawMessage
		if err := json.Unmarshal(raw, &events); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		topic := strings.TrimSuffix(filepath.Base(f), ".json")
		for i, ev := range events {
			e := FromMessage(topic, 0, int64(i), time.Now(), ev)
			if e.Type == TypeInvalidMessage {
				t.Errorf("%s[%d] recusado: %s", topic, i, e.Content)
				continue
			}
			if e.Actor.Kind == "" || e.Actor.ID == "" || e.Actor.Name == "" || e.Action == "" || e.OccurredAt.IsZero() ||
				e.Source == "" || e.Content == "" || e.CorrelationID == "" {
				t.Errorf("%s[%d] incompleto: %+v", topic, i, e)
			}
			if e.Type == TypeUserAction && (e.Outcome == "" || e.Actor.Kind != "user") {
				t.Errorf("%s[%d] ação de usuário sem resultado ou sem pessoa: %+v", topic, i, e)
			}
			canonical, _ := CanonicalizeJSON(ev)
			if e.Content != string(canonical) {
				t.Errorf("%s[%d] conteúdo fora da forma canônica", topic, i)
			}
		}
	}
}

func TestActorComesFromTheEventOrTheService(t *testing.T) {
	ev := func(source, data string) []byte {
		return []byte(`{"specversion":"1.0","id":"3e9c6d4b-1f50-4b82-8d43-777777777701","type":"torre.inventory.quarantine.decided.v1",` +
			`"source":"` + source + `","time":"2026-12-23T13:40:00.000Z","subject":"CF-01",` +
			`"correlationid":"7d9e2c1a-3b4f-4a6e-9c2d-1e5f8a7b6c01","datacontenttype":"application/json","data":` + data + `}`)
	}
	e := FromMessage("inventory.events.v1", 0, 1, time.Now(),
		ev("/torre/inventory", `{"decidedBy":{"kind":"user","id":"u-1","name":"qualidade.demo","roles":["quality"]}}`))
	if e.Actor != (Actor{Kind: "user", ID: "u-1", Name: "qualidade.demo"}) || e.Action != "inventory.quarantine.decided" {
		t.Errorf("pessoa da decisão: %+v %s", e.Actor, e.Action)
	}
	e = FromMessage("inventory.events.v1", 0, 2, time.Now(), ev("/torre/inventory", `{"zoneCode":"CF-01"}`))
	if e.Actor != (Actor{Kind: "system", ID: "/torre/inventory", Name: "inventory"}) {
		t.Errorf("sem campo de autor, o serviço é o autor: %+v", e.Actor)
	}
	e = FromMessage("inventory.events.v1", 0, 3, time.Now(), ev("/torre/inventory", `{"decidedBy":{"kind":"root","id":"","name":"x"}}`))
	if e.Actor.Kind != "system" {
		t.Errorf("autor inválido no evento não pode virar pessoa: %+v", e.Actor)
	}
}

func TestInvalidMessagesAreKeptOnceWithTheirOrigin(t *testing.T) {
	cases := map[string]string{
		"não é JSON":         `isto não é json`,
		"sem id":             `{"specversion":"1.0","type":"torre.x.y.v1","source":"/torre/bff","time":"2026-12-23T13:40:00.000Z","subject":"s","correlationid":"7d9e2c1a-3b4f-4a6e-9c2d-1e5f8a7b6c01","data":{}}`,
		"source estranho":    `{"specversion":"1.0","id":"3e9c6d4b-1f50-4b82-8d43-777777777701","type":"torre.x.y.v1","source":"/atacante","time":"2026-12-23T13:40:00.000Z","subject":"s","correlationid":"7d9e2c1a-3b4f-4a6e-9c2d-1e5f8a7b6c01","data":{}}`,
		"data não é objeto":  `{"specversion":"1.0","id":"3e9c6d4b-1f50-4b82-8d43-777777777701","type":"torre.x.y.v1","source":"/torre/bff","time":"2026-12-23T13:40:00.000Z","subject":"s","correlationid":"7d9e2c1a-3b4f-4a6e-9c2d-1e5f8a7b6c01","data":[1]}`,
		"chave repetida":     `{"id":"a","id":"b"}`,
		"bytes inválidos":    "\xff\xfe\x00{",
		"horário sem fuso":   `{"specversion":"1.0","id":"3e9c6d4b-1f50-4b82-8d43-777777777701","type":"torre.x.y.v1","source":"/torre/bff","time":"2026-12-23T13:40:00","subject":"s","correlationid":"7d9e2c1a-3b4f-4a6e-9c2d-1e5f8a7b6c01","data":{}}`,
		"ação sem resultado": `{"specversion":"1.0","id":"3e9c6d4b-1f50-4b82-8d43-777777777701","type":"torre.audit.user.action.v1","source":"/torre/bff","time":"2026-12-23T13:40:00.000Z","subject":"s","correlationid":"7d9e2c1a-3b4f-4a6e-9c2d-1e5f8a7b6c01","data":{"action":"x"}}`,
	}
	for name, raw := range cases {
		a := FromMessage("dlq.v1", 2, 77, time.Now(), []byte(raw))
		b := FromMessage("dlq.v1", 2, 77, time.Now(), []byte(raw))
		if a.Type != TypeInvalidMessage {
			t.Errorf("%s: aceito como evento", name)
			continue
		}
		if a.EventID != b.EventID || !uuidRe.MatchString(a.EventID) {
			t.Errorf("%s: id não determinístico ou fora do padrão: %s %s", name, a.EventID, b.EventID)
		}
		var detail map[string]any
		if err := json.Unmarshal([]byte(a.Content), &detail); err != nil || detail["topic"] != "dlq.v1" || detail["offset"] != float64(77) {
			t.Errorf("%s: origem ausente no conteúdo: %s", name, a.Content)
		}
	}
	other := FromMessage("dlq.v1", 2, 78, time.Now(), []byte(cases["não é JSON"]))
	if other.EventID == FromMessage("dlq.v1", 2, 77, time.Now(), []byte(cases["não é JSON"])).EventID {
		t.Error("mensagens diferentes com o mesmo id")
	}
	big := FromMessage("dlq.v1", 0, 1, time.Now(), []byte(strings.Repeat("a", 10000)))
	if len(big.Content) > maxRawKept+500 {
		t.Errorf("conteúdo de mensagem inválida não foi truncado: %d bytes", len(big.Content))
	}
}
