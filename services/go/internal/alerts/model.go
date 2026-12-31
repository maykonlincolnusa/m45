// Package alerts turns the events of every domain into one queue: what needs a person now, in which order,
// who took it and how long it took. It never acts on the operation: taking an occurrence means "I saw it
// and I am on it", and nothing is released, approved or moved here.
package alerts

import (
	"cmp"
	"math"
	"slices"
	"time"
)

// Domains, as the panel shows them.
const (
	Yard      = "yard"
	Orders    = "orders"
	Inventory = "inventory"
	Telemetry = "telemetry"
	Audit     = "audit"
	System    = "system"
)

// Severities.
const (
	Critical  = "CRITICAL"  // money or product is being lost
	Attention = "ATTENTION" // it will be, if nobody acts
	Notice    = "NOTICE"    // worth knowing, no deadline
)

var rank = map[string]int{Critical: 0, Attention: 1, Notice: 2}

// Status of an occurrence.
const (
	Open         = "OPEN"
	Acknowledged = "ACKNOWLEDGED"
	Closed       = "CLOSED"
)

// How an occurrence ended.
const (
	Resolved  = "RESOLVED"  // the situation is over
	Dismissed = "DISMISSED" // a person said it did not need attention
)

// Kind is a type of situation: whose problem it is, and whether an event tells that it is over.
type Kind struct {
	Domain  string
	Profile string // who should take it first
	Manual  bool   // no event ends it: a person closes it, saying why
}

// Kinds known by the central. The panel has a sentence for each one.
var Kinds = map[string]Kind{
	"TRUCK_WAIT":        {Domain: Yard, Profile: "operator"},
	"DOCK_BLOCKED":      {Domain: Yard, Profile: "manager"},
	"ORDER_BLOCKED":     {Domain: Orders, Profile: "operator"},
	"QUARANTINE":        {Domain: Inventory, Profile: "quality"},
	"SHIPMENT_FLAGGED":  {Domain: Inventory, Profile: "quality", Manual: true},
	"EXCURSION":         {Domain: Telemetry, Profile: "operator"},
	"SENSOR_SILENT":     {Domain: Telemetry, Profile: "operator"},
	"SENSOR_DIVERGENCE": {Domain: Telemetry, Profile: "operator"},
	"STAGE_SLOW":        {Domain: Yard, Profile: "operator"},
	"SERVICE_DOWN":      {Domain: System, Profile: "manager"},
	"MESSAGE_REFUSED":   {Domain: System, Profile: "manager", Manual: true},
	"AUDIT_BROKEN":      {Domain: Audit, Profile: "manager", Manual: true},
}

// Occurrence is one situation that needs attention, from the moment it began until it is over.
type Occurrence struct {
	ID            string
	No            int64
	Code          string
	Kind          string
	Domain        string
	Subject       string // identifies the situation inside its kind: a second report of it is the same occurrence
	Label         string // what people call it: CAM-101, PED-000102, CF-01
	Severity      string
	Status        string
	Profile       string
	CorrelationID string
	OpenedAt      time.Time
	LastSeenAt    time.Time
	Repeats       int
	DueAt         *time.Time // when the loss begins; nil: it began already, or there is no deadline
	CentsPerHour  int64      // 0: unknown. It is never guessed
	ClockSpeed    int
	Facts         map[string]any
	AckDueAt      *time.Time
	EscalatedAt   *time.Time
	AssigneeID    string
	AssigneeName  string
	AckAt         *time.Time
	ClosedAt      *time.Time
	ClosedAs      string
	Keys          []string
}

// Loss is what this occurrence costs in the next horizon if nobody acts, in cents. Before the deadline
// nothing is lost: only the time after it counts. Hours are the site's (the demonstration has a fast clock).
func (o Occurrence) Loss(now time.Time, horizon time.Duration) int64 {
	left := horizon.Minutes()
	if o.DueAt != nil && o.DueAt.After(now) {
		left -= o.DueAt.Sub(now).Minutes() * float64(max(o.ClockSpeed, 1))
	}
	if left <= 0 || o.CentsPerHour <= 0 {
		return 0
	}
	return int64(math.Round(float64(o.CentsPerHour) * left / 60))
}

// Sort puts first what to solve first: the critical ones; among equals, what nobody took; then what loses
// more in the horizon; then the nearest deadline; then the oldest. The rule fits in one sentence on purpose:
// a person must be able to see why something is on top.
func Sort(list []Occurrence, now time.Time, horizon time.Duration) {
	due := func(o Occurrence) int64 {
		if o.DueAt == nil {
			return math.MaxInt64
		}
		return o.DueAt.UnixNano()
	}
	taken := func(o Occurrence) int {
		if o.Status == Open {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(list, func(a, b Occurrence) int {
		return cmp.Or(
			cmp.Compare(rank[a.Severity], rank[b.Severity]),
			cmp.Compare(taken(a), taken(b)),
			cmp.Compare(b.Loss(now, horizon), a.Loss(now, horizon)),
			cmp.Compare(due(a), due(b)),
			a.OpenedAt.Compare(b.OpenedAt),
			cmp.Compare(a.No, b.No),
		)
	})
}

// Link says that two open occurrences share something: the same order, the same truck, the same lot. It
// says "related", never "caused by".
type Link struct {
	A, B int // positions in the list
	Key  string
}

// Links finds the pairs that share a key. A key shared by many (a whole zone) links each one to the first,
// so the number of links grows with the list and not with its square.
func Links(list []Occurrence) []Link {
	first := map[string]int{}
	seen := map[[2]int]bool{}
	var out []Link
	for i, o := range list {
		for _, key := range o.Keys {
			j, ok := first[key]
			if !ok {
				first[key] = i
				continue
			}
			if j != i && !seen[[2]int{j, i}] {
				seen[[2]int{j, i}] = true
				out = append(out, Link{A: j, B: i, Key: key})
			}
		}
	}
	return out
}

// Usual learns the ordinary length of a stage from the finished ones, and the length above which one is out
// of its own pattern. The median and the MAD ignore a few absurd values, which a mean and a standard
// deviation would follow. With few samples it says nothing: a limit made up from three cases would only
// teach people to ignore alarms.
func Usual(minutes []float64, minSamples int, deviations float64) (median, limit float64, ok bool) {
	if len(minutes) < max(minSamples, 1) {
		return 0, 0, false
	}
	median = middle(minutes)
	away := make([]float64, len(minutes))
	for i, m := range minutes {
		away[i] = math.Abs(m - median)
	}
	const normal = 1.4826 // makes the MAD comparable to a standard deviation
	return median, max(median+deviations*normal*middle(away), median*1.5, median+1), true
}

func middle(v []float64) float64 {
	s := slices.Sorted(slices.Values(v))
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}
