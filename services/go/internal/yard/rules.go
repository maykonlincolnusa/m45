// Package yard keeps each truck's stay: arrival at the gate, call to a dock, operation, release and exit.
// It runs the legal waiting clock and its cost, guarantees one truck per dock, and suggests which truck
// goes next. A person decides (docs/decisoes/0023-patio-e-docas.md).
package yard

import (
	"time"
)

// Elapsed is yard time in milliseconds. Integer arithmetic: money never depends on float rounding.
type Elapsed int64

const (
	Minute Elapsed = 60_000
	Hour           = 60 * Minute
)

// Minutes drops the started minute.
func (e Elapsed) Minutes() int { return int(e / Minute) }

// Clock converts real time into yard time. Speed is 1 in real use; the demonstration profile runs the
// clock faster so that five hours fit in a short scene. The rule, in minutes, is always the legal one.
type Clock struct{ Speed int }

// Between is the yard time from one instant to another, never negative.
func (c Clock) Between(from, to time.Time) Elapsed {
	if !to.After(from) {
		return 0
	}
	return Elapsed(to.Sub(from).Milliseconds() * int64(c.Speed))
}

// Real is how long the given yard time takes on the wall clock.
func (c Clock) Real(e Elapsed) time.Duration {
	return time.Duration(int64(e)/int64(c.Speed)) * time.Millisecond
}

// Rule is the legal waiting time in force from a date on (Lei 11.442/2007, art. 11, §§ 5 to 8). The
// amount per tonne-hour is updated every year, so each stay keeps the rule in force on its arrival.
type Rule struct {
	ValidFrom         string `json:"validFrom"` // civil date (YYYY-MM-DD) in the site's time zone
	FreeMinutes       int    `json:"freeMinutes"`
	CentsPerTonneHour int64  `json:"centsPerTonneHour"`
	Source            string `json:"source"`
}

// Charge is the estimated amount due for the waiting time, in the two readings of the law. ANTT's
// technical note speaks of the hours past the limit; § 8 says the amount is calculated from the arrival,
// and there are court decisions both ways. The panel shows both and never picks one silently.
type Charge struct {
	ExcessHours      int64
	ExcessCents      int64
	FromArrivalHours int64
	FromArrivalCents int64
}

// Charge is zero up to the limit, inclusive. A started hour counts whole ("tonelada/hora ou fração") and
// the tonnage is the vehicle's total capacity (§ 7), not what it is carrying.
func (r Rule) Charge(e Elapsed, capacityKg int) Charge {
	free := Elapsed(r.FreeMinutes) * Minute
	if e <= free {
		return Charge{}
	}
	excess, all := startedHours(e-free), startedHours(e)
	return Charge{
		ExcessHours: excess, ExcessCents: r.cents(excess, capacityKg),
		FromArrivalHours: all, FromArrivalCents: r.cents(all, capacityKg),
	}
}

// CentsPerHour is what each further hour costs for a vehicle of this capacity.
func (r Rule) CentsPerHour(capacityKg int) int64 { return r.cents(1, capacityKg) }

func (r Rule) cents(hours int64, capacityKg int) int64 {
	return (hours*int64(capacityKg)*r.CentsPerTonneHour + 500) / 1000
}

func startedHours(e Elapsed) int64 { return int64((e + Hour - 1) / Hour) }

// RuleFor picks the rule in force on the civil date of the arrival, in the site's time zone.
func RuleFor(rules []Rule, arrival time.Time, site *time.Location) (Rule, bool) {
	day := arrival.In(site).Format(time.DateOnly)
	var best Rule
	found := false
	for _, r := range rules {
		if r.ValidFrom <= day && (!found || r.ValidFrom > best.ValidFrom) {
			best, found = r, true
		}
	}
	return best, found
}
