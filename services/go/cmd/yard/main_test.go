package main

import "testing"

func TestOnlyTheDemonstrationRunsAFastClock(t *testing.T) {
	cases := []struct {
		profile, speed string
		want           int
		ok             bool
	}{
		{"demo", "180", 180, true},
		{"demo", "1", 1, true},
		{"padrao", "1", 1, true},
		{"padrao", "180", 1, true}, // the configured speed is ignored: real use is always real time
		{"demo", "0", 0, false},
		{"demo", "601", 0, false},
		{"demo", "1.5", 0, false},
		{"producao", "1", 0, false},
	}
	for _, c := range cases {
		got, err := clock(c.profile, c.speed)
		if (err == nil) != c.ok || got.Speed != c.want {
			t.Errorf("%s/%s: %d, %v", c.profile, c.speed, got.Speed, err)
		}
	}
}
