package audit

import (
	"fmt"
	"testing"
	"time"
)

// chain builds n consistent records, as Store.Append would.
func chain(t *testing.T, n int) []Entry {
	t.Helper()
	prev := Genesis
	at := time.Date(2026, 12, 23, 13, 0, 0, 0, time.UTC)
	out := make([]Entry, n)
	for i := range out {
		e := Entry{
			Seq: int64(i + 1), EventID: fmt.Sprintf("00000000-0000-4000-8000-%012d", i+1), Topic: "inventory.events.v1",
			Partition: 1, Offset: int64(i), Type: "torre.inventory.quarantine.applied.v1", Source: "/torre/inventory",
			Subject: "CF-01", CorrelationID: "7d9e2c1a-3b4f-4a6e-9c2d-1e5f8a7b6c01",
			Actor:  Actor{Kind: "system", ID: "/torre/inventory", Name: "inventory"},
			Action: "inventory.quarantine.applied", OccurredAt: at.Add(time.Duration(i) * time.Second),
			RecordedAt: at.Add(time.Duration(i)*time.Second + 50*time.Millisecond),
			Content:    fmt.Sprintf(`{"data":{"lot":"L-%d","quantity":%d},"id":"x"}`, i, 10*i), PrevHash: prev,
		}
		h, err := e.ComputeHash()
		if err != nil {
			t.Fatal(err)
		}
		e.Hash, prev = h, h
		out[i] = e
	}
	return out
}

func walk(t *testing.T, entries []Entry) (*Problem, int64) {
	t.Helper()
	w := NewWalker()
	for i := range entries {
		p, err := w.Step(&entries[i])
		if err != nil {
			t.Fatal(err)
		}
		if p != nil {
			return p, w.Checked()
		}
	}
	return nil, w.Checked()
}

func TestIntactChainVerifies(t *testing.T) {
	entries := chain(t, 50)
	if p, checked := walk(t, entries); p != nil || checked != 50 {
		t.Fatalf("cadeia íntegra recusada: %+v (%d conferidos)", p, checked)
	}
}

func TestEveryKindOfTamperingIsFoundAtTheExactRecord(t *testing.T) {
	cases := []struct {
		name     string
		tamper   func([]Entry) []Entry
		wantSeq  int64
		wantKind string
	}{
		{"conteúdo alterado", func(c []Entry) []Entry {
			c[19].Content = `{"data":{"lot":"L-19","quantity":0},"id":"x"}`
			return c
		}, 20, ProblemAltered},
		{"quem fez alterado", func(c []Entry) []Entry { c[9].Actor.Name = "outra.pessoa"; return c }, 10, ProblemAltered},
		{"horário alterado", func(c []Entry) []Entry { c[29].OccurredAt = c[29].OccurredAt.Add(-time.Hour); return c }, 30, ProblemAltered},
		{"hash trocado sem mexer no conteúdo", func(c []Entry) []Entry { c[4].Hash = Genesis; return c }, 5, ProblemAltered},
		{"conteúdo alterado e hash recalculado", func(c []Entry) []Entry {
			c[24].Content = `{"data":{"lot":"L-24","quantity":999},"id":"x"}`
			c[24].Hash, _ = c[24].ComputeHash()
			return c
		}, 25, ProblemHashRewritten},
		{"registro apagado no meio", func(c []Entry) []Entry { return append(c[:14:14], c[15:]...) }, 15, ProblemMissing},
		{"primeiro registro apagado", func(c []Entry) []Entry { return c[1:] }, 1, ProblemMissing},
		{"dois registros trocados de lugar", func(c []Entry) []Entry {
			c[39].Seq, c[40].Seq = c[40].Seq, c[39].Seq
			c[39], c[40] = c[40], c[39]
			return c
		}, 40, ProblemAltered},
		{"primeiro registro sem origem", func(c []Entry) []Entry {
			c[0].PrevHash = "1" + Genesis[1:]
			c[0].Hash, _ = c[0].ComputeHash()
			return c
		}, 1, ProblemBrokenLink},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, checked := walk(t, tc.tamper(chain(t, 50)))
			if p == nil {
				t.Fatal("adulteração não detectada")
			}
			if p.Seq != tc.wantSeq || p.Kind != tc.wantKind {
				t.Fatalf("apontou %d (%s), esperado %d (%s): %s", p.Seq, p.Kind, tc.wantSeq, tc.wantKind, p.Detail)
			}
			if p.Kind != ProblemHashRewritten && checked != tc.wantSeq-1 {
				t.Errorf("%d conferidos antes do problema, esperado %d", checked, tc.wantSeq-1)
			}
		})
	}
}

func TestHashCoversEveryColumn(t *testing.T) {
	base := chain(t, 1)[0]
	mutations := map[string]func(*Entry){
		"seq": func(e *Entry) { e.Seq++ }, "eventId": func(e *Entry) { e.EventID = "x" },
		"topic": func(e *Entry) { e.Topic = "x" }, "partition": func(e *Entry) { e.Partition++ },
		"offset": func(e *Entry) { e.Offset++ }, "type": func(e *Entry) { e.Type = "x" },
		"source": func(e *Entry) { e.Source = "x" }, "subject": func(e *Entry) { e.Subject = "x" },
		"correlationId": func(e *Entry) { e.CorrelationID = "x" }, "actor.kind": func(e *Entry) { e.Actor.Kind = "user" },
		"actor.id": func(e *Entry) { e.Actor.ID = "x" }, "actor.name": func(e *Entry) { e.Actor.Name = "x" },
		"action": func(e *Entry) { e.Action = "x" }, "outcome": func(e *Entry) { e.Outcome = "DENIED" },
		"occurredAt": func(e *Entry) { e.OccurredAt = e.OccurredAt.Add(time.Millisecond) },
		"recordedAt": func(e *Entry) { e.RecordedAt = e.RecordedAt.Add(time.Millisecond) },
		"content":    func(e *Entry) { e.Content += " " }, "prevHash": func(e *Entry) { e.PrevHash = "1" + Genesis[1:] },
	}
	for name, mutate := range mutations {
		e := base
		mutate(&e)
		if h, _ := e.ComputeHash(); h == base.Hash {
			t.Errorf("mudar %s não muda o hash", name)
		}
	}
}
