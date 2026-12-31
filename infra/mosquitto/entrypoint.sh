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
add_user yard "${MQTT_YARD_PASSWORD:-}"
add_user yard-board "${MQTT_YARD_BOARD_PASSWORD:-}"
# add_devices <prefix> <id>...: the password of cf01-s1 is in <prefix>_CF01_S1_PASSWORD
add_devices() {
  prefix="$1"; shift
  for device in "$@"; do
    var="${prefix}_$(echo "$device" | tr 'a-z-' 'A-Z_')_PASSWORD"
    eval "pass=\${$var:-}"
    add_user "$device" "$pass"
  done
}
add_devices MQTT_SENSOR ${MQTT_SENSORS:?MQTT_SENSORS is required}
add_devices MQTT_READER ${MQTT_READERS:?MQTT_READERS is required}
echo "mosquitto: $(wc -l <"$PASSWD" | tr -d ' ') credentials loaded"
exec /usr/sbin/mosquitto -c /mosquitto/config/mosquitto.conf
