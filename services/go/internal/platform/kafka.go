package platform

import (
	"crypto/tls"
	"fmt"
	"strings"

	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/sasl/plain"
	"github.com/twmb/franz-go/pkg/sasl/scram"
)

// KafkaConfig comes from environment variables. SASL and TLS are optional locally and
// required on Azure Event Hubs (SASL PLAIN over TLS).
type KafkaConfig struct {
	Brokers       []string
	SASLMechanism string // "", PLAIN, SCRAM-SHA-256, SCRAM-SHA-512
	SASLUsername  string
	SASLPassword  string
	TLS           bool
}

func KafkaConfigFromEnv(e *Env) KafkaConfig {
	c := KafkaConfig{
		Brokers:       splitList(e.Required("KAFKA_BROKERS")),
		SASLMechanism: strings.ToUpper(e.Optional("KAFKA_SASL_MECHANISM", "")),
		SASLUsername:  e.Optional("KAFKA_SASL_USERNAME", ""),
		SASLPassword:  e.Optional("KAFKA_SASL_PASSWORD", ""),
		TLS:           e.Bool("KAFKA_TLS", false),
	}
	return c
}

// ProducerOptions: acks from all in-sync replicas, ordered per partition. Kafka transactions and
// idempotent writes are not used (Event Hubs compatibility); consumers deduplicate by event id.
func (c KafkaConfig) ProducerOptions(clientID string) ([]kgo.Opt, error) {
	opts, err := c.ClientOptions(clientID)
	if err != nil {
		return nil, err
	}
	return append(opts,
		kgo.RequiredAcks(kgo.AllISRAcks()),
		kgo.DisableIdempotentWrite(),
		kgo.MaxProduceRequestsInflightPerBroker(1),
		// No compression: Event Hubs Standard does not accept compressed Kafka batches, and franz-go
		// would use snappy by default.
		kgo.ProducerBatchCompression(kgo.NoCompression()),
		// Topics are created only by infra/redpanda/create-topics.sh (no auto creation).
	), nil
}

// ClientOptions: brokers, TLS and SASL, shared by producers and consumers.
func (c KafkaConfig) ClientOptions(clientID string) ([]kgo.Opt, error) {
	opts := []kgo.Opt{
		kgo.SeedBrokers(c.Brokers...),
		kgo.ClientID(clientID),
	}
	if c.TLS {
		opts = append(opts, kgo.DialTLSConfig(&tls.Config{MinVersion: tls.VersionTLS12}))
	}
	switch c.SASLMechanism {
	case "":
	case "PLAIN":
		opts = append(opts, kgo.SASL(plain.Auth{User: c.SASLUsername, Pass: c.SASLPassword}.AsMechanism()))
	case "SCRAM-SHA-256":
		opts = append(opts, kgo.SASL(scram.Auth{User: c.SASLUsername, Pass: c.SASLPassword}.AsSha256Mechanism()))
	case "SCRAM-SHA-512":
		opts = append(opts, kgo.SASL(scram.Auth{User: c.SASLUsername, Pass: c.SASLPassword}.AsSha512Mechanism()))
	default:
		return nil, fmt.Errorf("KAFKA_SASL_MECHANISM desconhecido: %s", c.SASLMechanism)
	}
	return opts, nil
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
