package telemetry

import (
	"math"
	"testing"
	"time"
)

var demo = Profile{Name: "demo", MinC: 2, MaxC: 8, MaxOut: 30 * time.Second, NoSignalAfter: 20 * time.Second}

var t0 = time.Date(2026, 12, 23, 13, 0, 0, 0, time.UTC)

// series builds readings for two sensors every 2 s from t0, using f(seconds) for the value.
func series(seconds int, f func(s int) float64) []Reading {
	var rs []Reading
	for s := 0; s <= seconds; s += 2 {
		at := t0.Add(time.Duration(s) * time.Second)
		rs = append(rs,
			Reading{SensorID: "cf01-s1", SensorTime: at, ReceivedAt: at, Celsius: f(s)},
			Reading{SensorID: "cf01-s2", SensorTime: at.Add(time.Second), ReceivedAt: at.Add(time.Second), Celsius: f(s) + 0.1})
	}
	return rs
}

func TestShortSpikeDoesNotOpen(t *testing.T) {
	// Door open: about 12 s above 8 °C, then back to 5 °C.
	rs := series(120, func(s int) float64 {
		if s >= 40 && s < 52 {
			return 10.4
		}
		return 5
	})
	for i := range rs {
		if got := Decide(TrailingRun(rs[:i+1], demo), false, demo); got != Keep {
			t.Fatalf("excursion opened at reading %d (%v)", i, rs[i].SensorTime)
		}
	}
}

func TestSustainedOutOfRangeOpensAfterMaxOut(t *testing.T) {
	rs := series(80, func(s int) float64 {
		if s >= 10 {
			return 11.8
		}
		return 5
	})
	openedAt := -1
	for i := range rs {
		if Decide(TrailingRun(rs[:i+1], demo), false, demo) == OpenExcursion {
			openedAt = i
			break
		}
	}
	if openedAt < 0 {
		t.Fatal("excursion never opened")
	}
	run := TrailingRun(rs[:openedAt+1], demo)
	if !run.Since.Equal(t0.Add(10 * time.Second)) {
		t.Errorf("first out of range = %v, want t0+10s", run.Since)
	}
	if d := run.Duration(); d < demo.MaxOut || d > demo.MaxOut+2*time.Second {
		t.Errorf("opened after %v out of range, want about %v", d, demo.MaxOut)
	}
	if math.Abs(run.Peak-11.9) > 1e-9 {
		t.Errorf("peak = %v, want 11.9", run.Peak)
	}
	if len(run.OutSensors) != 2 {
		t.Errorf("out sensors = %v", run.OutSensors)
	}
}

func TestIsolatedReadingDoesNotOpen(t *testing.T) {
	rs := series(90, func(int) float64 { return 5 })
	rs = append(rs, Reading{SensorID: "cf01-s1", SensorTime: t0.Add(91 * time.Second), Celsius: 30})
	if got := Decide(TrailingRun(rs, demo), false, demo); got != Keep {
		t.Fatalf("a single reading opened an excursion")
	}
}

func TestOutOfOrderArrivalUsesSensorTime(t *testing.T) {
	rs := series(60, func(s int) float64 {
		if s >= 20 {
			return 12
		}
		return 5
	})
	// Deliver in reverse order: the result must be the same as in order.
	rev := make([]Reading, len(rs))
	for i := range rs {
		rev[len(rs)-1-i] = rs[i]
	}
	a, b := TrailingRun(rs, demo), TrailingRun(rev, demo)
	if !a.Since.Equal(b.Since) || a.Out != b.Out || a.Peak != b.Peak {
		t.Fatalf("order changed the result: %+v vs %+v", a, b)
	}
}

func TestOneSensorOutKeepsZoneOut(t *testing.T) {
	// Conservative: s1 out, s2 in range. The zone counts as out of range.
	var rs []Reading
	for s := 0; s <= 40; s += 2 {
		at := t0.Add(time.Duration(s) * time.Second)
		rs = append(rs,
			Reading{SensorID: "cf01-s1", SensorTime: at, Celsius: 9.5},
			Reading{SensorID: "cf01-s2", SensorTime: at.Add(time.Second), Celsius: 5})
	}
	run := TrailingRun(rs, demo)
	if !run.Out || Decide(run, false, demo) != OpenExcursion {
		t.Fatalf("zone with one sensor out should open: %+v", run)
	}
	if len(run.OutSensors) != 1 || run.OutSensors[0] != "cf01-s1" {
		t.Errorf("out sensors = %v", run.OutSensors)
	}
}

func TestCloseOnlyAfterInRangeForMaxOut(t *testing.T) {
	rs := series(100, func(s int) float64 {
		if s < 50 {
			return 12
		}
		return 5
	})
	// 20 s back in range: still open.
	short := series(70, func(s int) float64 {
		if s < 50 {
			return 12
		}
		return 5
	})
	if got := Decide(TrailingRun(short, demo), true, demo); got != Keep {
		t.Fatalf("closed after only 20 s in range")
	}
	run := TrailingRun(rs, demo)
	if got := Decide(run, true, demo); got != CloseExcursion {
		t.Fatalf("did not close after 50 s in range: %+v", run)
	}
	if !run.Since.Equal(t0.Add(51 * time.Second)) {
		// s1 at 50 s is in range, but s2 at 49 s (12.1) is still recent: back in range at s2's 51 s reading.
		t.Errorf("back in range since %v", run.Since)
	}
}

func TestNoSignalIsNeverNormal(t *testing.T) {
	rs := series(10, func(int) float64 { return 5 })
	now := t0.Add(11*time.Second + demo.NoSignalAfter + time.Second) // s2 last arrived at 11 s
	views := SensorsNow([]string{"cf01-s1", "cf01-s2"}, rs, demo, now, nil)
	for _, v := range views {
		if v.Status != "NO_SIGNAL" || v.Celsius != nil {
			t.Fatalf("sensor %s: status %s celsius %v", v.SensorID, v.Status, v.Celsius)
		}
	}
	if got := ZoneStatus(views, false, demo); got != "NO_SIGNAL" {
		t.Fatalf("zone status %s, want NO_SIGNAL", got)
	}
	// A sensor that never sent anything is NO_SIGNAL too.
	views = SensorsNow([]string{"cf01-s1", "cf01-s9"}, rs, demo, t0.Add(11*time.Second), nil)
	if views[1].Status != "NO_SIGNAL" || ZoneStatus(views, false, demo) != "NO_SIGNAL" {
		t.Fatalf("sensor without readings: %+v", views[1])
	}
}

func TestZoneStatusPrecedence(t *testing.T) {
	c5, c9 := 5.0, 9.0
	ok5 := SensorView{SensorID: "a", Status: "OK", Celsius: &c5}
	ok9 := SensorView{SensorID: "b", Status: "OK", Celsius: &c9}
	dead := SensorView{SensorID: "c", Status: "NO_SIGNAL"}
	cases := []struct {
		s       []SensorView
		hasOpen bool
		want    string
	}{
		{[]SensorView{ok5, ok5}, false, "NORMAL"},
		{[]SensorView{ok5, dead}, false, "NO_SIGNAL"},
		{[]SensorView{ok9, dead}, false, "OUT_OF_RANGE"},
		{[]SensorView{dead, dead}, true, "EXCURSION"},
	}
	for i, c := range cases {
		if got := ZoneStatus(c.s, c.hasOpen, demo); got != c.want {
			t.Errorf("case %d: %s, want %s", i, got, c.want)
		}
	}
}

func TestDivergenceWithHysteresis(t *testing.T) {
	mk := func(a, b float64) []SensorView {
		return []SensorView{{Status: "OK", Celsius: &a}, {Status: "OK", Celsius: &b}}
	}
	if on, _, _ := Divergence(mk(5, 6.4), 1.5, false); on {
		t.Error("1.4 below limit 1.5 should not activate")
	}
	if on, d, _ := Divergence(mk(5, 7.5), 1.5, false); !on || d != 2.5 {
		t.Errorf("2.5 should activate, got %v %v", on, d)
	}
	if on, _, _ := Divergence(mk(5, 6.3), 1.5, true); !on {
		t.Error("1.3 is above 80% of the limit: should stay active")
	}
	if on, _, _ := Divergence(mk(5, 6.1), 1.5, true); on {
		t.Error("1.1 should clear")
	}
	c := 5.0
	if _, _, ok := Divergence([]SensorView{{Status: "OK", Celsius: &c}, {Status: "NO_SIGNAL"}}, 1.5, false); ok {
		t.Error("divergence needs two sensors with signal")
	}
}
