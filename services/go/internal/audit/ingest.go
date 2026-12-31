package audit

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// TypeUserAction is published by the BFF for every human action, allowed or denied.
	TypeUserAction = "torre.audit.user.action.v1"
	// TypeInvalidMessage marks a message that is not a valid event: it is kept in the trail anyway.
	TypeInvalidMessage = "torre.audit.invalid.message.v1"
	// Source of the entries the trail writes itself.
	Source = "/torre/audit"

	maxMessageBytes = 1 << 20
	maxRawKept      = 4096
)

var (
	uuidRe     = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	typeRe     = regexp.MustCompile(`^torre\.[a-z]+(\.[a-z]+)+\.v[0-9]+$`)
	timeRe     = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,9})?Z$`)
	versionRe  = regexp.MustCompile(`\.v[0-9]+$`)
	knownSrc   = map[string]bool{"/torre/telemetry": true, "/torre/inventory": true, "/torre/orders": true, "/torre/yard": true, "/torre/alerts": true, "/torre/audit": true, "/torre/bff": true}
	outcomes   = map[string]bool{"ALLOWED": true, "DENIED": true, "FAILED": true}
	actorKinds = map[string]bool{"user": true, "system": true}
	// Fields of the event data that say who acted, in the order they are looked up.
	actorFields = []string{"actor", "decidedBy", "changedBy", "reallocatedBy", "recordedBy"}
)

type envelope struct {
	SpecVersion   string          `json:"specversion"`
	ID            string          `json:"id"`
	Type          string          `json:"type"`
	Source        string          `json:"source"`
	Time          string          `json:"time"`
	Subject       string          `json:"subject"`
	CorrelationID string          `json:"correlationid"`
	Data          json.RawMessage `json:"data"`
}

// FromMessage builds the trail entry of one Kafka message, without sequence number and hashes.
// A message that is not a valid event is recorded too, as an invalid message: nothing that crossed
// the bus disappears from the trail.
func FromMessage(topic string, partition int32, offset int64, kafkaTime time.Time, value []byte) Entry {
	e, err := fromEnvelope(value)
	if err != nil {
		return invalidEntry(topic, partition, offset, kafkaTime, value, err)
	}
	e.Topic, e.Partition, e.Offset = topic, partition, offset
	return e
}

func fromEnvelope(value []byte) (Entry, error) {
	if len(value) > maxMessageBytes {
		return Entry{}, fmt.Errorf("mensagem com %d bytes, acima do limite de %d", len(value), maxMessageBytes)
	}
	canonical, err := CanonicalizeJSON(value)
	if err != nil {
		return Entry{}, err
	}
	var env envelope
	dec := json.NewDecoder(bytes.NewReader(value))
	if err := dec.Decode(&env); err != nil {
		return Entry{}, fmt.Errorf("envelope ilegível: %w", err)
	}
	switch {
	case env.SpecVersion != "1.0":
		return Entry{}, errors.New("specversion diferente de 1.0")
	case !uuidRe.MatchString(env.ID):
		return Entry{}, errors.New("id não é um UUID")
	case !typeRe.MatchString(env.Type):
		return Entry{}, errors.New("type fora do padrão torre.<área>.<nome>.v<n>")
	case !knownSrc[env.Source]:
		return Entry{}, errors.New("source desconhecido")
	case env.Subject == "" || utf8.RuneCountInString(env.Subject) > 128:
		return Entry{}, errors.New("subject vazio ou com mais de 128 caracteres")
	case !uuidRe.MatchString(env.CorrelationID):
		return Entry{}, errors.New("correlationid não é um UUID")
	}
	if !timeRe.MatchString(env.Time) {
		return Entry{}, errors.New("time fora do formato AAAA-MM-DDThh:mm:ss[.fração]Z")
	}
	at, err := time.Parse(time.RFC3339Nano, env.Time)
	if err != nil {
		return Entry{}, errors.New("time não é um instante válido")
	}
	var data map[string]json.RawMessage
	if err := json.Unmarshal(env.Data, &data); err != nil || data == nil {
		return Entry{}, errors.New("data não é um objeto")
	}
	e := Entry{
		EventID:       env.ID,
		Type:          env.Type,
		Source:        env.Source,
		Subject:       env.Subject,
		CorrelationID: env.CorrelationID,
		Actor:         actorOf(env.Source, data),
		Action:        versionRe.ReplaceAllString(strings.TrimPrefix(env.Type, "torre."), ""),
		OccurredAt:    at,
		Content:       string(canonical),
	}
	if env.Type == TypeUserAction {
		var ua struct {
			Action  string `json:"action"`
			Outcome string `json:"outcome"`
		}
		if err := json.Unmarshal(env.Data, &ua); err != nil || ua.Action == "" || len(ua.Action) > 64 || !outcomes[ua.Outcome] {
			return Entry{}, errors.New("ação de usuário sem action ou com outcome inválido")
		}
		e.Action, e.Outcome = ua.Action, ua.Outcome
	}
	return e, nil
}

// actorOf finds who acted in the event data; without an actor field the producing service is the actor.
func actorOf(source string, data map[string]json.RawMessage) Actor {
	for _, field := range actorFields {
		raw, ok := data[field]
		if !ok {
			continue
		}
		var a Actor
		if json.Unmarshal(raw, &a) == nil && actorKinds[a.Kind] && validText(a.ID, 64) && validText(a.Name, 128) {
			return a
		}
	}
	return Actor{Kind: "system", ID: source, Name: strings.TrimPrefix(source, "/torre/")}
}

func validText(s string, max int) bool {
	n := utf8.RuneCountInString(s)
	return n > 0 && n <= max
}

func invalidEntry(topic string, partition int32, offset int64, kafkaTime time.Time, value []byte, problem error) Entry {
	// Deterministic id: the same message read twice is recorded once.
	sum := sha256.Sum256([]byte("kafka:" + topic + ":" + strconv.Itoa(int(partition)) + ":" + strconv.FormatInt(offset, 10)))
	id := uuidV8(sum[:16])
	detail := map[string]any{
		"problem":   problem.Error(),
		"topic":     topic,
		"partition": partition,
		"offset":    offset,
		"bytes":     len(value),
	}
	kept := value
	if len(kept) > maxRawKept {
		kept = kept[:maxRawKept]
	}
	if utf8.Valid(kept) {
		detail["raw"] = string(kept)
	} else {
		detail["rawBase64"] = base64.StdEncoding.EncodeToString(kept)
	}
	content, err := Canonical(detail)
	if err != nil { // only strings and integers above: cannot fail
		content = []byte(`{}`)
	}
	at := kafkaTime
	if at.IsZero() {
		at = time.Now()
	}
	return Entry{
		EventID:       id,
		Topic:         topic,
		Partition:     partition,
		Offset:        offset,
		Type:          TypeInvalidMessage,
		Source:        Source,
		Subject:       topic,
		CorrelationID: id,
		Actor:         Actor{Kind: "system", ID: Source, Name: "audit"},
		Action:        "audit.invalid.message",
		OccurredAt:    at,
		Content:       string(content),
	}
}

// uuidV8 formats 16 bytes as a version 8 (custom) UUID, RFC 9562.
func uuidV8(b []byte) string {
	var u [16]byte
	copy(u[:], b)
	u[6] = (u[6] & 0x0f) | 0x80
	u[8] = (u[8] & 0x3f) | 0x80
	h := hex.EncodeToString(u[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}
