"""Acceptance tests of the audit trail (Etapa 5), against the running stack.

Spec acceptance test covered here: 10 (altering an audit record is detected by GET /verify at the exact
record). The tampering is done as the database superuser, with the append-only triggers bypassed: the
"whoever controls the database" of the threat model. Every change is undone at the end of the test.

The hash of a record is recomputed here in Python, independently of the Go service, from the columns
and the stored canonical JSON: both implementations must agree byte for byte."""

import hashlib
import json
from datetime import timezone

import httpx
import psycopg
import pytest

from helpers import auth, env, wait_until

pytestmark = pytest.mark.acceptance

AUDIT = "http://audit:8080"
GENESIS = "0" * 64
COLUMNS = ("seq, event_id::text, topic, kafka_partition, kafka_offset, event_type, source, subject, correlation_id::text, "
           "actor_kind, actor_id, actor_name, action, outcome, occurred_at, recorded_at, content, prev_hash, hash")


def verify(user: str = "qualidade.demo") -> dict:
    r = httpx.get(f"{AUDIT}/verify", headers=auth(user), timeout=70)
    assert r.status_code == 200, r.text
    return r.json()


def admin() -> psycopg.Connection:
    return psycopg.connect(host="postgres", user="postgres", password=env("POSTGRES_SUPERUSER_PASSWORD"),
                           dbname="audit", autocommit=True, connect_timeout=10)


def millis(ts) -> str:
    ts = ts.astimezone(timezone.utc)
    return ts.strftime("%Y-%m-%dT%H:%M:%S.") + f"{ts.microsecond // 1000:03d}Z"


def record_hash(row: tuple) -> str:
    """SHA-256(prev_hash || canonical JSON of the record), as in services/go/internal/audit/chain.go.
    Keys are ASCII and the only numbers are integers, so sorted json.dumps is the RFC 8785 form here;
    the stored event content is already canonical and goes in verbatim."""
    (seq, event_id, topic, partition, offset, type_, source, subject, corr, actor_kind, actor_id, actor_name, action,
     outcome, occurred_at, recorded_at, content, prev_hash, _hash) = row
    record = {"seq": seq, "eventId": event_id, "topic": topic, "partition": partition, "offset": offset, "type": type_,
              "source": source, "subject": subject, "correlationId": corr,
              "actor": {"kind": actor_kind, "id": actor_id, "name": actor_name}, "action": action, "outcome": outcome,
              "occurredAt": millis(occurred_at), "recordedAt": millis(recorded_at), "event": "\x00EVENT\x00"}
    text = json.dumps(record, sort_keys=True, separators=(",", ":"), ensure_ascii=False)
    text = text.replace(json.dumps("\x00EVENT\x00"), content, 1)
    return hashlib.sha256((prev_hash + text).encode("utf-8")).hexdigest()


def middle_record(db: psycopg.Connection) -> tuple:
    """A record in the middle of the chain, so that others come before and after it."""
    wait_until("pelo menos 20 registros na trilha",
               lambda: db.execute("SELECT coalesce(max(seq), 0) FROM audit_entries").fetchone()[0] >= 20, timeout=60)
    head, = db.execute("SELECT max(seq) FROM audit_entries").fetchone()
    return db.execute(f"SELECT {COLUMNS} FROM audit_entries WHERE seq = %s", (head // 2,)).fetchone()


def test_python_and_go_compute_the_same_hashes():
    with admin() as db:
        rows = db.execute(f"SELECT {COLUMNS} FROM audit_entries ORDER BY seq LIMIT 300").fetchall()
    assert rows, "trilha vazia"
    prev = GENESIS
    for row in rows:
        assert row[17] == prev, f"registro {row[0]}: elo com o anterior"
        assert record_hash(row) == row[18], f"registro {row[0]}: hash recalculado em Python difere do gravado em Go"
        prev = row[18]


def test_the_database_refuses_changes_to_the_trail():
    with psycopg.connect(host="postgres", user="audit_app", password=env("PG_AUDIT_APP_PASSWORD"), dbname="audit",
                         autocommit=True) as app:
        for sql in ("UPDATE audit_entries SET actor_name = 'x' WHERE seq = 1", "DELETE FROM audit_entries WHERE seq = 1",
                    "TRUNCATE audit_entries"):
            with pytest.raises(psycopg.errors.InsufficientPrivilege):
                app.execute(sql)
    with psycopg.connect(host="postgres", user="audit_owner", password=env("PG_AUDIT_OWNER_PASSWORD"), dbname="audit",
                         autocommit=True) as owner:
        with pytest.raises(psycopg.errors.InsufficientPrivilege, match="só recebe inserção"):
            owner.execute("UPDATE audit_entries SET actor_name = 'x' WHERE seq = 1")
        with pytest.raises(psycopg.errors.InsufficientPrivilege, match="só recebe inserção"):
            owner.execute("DELETE FROM audit_entries WHERE seq = 1")


def test_10_altered_record_is_found_at_the_exact_record():
    assert verify()["valid"], "a cadeia já estava quebrada antes do teste"
    with admin() as db:
        row = middle_record(db)
        seq, content = row[0], row[16]
        event = json.loads(content)
        event["data"]["adulterado"] = True
        tampered = json.dumps(event, sort_keys=True, separators=(",", ":"), ensure_ascii=False)
        db.execute("SET session_replication_role = replica")  # an administrator can switch the triggers off
        try:
            db.execute("UPDATE audit_entries SET content = %s WHERE seq = %s", (tampered, seq))
            result = verify()
            assert not result["valid"], result
            assert result["firstBroken"]["seq"] == seq, result
            assert result["firstBroken"]["kind"] == "ALTERED", result
            assert result["checked"] == seq - 1, result
        finally:
            db.execute("UPDATE audit_entries SET content = %s WHERE seq = %s", (content, seq))
            db.execute("SET session_replication_role = origin")
    assert verify()["valid"], "a cadeia não voltou a fechar depois de desfazer a alteração"


def test_10_altered_record_with_recalculated_hash_is_still_found():
    """A more careful attacker also recalculates the hash of the record changed: the next record still
    keeps the original hash, and the verification points to the changed record, not to the next one."""
    with admin() as db:
        row = middle_record(db)
        seq, content, original_hash = row[0], row[16], row[18]
        event = json.loads(content)
        event["subject"] = "ZONA-ADULTERADA"
        tampered = json.dumps(event, sort_keys=True, separators=(",", ":"), ensure_ascii=False)
        forged = list(row)
        forged[16] = tampered
        new_hash = record_hash(tuple(forged))
        db.execute("SET session_replication_role = replica")
        try:
            db.execute("UPDATE audit_entries SET content = %s, hash = %s WHERE seq = %s", (tampered, new_hash, seq))
            result = verify()
            assert not result["valid"], result
            assert result["firstBroken"]["seq"] == seq, result
            assert result["firstBroken"]["kind"] == "HASH_REWRITTEN", result
        finally:
            db.execute("UPDATE audit_entries SET content = %s, hash = %s WHERE seq = %s", (content, original_hash, seq))
            db.execute("SET session_replication_role = origin")
    assert verify()["valid"]


def test_10_deleted_record_is_found():
    with admin() as db:
        seq = middle_record(db)[0]
        db.execute("CREATE TEMP TABLE saved AS SELECT * FROM audit_entries WHERE seq = %s", (seq,))
        db.execute("SET session_replication_role = replica")
        try:
            db.execute("DELETE FROM audit_entries WHERE seq = %s", (seq,))
            result = verify()
            assert not result["valid"], result
            assert result["firstBroken"] == {**result["firstBroken"], "seq": seq, "kind": "MISSING"}, result
        finally:
            db.execute("INSERT INTO audit_entries SELECT * FROM saved")
            db.execute("SET session_replication_role = origin")
    assert verify()["valid"]


def test_only_quality_and_manager_search_and_verify_but_everyone_sees_the_timeline():
    entries = httpx.get(f"{AUDIT}/entries", params={"limit": 5}, headers=auth("gestor.demo"), timeout=10)
    assert entries.status_code == 200, entries.text
    corr = entries.json()["entries"][0]["correlationId"]
    for user, allowed in (("operador.demo", False), ("qualidade.demo", True), ("gestor.demo", True)):
        for path in ("/verify", "/entries", f"/entries/{entries.json()['entries'][0]['seq']}"):
            r = httpx.get(AUDIT + path, headers=auth(user), timeout=70)
            assert (r.status_code == 200) == allowed and r.status_code in (200, 403), (user, path, r.status_code)
        r = httpx.get(f"{AUDIT}/timeline/{corr}", headers=auth(user), timeout=10)
        assert r.status_code == 200 and r.json()["entries"], (user, r.status_code)


def test_every_service_reaches_the_trail_with_who_what_when_origin_and_content():
    with admin() as db:
        wait_until("eventos dos três serviços na trilha",
                   lambda: {r[0] for r in db.execute("SELECT DISTINCT source FROM audit_entries")} >=
                   {"/torre/telemetry", "/torre/inventory", "/torre/orders"}, timeout=90)
        missing = db.execute("""SELECT count(*) FROM audit_entries WHERE actor_id = '' OR actor_name = '' OR action = ''
                                OR content = '' OR source = ''""").fetchone()[0]
    assert missing == 0
