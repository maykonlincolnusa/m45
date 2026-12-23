-- migrate:up

-- Zone registry, loaded from seed/warehouse.json at service start (configuration, not history).
CREATE TABLE zones (
    code               text PRIMARY KEY CHECK (code ~ '^[A-Z][A-Z0-9-]{1,15}$'),
    name               text NOT NULL,
    divergence_limit_c numeric(5,2) NOT NULL CHECK (divergence_limit_c > 0),
    updated_at         timestamptz NOT NULL DEFAULT now()
);

-- Demonstration parameters, not regulatory limits.
CREATE TABLE zone_profiles (
    zone_code                text NOT NULL REFERENCES zones (code),
    name                     text NOT NULL CHECK (name IN ('padrao', 'demo')),
    min_c                    numeric(5,2) NOT NULL,
    max_c                    numeric(5,2) NOT NULL,
    max_out_of_range_seconds integer NOT NULL CHECK (max_out_of_range_seconds > 0),
    no_signal_after_seconds  integer NOT NULL CHECK (no_signal_after_seconds > 0),
    PRIMARY KEY (zone_code, name),
    CHECK (min_c < max_c)
);

CREATE TABLE sensors (
    id              text PRIMARY KEY CHECK (id ~ '^[a-z0-9][a-z0-9-]{2,31}$'),
    zone_code       text NOT NULL REFERENCES zones (code),
    -- Fixed at first load (seed dates are relative to the load day).
    calibration_due date NOT NULL
);

-- Raw readings. sensor_time is the sensor clock (used for every rule); received_at is arrival.
-- Duplicates (same sensor and sensor_time) are stored once.
CREATE TABLE readings (
    sensor_id   text NOT NULL,
    zone_code   text NOT NULL,
    sensor_time timestamptz NOT NULL,
    received_at timestamptz NOT NULL,
    celsius     numeric(5,2) NOT NULL CHECK (celsius BETWEEN -60 AND 90),
    seq         bigint NOT NULL CHECK (seq >= 0),
    UNIQUE (sensor_id, sensor_time)
);
-- Only hypertable and time_bucket (Azure supports the Apache 2 edition): no compression,
-- no continuous aggregates, no retention policy.
SELECT create_hypertable('readings', by_range('sensor_time', INTERVAL '1 day'));
CREATE INDEX readings_zone_time ON readings (zone_code, sensor_time DESC);

-- Messages refused at the edge (fake sensor, bad payload, clock far off). Kept for the threat model.
CREATE TABLE rejected_readings (
    id          bigserial PRIMARY KEY,
    topic       text NOT NULL,
    reason      text NOT NULL,
    payload     text NOT NULL,
    received_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE excursions (
    id                       uuid PRIMARY KEY,
    zone_code                text NOT NULL REFERENCES zones (code),
    status                   text NOT NULL CHECK (status IN ('OPEN', 'CLOSED')),
    profile_name             text NOT NULL,
    min_c                    numeric(5,2) NOT NULL,
    max_c                    numeric(5,2) NOT NULL,
    max_out_of_range_seconds integer NOT NULL,
    first_out_of_range_at    timestamptz NOT NULL,
    opened_at                timestamptz NOT NULL,
    peak_c                   numeric(5,2) NOT NULL,
    sensor_ids               text[] NOT NULL,
    back_in_range_since      timestamptz,
    closed_at                timestamptz,
    CHECK ((status = 'OPEN') = (closed_at IS NULL)),
    CHECK (first_out_of_range_at <= opened_at)
);
-- One excursion per zone at a time, enforced by the database.
CREATE UNIQUE INDEX excursions_one_open_per_zone ON excursions (zone_code) WHERE status = 'OPEN';
CREATE INDEX excursions_zone_opened ON excursions (zone_code, opened_at DESC);

CREATE TABLE sensor_state (
    sensor_id  text PRIMARY KEY REFERENCES sensors (id),
    status     text NOT NULL CHECK (status IN ('OK', 'NO_SIGNAL')),
    changed_at timestamptz NOT NULL
);

CREATE TABLE divergence_state (
    zone_code  text PRIMARY KEY REFERENCES zones (code),
    active     boolean NOT NULL,
    delta_c    numeric(5,2) NOT NULL,
    changed_at timestamptz NOT NULL
);

-- Transactional outbox: written in the same transaction as the state change.
CREATE TABLE outbox (
    seq          bigserial PRIMARY KEY,
    topic        text NOT NULL,
    message_key  text NOT NULL,
    payload      jsonb NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    published_at timestamptz
);
CREATE INDEX outbox_pending ON outbox (seq) WHERE published_at IS NULL;

-- migrate:down

DROP TABLE outbox;
DROP TABLE divergence_state;
DROP TABLE sensor_state;
DROP TABLE excursions;
DROP TABLE rejected_readings;
DROP TABLE readings;
DROP TABLE sensors;
DROP TABLE zone_profiles;
DROP TABLE zones;
