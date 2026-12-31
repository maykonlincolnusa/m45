package alerts

import (
	"time"

	"torre.example/services/internal/platform"
)

// Topics read by the central: every domain, plus the messages that some service refused.
var Topics = []string{"telemetry.events.v1", "inventory.events.v1", "orders.events.v1", "yard.events.v1", platform.DeadLetterTopic}

// Signal is what an event says about one situation: it is happening, or it is over.
type Signal struct {
	Kind          string
	Subject       string
	Label         string
	CorrelationID string
	At            time.Time
	Over          bool
	OnlyUpTo      string                   // with Over: ends the occurrence only up to this severity ("" ends any)
	When          func(o *Occurrence) bool // with Over: ends only the occurrence for which this is true (nil: any)
	Severity      string
	DueAt         *time.Time
	CentsPerHour  int64
	ClockSpeed    int
	Keys          []string
	Facts         map[string]any
	Domain        string // when the kind belongs to several domains, whose it is and who takes it
	Profile       string
}

// Stage is a piece of work with a beginning and an end, whose usual length is learned from the finished ones.
type Stage struct {
	Name          string // what is compared with what: "yard.operation.CARRETA.LOAD"
	Subject       string
	Label         string
	CorrelationID string
	Begin         bool
	Aborted       bool // ended without being done: not a sample
	At            time.Time
	ClockSpeed    int
	Keys          []string
}

// Reading is everything an event tells the central.
type Reading struct {
	Signals []Signal
	Stages  []Stage
}

// Rules maps an event type to what it means here. A type that is not here is not read.
var Rules = map[string]func(e platform.Event) (Reading, error){
	"torre.yard.wait.alerted.v1":               truckWait,
	"torre.yard.visit.status.changed.v1":       truckStep,
	"torre.yard.dock.status.changed.v1":        dockStatus,
	"torre.orders.order.status.changed.v1":     orderStatus,
	"torre.inventory.quarantine.applied.v1":    quarantineApplied,
	"torre.inventory.quarantine.decided.v1":    quarantineDecided,
	"torre.inventory.shipment.flagged.v1":      shipmentFlagged,
	"torre.telemetry.excursion.opened.v1":      excursionOpened,
	"torre.telemetry.excursion.closed.v1":      excursionClosed,
	"torre.telemetry.sensor.status.changed.v1": sensorStatus,
	"torre.telemetry.divergence.changed.v1":    divergence,
	zoneSnapshotType:                           zoneSnapshot,
	"torre.dlq.message.v1":                     refusedMessage,
}

func instant(s string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return t, platform.BadInput("horário inválido no evento")
	}
	return t.UTC(), nil
}

// Yard ---------------------------------------------------------------------------------------------

type wait struct {
	ElapsedMinutes int `json:"elapsedMinutes"`
	FreeMinutes    int `json:"freeMinutes"`
	ClockSpeed     int `json:"clockSpeed"`
}

func truckWait(e platform.Event) (Reading, error) {
	var d struct {
		VisitID      string  `json:"visitId"`
		VehicleCode  string  `json:"vehicleCode"`
		DockCode     *string `json:"dockCode"`
		Level        string  `json:"level"`
		RaisedAt     string  `json:"raisedAt"`
		LimitAt      string  `json:"limitAt"`
		DockBy       string  `json:"dockBy"`
		CentsPerHour int64   `json:"centsPerHour"`
		Wait         wait    `json:"wait"`
	}
	if err := e.Into(&d); err != nil {
		return Reading{}, err
	}
	at, err1 := instant(d.RaisedAt)
	limit, err2 := instant(d.LimitAt)
	if err1 != nil || err2 != nil {
		return Reading{}, platform.BadInput("alerta de espera sem horários válidos")
	}
	severity := Attention
	if d.Level == "EXCEEDED" {
		severity = Critical
	}
	return Reading{Signals: []Signal{{
		Kind: "TRUCK_WAIT", Subject: d.VisitID, Label: d.VehicleCode, CorrelationID: e.CorrelationID, At: at,
		Severity: severity, DueAt: &limit, CentsPerHour: d.CentsPerHour, ClockSpeed: d.Wait.ClockSpeed,
		Keys:  []string{"visit:" + d.VisitID, "vehicle:" + d.VehicleCode},
		Facts: map[string]any{"visitId": d.VisitID, "dockCode": d.DockCode, "dockBy": d.DockBy, "limitAt": d.LimitAt, "freeMinutes": d.Wait.FreeMinutes},
	}}}, nil
}

func truckStep(e platform.Event) (Reading, error) {
	var d struct {
		VisitID     string  `json:"visitId"`
		VehicleCode string  `json:"vehicleCode"`
		VehicleType string  `json:"vehicleType"`
		Operation   string  `json:"operation"`
		OrderNumber *string `json:"orderNumber"`
		From        *string `json:"from"`
		To          string  `json:"to"`
		At          string  `json:"at"`
		Wait        wait    `json:"wait"`
	}
	if err := e.Into(&d); err != nil {
		return Reading{}, err
	}
	at, err := instant(d.At)
	if err != nil {
		return Reading{}, err
	}
	from := ""
	if d.From != nil {
		from = *d.From
	}
	over := Signal{Kind: "TRUCK_WAIT", Subject: d.VisitID, At: at, Over: true}
	stage := Stage{
		Subject: d.VisitID, Label: d.VehicleCode, CorrelationID: e.CorrelationID, At: at, ClockSpeed: d.Wait.ClockSpeed,
		Keys: []string{"visit:" + d.VisitID, "vehicle:" + d.VehicleCode},
	}
	if d.OrderNumber != nil {
		stage.Keys = append(stage.Keys, "order:"+*d.OrderNumber)
	}
	named := func(name string, begin, aborted bool) Stage {
		s := stage
		s.Name, s.Begin, s.Aborted = name, begin, aborted
		return s
	}
	const toDock, exit = "yard.to-dock", "yard.exit"
	operation := "yard.operation." + d.VehicleType + "." + d.Operation

	var r Reading
	switch from {
	case "CALLED":
		r.Stages = append(r.Stages, named(toDock, false, d.To != "DOCKED"))
	case "DOCKED":
		r.Stages = append(r.Stages, named(operation, false, d.To != "RELEASED"))
	case "RELEASED":
		r.Stages = append(r.Stages, named(exit, false, false))
	}
	switch d.To {
	case "CALLED":
		r.Stages = append(r.Stages, named(toDock, true, false))
	case "DOCKED":
		// In time at the dock: the risk is over. Past the limit it is not, the cost runs until the release.
		over.OnlyUpTo = Attention
		r.Signals = append(r.Signals, over)
		r.Stages = append(r.Stages, named(operation, true, false))
	case "RELEASED":
		r.Signals = append(r.Signals, over)
		r.Stages = append(r.Stages, named(exit, true, false))
	case "DEPARTED":
		r.Signals = append(r.Signals, over)
	}
	return r, nil
}

func dockStatus(e platform.Event) (Reading, error) {
	var d struct {
		DockCode      string  `json:"dockCode"`
		To            string  `json:"to"`
		ChangedAt     string  `json:"changedAt"`
		Justification *string `json:"justification"`
	}
	if err := e.Into(&d); err != nil {
		return Reading{}, err
	}
	at, err := instant(d.ChangedAt)
	if err != nil {
		return Reading{}, err
	}
	return Reading{Signals: []Signal{{
		Kind: "DOCK_BLOCKED", Subject: d.DockCode, Label: d.DockCode, CorrelationID: e.CorrelationID, At: at,
		Over: d.To != "BLOCKED", Severity: Notice, Keys: []string{"dock:" + d.DockCode}, Facts: map[string]any{"reason": d.Justification},
	}}}, nil
}

// Orders and stock ---------------------------------------------------------------------------------

func orderStatus(e platform.Event) (Reading, error) {
	var d struct {
		OrderID     string `json:"orderId"`
		OrderNumber string `json:"orderNumber"`
		To          string `json:"to"`
		ChangedAt   string `json:"changedAt"`
		Reason      *struct {
			Code        string   `json:"code"`
			ExcursionID string   `json:"excursionId"`
			HoldIDs     []string `json:"holdIds"`
		} `json:"reason"`
	}
	if err := e.Into(&d); err != nil {
		return Reading{}, err
	}
	at, err := instant(d.ChangedAt)
	if err != nil {
		return Reading{}, err
	}
	s := Signal{
		Kind: "ORDER_BLOCKED", Subject: d.OrderID, Label: d.OrderNumber, CorrelationID: e.CorrelationID, At: at,
		Over: d.To != "BLOCKED", Severity: Attention, Keys: []string{"order:" + d.OrderNumber}, Facts: map[string]any{"orderId": d.OrderID},
	}
	if d.Reason != nil {
		s.Facts["reason"] = d.Reason.Code
		for _, h := range d.Reason.HoldIDs {
			s.Keys = append(s.Keys, "hold:"+h)
		}
	}
	stage := Stage{Name: "orders.picking", Subject: d.OrderID, Label: d.OrderNumber, CorrelationID: e.CorrelationID, At: at, Keys: []string{"order:" + d.OrderNumber}}
	switch d.To {
	case "PICKING":
		stage.Begin = true
	case "READY":
	default:
		stage.Aborted = true
	}
	return Reading{Signals: []Signal{s}, Stages: []Stage{stage}}, nil
}

func quarantineApplied(e platform.Event) (Reading, error) {
	var d struct {
		ZoneCode  string `json:"zoneCode"`
		Reason    string `json:"reason"`
		AppliedAt string `json:"appliedAt"`
		Holds     []struct {
			HoldID       string `json:"holdId"`
			LotNumber    string `json:"lotNumber"`
			PositionCode string `json:"positionCode"`
			Quantity     int    `json:"quantity"`
		} `json:"holds"`
	}
	if err := e.Into(&d); err != nil {
		return Reading{}, err
	}
	at, err := instant(d.AppliedAt)
	if err != nil {
		return Reading{}, err
	}
	var r Reading
	for _, h := range d.Holds {
		keys := []string{"hold:" + h.HoldID, "lot:" + h.LotNumber, "zone:" + d.ZoneCode}
		r.Signals = append(r.Signals, Signal{
			Kind: "QUARANTINE", Subject: h.HoldID, Label: h.LotNumber, CorrelationID: e.CorrelationID, At: at, Severity: Attention, Keys: keys,
			Facts: map[string]any{"zoneCode": d.ZoneCode, "positionCode": h.PositionCode, "quantity": h.Quantity, "reason": d.Reason},
		})
		r.Stages = append(r.Stages, Stage{Name: "inventory.decision", Subject: h.HoldID, Label: h.LotNumber, CorrelationID: e.CorrelationID, Begin: true, At: at, Keys: keys})
	}
	return r, nil
}

func quarantineDecided(e platform.Event) (Reading, error) {
	var d struct {
		HoldID    string `json:"holdId"`
		DecidedAt string `json:"decidedAt"`
	}
	if err := e.Into(&d); err != nil {
		return Reading{}, err
	}
	at, err := instant(d.DecidedAt)
	if err != nil {
		return Reading{}, err
	}
	return Reading{
		Signals: []Signal{{Kind: "QUARANTINE", Subject: d.HoldID, At: at, Over: true}},
		Stages:  []Stage{{Name: "inventory.decision", Subject: d.HoldID, At: at}},
	}, nil
}

func shipmentFlagged(e platform.Event) (Reading, error) {
	var d struct {
		OrderID   string `json:"orderId"`
		LotNumber string `json:"lotNumber"`
		ZoneCode  string `json:"zoneCode"`
		Quantity  int    `json:"quantity"`
		ShippedAt string `json:"shippedAt"`
	}
	if err := e.Into(&d); err != nil {
		return Reading{}, err
	}
	// One occurrence for the zone, not one for each shipment: whoever warns the receivers does it for all of them,
	// and dozens of equal lines would push everything else out of the top of the queue. The repeats count them.
	return Reading{Signals: []Signal{{
		Kind: "SHIPMENT_FLAGGED", Subject: d.ZoneCode, Label: d.ZoneCode, CorrelationID: e.CorrelationID, At: e.Time,
		Severity: Critical, Keys: []string{"zone:" + d.ZoneCode},
		Facts: map[string]any{"orderId": d.OrderID, "lotNumber": d.LotNumber, "zoneCode": d.ZoneCode, "quantity": d.Quantity, "shippedAt": d.ShippedAt},
	}}}, nil
}

// Temperature --------------------------------------------------------------------------------------

func excursionOpened(e platform.Event) (Reading, error) {
	var d struct {
		ExcursionID string  `json:"excursionId"`
		ZoneCode    string  `json:"zoneCode"`
		OpenedAt    string  `json:"openedAt"`
		PeakC       float64 `json:"peakC"`
	}
	if err := e.Into(&d); err != nil {
		return Reading{}, err
	}
	at, err := instant(d.OpenedAt)
	if err != nil {
		return Reading{}, err
	}
	return Reading{Signals: []Signal{{
		Kind: "EXCURSION", Subject: d.ZoneCode, Label: d.ZoneCode, CorrelationID: e.CorrelationID, At: at, Severity: Critical,
		Keys: []string{"zone:" + d.ZoneCode}, Facts: map[string]any{"excursionId": d.ExcursionID, "zoneCode": d.ZoneCode, "peakC": d.PeakC},
	}}}, nil
}

func excursionClosed(e platform.Event) (Reading, error) {
	var d struct {
		ExcursionID string `json:"excursionId"`
		ZoneCode    string `json:"zoneCode"`
		ClosedAt    string `json:"closedAt"`
	}
	if err := e.Into(&d); err != nil {
		return Reading{}, err
	}
	at, err := instant(d.ClosedAt)
	if err != nil {
		return Reading{}, err
	}
	return Reading{Signals: []Signal{{Kind: "EXCURSION", Subject: d.ZoneCode, At: at, Over: true, When: func(o *Occurrence) bool {
		return o.Facts["excursionId"] == d.ExcursionID
	}}}}, nil
}

func sensorStatus(e platform.Event) (Reading, error) {
	var d struct {
		SensorID      string  `json:"sensorId"`
		ZoneCode      string  `json:"zoneCode"`
		Status        string  `json:"status"`
		LastReadingAt *string `json:"lastReadingAt"`
		ChangedAt     string  `json:"changedAt"`
	}
	if err := e.Into(&d); err != nil {
		return Reading{}, err
	}
	at, err := instant(d.ChangedAt)
	if err != nil {
		return Reading{}, err
	}
	return Reading{Signals: []Signal{{
		Kind: "SENSOR_SILENT", Subject: d.SensorID, Label: d.SensorID, CorrelationID: e.CorrelationID, At: at, Over: d.Status != "NO_SIGNAL",
		Severity: Attention, Keys: []string{"zone:" + d.ZoneCode}, Facts: map[string]any{"zoneCode": d.ZoneCode, "lastReadingAt": d.LastReadingAt},
	}}}, nil
}

const zoneSnapshotType = "torre.telemetry.zone.snapshot.v1"

// Repeatable events say how things are, not what changed: applying one twice gives the same result, so they
// are not kept in the list of applied events (there is one every few seconds).
var Repeatable = map[string]bool{zoneSnapshotType: true}

// zoneSnapshot ends what the zone itself says is over. The change was announced by another event; if that one
// was lost, this keeps a warning from staying on the screen forever.
func zoneSnapshot(e platform.Event) (Reading, error) {
	var d struct {
		ZoneCode        string  `json:"zoneCode"`
		At              string  `json:"at"`
		OpenExcursionID *string `json:"openExcursionId"`
		Sensors         []struct {
			SensorID string `json:"sensorId"`
			Status   string `json:"status"`
		} `json:"sensors"`
	}
	if err := e.Into(&d); err != nil {
		return Reading{}, err
	}
	at, err := instant(d.At)
	if err != nil {
		return Reading{}, err
	}
	r := Reading{Signals: []Signal{{Kind: "EXCURSION", Subject: d.ZoneCode, At: at, Over: true, When: func(o *Occurrence) bool {
		return !o.OpenedAt.After(at) && (d.OpenExcursionID == nil || o.Facts["excursionId"] != *d.OpenExcursionID)
	}}}}
	for _, s := range d.Sensors {
		if s.Status == "OK" {
			r.Signals = append(r.Signals, Signal{Kind: "SENSOR_SILENT", Subject: s.SensorID, At: at, Over: true, When: func(o *Occurrence) bool {
				return !o.OpenedAt.After(at)
			}})
		}
	}
	return r, nil
}

func divergence(e platform.Event) (Reading, error) {
	var d struct {
		ZoneCode  string  `json:"zoneCode"`
		State     string  `json:"state"`
		DeltaC    float64 `json:"deltaC"`
		LimitC    float64 `json:"limitC"`
		ChangedAt string  `json:"changedAt"`
	}
	if err := e.Into(&d); err != nil {
		return Reading{}, err
	}
	at, err := instant(d.ChangedAt)
	if err != nil {
		return Reading{}, err
	}
	return Reading{Signals: []Signal{{
		Kind: "SENSOR_DIVERGENCE", Subject: d.ZoneCode, Label: d.ZoneCode, CorrelationID: e.CorrelationID, At: at, Over: d.State != "ACTIVE",
		Severity: Notice, Keys: []string{"zone:" + d.ZoneCode}, Facts: map[string]any{"zoneCode": d.ZoneCode, "deltaC": d.DeltaC, "limitC": d.LimitC},
	}}}, nil
}

// The system itself --------------------------------------------------------------------------------

func refusedMessage(e platform.Event) (Reading, error) {
	var d struct {
		OriginalTopic string `json:"originalTopic"`
		ConsumerGroup string `json:"consumerGroup"`
		FailedAt      string `json:"failedAt"`
		Error         struct {
			Kind string `json:"kind"`
		} `json:"error"`
	}
	if err := e.Into(&d); err != nil {
		return Reading{}, err
	}
	at, err := instant(d.FailedAt)
	if err != nil {
		return Reading{}, err
	}
	return Reading{Signals: []Signal{{
		Kind: "MESSAGE_REFUSED", Subject: d.OriginalTopic + "/" + d.ConsumerGroup, Label: d.OriginalTopic, CorrelationID: e.CorrelationID, At: at,
		Severity: Attention, Facts: map[string]any{"consumerGroup": d.ConsumerGroup, "error": d.Error.Kind},
	}}}, nil
}
