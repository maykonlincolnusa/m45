package yard

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"torre.example/services/internal/platform"
)

// API is internal (backend network only). Every route needs a token (platform.RequireAuth) and the profile
// is checked here too: operation and management change the yard, only management blocks a dock, quality
// reads. The TV mode's service account (profile viewer) reads the snapshot and nothing else.
type API struct {
	Store *Store
	Log   *slog.Logger
}

const notice = "Estimativa com a regra de tempo de espera da Lei 11.442/2007 (art. 11). Não é cobrança nem parecer jurídico."

func (a *API) Register(mux *http.ServeMux) {
	people := []string{"operator", "quality", "manager"}
	operation := []string{"operator", "manager"}
	mux.HandleFunc("GET /yard", platform.RequireRole(a.yard, append(people, "viewer")...))
	mux.HandleFunc("GET /visits", platform.RequireRole(a.visits, people...))
	mux.HandleFunc("GET /visits/{id}", platform.RequireRole(a.visit, people...))
	mux.HandleFunc("GET /report", platform.RequireRole(a.report, people...))
	mux.HandleFunc("POST /visits", platform.RequireRole(a.checkIn, operation...))
	mux.HandleFunc("POST /visits/{id}/call", platform.RequireRole(a.call, operation...))
	mux.HandleFunc("POST /visits/{id}/step", platform.RequireRole(a.step, operation...))
	mux.HandleFunc("POST /suggestions/{id}/decision", platform.RequireRole(a.decide, operation...))
	mux.HandleFunc("POST /docks/{code}/status", platform.RequireRole(a.dockStatus, "manager"))
}

type visitView struct {
	VisitID          string  `json:"visitId"`
	VisitCode        string  `json:"visitCode"`
	VehicleCode      string  `json:"vehicleCode"`
	VehicleType      string  `json:"vehicleType"`
	VehicleTypeName  string  `json:"vehicleTypeName"`
	CapacityKg       int     `json:"capacityKg"`
	Refrigerated     bool    `json:"refrigerated"`
	Operation        string  `json:"operation"`
	CarrierCode      string  `json:"carrierCode"`
	CarrierName      string  `json:"carrierName"`
	OwnerID          string  `json:"ownerId"`
	OwnerName        string  `json:"ownerName"`
	OrderNumber      *string `json:"orderNumber"`
	OrderStatus      *string `json:"orderStatus"`
	CargoHeld        bool    `json:"cargoHeld"`
	Status           string  `json:"status"`
	DockCode         *string `json:"dockCode"`
	Outcome          *string `json:"outcome"`
	ArrivedAt        string  `json:"arrivedAt"`
	CalledAt         *string `json:"calledAt"`
	DockedAt         *string `json:"dockedAt"`
	ReleasedAt       *string `json:"releasedAt"`
	DepartedAt       *string `json:"departedAt"`
	ExpectedMinutes  int     `json:"expectedMinutes"`
	ExpectedEndAt    *string `json:"expectedEndAt"`
	ElapsedMinutes   int     `json:"elapsedMinutes"`
	FreeMinutes      int     `json:"freeMinutes"`
	DockBy           string  `json:"dockBy"`
	LimitAt          string  `json:"limitAt"`
	SlackMinutes     int     `json:"slackMinutes"`
	Risk             string  `json:"risk"`
	CallOverdue      bool    `json:"callOverdue"`
	CentsPerHour     int64   `json:"centsPerHour"`
	ExcessHours      int64   `json:"excessHours"`
	ExcessCents      int64   `json:"excessCents"`
	FromArrivalHours int64   `json:"fromArrivalHours"`
	FromArrivalCents int64   `json:"fromArrivalCents"`
	ClockSpeed       int     `json:"clockSpeed"`
}

func (a *API) view(v Visit, now time.Time) visitView {
	site := a.Store.Site
	x := v.Assess(now, site.Policy)
	return visitView{
		VisitID: v.ID, VisitCode: v.Code, VehicleCode: v.VehicleCode, VehicleType: v.VehicleType,
		VehicleTypeName: site.types[v.VehicleType].Name, CapacityKg: v.CapacityKg, Refrigerated: v.Refrigerated,
		Operation: v.Operation, CarrierCode: v.CarrierCode, CarrierName: site.carriers[v.CarrierCode],
		OwnerID: v.OwnerID, OwnerName: site.owners[v.OwnerID], OrderNumber: opt(v.OrderNumber), OrderStatus: opt(v.OrderStatus),
		CargoHeld: v.CargoHeld() && v.Status == Waiting, Status: v.Status, DockCode: opt(v.DockCode), Outcome: opt(v.Outcome),
		ArrivedAt: ts(v.ArrivedAt), CalledAt: tsPtr(v.CalledAt), DockedAt: tsPtr(v.DockedAt), ReleasedAt: tsPtr(v.ReleasedAt),
		DepartedAt: tsPtr(v.DepartedAt), ExpectedMinutes: v.ExpectedMinutes, ExpectedEndAt: tsPtr(x.ExpectedEndAt),
		ElapsedMinutes: x.Elapsed.Minutes(), FreeMinutes: v.Rule.FreeMinutes, DockBy: ts(x.DockBy), LimitAt: ts(x.LimitAt),
		SlackMinutes: x.Slack.Minutes(), Risk: x.Risk,
		CallOverdue:  v.Status == Called && v.CalledAt != nil && v.clock().Between(*v.CalledAt, now) > site.Policy.CallOverdue,
		CentsPerHour: v.Rule.CentsPerHour(v.CapacityKg),
		ExcessHours:  x.Charge.ExcessHours, ExcessCents: x.Charge.ExcessCents,
		FromArrivalHours: x.Charge.FromArrivalHours, FromArrivalCents: x.Charge.FromArrivalCents, ClockSpeed: v.ClockSpeed,
	}
}

// riskOrder puts first what needs a person now.
var riskOrder = map[string]int{RiskExceeded: 0, RiskLate: 1, RiskAttention: 2, RiskOK: 3}

type dockView struct {
	Code         string  `json:"code"`
	Name         string  `json:"name"`
	Refrigerated bool    `json:"refrigerated"`
	Status       string  `json:"status"`
	Reason       *string `json:"reason"`
	StatusAt     string  `json:"statusAt"`
	VisitID      *string `json:"visitId"`
}

type suggestionView struct {
	SuggestionID string `json:"suggestionId"`
	VisitID      string `json:"visitId"`
	VehicleCode  string `json:"vehicleCode"`
	DockCode     string `json:"dockCode"`
	Reason       string `json:"reason"`
	AvoidsCents  int64  `json:"avoidsCents"`
	CreatedAt    string `json:"createdAt"`
}

type totals struct {
	InYard           int   `json:"inYard"`
	Waiting          int   `json:"waiting"`
	AtRisk           int   `json:"atRisk"`
	Exceeded         int   `json:"exceeded"`
	CargoHeld        int   `json:"cargoHeld"`
	FreeDocks        int   `json:"freeDocks"`
	Docks            int   `json:"docks"`
	ExcessCents      int64 `json:"excessCents"`
	FromArrivalCents int64 `json:"fromArrivalCents"`
	CentsPerHour     int64 `json:"centsPerHour"` // what one more hour costs, adding the trucks past the limit
}

// maxListed keeps the answer bounded in a large yard; the totals always cover every truck.
const maxListed = 200

// yard is the whole picture in one answer, read in one snapshot of the database.
func (a *API) yard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tx, err := a.Store.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		a.fail(w, err)
		return
	}
	defer tx.Rollback(context.Background()) //nolint:errcheck
	docks, err := selectDocks(ctx, tx)
	if err != nil {
		a.fail(w, err)
		return
	}
	visits, err := selectVisits(ctx, tx, `WHERE v.status <> 'DEPARTED' ORDER BY v.arrived_at, v.visit_id`)
	if err != nil {
		a.fail(w, err)
		return
	}
	open, err := selectOpen(ctx, tx)
	if err != nil {
		a.fail(w, err)
		return
	}
	now := a.Store.Now().UTC()
	site := a.Store.Site

	t := totals{Docks: len(docks)}
	atDock := map[string]string{}
	vehicle := map[string]string{}
	views := make([]visitView, 0, len(visits))
	for _, v := range visits {
		x := a.view(v, now)
		vehicle[v.ID] = v.VehicleCode
		t.InYard++
		if v.Status == Waiting {
			t.Waiting++
		}
		if x.CargoHeld {
			t.CargoHeld++
		}
		switch x.Risk {
		case RiskExceeded:
			t.Exceeded++
			t.ExcessCents += x.ExcessCents
			t.FromArrivalCents += x.FromArrivalCents
			if v.ReleasedAt == nil {
				t.CentsPerHour += x.CentsPerHour
			}
		case RiskAttention, RiskLate:
			t.AtRisk++
		}
		if v.Status == Called || v.Status == Docked {
			atDock[v.DockCode] = v.ID
		}
		views = append(views, x)
	}
	slices.SortStableFunc(views, func(p, q visitView) int { return riskOrder[p.Risk] - riskOrder[q.Risk] })
	listed := views
	if len(listed) > maxListed {
		listed = listed[:maxListed]
	}
	dockViews := make([]dockView, 0, len(docks))
	for _, d := range docks {
		x := dockView{Code: d.Code, Name: d.Name, Refrigerated: d.Refrigerated, Status: d.Status, Reason: opt(d.Reason),
			StatusAt: ts(d.StatusAt), VisitID: opt(atDock[d.Code])}
		if d.Status == "AVAILABLE" {
			x.Reason = nil
			if x.VisitID == nil {
				t.FreeDocks++
			}
		}
		dockViews = append(dockViews, x)
	}
	suggestions := make([]suggestionView, 0, len(open))
	for _, o := range open {
		suggestions = append(suggestions, suggestionView{SuggestionID: o.ID, VisitID: o.VisitID, VehicleCode: vehicle[o.VisitID],
			DockCode: o.DockCode, Reason: o.Reason, AvoidsCents: o.AvoidsCents, CreatedAt: ts(o.CreatedAt)})
	}
	rule, _ := RuleFor(site.Rules, now, site.Location)
	platform.WriteJSON(w, http.StatusOK, map[string]any{
		"at": ts(now), "clockSpeed": site.Clock.Speed, "rule": rule, "notice": notice,
		"docks": dockViews, "visits": listed, "truncated": len(views) > len(listed),
		"suggestions": suggestions, "totals": t,
		"catalog": map[string]any{"vehicleTypes": site.VehicleTypes, "carriers": site.Carriers, "owners": site.Owners},
	})
}

var statuses = map[string]bool{Waiting: true, Called: true, Docked: true, Released: true, Departed: true}

// visits is the history, newest first, by pages.
func (a *API) visits(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	for key := range q {
		if key != "status" && key != "limit" && key != "before" {
			platform.WriteError(w, http.StatusBadRequest, "parâmetro desconhecido")
			return
		}
	}
	status := q.Get("status")
	if status != "" && !statuses[status] {
		platform.WriteError(w, http.StatusBadRequest, "situação desconhecida")
		return
	}
	limit := 50
	if l := q.Get("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 || n > 200 {
			platform.WriteError(w, http.StatusBadRequest, "limit deve ficar entre 1 e 200")
			return
		}
		limit = n
	}
	before := int64(math.MaxInt64)
	if b := q.Get("before"); b != "" {
		n, err := strconv.ParseInt(b, 10, 64)
		if err != nil || n < 1 {
			platform.WriteError(w, http.StatusBadRequest, "before deve ser um número de permanência")
			return
		}
		before = n
	}
	vs, err := selectVisits(r.Context(), a.Store.Pool,
		`WHERE ($1 = '' OR v.status = $1) AND v.visit_no < $2 ORDER BY v.visit_no DESC LIMIT $3`, status, before, limit)
	if err != nil {
		a.fail(w, err)
		return
	}
	now := a.Store.Now().UTC()
	out := make([]visitView, 0, len(vs))
	for _, v := range vs {
		out = append(out, a.view(v, now))
	}
	resp := map[string]any{"visits": out}
	if len(out) == limit {
		resp["nextBefore"] = vs[len(vs)-1].No
	}
	platform.WriteJSON(w, http.StatusOK, resp)
}

type stepView struct {
	StepNo        int     `json:"stepNo"`
	From          *string `json:"from"`
	To            string  `json:"to"`
	DockCode      *string `json:"dockCode"`
	At            string  `json:"at"`
	RecordedAt    string  `json:"recordedAt"`
	RecordedKind  string  `json:"recordedKind"`
	RecordedName  string  `json:"recordedName"`
	Justification *string `json:"justification"`
}

// visit is one stay with every step: who or what recorded it, and when.
func (a *API) visit(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !uuidRe.MatchString(id) {
		platform.WriteError(w, http.StatusBadRequest, "identificador inválido")
		return
	}
	ctx := r.Context()
	v, err := VisitByID(ctx, a.Store.Pool, id)
	if err != nil {
		a.fail(w, err)
		return
	}
	rows, err := a.Store.Pool.Query(ctx, `
		SELECT step_no, from_status, to_status, dock_code, at, recorded_at, recorded_kind, recorded_name, justification
		  FROM visit_steps WHERE visit_id = $1::text::uuid ORDER BY step_no`, id)
	if err != nil {
		a.fail(w, err)
		return
	}
	steps, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (stepView, error) {
		var s stepView
		var at, rec time.Time
		err := row.Scan(&s.StepNo, &s.From, &s.To, &s.DockCode, &at, &rec, &s.RecordedKind, &s.RecordedName, &s.Justification)
		s.At, s.RecordedAt = ts(at), ts(rec)
		return s, err
	})
	if err != nil {
		a.fail(w, err)
		return
	}
	platform.WriteJSON(w, http.StatusOK, map[string]any{
		"visit": a.view(*v, a.Store.Now().UTC()), "steps": steps, "rule": v.Rule, "notice": notice,
	})
}

// report sums the finished stays of a period. Durations are yard time (the fast clock included).
func (a *API) report(w http.ResponseWriter, r *http.Request) {
	hours := 24
	if h := r.URL.Query().Get("hours"); h != "" {
		n, err := strconv.Atoi(h)
		if err != nil || n < 1 || n > 24*90 {
			platform.WriteError(w, http.StatusBadRequest, "hours deve ficar entre 1 e 2160")
			return
		}
		hours = n
	}
	var out struct {
		Hours            int      `json:"hours"`
		Stays            int      `json:"stays"`
		WithinLimit      int      `json:"withinLimit"`
		LeftWithout      int      `json:"leftWithoutService"`
		AvgStayMinutes   *float64 `json:"avgStayMinutes"`
		P90StayMinutes   *float64 `json:"p90StayMinutes"`
		AvgWaitMinutes   *float64 `json:"avgWaitMinutes"`
		AvgDockMinutes   *float64 `json:"avgDockMinutes"`
		ExcessCents      int64    `json:"excessCents"`
		FromArrivalCents int64    `json:"fromArrivalCents"`
	}
	out.Hours = hours
	err := a.Store.Pool.QueryRow(r.Context(), `
		SELECT count(*), count(*) FILTER (WHERE excess_hours = 0), count(*) FILTER (WHERE outcome = 'LEFT_WITHOUT_SERVICE'),
		       avg(stay_minutes)::float8, percentile_cont(0.9) WITHIN GROUP (ORDER BY stay_minutes)::float8,
		       avg(extract(epoch FROM docked_at - arrived_at) * clock_speed / 60)::float8,
		       avg(extract(epoch FROM released_at - docked_at) * clock_speed / 60)::float8,
		       coalesce(sum(excess_cents), 0)::bigint, coalesce(sum(from_arrival_cents), 0)::bigint
		  FROM visits WHERE released_at >= $1`, a.Store.Now().UTC().Add(-time.Duration(hours)*time.Hour)).
		Scan(&out.Stays, &out.WithinLimit, &out.LeftWithout, &out.AvgStayMinutes, &out.P90StayMinutes,
			&out.AvgWaitMinutes, &out.AvgDockMinutes, &out.ExcessCents, &out.FromArrivalCents)
	if err != nil {
		a.fail(w, err)
		return
	}
	platform.WriteJSON(w, http.StatusOK, out)
}

// Changes ------------------------------------------------------------------------------------------

func person(r *http.Request) Actor {
	c := platform.ClaimsFrom(r.Context())
	var roles []string
	for _, role := range []string{"operator", "quality", "manager"} {
		if c.HasAnyRole(role) {
			roles = append(roles, role)
		}
	}
	return Actor{Kind: "user", ID: c.Subject, Name: c.Username, Roles: roles}
}

// change runs fn and answers with the stay as it is afterwards.
func (a *API) change(w http.ResponseWriter, r *http.Request, status int, fn func(ctx context.Context, tx pgx.Tx, now time.Time) (*Visit, error)) {
	var v *Visit
	err := a.Store.Change(r.Context(), func(ctx context.Context, tx pgx.Tx, now time.Time) error {
		var err error
		v, err = fn(ctx, tx, now)
		return err
	})
	if err != nil {
		a.fail(w, err)
		return
	}
	if v == nil {
		platform.WriteJSON(w, status, map[string]any{"ok": true})
		return
	}
	platform.WriteJSON(w, status, map[string]any{"visit": a.view(*v, a.Store.Now().UTC())})
}

func (a *API) pathID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !uuidRe.MatchString(id) {
		platform.WriteError(w, http.StatusBadRequest, "identificador inválido")
		return "", false
	}
	return id, true
}

// reason reads a justification; optional ones may be empty.
func reason(w http.ResponseWriter, text string, required bool) (string, bool) {
	if text == "" && !required {
		return "", true
	}
	t, err := platform.Text(text, 10, 500, "a justificativa")
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, err.Error())
		return "", false
	}
	return t, true
}

// checkIn registers an arrival by hand: the gate reader failed, or there is none. The arrival is now: a
// past instant typed by a person would not be evidence of anything.
func (a *API) checkIn(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Arrival
		Justification string `json:"justification"`
	}
	if !platform.ReadJSON(w, r, &in) {
		return
	}
	note, ok := reason(w, in.Justification, true)
	if !ok {
		return
	}
	a.change(w, r, http.StatusCreated, func(ctx context.Context, tx pgx.Tx, now time.Time) (*Visit, error) {
		return a.Store.Arrive(ctx, tx, in.Arrival, now.Truncate(time.Millisecond), person(r), note)
	})
}

// call sends a truck to the dock a person chose, with or without a suggestion.
func (a *API) call(w http.ResponseWriter, r *http.Request) {
	id, ok := a.pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		DockCode      string `json:"dockCode"`
		Justification string `json:"justification"`
	}
	if !platform.ReadJSON(w, r, &in) {
		return
	}
	note, ok := reason(w, in.Justification, false)
	if !ok {
		return
	}
	a.change(w, r, http.StatusOK, func(ctx context.Context, tx pgx.Tx, now time.Time) (*Visit, error) {
		v, err := VisitByID(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		return v, a.Store.Call(ctx, tx, v, in.DockCode, now, person(r), note)
	})
}

// step records by hand what a reader should have recorded. It always asks why.
func (a *API) step(w http.ResponseWriter, r *http.Request) {
	id, ok := a.pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Step          string `json:"step"`
		DockCode      string `json:"dockCode"`
		Justification string `json:"justification"`
	}
	if !platform.ReadJSON(w, r, &in) {
		return
	}
	note, ok := reason(w, in.Justification, true)
	if !ok {
		return
	}
	a.change(w, r, http.StatusOK, func(ctx context.Context, tx pgx.Tx, now time.Time) (*Visit, error) {
		v, err := VisitByID(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		s, by := a.Store, person(r)
		switch in.Step {
		case Waiting:
			return v, s.Requeue(ctx, tx, v, now, by, note)
		case Docked:
			dock := in.DockCode
			if dock == "" {
				dock = v.DockCode
			}
			if dock == "" {
				return nil, refuse(http.StatusBadRequest, "informe a doca")
			}
			return v, s.Dock(ctx, tx, v, dock, now, by, note)
		case Released:
			return v, s.Release(ctx, tx, v, now, by, note)
		case Departed:
			return v, s.Depart(ctx, tx, v, now, by, note)
		}
		return nil, refuse(http.StatusBadRequest, "etapa inválida (WAITING, DOCKED, RELEASED ou DEPARTED)")
	})
}

func (a *API) decide(w http.ResponseWriter, r *http.Request) {
	id, ok := a.pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Decision      string `json:"decision"`
		Justification string `json:"justification"`
	}
	if !platform.ReadJSON(w, r, &in) {
		return
	}
	if in.Decision != Approved && in.Decision != Refused {
		platform.WriteError(w, http.StatusBadRequest, "decisão inválida (APPROVED ou REFUSED)")
		return
	}
	note, ok := reason(w, in.Justification, in.Decision == Refused)
	if !ok {
		return
	}
	a.change(w, r, http.StatusOK, func(ctx context.Context, tx pgx.Tx, now time.Time) (*Visit, error) {
		return a.Store.Decide(ctx, tx, id, in.Decision, now, person(r), note)
	})
}

func (a *API) dockStatus(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Status        string `json:"status"`
		Justification string `json:"justification"`
	}
	if !platform.ReadJSON(w, r, &in) {
		return
	}
	if in.Status != "BLOCKED" && in.Status != "AVAILABLE" {
		platform.WriteError(w, http.StatusBadRequest, "situação inválida (BLOCKED ou AVAILABLE)")
		return
	}
	note, ok := reason(w, in.Justification, true)
	if !ok {
		return
	}
	a.change(w, r, http.StatusOK, func(ctx context.Context, tx pgx.Tx, now time.Time) (*Visit, error) {
		return nil, a.Store.SetDock(ctx, tx, r.PathValue("code"), in.Status, now, person(r), note)
	})
}

// fail answers a refusal with its text; anything else is logged and hidden.
func (a *API) fail(w http.ResponseWriter, err error) {
	var p Problem
	switch {
	case errors.As(err, &p):
		platform.WriteError(w, p.Status, p.Msg)
	case sqlState(err) == lockTimeout:
		w.Header().Set("Retry-After", "1")
		platform.WriteError(w, http.StatusServiceUnavailable, "o pátio está ocupado com outra mudança; tente de novo")
	default:
		a.Log.Error("consulta ou mudança do pátio falhou", "err", err)
		platform.WriteError(w, http.StatusInternalServerError, "erro interno")
	}
}
