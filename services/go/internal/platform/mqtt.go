package platform

import (
	"context"
	"log/slog"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)

// MQTTConfig comes from environment variables. The session is persistent (clean session off) and messages
// are acknowledged only after they are stored: unacknowledged QoS 1 messages are redelivered after a
// restart, so SIGTERM loses nothing.
type MQTTConfig struct {
	URL, Username, Password, ClientID string
}

// ConnectMQTT subscribes to the topics with QoS 1 and gives every message to handle, one at a time and in
// order. An error from handle is transient: the message is tried again until it is stored, or left
// unacknowledged when the service stops.
func ConnectMQTT(ctx context.Context, cfg MQTTConfig, topics []string, handle func(ctx context.Context, topic string, body []byte) error, log *slog.Logger) mqtt.Client {
	handler := func(_ mqtt.Client, msg mqtt.Message) {
		backoff := 200 * time.Millisecond
		for {
			hctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := handle(hctx, msg.Topic(), msg.Payload())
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
	filters := make(map[string]byte, len(topics))
	for _, t := range topics {
		filters[t] = 1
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
			if t := c.SubscribeMultiple(filters, nil); t.WaitTimeout(10*time.Second) && t.Error() != nil {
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
