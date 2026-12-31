// Package contracttest checks, in the tests of the Go services, that what they produce validates against
// contracts/events: the same JSON Schemas the consumers use. Only tests import it.
package contracttest

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"torre.example/services/internal/platform"
)

const base = "https://torre.example/contracts/events/"

// Dir is where the contracts are in the repository, seen from a package of internal/.
func Dir() string {
	if d := os.Getenv("CONTRACTS_DIR"); d != "" {
		return d
	}
	return filepath.Join("..", "..", "..", "..", "contracts", "events")
}

type entry struct {
	Type, Topic, Schema, SubjectField string
}

// Contracts are the schemas and the catalogue of event types.
type Contracts struct {
	compiler *jsonschema.Compiler
	types    map[string]entry
}

// Load reads every schema and the catalogue.
func Load(t *testing.T) *Contracts {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(Dir(), "*.schema.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("contratos não encontrados em %s", Dir())
	}
	c := &Contracts{compiler: jsonschema.NewCompiler(), types: map[string]entry{}}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if err := c.compiler.AddResource(doc.(map[string]any)["$id"].(string), doc); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(filepath.Join(Dir(), "catalog.v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cat struct{ Types []entry }
	if err := json.Unmarshal(raw, &cat); err != nil {
		t.Fatal(err)
	}
	for _, e := range cat.Types {
		c.types[e.Type] = e
	}
	return c
}

// Check returns the reason an event breaks its contract, or nil.
func (c *Contracts) Check(t *testing.T, topic string, env platform.Envelope) error {
	t.Helper()
	e, ok := c.types[env.Type]
	if !ok || e.Topic != topic {
		t.Fatalf("tipo %s fora do catálogo de %s", env.Type, topic)
	}
	raw, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	whole, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.schema(t, "envelope.v1.schema.json").Validate(whole); err != nil {
		return err
	}
	data := whole.(map[string]any)["data"].(map[string]any)
	if err := c.schema(t, e.Schema).Validate(data); err != nil {
		return err
	}
	if data[e.SubjectField] != env.Subject {
		t.Fatalf("%s: subject %q difere de data.%s", env.Type, env.Subject, e.SubjectField)
	}
	return nil
}

// Types are the event types the catalogue gives to a topic.
func (c *Contracts) Types(topic string) []string {
	var out []string
	for name, e := range c.types {
		if e.Topic == topic {
			out = append(out, name)
		}
	}
	return out
}

func (c *Contracts) schema(t *testing.T, ref string) *jsonschema.Schema {
	t.Helper()
	s, err := c.compiler.Compile(base + ref)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Examples are the published examples of a topic, as the messages a consumer reads.
func Examples(t *testing.T, topic string) [][]byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(Dir(), "examples", topic+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var list []json.RawMessage
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	out := make([][]byte, len(list))
	for i, m := range list {
		out[i] = m
	}
	return out
}
