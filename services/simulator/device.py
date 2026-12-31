"""One MQTT client with its own credential: a sensor, a reader of the yard or a display."""

from __future__ import annotations

import json
import logging
from collections.abc import Callable

log = logging.getLogger("simulator")


def password_key(kind: str, device_id: str) -> str:
    """Environment variable with the device's password: cf01-s1 -> MQTT_SENSOR_CF01_S1_PASSWORD."""
    return f"MQTT_{kind}_{device_id.upper().replace('-', '_')}_PASSWORD"


class Device:
    def __init__(self, env: dict[str, str], username: str, password: str,
                 topic: str | None = None, on_message: Callable[[str, bytes], None] | None = None):
        self.username = username
        self.connected = False
        self._password = password
        self._host, self._port = env.get("MQTT_HOST", "mosquitto"), int(env.get("MQTT_PORT", "1883"))
        self._topic, self._on_message = topic, on_message
        self._client = None

    def start(self) -> None:
        """Connects, and keeps reconnecting by itself. Does nothing when already started."""
        if self._client is not None:
            return
        import paho.mqtt.client as mqtt

        client = mqtt.Client(mqtt.CallbackAPIVersion.VERSION2, client_id=f"sim-{self.username}",
                             protocol=mqtt.MQTTv311, clean_session=True)
        client.username_pw_set(self.username, self._password)

        def on_connect(c, userdata, flags, reason, props):
            self.connected = not reason.is_failure
            if reason.is_failure:
                log.warning("%s: conexão recusada (%s)", self.username, reason)
            elif self._topic:
                c.subscribe(self._topic, qos=1)

        def on_disconnect(c, userdata, flags, reason, props):
            self.connected = False

        client.on_connect, client.on_disconnect = on_connect, on_disconnect
        if self._on_message:
            client.on_message = lambda c, userdata, m: self._on_message(m.topic, m.payload)
        client.reconnect_delay_set(1, 10)
        client.connect_async(self._host, self._port, keepalive=30)
        client.loop_start()
        self._client = client

    def stop(self) -> bool:
        """Disconnects; True when it was started."""
        client, self._client = self._client, None
        if client is None:
            return False
        client.disconnect()
        client.loop_stop()
        self.connected = False
        return True

    def publish(self, topic: str, payload: dict) -> bool:
        """False when there is no connection: nothing is queued here."""
        client = self._client
        if client is None or not self.connected:
            return False
        client.publish(topic, json.dumps(payload), qos=1)
        return True
