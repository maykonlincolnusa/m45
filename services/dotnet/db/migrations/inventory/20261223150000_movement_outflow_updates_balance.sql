-- migrate:up

-- An outflow (negative delta) only updates the existing balance. With INSERT ... ON CONFLICT, PostgreSQL
-- checks the CHECK constraints of the proposed row (on_hand = delta < 0) before resolving the conflict,
-- so every outflow was refused. An outflow without a balance row is an error, never a new negative row.
CREATE OR REPLACE FUNCTION apply_movement() RETURNS trigger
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
    IF NEW.quantity_delta > 0 THEN
        INSERT INTO stock_balances (lot_id, position_code, on_hand)
        VALUES (NEW.lot_id, NEW.position_code, NEW.quantity_delta)
        ON CONFLICT (lot_id, position_code) DO UPDATE SET on_hand = stock_balances.on_hand + EXCLUDED.on_hand;
    ELSE
        -- The CHECK constraints (on_hand >= 0, reserved <= on_hand) refuse a balance that would go negative.
        UPDATE stock_balances SET on_hand = on_hand + NEW.quantity_delta
         WHERE lot_id = NEW.lot_id AND position_code = NEW.position_code;
        IF NOT FOUND THEN
            RAISE EXCEPTION 'sem saldo do lote na posição %', NEW.position_code USING ERRCODE = 'check_violation';
        END IF;
    END IF;
    RETURN NEW;
END $$;

-- migrate:down

CREATE OR REPLACE FUNCTION apply_movement() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    product_condition text;
    zone_condition    text;
BEGIN
    SELECT p.storage_condition INTO product_condition
      FROM lots l JOIN products p ON p.sku = l.product_sku WHERE l.id = NEW.lot_id;
    SELECT z.storage_condition INTO zone_condition
      FROM positions pos JOIN zones z ON z.code = pos.zone_code WHERE pos.code = NEW.position_code;
    IF NEW.quantity_delta > 0 AND product_condition IS DISTINCT FROM zone_condition THEN
        RAISE EXCEPTION 'o produto exige %, a posição % oferece %', product_condition, NEW.position_code, zone_condition
            USING ERRCODE = 'check_violation';
    END IF;
    INSERT INTO stock_balances (lot_id, position_code, on_hand)
    VALUES (NEW.lot_id, NEW.position_code, NEW.quantity_delta)
    ON CONFLICT (lot_id, position_code) DO UPDATE SET on_hand = stock_balances.on_hand + EXCLUDED.on_hand;
    RETURN NEW;
END $$;
