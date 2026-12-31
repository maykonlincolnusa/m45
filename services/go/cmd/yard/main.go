// Command yard keeps the trucks' stays: arrival, legal waiting clock and its cost, dock occupancy,
// suggestions and the decisions of people. Events leave through a transactional outbox.
//
//	yard              run the service
//	yard healthcheck  container healthcheck (the image has no shell)
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kgo"

	"torre.example/services/internal/platform"
	"torre.example/services/internal/yard"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(platform.HealthcheckCommand("127.0.0.1:8080"))
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})).With("service", "yard")
	if err := run(log); err != nil {
		log.Error("encerrado com erro", "err", err)
		os.Exit(1)
	}
}

// clock reads the speed of the yard clock. Only the demonstration profile may run it faster than real
// time: in real use a fast clock would invent waiting time and money.
func clock(profile, speed string) (yard.Clock, error) {
	if profile != "padrao" && profile != "demo" {
		return yard.Clock{}, fmt.Errorf("YARD_PROFILE deve ser padrao ou demo, recebido %q", profile)
	}
	n, err := strconv.Atoi(speed)
	if err != nil || n < 1 || n > 600 {
		return yard.Clock{}, fmt.Errorf("YARD_CLOCK_SPEED deve ser um inteiro de 1 a 600, recebido %q", speed)
	}
	if profile == "padrao" {
		n = 1
	}
	return yard.Clock{Speed: n}, nil
}

func run(log *slog.Logger) error {
	var e platform.Env
	dbURL := e.Required("DATABASE_URL") // TLS by sslmode in the URL (sslmode=verify-full on Azure)
	kafkaCfg := platform.KafkaConfigFromEnv(&e)
	mqttCfg := platform.MQTTConfig{
		URL:      e.Required("MQTT_URL"),
		Username: e.Required("MQTT_USERNAME"),
		Password: e.Required("MQTT_PASSWORD"),
		ClientID: e.Optional("MQTT_CLIENT_ID", "torre-yard"),
	}
	speed, clockErr := clock(e.Optional("YARD_PROFILE", "padrao"), e.Optional("YARD_CLOCK_SPEED", "1"))
	seedPath := e.Optional("SEED_PATH", "/seed/warehouse.json")
	httpAddr := e.Optional("HTTP_ADDR", ":8080")
	group := e.Optional("KAFKA_GROUP", "torre-yard")
	oidcIssuer := e.Required("OIDC_ISSUER")
	oidc := platform.OIDCConfig{
		Issuer:      oidcIssuer,
		MetadataURL: e.Optional("OIDC_METADATA_URL", strings.TrimSuffix(oidcIssuer, "/")+"/.well-known/openid-configuration"),
		Audience:    e.Optional("OIDC_AUDIENCE", "torre-bff"),
	}
	evalEvery := e.Duration("EVAL_INTERVAL", time.Second)
	if err := errors.Join(e.Err(), clockErr); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	poolCfg, err := pgxpool.ParseConfig(dbURL)
	if err != nil {
		return fmt.Errorf("DATABASE_URL: %w", err)
	}
	poolCfg.MaxConns = 6
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return err
	}
	defer pool.Close()

	var site *yard.Site
	for attempt := 1; ; attempt++ {
		if site, err = yard.LoadSite(ctx, pool, seedPath, speed); err == nil {
			break
		}
		if attempt >= 30 || ctx.Err() != nil {
			return fmt.Errorf("cadastro do pátio: %w", err)
		}
		log.Warn("cadastro do pátio não carregado; nova tentativa", "err", err)
		time.Sleep(2 * time.Second)
	}
	log.Info("pátio carregado", "docks", len(site.Docks), "rules", len(site.Rules), "clockSpeed", speed.Speed)

	producerOpts, err := kafkaCfg.ProducerOptions("torre-yard")
	if err != nil {
		return err
	}
	producer, err := kgo.NewClient(producerOpts...)
	if err != nil {
		return err
	}
	consumerOpts, err := kafkaCfg.ClientOptions("torre-yard")
	if err != nil {
		return err
	}
	consumer, err := kgo.NewClient(append(consumerOpts,
		kgo.ConsumerGroup(group),
		kgo.ConsumeTopics(yard.OrdersTopic),
		// A new group starts at the oldest retained message: the current status of each order is known.
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
		// Offsets are committed only for records already stored.
		kgo.AutoCommitMarks(),
		kgo.AutoCommitInterval(time.Second),
		// Bounded memory: the container has 48 MiB.
		kgo.FetchMaxBytes(1<<20),
		kgo.FetchMaxPartitionBytes(256<<10),
		kgo.MaxConcurrentFetches(1),
		kgo.FetchMaxWait(500*time.Millisecond),
	)...)
	if err != nil {
		return err
	}

	store := &yard.Store{Pool: pool, Site: site, Log: log, Now: time.Now}
	ingest := &yard.Ingest{Store: store, Log: log}
	orders := &yard.Orders{Client: consumer, Store: store, Group: group, Log: log}
	publisher := &platform.OutboxPublisher{
		Pool: pool, Client: producer, LockKey: 0x796172646f7574, Batch: 200, Interval: 250 * time.Millisecond, Log: log,
	}
	mqttClient := platform.ConnectMQTT(ctx, mqttCfg, []string{yard.GateTopic, yard.DockTopic}, ingest.Handle, log)
	engine := &yard.Engine{Store: store, Log: log, Interval: evalEvery, Publish: func(topic string, payload []byte) error {
		if !mqttClient.IsConnectionOpen() {
			return errors.New("sem conexão com o broker MQTT")
		}
		t := mqttClient.Publish(topic, 1, true, payload)
		if !t.WaitTimeout(3 * time.Second) {
			return errors.New("o broker MQTT não confirmou a tempo")
		}
		return t.Error()
	}}

	mux := http.NewServeMux()
	platform.RegisterHealth(mux, []platform.Check{
		{Name: "database", Fn: func(ctx context.Context) error { return pool.Ping(ctx) }},
		{Name: "mqtt", Fn: func(context.Context) error {
			if !mqttClient.IsConnectionOpen() {
				return errors.New("desconectado")
			}
			return nil
		}},
		{Name: "kafka", Fn: func(context.Context) error {
			if !publisher.Healthy(15 * time.Second) {
				return errors.New("sem confirmação do broker nos últimos 15 s")
			}
			return nil
		}},
		{Name: "evaluation", Fn: func(context.Context) error {
			if !engine.Healthy(10 * time.Second) {
				return errors.New("avaliação do pátio parada")
			}
			return nil
		}},
		{Name: "orders", Fn: func(context.Context) error {
			if !orders.Healthy(15 * time.Second) {
				return errors.New("leitura dos pedidos parada há mais de 15 s")
			}
			return nil
		}},
	})
	(&yard.API{Store: store, Log: log}).Register(mux)
	verifier := platform.NewVerifier(oidc, log)
	srv := &http.Server{
		Addr: httpAddr, Handler: verifier.RequireAuth(mux),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second,
		MaxHeaderBytes: 16 << 10,
	}

	var wg sync.WaitGroup
	wg.Add(4)
	go func() { defer wg.Done(); engine.Run(ctx) }()
	go func() { defer wg.Done(); publisher.Run(ctx) }()
	go func() { defer wg.Done(); orders.Run(ctx) }()
	go func() {
		defer wg.Done()
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("HTTP", "err", err)
			stop()
		}
	}()
	log.Info("pátio no ar", "http", httpAddr, "mqtt", mqttCfg.URL)

	<-ctx.Done()
	log.Info("SIGTERM recebido: encerrando sem perder mensagem")
	// 1. Stop taking readings. What was not stored was not acknowledged: the broker keeps it in the
	//    persistent session and redelivers it on the next start.
	mqttClient.Disconnect(500)
	// 2. HTTP stops, the round in progress finishes, the publisher drains the outbox (what is left stays in
	//    the database and goes out on the next start).
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	wg.Wait()
	commitCtx, cancelCommit := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelCommit()
	if err := consumer.CommitMarkedOffsets(commitCtx); err != nil {
		log.Warn("offsets não confirmados; as mensagens serão lidas de novo", "err", err)
	}
	consumer.Close()
	producer.Close()
	log.Info("encerrado")
	return nil
}
