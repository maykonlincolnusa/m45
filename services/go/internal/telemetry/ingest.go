package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	SubscribeTopic = "torre/v1/sensors/+/reading"
	maxFutureSkew  = 60 * time.Second
	maxAge         = 24 * time.Hour
)

// errRejected marks a message that is invalid and will never become valid: it is recorded and dropped.
type errRejected struct{ reason string }

func (e errRejected) Error() string { return e.reason }

// Ingest stores sensor readings. Duplicates (same sensor and sensor time) are stored once; late
// and out-of-order readings are stored with both the sensor time and the arrival time.
type Ingest struct {
	Pool *pgxpool.Pool
	Reg  *Registry
	Log  *slog.Logger
	Now  func() time.Time

	Received, Stored, Duplicates, OutOfOrder, Rejected atomic.Int64

	mu       sync.Mutex
	lastTime map[string]time.Time
}

type readingPayload struct {
	SensorID   *string  `json:"sensorId"`
	SensorTime *string  `json:"sensorTime"`
	Celsius    *float64 `json:"celsius"`
	Seq        *int64   `json:"seq"`
}

// Parse validates one MQTT message. It never trusts the payload: the sensor in the payload must be
// the one in the topic (which the broker ACL ties to the authenticated user).
func (in *Ingest) Parse(topic string, body []byte, now time.Time) (Reading, int64, error) {
	parts := strings.Split(topic, "/")
	if len(parts) != 5 || parts[0] != "torre" || parts[1] != "v1" || parts[2] != "sensors" || parts[4] != "reading" {
		return Reading{}, 0, errRejected{"tópico inválido"}
	}
	topicSensor := parts[3]
	if !utf8.Valid(body) {
		return Reading{}, 0, errRejected{"conteúdo não é UTF-8"}
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	var p readingPayload
	if err := dec.Decode(&p); err != nil {
		return Reading{}, 0, errRejected{"JSON inválido: " + err.Error()}
	}
	if dec.More() {
		return Reading{}, 0, errRejected{"mais de um objeto JSON"}
	}
	if p.SensorID == nil || p.SensorTime == nil || p.Celsius == nil || p.Seq == nil {
		return Reading{}, 0, errRejected{"campos obrigatórios: sensorId, sensorTime, celsius, seq"}
	}
	if *p.SensorID != topicSensor {
		return Reading{}, 0, errRejected{fmt.Sprintf("sensorId %q difere do tópico %q", *p.SensorID, topicSensor)}
	}
	if _, ok := in.Reg.SensorZone[topicSensor]; !ok {
		return Reading{}, 0, errRejected{"sensor desconhecido"}
	}
	c := *p.Celsius
	if math.IsNaN(c) || c < -60 || c > 90 {
		return Reading{}, 0, errRejected{"celsius fora de -60 a 90"}
	}
	if *p.Seq < 0 {
		return Reading{}, 0, errRejected{"seq negativo"}
	}
	if !strings.HasSuffix(*p.SensorTime, "Z") {
		return Reading{}, 0, errRejected{"sensorTime precisa estar em UTC (sufixo Z)"}
	}
	st, err := time.Parse(time.RFC3339Nano, *p.SensorTime)
	if err != nil {
		return Reading{}, 0, errRejected{"sensorTime inválido"}
	}
	if st.After(now.Add(maxFutureSkew)) {
		return Reading{}, 0, errRejected{"sensorTime no futuro (relógio do sensor adiantado)"}
	}
	if st.Before(now.Add(-maxAge)) {
		return Reading{}, 0, errRejected{"sensorTime com mais de 24 horas"}
	}
	return Reading{SensorID: topicSensor, SensorTime: st.UTC(), ReceivedAt: now, Celsius: math.Round(c*100) / 100}, *p.Seq, nil
}

// Handle stores one message. A returned error is transient (database unavailable): the caller
// retries and does not acknowledge, so the broker redelivers it.
func (in *Ingest) Handle(ctx context.Context, topic string, body []byte) error {
	in.Received.Add(1)
	now := in.Now().UTC()
	r, seq, err := in.Parse(topic, body, now)
	var rej errRejected
	if errors.As(err, &rej) {
		in.Rejected.Add(1)
		in.Log.Warn("leitura recusada", "topic", topic, "reason", rej.reason)
		payload := string(body)
		if len(payload) > 1024 {
			payload = payload[:1024]
		}
		_, dbErr := in.Pool.Exec(ctx,
			`INSERT INTO rejected_readings (topic, reason, payload) VALUES ($1, $2, $3)`,
			truncate(topic, 256), rej.reason, strings.ToValidUTF8(payload, "?"))
		return dbErr
	}
	if err != nil {
		return err
	}
	tag, err := in.Pool.Exec(ctx, `
		INSERT INTO readings (sensor_id, zone_code, sensor_time, received_at, celsius, seq)
		VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (sensor_id, sensor_time) DO NOTHING`,
		r.SensorID, in.Reg.SensorZone[r.SensorID], r.SensorTime, r.ReceivedAt, r.Celsius, seq)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		in.Duplicates.Add(1)
		return nil
	}
	in.Stored.Add(1)
	in.mu.Lock()
	if in.lastTime == nil {
		in.lastTime = map[string]time.Time{}
	}
	if last, ok := in.lastTime[r.SensorID]; ok && r.SensorTime.Before(last) {
		in.OutOfOrder.Add(1)
	} else {
		in.lastTime[r.SensorID] = r.SensorTime
	}
	in.mu.Unlock()
	return nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// MQTTConfig comes from environment variables. The session is persistent (clean session off) and
// messages are acknowledged only after they are stored: unacknowledged QoS 1 messages are
// redelivered after a restart, so SIGTERM loses nothing.
type MQTTConfig struct {
	URL, Username, Password, ClientID string
}

func ConnectMQTT(ctx context.Context, cfg MQTTConfig, in *Ingest, log *slog.Logger) mqtt.Client {
	handler := func(_ mqtt.Client, msg mqtt.Message) {
		backoff := 200 * time.Millisecond
		for {
			hctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := in.Handle(hctx, msg.Topic(), msg.Payload())
			cancel()
			if err == nil {
				msg.Ack()
				return
			}
			if ctx.Err() != nil {
				return // shutting down: not acknowledged, the broker redelivers it
			}
			log.Warn("gravação da leitura falhou; nova tentativa", "err", err, "espera", backoff)
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			backoff = min(backoff*2, 5*time.Second)
		}
	}
	opts := mqtt.NewClientOptions().
		AddBroker(cfg.URL).
		SetClientID(cfg.ClientID).
		// Queued messages of a resumed session can arrive before Subscribe returns: the default
		// handler is the same, so none is dropped.
		SetDefaultPublishHandler(handler).
		SetUsername(cfg.Username).
		SetPassword(cfg.Password).
		SetCleanSession(false).
		SetAutoAckDisabled(true).
		SetOrderMatters(true).
		SetKeepAlive(30 * time.Second).
		SetAutoReconnect(true).
		SetConnectRetry(true).
		SetConnectRetryInterval(2 * time.Second).
		SetMaxReconnectInterval(10 * time.Second).
		SetOnConnectHandler(func(c mqtt.Client) {
			log.Info("MQTT conectado", "broker", cfg.URL)
			if t := c.Subscribe(SubscribeTopic, 1, nil); t.WaitTimeout(10*time.Second) && t.Error() != nil {
				log.Error("assinatura MQTT falhou", "err", t.Error())
			}
		}).
		SetConnectionLostHandler(func(_ mqtt.Client, err error) {
			log.Warn("conexão MQTT perdida", "err", err)
		})
	client := mqtt.NewClient(opts)
	client.Connect() // with ConnectRetry the token completes only when connected; readiness reports it
	return client
}
