-- migrate:up

-- When this installation started to watch: events from before it are read, not announced.
CREATE TABLE installation (
    id              boolean PRIMARY KEY DEFAULT true CHECK (id),
    watching_since  timestamptz NOT NULL DEFAULT date_trunc('milliseconds', now())
);

CREATE SEQUENCE occurrence_number;

-- One row per situation that needed attention.
CREATE TABLE occurrences (
    occurrence_id    uuid PRIMARY KEY,
    occurrence_no    bigint NOT NULL UNIQUE DEFAULT nextval('occurrence_number'),
    occurrence_code  text NOT NULL GENERATED ALWAYS AS
                     ('OC-' || lpad(occurrence_no::text, greatest(6, length(occurrence_no::text)), '0')) STORED,
    kind             text NOT NULL CHECK (kind ~ '^[A-Z_]{3,32}$'),
    domain           text NOT NULL CHECK (domain ~ '^[a-z]{3,16}$'),
    subject          text NOT NULL CHECK (length(subject) BETWEEN 1 AND 160),
    label            text NOT NULL CHECK (length(label) BETWEEN 1 AND 64),
    severity         text NOT NULL CHECK (severity IN ('CRITICAL', 'ATTENTION', 'NOTICE')),
    status           text NOT NULL CHECK (status IN ('OPEN', 'ACKNOWLEDGED', 'CLOSED')),
    profile          text NOT NULL CHECK (profile IN ('operator', 'quality', 'manager')),
    correlation_id   uuid NOT NULL,
    opened_at        timestamptz NOT NULL,
    last_seen_at     timestamptz NOT NULL,
    repeats          integer NOT NULL DEFAULT 1 CHECK (repeats >= 1),
    due_at           timestamptz,
    cents_per_hour   bigint NOT NULL CHECK (cents_per_hour >= 0),
    clock_speed      integer NOT NULL CHECK (clock_speed BETWEEN 1 AND 600),
    facts            jsonb NOT NULL,
    keys             text[] NOT NULL,
    ack_due_at       timestamptz,
    escalated_at     timestamptz,
    assignee_id      text CHECK (length(assignee_id) <= 64),
    assignee_name    text CHECK (length(assignee_name) <= 128),
    acknowledged_at  timestamptz,
    closed_at        timestamptz,
    closed_as        text CHECK (closed_as IN ('RESOLVED', 'DISMISSED')),
    CHECK ((status = 'CLOSED') = (closed_at IS NOT NULL)),
    CHECK ((closed_at IS NULL) = (closed_as IS NULL)),
    CHECK (closed_at IS NULL OR closed_at >= opened_at),
    CHECK ((assignee_id IS NULL) = (acknowledged_at IS NULL)),
    CHECK (status <> 'ACKNOWLEDGED' OR acknowledged_at IS NOT NULL)
);
-- The same situation is in the queue at most once, however many times it is reported.
CREATE UNIQUE INDEX occurrences_open ON occurrences (kind, subject) WHERE status <> 'CLOSED';
CREATE INDEX occurrences_ack_due ON occurrences (ack_due_at) WHERE status = 'OPEN' AND escalated_at IS NULL;
CREATE INDEX occurrences_opened ON occurrences (opened_at);

-- Every change of an occurrence, who made it and when.
CREATE TABLE occurrence_steps (
    occurrence_id  uuid NOT NULL REFERENCES occurrences (occurrence_id),
    step_no        integer NOT NULL CHECK (step_no >= 1),
    change         text NOT NULL CHECK (change IN ('OPENED', 'RAISED', 'ACKNOWLEDGED', 'ESCALATED', 'CLOSED')),
    severity       text NOT NULL,
    at             timestamptz NOT NULL,
    recorded_at    timestamptz NOT NULL DEFAULT now(),
    by_kind        text NOT NULL CHECK (by_kind IN ('user', 'system')),
    by_id          text NOT NULL CHECK (length(by_id) BETWEEN 1 AND 64),
    by_name        text NOT NULL CHECK (length(by_name) BETWEEN 1 AND 128),
    justification  text CHECK (length(justification) <= 500),
    PRIMARY KEY (occurrence_id, step_no)
);

-- Work in progress, against the usual length of the same stage.
CREATE TABLE stage_watches (
    stage           text NOT NULL CHECK (length(stage) BETWEEN 1 AND 64),
    subject         text NOT NULL CHECK (length(subject) BETWEEN 1 AND 64),
    label           text NOT NULL CHECK (length(label) BETWEEN 1 AND 64),
    correlation_id  uuid NOT NULL,
    started_at      timestamptz NOT NULL,
    clock_speed     integer NOT NULL CHECK (clock_speed BETWEEN 1 AND 600),
    usual_minutes   double precision,
    due_at          timestamptz,
    raised          boolean NOT NULL DEFAULT false,
    keys            text[] NOT NULL,
    PRIMARY KEY (stage, subject)
);
CREATE INDEX stage_watches_due ON stage_watches (due_at) WHERE NOT raised;

CREATE TABLE stage_durations (
    id        bigserial PRIMARY KEY,
    stage     text NOT NULL,
    minutes   double precision NOT NULL CHECK (minutes >= 0),
    ended_at  timestamptz NOT NULL
);
CREATE INDEX stage_durations_recent ON stage_durations (stage, ended_at DESC);

-- Last known readiness of each service.
CREATE TABLE service_status (
    name        text PRIMARY KEY CHECK (name ~ '^[a-z][a-z0-9-]{1,31}$'),
    status      text NOT NULL CHECK (status IN ('UP', 'DOWN', 'UNKNOWN')),
    since       timestamptz NOT NULL,
    checked_at  timestamptz NOT NULL,
    failures    integer NOT NULL DEFAULT 0,
    answers     integer NOT NULL DEFAULT 0,
    latency_ms  integer,
    missing     text[]
);

-- Events already applied: Kafka may deliver one again.
CREATE TABLE processed_events (
    event_id  uuid PRIMARY KEY,
    at        timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX processed_events_at ON processed_events (at);

CREATE TABLE outbox (
    seq           bigserial PRIMARY KEY,
    topic         text NOT NULL,
    message_key   text NOT NULL,
    payload       jsonb NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    published_at  timestamptz
);
CREATE INDEX outbox_pending ON outbox (seq) WHERE published_at IS NULL;

-- The history is not the service's to rewrite: the database refuses it, whatever the application does.
REVOKE DELETE ON installation, occurrences, occurrence_steps FROM alerts_app;
REVOKE UPDATE ON occurrence_steps FROM alerts_app;

-- migrate:down
DROP TABLE outbox, processed_events, service_status, stage_durations, stage_watches, occurrence_steps, occurrences, installation;
DROP SEQUENCE occurrence_number;
