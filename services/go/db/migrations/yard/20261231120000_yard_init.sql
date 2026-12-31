-- migrate:up

-- Equality on text and uuid inside an exclusion constraint. Trusted extension: the database owner creates it.
CREATE EXTENSION IF NOT EXISTS btree_gist;

-- Legal waiting time, dated. Never updated: a new amount is a new row (docs/decisoes/0023).
CREATE TABLE waiting_rules (
    valid_from            date PRIMARY KEY,
    free_minutes          integer NOT NULL CHECK (free_minutes BETWEEN 1 AND 10080),
    cents_per_tonne_hour  integer NOT NULL CHECK (cents_per_tonne_hour BETWEEN 0 AND 1000000),
    source                text    NOT NULL CHECK (length(source) BETWEEN 5 AND 300),
    created_at            timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE docks (
    code            text PRIMARY KEY CHECK (code ~ '^DOCA-[0-9]{2}$'),
    name            text NOT NULL CHECK (length(name) BETWEEN 1 AND 64),
    refrigerated    boolean NOT NULL DEFAULT false,
    status          text NOT NULL DEFAULT 'AVAILABLE' CHECK (status IN ('AVAILABLE', 'BLOCKED')),
    status_reason   text CHECK (length(status_reason) <= 500),
    status_at       timestamptz NOT NULL DEFAULT now(),
    status_by       text CHECK (length(status_by) <= 128),
    CHECK (status = 'AVAILABLE' OR status_reason IS NOT NULL)
);

CREATE SEQUENCE visit_number;

-- One row per stay. No driver, plate or document: vehicle_code is a code of the site.
CREATE TABLE visits (
    visit_id            uuid PRIMARY KEY,
    visit_no            bigint NOT NULL UNIQUE DEFAULT nextval('visit_number'),
    -- lpad cuts what is longer than the size asked for: without greatest(), stay 1,000,000 would repeat a code.
    visit_code          text NOT NULL GENERATED ALWAYS AS
                        ('VIS-' || lpad(visit_no::text, greatest(6, length(visit_no::text)), '0')) STORED,
    vehicle_code        text NOT NULL CHECK (vehicle_code ~ '^CAM-[0-9]{3,6}$'),
    vehicle_type        text NOT NULL CHECK (vehicle_type ~ '^[A-Z]{2,12}$'),
    capacity_kg         integer NOT NULL CHECK (capacity_kg BETWEEN 500 AND 100000),
    refrigerated        boolean NOT NULL,
    operation           text NOT NULL CHECK (operation IN ('LOAD', 'UNLOAD')),
    carrier_code        text NOT NULL CHECK (carrier_code ~ '^TRN-[0-9]{2,4}$'),
    owner_id            text NOT NULL CHECK (owner_id ~ '^DEP-[A-Z0-9]{2,16}$'),
    order_number        text CHECK (order_number ~ '^PED-[0-9]{4,10}$'),
    status              text NOT NULL CHECK (status IN ('WAITING', 'CALLED', 'DOCKED', 'RELEASED', 'DEPARTED')),
    dock_code           text REFERENCES docks (code),
    outcome             text CHECK (outcome IN ('COMPLETED', 'LEFT_WITHOUT_SERVICE')),
    arrived_at          timestamptz NOT NULL,
    called_at           timestamptz,
    docked_at           timestamptz,
    released_at         timestamptz,
    departed_at         timestamptz,
    expected_minutes    integer NOT NULL CHECK (expected_minutes BETWEEN 1 AND 1440),
    clock_speed         integer NOT NULL CHECK (clock_speed BETWEEN 1 AND 600),
    rule_valid_from     date NOT NULL REFERENCES waiting_rules (valid_from),
    -- Fixed at the release, with the rule of the arrival: history is never recalculated.
    stay_minutes        integer CHECK (stay_minutes >= 0),
    excess_hours        integer CHECK (excess_hours >= 0),
    excess_cents        bigint  CHECK (excess_cents >= 0),
    from_arrival_cents  bigint  CHECK (from_arrival_cents >= excess_cents),
    CHECK (order_number IS NULL OR operation = 'LOAD'),
    CHECK (called_at IS NULL OR called_at >= arrived_at),
    CHECK (docked_at IS NULL OR docked_at >= coalesce(called_at, arrived_at)),
    CHECK (released_at IS NULL OR released_at >= coalesce(docked_at, called_at, arrived_at)),
    CHECK (departed_at IS NULL OR departed_at >= released_at),
    CHECK (status <> 'WAITING' OR (dock_code IS NULL AND called_at IS NULL AND docked_at IS NULL)),
    CHECK (status <> 'CALLED' OR (dock_code IS NOT NULL AND called_at IS NOT NULL AND docked_at IS NULL)),
    CHECK (status <> 'DOCKED' OR (dock_code IS NOT NULL AND docked_at IS NOT NULL AND released_at IS NULL)),
    CHECK ((status IN ('RELEASED', 'DEPARTED')) = (released_at IS NOT NULL)),
    CHECK ((status = 'DEPARTED') = (departed_at IS NOT NULL)),
    CHECK ((released_at IS NULL) = (stay_minutes IS NULL)),
    CHECK ((released_at IS NULL) = (outcome IS NULL))
);
-- The same truck is in the yard at most once.
CREATE UNIQUE INDEX visits_vehicle_in_yard ON visits (vehicle_code) WHERE status <> 'DEPARTED';
CREATE INDEX visits_in_yard ON visits (arrived_at) WHERE status <> 'DEPARTED';
CREATE INDEX visits_released ON visits (released_at) WHERE released_at IS NOT NULL;

-- One truck per dock and one dock per truck, at any instant. The database refuses the overlap, whatever
-- the application does: two people sending two trucks to the same dock at once, only one succeeds.
CREATE TABLE dock_occupancies (
    occupancy_id  uuid PRIMARY KEY,
    dock_code     text NOT NULL REFERENCES docks (code),
    visit_id      uuid NOT NULL REFERENCES visits (visit_id),
    during        tstzrange NOT NULL CHECK (NOT isempty(during) AND NOT lower_inf(during)),
    CONSTRAINT one_truck_per_dock EXCLUDE USING gist (dock_code WITH =, during WITH &&),
    CONSTRAINT one_dock_per_truck EXCLUDE USING gist (visit_id WITH =, during WITH &&)
);

-- Every step of the stay, who recorded it and when.
CREATE TABLE visit_steps (
    visit_id       uuid NOT NULL REFERENCES visits (visit_id),
    step_no        integer NOT NULL CHECK (step_no >= 1),
    from_status    text,
    to_status      text NOT NULL,
    dock_code      text,
    at             timestamptz NOT NULL,
    recorded_at    timestamptz NOT NULL DEFAULT now(),
    recorded_kind  text NOT NULL CHECK (recorded_kind IN ('user', 'system')),
    recorded_id    text NOT NULL CHECK (length(recorded_id) BETWEEN 1 AND 64),
    recorded_name  text NOT NULL CHECK (length(recorded_name) BETWEEN 1 AND 128),
    justification  text CHECK (length(justification) <= 500),
    PRIMARY KEY (visit_id, step_no)
);

-- Each level is raised at most once per stay, even with two replicas evaluating.
CREATE TABLE wait_alerts (
    visit_id         uuid NOT NULL REFERENCES visits (visit_id),
    level            text NOT NULL CHECK (level IN ('WARNING', 'EXCEEDED')),
    raised_at        timestamptz NOT NULL,
    elapsed_minutes  integer NOT NULL CHECK (elapsed_minutes >= 0),
    PRIMARY KEY (visit_id, level)
);

CREATE TABLE suggestions (
    suggestion_id  uuid PRIMARY KEY,
    visit_id       uuid NOT NULL REFERENCES visits (visit_id),
    dock_code      text NOT NULL REFERENCES docks (code),
    status         text NOT NULL DEFAULT 'OPEN' CHECK (status IN ('OPEN', 'APPROVED', 'REFUSED', 'EXPIRED')),
    reason         text NOT NULL CHECK (reason IN ('LONGEST_WAIT', 'COST_OF_DELAY', 'CLOSEST_TO_LIMIT')),
    avoids_cents   bigint NOT NULL CHECK (avoids_cents >= 0),
    created_at     timestamptz NOT NULL,
    decided_at     timestamptz,
    decided_id     text,
    decided_name   text CHECK (length(decided_name) <= 128),
    justification  text CHECK (length(justification) <= 500),
    CHECK ((status = 'OPEN') = (decided_at IS NULL)),
    CHECK (status <> 'REFUSED' OR justification IS NOT NULL)
);
CREATE UNIQUE INDEX suggestions_open_dock ON suggestions (dock_code) WHERE status = 'OPEN';
CREATE UNIQUE INDEX suggestions_open_visit ON suggestions (visit_id) WHERE status = 'OPEN';
CREATE INDEX suggestions_visit ON suggestions (visit_id, created_at);
CREATE INDEX suggestions_refused ON suggestions (decided_at) WHERE status = 'REFUSED';

-- Last known status of the orders, from orders.events.v1: a truck whose cargo is held does not take a dock.
CREATE TABLE order_status (
    order_number  text PRIMARY KEY CHECK (order_number ~ '^PED-[0-9]{4,10}$'),
    status        text NOT NULL CHECK (length(status) BETWEEN 1 AND 32),
    changed_at    timestamptz NOT NULL
);

-- Messages from the gate and dock readers already applied (the broker may deliver one again).
CREATE TABLE device_events (
    event_id     uuid PRIMARY KEY,
    device_id    text NOT NULL,
    read_at      timestamptz NOT NULL,
    received_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX device_events_received ON device_events (received_at);

CREATE TABLE rejected_messages (
    id           bigserial PRIMARY KEY,
    topic        text NOT NULL,
    reason       text NOT NULL,
    payload      text NOT NULL,
    received_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX rejected_messages_received ON rejected_messages (received_at);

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
REVOKE DELETE ON waiting_rules, docks, visits, dock_occupancies, visit_steps, wait_alerts, suggestions FROM yard_app;
REVOKE UPDATE ON waiting_rules, visit_steps, wait_alerts FROM yard_app;

-- migrate:down
DROP TABLE outbox, rejected_messages, device_events, order_status, suggestions, wait_alerts, visit_steps,
    dock_occupancies, visits, docks, waiting_rules;
DROP SEQUENCE visit_number;
