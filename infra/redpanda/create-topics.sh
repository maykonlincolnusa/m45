#!/bin/bash
# Creates the 7 topics. Idempotent. Only standard Kafka features:
# delete cleanup policy (no compaction), 7-day retention (Event Hubs Standard max), no transactions.
set -euo pipefail

BROKERS="${KAFKA_BROKERS:-redpanda:9092}"
ADMIN="${REDPANDA_ADMIN:-redpanda:9644}"
PARTITIONS="${TOPIC_PARTITIONS:-3}"
RETENTION_MS=604800000
TOPICS="telemetry.events.v1 inventory.events.v1 orders.events.v1 yard.events.v1 alerts.events.v1 audit.actions.v1 dlq.v1"

rpk_() { rpk -X brokers="$BROKERS" -X admin.hosts="$ADMIN" "$@"; }

echo "kafka-init: disabling automatic topic creation (Event Hubs does not rely on it either)"
rpk_ cluster config set auto_create_topics_enabled false

existing="$(rpk_ topic list --format json | grep -o '"name":"[^"]*"' | cut -d'"' -f4 || true)"
for t in $TOPICS; do
  if printf '%s\n' "$existing" | grep -qx "$t"; then
    echo "kafka-init: topic $t already exists"
  else
    rpk_ topic create "$t" -p "$PARTITIONS" -r 1 \
      -c cleanup.policy=delete -c retention.ms="$RETENTION_MS"
  fi
done
rpk_ topic list
echo "kafka-init: done"
