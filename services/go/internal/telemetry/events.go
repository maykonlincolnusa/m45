package telemetry

import (
	"math"
	"time"

	"torre.example/services/internal/platform"
)

const (
	Topic  = "telemetry.events.v1"
	Source = "/torre/telemetry"

	TypeExcursionOpened = "torre.telemetry.excursion.opened.v1"
	TypeExcursionClosed = "torre.telemetry.excursion.closed.v1"
	TypeSensorStatus    = "torre.telemetry.sensor.status.changed.v1"
	TypeDivergence      = "torre.telemetry.divergence.changed.v1"
	TypeZoneSnapshot    = "torre.telemetry.zone.snapshot.v1"
)

// Data payloads of telemetry.events.v1 (contracts/events/telemetry.events.v1.schema.json).

type EventProfile struct {
	Name                 string  `json:"name"`
	MinC                 float64 `json:"minC"`
	MaxC                 float64 `json:"maxC"`
	MaxOutOfRangeSeconds int     `json:"maxOutOfRangeSeconds"`
}

type ExcursionOpened struct {
	ExcursionID       string       `json:"excursionId"`
	ZoneCode          string       `json:"zoneCode"`
	Profile           EventProfile `json:"profile"`
	FirstOutOfRangeAt string       `json:"firstOutOfRangeAt"`
	OpenedAt          string       `json:"openedAt"`
	PeakC             float64      `json:"peakC"`
	SensorIDs         []string     `json:"sensorIds"`
}

type ExcursionClosed struct {
	ExcursionID      string  `json:"excursionId"`
	ZoneCode         string  `json:"zoneCode"`
	OpenedAt         string  `json:"openedAt"`
	BackInRangeSince string  `json:"backInRangeSince"`
	ClosedAt         string  `json:"closedAt"`
	PeakC            float64 `json:"peakC"`
	DurationSeconds  int64   `json:"durationSeconds"` // from first out-of-range reading to back in range
}

type SensorStatusChanged struct {
	SensorID           string  `json:"sensorId"`
	ZoneCode           string  `json:"zoneCode"`
	Status             string  `json:"status"`
	PreviousStatus     string  `json:"previousStatus"`
	LastReadingAt      *string `json:"lastReadingAt"`
	ChangedAt          string  `json:"changedAt"`
	CalibrationExpired bool    `json:"calibrationExpired"`
}

type DivergenceReading struct {
	SensorID string  `json:"sensorId"`
	Celsius  float64 `json:"celsius"`
}

type DivergenceChanged struct {
	ZoneCode  string              `json:"zoneCode"`
	State     string              `json:"state"` // ACTIVE or CLEARED
	Readings  []DivergenceReading `json:"readings"`
	DeltaC    float64             `json:"deltaC"`
	LimitC    float64             `json:"limitC"`
	ChangedAt string              `json:"changedAt"`
}

type SnapshotSensor struct {
	SensorID           string   `json:"sensorId"`
	Status             string   `json:"status"`
	Celsius            *float64 `json:"celsius"`
	SensorTime         *string  `json:"sensorTime"`
	CalibrationExpired bool     `json:"calibrationExpired"`
}

type ZoneSnapshot struct {
	ZoneCode        string           `json:"zoneCode"`
	At              string           `json:"at"`
	Status          string           `json:"status"`
	Sensors         []SnapshotSensor `json:"sensors"`
	OpenExcursionID *string          `json:"openExcursionId"`
}

func eventProfile(p Profile) EventProfile {
	return EventProfile{Name: p.Name, MinC: p.MinC, MaxC: p.MaxC, MaxOutOfRangeSeconds: int(p.MaxOut / time.Second)}
}

func ts(t time.Time) string { return platform.Timestamp(t) }

func tsPtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := ts(*t)
	return &s
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

func snapshotSensors(views []SensorView) []SnapshotSensor {
	out := make([]SnapshotSensor, 0, len(views))
	for _, v := range views {
		s := SnapshotSensor{SensorID: v.SensorID, Status: v.Status, CalibrationExpired: v.CalibrationExpired}
		if v.Status == "OK" {
			c := round2(*v.Celsius)
			s.Celsius, s.SensorTime = &c, tsPtr(v.SensorTime)
		}
		out = append(out, s)
	}
	return out
}
