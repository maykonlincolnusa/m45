#!/bin/sh
# Builds the hashed password file in a tmpfs at startup from environment variables, then starts mosquitto.
# Runs as the unprivileged mosquitto user; the root filesystem is read-only.
set -eu
umask 077
PASSWD=/mosquitto/run/passwd
: >"$PASSWD"

add_user() {
  user="$1"; pass="$2"
  [ -n "$pass" ] || { echo "mosquitto: missing password for $user" >&2; exit 1; }
  mosquitto_passwd -b "$PASSWD" "$user" "$pass"
}

add_user telemetry "${MQTT_TELEMETRY_PASSWORD:-}"
add_user probe "${MQTT_PROBE_PASSWORD:-}"
for sensor in ${MQTT_SENSORS:?MQTT_SENSORS is required}; do
  var="MQTT_SENSOR_$(echo "$sensor" | tr 'a-z-' 'A-Z_')_PASSWORD"
  eval "pass=\${$var:-}"
  add_user "$sensor" "$pass"
done
echo "mosquitto: $(wc -l <"$PASSWD" | tr -d ' ') credentials loaded"
exec /usr/sbin/mosquitto -c /mosquitto/config/mosquitto.conf
