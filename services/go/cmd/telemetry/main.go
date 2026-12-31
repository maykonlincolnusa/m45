// Command telemetry ingests sensor readings over MQTT, opens and closes excursions, tracks
// NO_SIGNAL and divergence, and publishes events through a transactional outbox.
//
//	telemetry              run the service
//	telemetry healthcheck  container healthcheck (the image has no shell)
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kgo"

	"torre.example/services/internal/platform"
	"torre.example/services/internal/telemetry"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(platform.HealthcheckCommand(env("HEALTHCHECK_ADDR", "127.0.0.1:8080")))
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})).With("service", "telemetry")
	if err := run(log); err != nil {
		log.Error("encerrado com erro", "err", err)
		os.Exit(1)
	}
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func run(log *slog.Logger) error {
	var e platform.Env
	dbURL := e.Required("DATABASE_URL") // TLS by sslmode in the URL (sslmode=verify-full on Azure)
	kafkaCfg := platform.KafkaConfigFromEnv(&e)
	mqttCfg := platform.MQTTConfig{
		URL:      e.Required("MQTT_URL"),
		Username: e.Required("MQTT_USERNAME"),
		Password: e.Required("MQTT_PASSWORD"),
		ClientID: e.Optional("MQTT_CLIENT_ID", "torre-telemetry"),
	}
	profile := e.Optional("TELEMETRY_PROFILE", "padrao")
	seedPath := e.Optional("SEED_PATH", "/seed/warehouse.json")
	httpAddr := e.Optional("HTTP_ADDR", ":8080")
	oidcIssuer := e.Required("OIDC_ISSUER")
	oidc := platform.OIDCConfig{
		Issuer:      oidcIssuer,
		MetadataURL: e.Optional("OIDC_METADATA_URL", strings.TrimSuffix(oidcIssuer, "/")+"/.well-known/openid-configuration"),
		Audience:    e.Optional("OIDC_AUDIENCE", "torre-bff"),
	}
	evalEvery := e.Duration("EVAL_INTERVAL", time.Second)
	snapshotEvery := e.Duration("SNAPSHOT_INTERVAL", 5*time.Second)
	if err := e.Err(); err != nil {
		return err
	}
	if profile != "padrao" && profile != "demo" {
		return fmt.Errorf("TELEMETRY_PROFILE deve ser padrao ou demo, recebido %q", profile)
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

	var reg *telemetry.Registry
	for attempt := 1; ; attempt++ {
		if reg, err = telemetry.LoadSeed(ctx, pool, seedPath, profile); err == nil {
			break
		}
		if attempt >= 30 || ctx.Err() != nil {
			return fmt.Errorf("cadastro das zonas: %w", err)
		}
		log.Warn("banco ainda indisponível; nova tentativa", "err", err)
		time.Sleep(2 * time.Second)
	}
	log.Info("zonas carregadas", "profile", profile, "zones", len(reg.Zones))

	kopts, err := kafkaCfg.ProducerOptions("torre-telemetry")
	if err != nil {
		return err
	}
	kafka, err := kgo.NewClient(kopts...)
	if err != nil {
		return err
	}

	now := time.Now
	ingest := &telemetry.Ingest{Pool: pool, Reg: reg, Log: log, Now: now}
	engine := &telemetry.Engine{Pool: pool, Reg: reg, Log: log, Interval: evalEvery, SnapshotEvery: snapshotEvery, Now: now}
	publisher := &platform.OutboxPublisher{
		Pool: pool, Client: kafka, LockKey: 0x746c6d6f7574, Batch: 200, Interval: 250 * time.Millisecond, Log: log,
	}
	mqttClient := platform.ConnectMQTT(ctx, mqttCfg, []string{telemetry.SubscribeTopic}, ingest.Handle, log)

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
				return errors.New("avaliação das zonas parada")
			}
			return nil
		}},
	})
	(&telemetry.API{Pool: pool, Reg: reg, Ingest: ingest, Now: now}).Register(mux)
	verifier := platform.NewVerifier(oidc, log)
	srv := &http.Server{
		Addr: httpAddr, Handler: verifier.RequireAuth(mux),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second,
		MaxHeaderBytes: 16 << 10,
	}

	var wg sync.WaitGroup
	wg.Add(3)
	go func() { defer wg.Done(); engine.Run(ctx) }()
	go func() { defer wg.Done(); publisher.Run(ctx) }()
	go func() {
		defer wg.Done()
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("HTTP", "err", err)
			stop()
		}
	}()
	log.Info("telemetria no ar", "http", httpAddr, "mqtt", mqttCfg.URL)

	<-ctx.Done()
	log.Info("SIGTERM recebido: encerrando sem perder mensagem")
	// 1. Stop taking readings. Messages not yet stored were not acknowledged: the broker keeps them
	//    in the persistent session and redelivers them on the next start.
	mqttClient.Disconnect(500)
	// 2. HTTP stops; the engine finishes its round; the publisher drains the outbox (what is left
	//    stays in the database and goes out on the next start).
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	wg.Wait()
	kafka.Close()
	log.Info("encerrado")
	return nil
}
