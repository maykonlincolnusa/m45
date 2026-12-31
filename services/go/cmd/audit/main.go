// Command audit consumes the events of every service and keeps them in a hash chain: each record
// stores the SHA-256 of the previous record plus its own content in canonical JSON. GET /verify walks
// the chain and points to the first broken record. Tampering is detectable, not impossible: whoever
// controls the whole database could rewrite the whole chain (docs/decisoes/0017).
//
//	audit              run the service
//	audit healthcheck  container healthcheck (the image has no shell)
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

	"torre.example/services/internal/audit"
	"torre.example/services/internal/platform"
)

const allTopics = "telemetry.events.v1,inventory.events.v1,orders.events.v1,yard.events.v1,alerts.events.v1,audit.actions.v1,dlq.v1"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		addr := os.Getenv("HEALTHCHECK_ADDR")
		if addr == "" {
			addr = "127.0.0.1:8080"
		}
		os.Exit(platform.HealthcheckCommand(addr))
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})).With("service", "audit")
	if err := run(log); err != nil {
		log.Error("encerrado com erro", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	var e platform.Env
	dbURL := e.Required("DATABASE_URL")
	kafkaCfg := platform.KafkaConfigFromEnv(&e)
	topics := strings.Split(e.Optional("AUDIT_TOPICS", allTopics), ",")
	group := e.Optional("KAFKA_GROUP", "torre-audit")
	httpAddr := e.Optional("HTTP_ADDR", ":8080")
	oidcIssuer := e.Required("OIDC_ISSUER")
	oidc := platform.OIDCConfig{
		Issuer:      oidcIssuer,
		MetadataURL: e.Optional("OIDC_METADATA_URL", strings.TrimSuffix(oidcIssuer, "/")+"/.well-known/openid-configuration"),
		Audience:    e.Optional("OIDC_AUDIENCE", "torre-bff"),
	}
	anchorEvery := e.Duration("ANCHOR_INTERVAL", time.Minute)
	verifyEvery := e.Duration("VERIFY_INTERVAL", time.Minute)
	if err := e.Err(); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	poolCfg, err := pgxpool.ParseConfig(dbURL)
	if err != nil {
		return fmt.Errorf("DATABASE_URL: %w", err)
	}
	poolCfg.MaxConns = 4
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return err
	}
	defer pool.Close()
	store := &audit.Store{Pool: pool, LockKey: 0x617564697463686e, Now: time.Now}

	kopts, err := kafkaCfg.ClientOptions("torre-audit")
	if err != nil {
		return err
	}
	kopts = append(kopts,
		kgo.ConsumerGroup(group),
		kgo.ConsumeTopics(topics...),
		// A new group starts at the oldest retained message: nothing produced before the first start is lost.
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
		// Offsets are committed only for records already stored (MarkCommitRecords after the transaction).
		kgo.AutoCommitMarks(),
		kgo.AutoCommitInterval(time.Second),
		// Bounded memory: the container has 48 MiB.
		kgo.FetchMaxBytes(1<<20),
		kgo.FetchMaxPartitionBytes(256<<10),
		kgo.MaxConcurrentFetches(1),
		kgo.FetchMaxWait(500*time.Millisecond),
	)
	client, err := kgo.NewClient(kopts...)
	if err != nil {
		return err
	}
	consumer := &audit.Consumer{Client: client, Store: store, Log: log}

	integrity := &audit.Integrity{Verify: store.Verify, Log: log}

	mux := http.NewServeMux()
	platform.RegisterHealth(mux, []platform.Check{
		{Name: "database", Fn: func(ctx context.Context) error { return pool.Ping(ctx) }},
		{Name: "kafka", Fn: func(ctx context.Context) error { return client.Ping(ctx) }},
		{Name: "consumer", Fn: func(context.Context) error {
			if !consumer.Healthy(15 * time.Second) {
				return errors.New("leitura do barramento parada há mais de 15 s")
			}
			return nil
		}},
		{Name: "chain", Fn: integrity.Check, Warning: true},
	})
	(&audit.API{Store: store, Log: log}).Register(mux)
	verifier := platform.NewVerifier(oidc, log)
	srv := &http.Server{
		Addr: httpAddr, Handler: verifier.RequireAuth(mux),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 70 * time.Second,
		MaxHeaderBytes: 16 << 10,
	}

	var wg sync.WaitGroup
	wg.Add(4)
	go func() { defer wg.Done(); consumer.Run(ctx) }()
	go func() { defer wg.Done(); anchor(ctx, store, anchorEvery, log) }()
	go func() { defer wg.Done(); integrity.Run(ctx, verifyEvery) }()
	go func() {
		defer wg.Done()
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("HTTP", "err", err)
			stop()
		}
	}()
	log.Info("auditoria no ar", "http", httpAddr, "topics", topics, "group", group)

	<-ctx.Done()
	log.Info("SIGTERM recebido: encerrando sem perder mensagem")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	wg.Wait() // the batch in progress is stored, or left unmarked to be read again
	commitCtx, cancelCommit := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelCommit()
	if err := client.CommitMarkedOffsets(commitCtx); err != nil {
		log.Warn("offsets não confirmados; as mensagens serão lidas de novo e ignoradas como repetidas", "err", err)
	}
	client.Close()
	log.Info("encerrado", "stored", consumer.Stored())
	return nil
}

// anchor writes the head of the chain to the log at a fixed interval. The log is a second, independent
// copy: rewriting the chain in the database does not rewrite anchors already shipped out.
func anchor(ctx context.Context, store *audit.Store, every time.Duration, log *slog.Logger) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	var last int64 = -1
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		qctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		seq, hash, err := store.Head(qctx)
		cancel()
		if err != nil || seq == last {
			continue
		}
		last = seq
		log.Info("âncora da cadeia de auditoria", "seq", seq, "hash", hash)
	}
}
