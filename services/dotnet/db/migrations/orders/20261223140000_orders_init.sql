-- migrate:up

-- New orders created through the API get numbers from here (the seed uses PED-000101 onwards).
CREATE SEQUENCE order_number_seq START 500001;

-- Orders of the fictitious warehouse. Stock itself lives in the inventory service: here only the
-- allocation the inventory returned (lot, position, quantity) is kept, to know which orders a
-- quarantine affects.
CREATE TABLE orders (
    id              uuid PRIMARY KEY,
    number          text NOT NULL UNIQUE CHECK (number ~ '^PED-[0-9]{4,10}$'),
    owner_id        text NOT NULL CHECK (owner_id ~ '^DEP-[A-Z0-9]{2,16}$'),
    destination     jsonb NOT NULL,
    dock_code       text CHECK (dock_code ~ '^DOCA-[0-9]{2}$'),
    status          text NOT NULL CHECK (status IN ('CREATED', 'RESERVED', 'PICKING', 'READY', 'SHIPPED', 'BLOCKED', 'CANCELLED')),
    -- Status to return to when every quarantine that blocked the order is released.
    status_before_block text CHECK (status_before_block IN ('RESERVED', 'PICKING', 'READY')),
    block_code      text CHECK (block_code IN ('QUARANTINE', 'INSUFFICIENT_STOCK')),
    reservation_id  uuid,
    -- Increments on every change: optimistic check for concurrent actions on the same order.
    version         integer NOT NULL DEFAULT 1,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    shipped_at      timestamptz,
    CHECK ((status = 'BLOCKED') = (block_code IS NOT NULL))
);
CREATE INDEX orders_status ON orders (status);

CREATE TABLE order_lines (
    order_id    uuid NOT NULL REFERENCES orders (id),
    product_sku text NOT NULL,
    quantity    integer NOT NULL CHECK (quantity > 0),
    PRIMARY KEY (order_id, product_sku)
);

-- Current allocation (replaced on reallocation; the history is in order_events and in the audit trail).
CREATE TABLE order_allocations (
    order_id      uuid NOT NULL REFERENCES orders (id),
    lot_id        uuid NOT NULL,
    lot_number    text NOT NULL,
    position_code text NOT NULL,
    quantity      integer NOT NULL CHECK (quantity > 0),
    expires_on    date NOT NULL,
    PRIMARY KEY (order_id, lot_id, position_code)
);
CREATE INDEX order_allocations_stock ON order_allocations (lot_id, position_code);

-- Quarantines (inventory holds) blocking an order, and their outcome.
-- lot/position/excursion are known when the block comes from QuarantineApplied; a block that comes from a
-- refused shipment (gRPC) only knows the hold ids.
CREATE TABLE order_blocks (
    order_id      uuid NOT NULL REFERENCES orders (id),
    hold_id       uuid NOT NULL,
    excursion_id  uuid,
    lot_id        uuid,
    position_code text,
    status       text NOT NULL CHECK (status IN ('OPEN', 'RELEASED', 'REJECTED')),
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (order_id, hold_id)
);
CREATE INDEX order_blocks_hold ON order_blocks (hold_id);

-- Status history, append-only.
CREATE TABLE order_events (
    id          bigserial PRIMARY KEY,
    order_id    uuid NOT NULL REFERENCES orders (id),
    from_status text,
    to_status   text NOT NULL,
    reason      jsonb,
    actor_kind  text NOT NULL CHECK (actor_kind IN ('user', 'system')),
    actor_id    text NOT NULL,
    actor_name  text NOT NULL,
    at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX order_events_order ON order_events (order_id, id);
REVOKE UPDATE, DELETE, TRUNCATE ON order_events FROM orders_app;

CREATE TABLE processed_events (
    consumer        text NOT NULL,
    event_id        uuid NOT NULL,
    event_type      text NOT NULL,
    topic           text NOT NULL,
    kafka_partition integer NOT NULL,
    kafka_offset    bigint NOT NULL,
    processed_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (consumer, event_id)
);

CREATE TABLE outbox (
    seq          bigserial PRIMARY KEY,
    topic        text NOT NULL,
    message_key  text NOT NULL,
    payload      jsonb NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    published_at timestamptz
);
CREATE INDEX outbox_pending ON outbox (seq) WHERE published_at IS NULL;

CREATE TABLE seed_loads (
    version   integer PRIMARY KEY,
    loaded_at timestamptz NOT NULL DEFAULT now()
);

-- migrate:down

DROP TABLE seed_loads, outbox, processed_events, order_events, order_blocks, order_allocations, order_lines, orders;
DROP SEQUENCE order_number_seq;
