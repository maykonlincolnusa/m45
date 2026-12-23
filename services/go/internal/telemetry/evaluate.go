// Package telemetry implements the telemetry service: sensor readings over MQTT, excursions,
// NO_SIGNAL and divergence, with events written to a transactional outbox.
package telemetry

import (
	"math"
	"sort"
	"time"
)

// Profile holds demonstration parameters for a zone, not regulatory limits.
type Profile struct {
	Name          string
	MinC, MaxC    float64
	MaxOut        time.Duration // time out of range before an excursion opens (and in range before it closes)
	NoSignalAfter time.Duration // no reading for this long means NO_SIGNAL
}

func (p Profile) Out(c float64) bool { return c < p.MinC || c > p.MaxC }

// deviation is how far a value is outside the range (<= 0 when inside).
func (p Profile) deviation(c float64) float64 { return math.Max(p.MinC-c, c-p.MaxC) }

// Reading as used by the rules: the sensor clock is what counts; ReceivedAt only feeds NO_SIGNAL.
type Reading struct {
	SensorID   string
	SensorTime time.Time
	ReceivedAt time.Time
	Celsius    float64
}

// Run is the most recent uninterrupted period in which the zone was out of range (Out) or in range.
type Run struct {
	Known                bool      // false when there is no reading at all
	Out                  bool      // true: out of range
	Since                time.Time // sensor time of the first reading of the run
	Last                 time.Time // sensor time of the last reading
	Peak                 float64   // reading furthest outside the range (only for Out runs)
	OutSensors           []string  // sensors that reported an out-of-range value in this run
	StartsAtFirstReading bool      // the run began at the first reading given: it may have started earlier
}

func (r Run) Duration() time.Duration { return r.Last.Sub(r.Since) }

// TrailingRun replays the readings in sensor-time order (late and out-of-order arrivals included)
// and returns the run that is still going on at the last reading.
//
// Conservative rule: at each reading, the zone is out of range if ANY sensor with a recent value
// (within NoSignalAfter of that instant) is out of range. A zone is back in range only when every
// recent value is in range.
func TrailingRun(readings []Reading, p Profile) Run {
	rs := make([]Reading, len(readings))
	copy(rs, readings)
	sort.SliceStable(rs, func(i, j int) bool {
		if rs[i].SensorTime.Equal(rs[j].SensorTime) {
			return rs[i].SensorID < rs[j].SensorID
		}
		return rs[i].SensorTime.Before(rs[j].SensorTime)
	})

	latest := map[string]Reading{}
	var run Run
	for i, r := range rs {
		latest[r.SensorID] = r
		out := false
		for _, v := range latest {
			if r.SensorTime.Sub(v.SensorTime) <= p.NoSignalAfter && p.Out(v.Celsius) {
				out = true
				break
			}
		}
		if !run.Known || out != run.Out {
			run = Run{Known: true, Out: out, Since: r.SensorTime, StartsAtFirstReading: i == 0, Peak: math.NaN()}
			if out {
				// The zone was in range (or unknown) before, so this reading is what made it out.
				run.addOut(r, p)
			}
		} else if out && p.Out(r.Celsius) {
			run.addOut(r, p)
		}
		run.Last = r.SensorTime
	}
	return run
}

func (r *Run) addOut(v Reading, p Profile) {
	if math.IsNaN(r.Peak) || p.deviation(v.Celsius) > p.deviation(r.Peak) {
		r.Peak = v.Celsius
	}
	for _, s := range r.OutSensors {
		if s == v.SensorID {
			return
		}
	}
	r.OutSensors = append(r.OutSensors, v.SensorID)
	sort.Strings(r.OutSensors)
}

// Decision for one zone. Only one excursion per zone at a time.
type Decision int

const (
	Keep Decision = iota
	OpenExcursion
	CloseExcursion
)

// Decide opens when the zone has been out of range for MaxOut (an isolated reading never opens)
// and closes only after it has been back in range for the same time.
func Decide(run Run, hasOpen bool, p Profile) Decision {
	if !run.Known || run.Duration() < p.MaxOut {
		return Keep
	}
	switch {
	case !hasOpen && run.Out:
		return OpenExcursion
	case hasOpen && !run.Out:
		return CloseExcursion
	}
	return Keep
}

// SensorView is the current situation of one sensor.
type SensorView struct {
	SensorID           string
	Status             string // OK or NO_SIGNAL
	Celsius            *float64
	SensorTime         *time.Time
	LastSensorTime     *time.Time // sensor time of the last reading, even when NO_SIGNAL
	LastReceivedAt     *time.Time
	CalibrationExpired bool
}

// SensorsNow derives each sensor's status. A sensor with no reading received within NoSignalAfter
// is NO_SIGNAL and its temperature is reported as unknown (nil), never as a normal value.
func SensorsNow(sensorIDs []string, readings []Reading, p Profile, now time.Time, calibrationExpired map[string]bool) []SensorView {
	latestBySensorTime := map[string]Reading{}
	lastReceived := map[string]time.Time{}
	for _, r := range readings {
		if cur, ok := latestBySensorTime[r.SensorID]; !ok || r.SensorTime.After(cur.SensorTime) {
			latestBySensorTime[r.SensorID] = r
		}
		if r.ReceivedAt.After(lastReceived[r.SensorID]) {
			lastReceived[r.SensorID] = r.ReceivedAt
		}
	}
	out := make([]SensorView, 0, len(sensorIDs))
	for _, id := range sensorIDs {
		v := SensorView{SensorID: id, Status: "NO_SIGNAL", CalibrationExpired: calibrationExpired[id]}
		if rcv, ok := lastReceived[id]; ok {
			r := latestBySensorTime[id]
			last := r.SensorTime
			v.LastReceivedAt, v.LastSensorTime = &rcv, &last
			if now.Sub(rcv) <= p.NoSignalAfter {
				c, t := r.Celsius, r.SensorTime
				v.Status, v.Celsius, v.SensorTime = "OK", &c, &t
			}
		}
		out = append(out, v)
	}
	return out
}

// ZoneStatus: EXCURSION > OUT_OF_RANGE > NO_SIGNAL > NORMAL. Missing data is never NORMAL.
func ZoneStatus(sensors []SensorView, hasOpen bool, p Profile) string {
	if hasOpen {
		return "EXCURSION"
	}
	noSignal := len(sensors) == 0
	for _, s := range sensors {
		if s.Status == "OK" && p.Out(*s.Celsius) {
			return "OUT_OF_RANGE"
		}
		if s.Status != "OK" {
			noSignal = true
		}
	}
	if noSignal {
		return "NO_SIGNAL"
	}
	return "NORMAL"
}

// Divergence compares the current values of the sensors that have signal. It needs at least two.
// Hysteresis: it becomes active above the limit and clears only at or below 80% of it.
func Divergence(sensors []SensorView, limit float64, wasActive bool) (active bool, delta float64, ok bool) {
	var vals []float64
	for _, s := range sensors {
		if s.Status == "OK" {
			vals = append(vals, *s.Celsius)
		}
	}
	if len(vals) < 2 {
		return wasActive, 0, false
	}
	lo, hi := vals[0], vals[0]
	for _, v := range vals[1:] {
		lo, hi = math.Min(lo, v), math.Max(hi, v)
	}
	delta = math.Round((hi-lo)*100) / 100
	if wasActive {
		return delta > limit*0.8, delta, true
	}
	return delta > limit, delta, true
}
