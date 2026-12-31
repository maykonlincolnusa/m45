package yard

import (
	"sort"
	"time"
)

// Reasons of a suggestion, in the order they weigh.
const (
	ReasonLongestWait    = "LONGEST_WAIT"     // waited twice the limit: goes first, whatever it costs
	ReasonCostOfDelay    = "COST_OF_DELAY"    // docking later costs more
	ReasonClosestToLimit = "CLOSEST_TO_LIMIT" // nothing to pay yet: the one with the least time left
)

// Dock as the suggestion sees it.
type Dock struct {
	Code         string
	Refrigerated bool
}

// Proposal is one truck for one free dock.
type Proposal struct {
	DockCode    string
	VisitID     string
	Reason      string
	AvoidsCents int64 // estimate of what docking now saves, against docking one horizon later
}

func pair(dock, visit string) string { return dock + "|" + visit }

type ranked struct {
	v        Visit
	starving bool
	avoids   int64
	slack    Elapsed
}

func rank(now time.Time, v Visit, p Policy) ranked {
	e := v.Elapsed(now) + v.expected()
	return ranked{
		v:        v,
		starving: v.Elapsed(now) >= 2*v.free(),
		avoids:   v.Rule.Charge(e+p.CostHorizon, v.CapacityKg).ExcessCents - v.Rule.Charge(e, v.CapacityKg).ExcessCents,
		slack:    v.Assess(now, p).Slack,
	}
}

func (r ranked) reason() string {
	switch {
	case r.starving:
		return ReasonLongestWait
	case r.avoids > 0:
		return ReasonCostOfDelay
	default:
		return ReasonClosestToLimit
	}
}

// before orders by cost of delay. Without the first rule a small truck could wait forever behind large
// ones in an overloaded yard.
func (r ranked) before(o ranked) bool {
	if r.starving != o.starving {
		return r.starving
	}
	if !r.starving {
		if r.avoids != o.avoids {
			return r.avoids > o.avoids
		}
		if r.slack != o.slack {
			return r.slack < o.slack
		}
	}
	if !r.v.ArrivedAt.Equal(o.v.ArrivedAt) {
		return r.v.ArrivedAt.Before(o.v.ArrivedAt)
	}
	return r.v.ID < o.v.ID
}

func compatible(v Visit, d Dock) bool { return !v.Refrigerated || d.Refrigerated }

// Suggest matches waiting trucks with free docks. Pure: same inputs, same answer. It skips trucks whose
// cargo is held (they would occupy the dock for nothing) and pairs a person just refused. A refrigerated
// dock goes to a dry truck only when no refrigerated truck needs it.
func Suggest(now time.Time, free []Dock, visits []Visit, refused map[string]bool, p Policy) []Proposal {
	queue := make([]ranked, 0, len(visits))
	cold := 0
	for _, v := range visits {
		if v.Status != Waiting || v.CargoHeld() {
			continue
		}
		queue = append(queue, rank(now, v, p))
		if v.Refrigerated {
			cold++
		}
	}
	sort.Slice(queue, func(i, j int) bool { return queue[i].before(queue[j]) })
	docks := append([]Dock(nil), free...)
	sort.Slice(docks, func(i, j int) bool { return docks[i].Code < docks[j].Code })

	var out []Proposal
	used := make([]bool, len(docks))
	for _, r := range queue {
		best := -1
		for i, d := range docks {
			if used[i] || !compatible(r.v, d) || refused[pair(d.Code, r.v.ID)] {
				continue
			}
			if d.Refrigerated && !r.v.Refrigerated {
				if cold == 0 && best < 0 {
					best = i // last resort: a dry dock found later takes its place
				}
				continue
			}
			if best < 0 || docks[best].Refrigerated && !r.v.Refrigerated {
				best = i
			}
		}
		if best < 0 {
			continue
		}
		used[best] = true
		if r.v.Refrigerated {
			cold--
		}
		out = append(out, Proposal{DockCode: docks[best].Code, VisitID: r.v.ID, Reason: r.reason(), AvoidsCents: r.avoids})
	}
	return out
}

// Open is a suggestion waiting for a person.
type Open struct {
	ID, DockCode, VisitID, Reason string
	AvoidsCents                   int64
}

// Plan is what the engine changes in the open suggestions in one round.
type Plan struct {
	Expire []Open
	Update []Open // same pair, new reason or amount
	Create []Proposal
}

// Replan keeps the suggestion on the screen while it is still valid, so it does not change under the
// person's finger. It is replaced only when it became impossible or another truck costs strictly more to delay.
func Replan(now time.Time, free []Dock, visits []Visit, open []Open, refused map[string]bool, p Policy) Plan {
	docks := map[string]Dock{}
	for _, d := range free {
		docks[d.Code] = d
	}
	byID := map[string]Visit{}
	for _, v := range visits {
		byID[v.ID] = v
	}
	var plan Plan
	taken := map[string]bool{} // docks and trucks of the suggestions that stay
	var alive []Open
	for _, o := range open {
		d, dockFree := docks[o.DockCode]
		v, ok := byID[o.VisitID]
		if !dockFree || !ok || v.Status != Waiting || v.CargoHeld() || !compatible(v, d) {
			plan.Expire = append(plan.Expire, o)
			continue
		}
		alive = append(alive, o)
		taken[o.VisitID] = true
	}
	for _, o := range alive {
		others := make([]Visit, 0, len(visits))
		for _, v := range visits {
			if v.ID == o.VisitID || !taken[v.ID] {
				others = append(others, v)
			}
		}
		current := rank(now, byID[o.VisitID], p)
		best := Suggest(now, []Dock{docks[o.DockCode]}, others, refused, p)
		if len(best) == 1 && best[0].VisitID != o.VisitID {
			rival := rank(now, byID[best[0].VisitID], p)
			needsIt := rival.v.Refrigerated && !current.v.Refrigerated // a dry truck gives the refrigerated dock back
			if needsIt || rival.starving && !current.starving || rival.starving == current.starving && rival.avoids > current.avoids {
				plan.Expire = append(plan.Expire, o)
				delete(taken, o.VisitID)
				continue
			}
		}
		taken[o.DockCode] = true
		if o.Reason != current.reason() || o.AvoidsCents != current.avoids {
			o.Reason, o.AvoidsCents = current.reason(), current.avoids
			plan.Update = append(plan.Update, o)
		}
	}
	var restDocks []Dock
	for _, d := range free {
		if !taken[d.Code] {
			restDocks = append(restDocks, d)
		}
	}
	var restVisits []Visit
	for _, v := range visits {
		if !taken[v.ID] {
			restVisits = append(restVisits, v)
		}
	}
	plan.Create = Suggest(now, restDocks, restVisits, refused, p)
	return plan
}
