package yard

import "time"

// Status of a stay.
const (
	Waiting  = "WAITING"  // arrived, waiting for a dock
	Called   = "CALLED"   // a dock is reserved for it, on its way there
	Docked   = "DOCKED"   // loading or unloading
	Released = "RELEASED" // operation finished: the legal clock stops here
	Departed = "DEPARTED" // left the site
)

// Outcome of a finished stay.
const (
	Completed          = "COMPLETED"
	LeftWithoutService = "LEFT_WITHOUT_SERVICE"
)

// Risk of passing the legal limit.
const (
	RiskOK        = "OK"
	RiskAttention = "ATTENTION" // little time left to dock, or an operation longer than planned
	RiskLate      = "LATE"      // even docking now it does not finish in time
	RiskExceeded  = "EXCEEDED"  // past the limit: the cost is running
)

// Visit is one truck's stay. There is no driver, plate or document here: the vehicle has a code of the site.
type Visit struct {
	ID              string
	No              int64
	Code            string
	VehicleCode     string
	VehicleType     string
	CapacityKg      int
	Refrigerated    bool
	Operation       string // LOAD or UNLOAD
	CarrierCode     string
	OwnerID         string
	OrderNumber     string // the order a LOAD truck came for, if any
	Status          string
	DockCode        string
	Outcome         string
	ArrivedAt       time.Time
	CalledAt        *time.Time
	DockedAt        *time.Time
	ReleasedAt      *time.Time
	DepartedAt      *time.Time
	ExpectedMinutes int // planned length of the operation for this type of vehicle
	ClockSpeed      int
	Rule            Rule
	OrderStatus     string // last known status of the order; "" when unknown
}

// CargoHeld: the order this truck came for cannot be loaded (a lot in quarantine, for example).
func (v Visit) CargoHeld() bool { return v.Operation == "LOAD" && v.OrderStatus == "BLOCKED" }

func (v Visit) clock() Clock { return Clock{Speed: max(v.ClockSpeed, 1)} }

func (v Visit) free() Elapsed { return Elapsed(v.Rule.FreeMinutes) * Minute }

func (v Visit) expected() Elapsed { return Elapsed(v.ExpectedMinutes) * Minute }

// Elapsed is the time counted by the law: from the arrival until the release.
func (v Visit) Elapsed(now time.Time) Elapsed {
	end := now
	if v.ReleasedAt != nil {
		end = *v.ReleasedAt
	}
	return v.clock().Between(v.ArrivedAt, end)
}

// Assessment is where a stay is against the legal limit at a given instant.
type Assessment struct {
	Elapsed Elapsed
	Charge  Charge
	Risk    string
	// LimitAt is the wall-clock instant when the free time ends.
	LimitAt time.Time
	// DockBy is the last wall-clock instant to dock and still finish inside the free time.
	DockBy time.Time
	// ExpectedEndAt is when the operation in progress should finish (nil when not docked).
	ExpectedEndAt *time.Time
	// Slack is the yard time left before the stay can no longer finish inside the limit.
	Slack Elapsed
}

// Assess never touches the database: the same inputs give the same answer.
func (v Visit) Assess(now time.Time, p Policy) Assessment {
	c := v.clock()
	elapsed := v.Elapsed(now)
	limitAt := v.ArrivedAt.Add(c.Real(v.free()))
	a := Assessment{
		Elapsed: elapsed, Charge: v.Rule.Charge(elapsed, v.CapacityKg), Risk: RiskOK,
		LimitAt: limitAt, DockBy: limitAt.Add(-c.Real(v.expected())),
	}
	switch v.Status {
	case Waiting, Called:
		a.Slack = v.free() - v.expected() - elapsed
		if a.Slack < 0 {
			a.Risk = RiskLate
		} else if a.Slack <= p.WarnBefore {
			a.Risk = RiskAttention
		}
	case Docked:
		var worked Elapsed
		if v.DockedAt != nil {
			worked = c.Between(*v.DockedAt, now)
			end := v.DockedAt.Add(c.Real(v.expected()))
			a.ExpectedEndAt = &end
		}
		a.Slack = v.free() - elapsed - max(v.expected()-worked, 0)
		if a.Slack < 0 {
			a.Risk = RiskLate
		} else if worked > v.expected() {
			a.Risk = RiskAttention
		}
	}
	if elapsed > v.free() {
		a.Risk = RiskExceeded
	}
	return a
}

// Policy holds the site's configuration, in yard minutes (seed/warehouse.json, "yard.policy").
type Policy struct {
	WarnBefore      Elapsed // warn this long before the last moment to dock
	CostHorizon     Elapsed // compare docking now with docking this much later
	RefusalCooldown Elapsed // a refused pair (truck, dock) is not suggested again for this long
	CallOverdue     Elapsed // a called truck should reach the dock in this time
}

// Steps allowed between statuses. Reality can skip a step (a reader failed, a truck left), never go back,
// except a call that was undone.
var allowed = map[string][]string{
	Waiting:  {Called, Docked, Departed},
	Called:   {Waiting, Docked, Departed},
	Docked:   {Released, Departed},
	Released: {Departed},
}

func canGo(from, to string) bool {
	for _, s := range allowed[from] {
		if s == to {
			return true
		}
	}
	return false
}
