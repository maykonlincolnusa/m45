package platform

import (
	"encoding/base64"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

// DeadLetterTopic keeps the messages a consumer could not process, with the reason.
const DeadLetterTopic = "dlq.v1"

// NewDeadLetter wraps a record that will never be processed (contracts/events/dlq.v1.schema.json).
func NewDeadLetter(source, group string, r *kgo.Record, kind, reason string, now time.Time) (Envelope, error) {
	var key *string
	if k := Printable(r.Key, 256); r.Key != nil && k == string(r.Key) {
		key = &k // any other key cannot be stored as it is; the payload is kept whole anyway
	}
	if runes := []rune(reason); len(runes) > 500 {
		reason = string(runes[:500])
	}
	return NewEnvelope("torre.dlq.message.v1", source, r.Topic, NewUUID(), now, map[string]any{
		"originalTopic": r.Topic, "partition": r.Partition, "offset": r.Offset, "key": key,
		"consumerGroup": group, "attempts": 1, "firstFailedAt": Timestamp(now), "failedAt": Timestamp(now),
		"error":         map[string]string{"kind": kind, "message": reason},
		"payloadBase64": base64.StdEncoding.EncodeToString(r.Value),
	})
}
