package telemetry

import (
	"errors"
	"testing"
	"time"
)

func TestParseValidatesEveryField(t *testing.T) {
	in := &Ingest{Reg: &Registry{SensorZone: map[string]string{"cf01-s1": "CF-01", "cf01-s2": "CF-01"}}}
	now := time.Date(2026, 12, 23, 13, 0, 0, 0, time.UTC)
	topic := "torre/v1/sensors/cf01-s1/reading"

	r, seq, err := in.Parse(topic, []byte(`{"sensorId":"cf01-s1","sensorTime":"2026-12-23T12:59:58.123Z","celsius":5.126,"seq":7}`), now)
	if err != nil || r.Celsius != 5.13 || seq != 7 || r.SensorTime.Nanosecond() != 123_000_000 || !r.ReceivedAt.Equal(now) {
		t.Fatalf("valid reading: %+v seq=%d err=%v", r, seq, err)
	}

	bad := []struct{ name, topic, body string }{
		{"payload names another sensor", topic, `{"sensorId":"cf01-s2","sensorTime":"2026-12-23T12:59:58Z","celsius":5,"seq":1}`},
		{"unknown sensor", "torre/v1/sensors/xx-99/reading", `{"sensorId":"xx-99","sensorTime":"2026-12-23T12:59:58Z","celsius":5,"seq":1}`},
		{"unknown field", topic, `{"sensorId":"cf01-s1","sensorTime":"2026-12-23T12:59:58Z","celsius":5,"seq":1,"x":1}`},
		{"missing celsius", topic, `{"sensorId":"cf01-s1","sensorTime":"2026-12-23T12:59:58Z","seq":1}`},
		{"celsius out of physical range", topic, `{"sensorId":"cf01-s1","sensorTime":"2026-12-23T12:59:58Z","celsius":120,"seq":1}`},
		{"not UTC", topic, `{"sensorId":"cf01-s1","sensorTime":"2026-12-23T09:59:58-03:00","celsius":5,"seq":1}`},
		{"clock in the future", topic, `{"sensorId":"cf01-s1","sensorTime":"2026-12-23T13:05:00Z","celsius":5,"seq":1}`},
		{"older than 24 h", topic, `{"sensorId":"cf01-s1","sensorTime":"2026-12-21T13:00:00Z","celsius":5,"seq":1}`},
		{"two objects", topic, `{"sensorId":"cf01-s1","sensorTime":"2026-12-23T12:59:58Z","celsius":5,"seq":1}{}`},
		{"wrong topic", "torre/v1/sensors/cf01-s1/other", `{}`},
		{"negative seq", topic, `{"sensorId":"cf01-s1","sensorTime":"2026-12-23T12:59:58Z","celsius":5,"seq":-1}`},
	}
	for _, b := range bad {
		_, _, err := in.Parse(b.topic, []byte(b.body), now)
		var rej errRejected
		if !errors.As(err, &rej) {
			t.Errorf("%s: accepted (err=%v)", b.name, err)
		}
	}
}
