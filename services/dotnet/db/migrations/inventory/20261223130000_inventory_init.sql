-- migrate:up

-- Registry (loaded from seed/warehouse.json on the first start).
CREATE TABLE owners (
    id   text PRIMARY KEY CHECK (id ~ '^DEP-[A-Z0-9]{2,16}$'),
    name text NOT NULL,
    size text NOT NULL CHECK (size IN ('LARGE', 'MEDIUM', 'SMALL'))
);

-- Storage condition required by a product and offered by a zone (docs/decisoes/0004).
CREATE TABLE storage_conditions (
    code  text PRIMARY KEY,
    name  text NOT NULL,
    min_c numeric(5,2) NOT NULL,
    max_c numeric(5,2) NOT NULL
);

CREATE TABLE zones (
    code              text PRIMARY KEY,
    name              text NOT NULL,
    storage_condition text NOT NULL REFERENCES storage_conditions (code)
);

-- Position = zone, aisle, bay, level (docs/decisoes/0007).
CREATE TABLE positions (
    code      text PRIMARY KEY,
    zone_code text NOT NULL REFERENCES zones (code),
    aisle     text NOT NULL,
    bay       integer NOT NULL CHECK (bay >= 1),
    level     integer NOT NULL CHECK (level >= 1),
    UNIQUE (zone_code, aisle, bay, level)
);

CREATE TABLE products (
    sku               text PRIMARY KEY,
    name              text NOT NULL,
    presentation      text NOT NULL,
    unit              text NOT NULL,
    storage_condition text NOT NULL REFERENCES storage_conditions (code)
);

CREATE TABLE lots (
    id              uuid PRIMARY KEY,
    number          text NOT NULL,
    product_sku     text NOT NULL REFERENCES products (sku),
    owner_id        text NOT NULL REFERENCES owners (id),
    manufactured_on date NOT NULL,
    expires_on      date NOT NULL,
    UNIQUE (product_sku, number),
    CHECK (manufactured_on < expires_on)
);

-- Balance per lot and position. Maintained ONLY by the movement ledger trigger below; the service
-- role may change just the reserved column. The database guarantees a balance is never negative.
CREATE TABLE stock_balances (
    lot_id        uuid NOT NULL REFERENCES lots (id),
    position_code text NOT NULL REFERENCES positions (code),
    on_hand       integer NOT NULL DEFAULT 0 CHECK (on_hand >= 0),
    reserved      integer NOT NULL DEFAULT 0 CHECK (reserved >= 0),
    PRIMARY KEY (lot_id, position_code),
    CHECK (reserved <= on_hand)
);

-- Movement ledger: insert only. A correction is a new movement.
CREATE TABLE movements (
    id               uuid PRIMARY KEY,
    type             text NOT NULL CHECK (type IN ('RECEIPT', 'SHIPMENT', 'ADJUSTMENT', 'TRANSFER_IN', 'TRANSFER_OUT')),
    lot_id           uuid NOT NULL REFERENCES lots (id),
    position_code    text NOT NULL REFERENCES positions (code),
    quantity_delta   integer NOT NULL CHECK (quantity_delta <> 0),
    reference_kind   text NOT NULL CHECK (reference_kind IN ('ORDER', 'SEED', 'CORRECTION', 'TRANSFER')),
    reference_id     text NOT NULL,
    recorded_at      timestamptz NOT NULL DEFAULT now(),
    recorded_by_kind text NOT NULL CHECK (recorded_by_kind IN ('user', 'system')),
    recorded_by_id   text NOT NULL,
    recorded_by_name text NOT NULL,
    correlation_id   uuid
);
CREATE INDEX movements_position_time ON movements (position_code, recorded_at);
CREATE INDEX movements_lot ON movements (lot_id, recorded_at);

CREATE FUNCTION apply_movement() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    product_condition text;
    zone_condition    text;
BEGIN
    SELECT p.storage_condition INTO product_condition
      FROM lots l JOIN products p ON p.sku = l.product_sku WHERE l.id = NEW.lot_id;
    SELECT z.storage_condition INTO zone_condition
      FROM positions pos JOIN zones z ON z.code = pos.zone_code WHERE pos.code = NEW.position_code;
    -- A refrigerated product cannot be put in a dry zone (and vice versa).
    IF NEW.quantity_delta > 0 AND product_condition IS DISTINCT FROM zone_condition THEN
        RAISE EXCEPTION 'o produto exige %, a posição % oferece %', product_condition, NEW.position_code, zone_condition
            USING ERRCODE = 'check_violation';
    END IF;
    INSERT INTO stock_balances (lot_id, position_code, on_hand)
    VALUES (NEW.lot_id, NEW.position_code, NEW.quantity_delta)
    ON CONFLICT (lot_id, position_code) DO UPDATE SET on_hand = stock_balances.on_hand + EXCLUDED.on_hand;
    RETURN NEW;
END $$;

CREATE TRIGGER movements_apply AFTER INSERT ON movements FOR EACH ROW EXECUTE FUNCTION apply_movement();

CREATE FUNCTION forbid_ledger_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'o livro de movimentações só recebe inserção; corrija com uma nova movimentação'
        USING ERRCODE = 'insufficient_privilege';
END $$;

CREATE TRIGGER movements_append_only BEFORE UPDATE OR DELETE ON movements
    FOR EACH ROW EXECUTE FUNCTION forbid_ledger_change();
CREATE TRIGGER movements_no_truncate BEFORE TRUNCATE ON movements
    FOR EACH STATEMENT EXECUTE FUNCTION forbid_ledger_change();

REVOKE UPDATE, DELETE, TRUNCATE ON movements FROM inventory_app;
REVOKE INSERT, UPDATE, DELETE, TRUNCATE ON stock_balances FROM inventory_app;
GRANT UPDATE (reserved) ON stock_balances TO inventory_app;

-- Excursions as received from telemetry (for the quality queue and the timeline).
CREATE TABLE excursions (
    id                    uuid PRIMARY KEY,
    zone_code             text NOT NULL REFERENCES zones (code),
    first_out_of_range_at timestamptz NOT NULL,
    opened_at             timestamptz NOT NULL,
    peak_c                numeric(5,2) NOT NULL,
    back_in_range_since   timestamptz,
    closed_at             timestamptz
);

-- Quarantine hold: the balance of a lot in a position of the affected zone. Only a person with the
-- quality profile releases or rejects it, with a justification. The end of the excursion releases nothing.
CREATE TABLE holds (
    id               uuid PRIMARY KEY,
    excursion_id     uuid NOT NULL REFERENCES excursions (id),
    zone_code        text NOT NULL REFERENCES zones (code),
    lot_id           uuid NOT NULL REFERENCES lots (id),
    position_code    text NOT NULL REFERENCES positions (code),
    quantity         integer NOT NULL CHECK (quantity > 0),
    reason           text NOT NULL CHECK (reason = 'TEMPERATURE_EXCURSION'),
    status           text NOT NULL CHECK (status IN ('OPEN', 'RELEASED', 'REJECTED')),
    applied_at       timestamptz NOT NULL,
    justification    text,
    decided_by_id    text,
    decided_by_name  text,
    decided_at       timestamptz,
    UNIQUE (excursion_id, lot_id, position_code),
    CHECK ((status = 'OPEN') = (decided_at IS NULL)),
    CHECK (status = 'OPEN' OR (char_length(btrim(justification)) >= 10 AND decided_by_id IS NOT NULL))
);
CREATE INDEX holds_blocking ON holds (lot_id, position_code) WHERE status IN ('OPEN', 'REJECTED');
CREATE INDEX holds_excursion ON holds (excursion_id);

-- A decision is final.
CREATE FUNCTION holds_decide_once() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.status <> 'OPEN' THEN
        RAISE EXCEPTION 'esta quarentena já foi decidida (%)', OLD.status USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.excursion_id <> OLD.excursion_id OR NEW.lot_id <> OLD.lot_id OR NEW.position_code <> OLD.position_code
       OR NEW.quantity <> OLD.quantity THEN
        RAISE EXCEPTION 'só a decisão de uma quarentena pode mudar' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER holds_decide_once BEFORE UPDATE ON holds FOR EACH ROW EXECUTE FUNCTION holds_decide_once();
REVOKE DELETE, TRUNCATE ON holds FROM inventory_app;

-- Lot that left between the first out-of-range reading and the quarantine.
CREATE TABLE shipment_flags (
    id                    uuid PRIMARY KEY,
    excursion_id          uuid NOT NULL REFERENCES excursions (id),
    zone_code             text NOT NULL,
    movement_id           uuid NOT NULL REFERENCES movements (id),
    order_id              uuid NOT NULL,
    lot_id                uuid NOT NULL REFERENCES lots (id),
    quantity              integer NOT NULL CHECK (quantity > 0),
    shipped_at            timestamptz NOT NULL,
    first_out_of_range_at timestamptz NOT NULL,
    UNIQUE (excursion_id, movement_id)
);

-- Reservations made by orders through gRPC (FEFO).
CREATE TABLE reservations (
    id         uuid PRIMARY KEY,
    order_id   uuid NOT NULL,
    owner_id   text NOT NULL REFERENCES owners (id),
    status     text NOT NULL CHECK (status IN ('ACTIVE', 'RELEASED', 'SHIPPED')),
    dock_code  text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX reservations_one_active_per_order ON reservations (order_id) WHERE status = 'ACTIVE';

CREATE TABLE reservation_lines (
    reservation_id uuid NOT NULL REFERENCES reservations (id),
    lot_id         uuid NOT NULL REFERENCES lots (id),
    position_code  text NOT NULL REFERENCES positions (code),
    quantity       integer NOT NULL CHECK (quantity > 0),
    PRIMARY KEY (reservation_id, lot_id, position_code)
);

-- gRPC idempotency: the same key returns the stored response and never applies twice.
CREATE TABLE grpc_requests (
    idempotency_key text PRIMARY KEY CHECK (char_length(idempotency_key) BETWEEN 8 AND 128),
    method          text NOT NULL,
    response        bytea NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now()
);

-- Idempotent consumer: one row per event handled (same transaction as its effect).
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

DROP TABLE seed_loads, outbox, processed_events, grpc_requests, reservation_lines, reservations,
    shipment_flags, holds, excursions, movements, stock_balances, lots, products, positions, zones,
    storage_conditions, owners;
DROP FUNCTION holds_decide_once();
DROP FUNCTION forbid_ledger_change();
DROP FUNCTION apply_movement();
