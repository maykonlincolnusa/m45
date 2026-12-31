package platform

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
	"sync/atomic"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kgo"
)

// Service assembles what every service has in common: configuration, database, outbox, readers, internal
// API with token, health and an orderly stop. A service adds only its own rules.
type Service struct {
	Name string
	Log  *slog.Logger
	Env  Env
	Pool *pgxpool.Pool
	Mux  *http.ServeMux

	ctx      context.Context
	kafka    KafkaConfig
	client   *kgo.Client
	consumer *Consumer
	devices  *MQTTConfig
	filters  []string
	handle   func(ctx context.Context, topic string, body []byte) error
	loops    []*loop
}

// WriterLock queues the writers of a service: the events it reads, its own rounds and what people do.
const WriterLock int64 = 0x746f727265

type loop struct {
	name   string
	every  time.Duration
	fn     func(ctx context.Context) error
	lastOK atomic.Int64
}

// Main runs a service: build adds its readers, loops and routes. The container healthcheck is the same
// binary (the image has no shell).
func Main(name string, build func(s *Service) error) {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(HealthcheckCommand("127.0.0.1:8080"))
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})).With("service", name)
	if err := run(name, log, build); err != nil {
		log.Error("encerrado com erro", "err", err)
		os.Exit(1)
	}
}

// Source identifies the service in its events.
func (s *Service) Source() string { return "/torre/" + s.Name }

// Context ends when the service is asked to stop.
func (s *Service) Context() context.Context { return s.ctx }

// Consume reads topics; the handlers are chosen by event type and the other types are skipped.
func (s *Service) Consume(topics []string, handlers map[string]Handler) error {
	opts, err := s.kafka.ClientOptions("torre-" + s.Name)
	if err != nil {
		return err
	}
	group := s.Env.Optional("KAFKA_GROUP", "torre-"+s.Name)
	s.client, err = kgo.NewClient(append(opts,
		kgo.ConsumerGroup(group),
		kgo.ConsumeTopics(topics...),
		// A new group starts at the oldest retained message: the current situation is known.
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
	s.consumer = &Consumer{
		Client: s.client, Pool: s.Pool, Source: s.Source(), Group: group, Handlers: handlers, Log: s.Log,
	}
	return nil
}

// Repeat names the event types that need no memory of having been applied (see Consumer.Repeatable).
func (s *Service) Repeat(types map[string]bool) { s.consumer.Repeatable = types }

// OnlyNewRefusals: messages older than t that cannot be read are skipped, not sent to the dead letter topic.
func (s *Service) OnlyNewRefusals(t time.Time) { s.consumer.Since = t }

// Devices reads messages from devices (MQTT), with the service's own credential.
func (s *Service) Devices(filters []string, handle func(ctx context.Context, topic string, body []byte) error) {
	s.devices = &MQTTConfig{
		URL: s.Env.Required("MQTT_URL"), Username: s.Env.Required("MQTT_USERNAME"), Password: s.Env.Required("MQTT_PASSWORD"),
		ClientID: s.Env.Optional("MQTT_CLIENT_ID", "torre-"+s.Name),
	}
	s.filters, s.handle = filters, handle
}

// Change applies what a person or a round of this service does, in its turn among the writers.
func (s *Service) Change(ctx context.Context, fn Change) error {
	return OneAtATime(ctx, s.Pool, WriterLock, time.Now, fn)
}

// Loop runs fn again and again. A round that fails is logged and the next one tries again; readiness fails
// when no round has worked for a while.
func (s *Service) Loop(name string, every time.Duration, fn func(ctx context.Context) error) {
	s.loops = append(s.loops, &loop{name: name, every: every, fn: fn})
}

func (l *loop) run(ctx context.Context, log *slog.Logger) {
	t := time.NewTicker(l.every)
	defer t.Stop()
	for {
		if err := l.fn(ctx); err == nil {
			l.lastOK.Store(time.Now().UnixNano())
		} else if ctx.Err() == nil {
			log.Error("rodada falhou; nova tentativa", "loop", l.name, "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (l *loop) check(context.Context) error {
	last := l.lastOK.Load()
	if last == 0 || time.Since(time.Unix(0, last)) > max(10*time.Second, 5*l.every) {
		return errors.New("nenhuma rodada terminou há pouco")
	}
	return nil
}

func run(name string, log *slog.Logger, build func(s *Service) error) error {
	s := &Service{Name: name, Log: log, Mux: http.NewServeMux()}
	dbURL := s.Env.Required("DATABASE_URL") // TLS by sslmode in the URL (sslmode=verify-full in the cloud)
	s.kafka = KafkaConfigFromEnv(&s.Env)
	issuer := s.Env.Required("OIDC_ISSUER")
	oidc := OIDCConfig{
		Issuer:      issuer,
		MetadataURL: s.Env.Optional("OIDC_METADATA_URL", strings.TrimSuffix(issuer, "/")+"/.well-known/openid-configuration"),
		Audience:    s.Env.Optional("OIDC_AUDIENCE", "torre-bff"),
	}
	addr := s.Env.Optional("HTTP_ADDR", ":8080")
	if err := s.Env.Err(); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	s.ctx = ctx

	poolCfg, err := pgxpool.ParseConfig(dbURL)
	if err != nil {
		return errors.New("DATABASE_URL inválida") // the text of the error could carry the password
	}
	poolCfg.MaxConns = 4
	if s.Pool, err = pgxpool.NewWithConfig(ctx, poolCfg); err != nil {
		return err
	}
	defer s.Pool.Close()

	producerOpts, err := s.kafka.ProducerOptions("torre-" + name)
	if err != nil {
		return err
	}
	producer, err := kgo.NewClient(producerOpts...)
	if err != nil {
		return err
	}
	defer producer.Close()

	if err := build(s); err != nil {
		return err
	}
	if err := s.Env.Err(); err != nil {
		return err
	}
	s.Loop("cleaning", time.Hour, s.clean)

	publisher := &OutboxPublisher{Pool: s.Pool, Client: producer, LockKey: 0x6f7574626f78, Batch: 200, Interval: 250 * time.Millisecond, Log: log}
	checks := []Check{
		{Name: "database", Fn: func(ctx context.Context) error { return s.Pool.Ping(ctx) }},
		{Name: "kafka", Fn: func(context.Context) error {
			if !publisher.Healthy(15 * time.Second) {
				return errors.New("sem confirmação do broker nos últimos 15 s")
			}
			return nil
		}},
	}
	for _, l := range s.loops {
		if l.name != "cleaning" {
			checks = append(checks, Check{Name: l.name, Fn: l.check})
		}
	}
	if s.consumer != nil {
		checks = append(checks, Check{Name: "events", Fn: func(context.Context) error {
			if !s.consumer.Healthy(15 * time.Second) {
				return errors.New("leitura dos eventos parada há mais de 15 s")
			}
			return nil
		}})
	}
	var disconnect func()
	if s.devices != nil {
		client := ConnectMQTT(ctx, *s.devices, s.filters, s.handle, log)
		disconnect = func() { client.Disconnect(500) }
		checks = append(checks, Check{Name: "mqtt", Fn: func(context.Context) error {
			if !client.IsConnectionOpen() {
				return errors.New("desconectado")
			}
			return nil
		}})
	}
	RegisterHealth(s.Mux, checks)
	srv := &http.Server{
		Addr: addr, Handler: NewVerifier(oidc, log).RequireAuth(s.Mux),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10,
	}

	var wg sync.WaitGroup
	start := func(fn func()) {
		wg.Add(1)
		go func() { defer wg.Done(); fn() }()
	}
	start(func() { publisher.Run(ctx) })
	for _, l := range s.loops {
		start(func() { l.run(ctx, log) })
	}
	if s.consumer != nil {
		start(func() { s.consumer.Run(ctx) })
	}
	start(func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("HTTP", "err", err)
			stop()
		}
	})
	log.Info("no ar", "http", addr)

	<-ctx.Done()
	log.Info("SIGTERM recebido: encerrando sem perder mensagem")
	// What was not stored was not acknowledged: MQTT and Kafka deliver it again on the next start.
	if disconnect != nil {
		disconnect()
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	wg.Wait()
	if s.client != nil {
		commitCtx, cancelCommit := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancelCommit()
		if err := s.client.CommitMarkedOffsets(commitCtx); err != nil {
			log.Warn("offsets não confirmados; as mensagens serão lidas de novo e ignoradas como repetidas", "err", err)
		}
		s.client.Close()
	}
	log.Info("encerrado")
	return nil
}

// clean removes what only serves to recognize a repeated event, after the topics no longer keep it.
func (s *Service) clean(ctx context.Context) error {
	if _, err := s.Pool.Exec(ctx, `DELETE FROM processed_events WHERE at < now() - interval '8 days'`); err != nil {
		return fmt.Errorf("limpeza: %w", err)
	}
	return nil
}

// Seed reads the site's configuration; a database that is still starting is waited for.
func (s *Service) Seed(what string, load func(ctx context.Context) error) error {
	for attempt := 1; ; attempt++ {
		err := load(s.ctx)
		if err == nil {
			return nil
		}
		if attempt >= 30 || s.ctx.Err() != nil {
			return fmt.Errorf("%s: %w", what, err)
		}
		s.Log.Warn("configuração não carregada; nova tentativa", "what", what, "err", err)
		select {
		case <-s.ctx.Done():
		case <-time.After(2 * time.Second):
		}
	}
}
