package alerts

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"torre.example/services/internal/platform"
)

// API is internal (backend network only). Every route needs a token, and the profile is checked here too.
type API struct {
	Store   *Store
	Service *platform.Service
	Now     func() time.Time
}

func (a *API) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /board", platform.RequireRole(a.board, "operator", "quality", "manager", "viewer"))
	mux.HandleFunc("GET /occurrences", platform.RequireRole(a.history, platform.People...))
	mux.HandleFunc("GET /occurrences/{id}", platform.RequireRole(a.one, platform.People...))
	mux.HandleFunc("GET /report", platform.RequireRole(a.report, platform.People...))
	mux.HandleFunc("POST /occurrences/{id}/acknowledge", platform.RequireRole(a.acknowledge, platform.People...))
	mux.HandleFunc("POST /occurrences/{id}/close", platform.RequireRole(a.close, platform.People...))
}

type view struct {
	OccurrenceID   string         `json:"occurrenceId"`
	Code           string         `json:"code"`
	Kind           string         `json:"kind"`
	Domain         string         `json:"domain"`
	Label          string         `json:"label"`
	CorrelationID  string         `json:"correlationId"`
	Severity       string         `json:"severity"`
	Status         string         `json:"status"`
	Profile        string         `json:"profile"`
	OpenedAt       string         `json:"openedAt"`
	LastSeenAt     string         `json:"lastSeenAt"`
	Repeats        int            `json:"repeats"`
	DueAt          *string        `json:"dueAt"`
	CentsPerHour   int64          `json:"centsPerHour"`
	LossCents      int64          `json:"lossCents"`
	ClockSpeed     int            `json:"clockSpeed"`
	Facts          map[string]any `json:"facts"`
	AckDueAt       *string        `json:"ackDueAt"`
	EscalatedAt    *string        `json:"escalatedAt"`
	AssigneeName   *string        `json:"assigneeName"`
	AcknowledgedAt *string        `json:"acknowledgedAt"`
	ClosedAt       *string        `json:"closedAt"`
	ClosedAs       *string        `json:"closedAs"`
	Manual         bool           `json:"manual"`
	Related        []related      `json:"related"`
}

type related struct {
	OccurrenceID string `json:"occurrenceId"`
	Code         string `json:"code"`
	Kind         string `json:"kind"`
	Label        string `json:"label"`
	Key          string `json:"key"` // what they share: "order:PED-000102"
}

func (a *API) view(o Occurrence, now time.Time) view {
	v := view{
		OccurrenceID: o.ID, Code: o.Code, Kind: o.Kind, Domain: o.Domain, Label: o.Label, CorrelationID: o.CorrelationID,
		Severity: o.Severity, Status: o.Status, Profile: o.Profile, OpenedAt: platform.Timestamp(o.OpenedAt), LastSeenAt: platform.Timestamp(o.LastSeenAt), Repeats: o.Repeats,
		DueAt: platform.TimestampPtr(o.DueAt), CentsPerHour: o.CentsPerHour, ClockSpeed: o.ClockSpeed, Facts: o.Facts,
		AckDueAt: platform.TimestampPtr(o.AckDueAt), EscalatedAt: platform.TimestampPtr(o.EscalatedAt), AssigneeName: platform.Opt(o.AssigneeName),
		AcknowledgedAt: platform.TimestampPtr(o.AckAt), ClosedAt: platform.TimestampPtr(o.ClosedAt), ClosedAs: platform.Opt(o.ClosedAs),
		Manual: Kinds[o.Kind].Manual, Related: []related{},
	}
	if o.Status != Closed {
		v.LossCents = o.Loss(now, a.Store.Policy.Horizon)
	}
	return v
}

type count struct {
	Critical  int `json:"critical"`
	Attention int `json:"attention"`
	Notice    int `json:"notice"`
}

func (c *count) add(severity string) {
	switch severity {
	case Critical:
		c.Critical++
	case Attention:
		c.Attention++
	default:
		c.Notice++
	}
}

type serviceView struct {
	Name      string   `json:"name"`
	Status    string   `json:"status"`
	Since     string   `json:"since"`
	LatencyMs *int     `json:"latencyMs"`
	Missing   []string `json:"missing"`
}

// maxListed keeps the answer bounded; the totals always cover every occurrence.
const maxListed = 100

// board is the whole situation in one answer, read in one snapshot of the database.
func (a *API) board(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tx, err := a.Service.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		platform.Fail(w, a.Store.Log, err)
		return
	}
	defer tx.Rollback(context.Background()) //nolint:errcheck
	list, err := a.Store.list(ctx, tx, `WHERE o.status <> 'CLOSED'`)
	if err != nil {
		platform.Fail(w, a.Store.Log, err)
		return
	}
	services, err := services(ctx, tx)
	if err != nil {
		platform.Fail(w, a.Store.Log, err)
		return
	}
	now := a.Now().UTC()
	Sort(list, now, a.Store.Policy.Horizon)

	var t struct {
		count
		Open         int   `json:"open"`
		Unassigned   int   `json:"unassigned"`
		Escalated    int   `json:"escalated"`
		LossCents    int64 `json:"lossCents"`    // in the next horizon, if nobody acts
		CentsPerHour int64 `json:"centsPerHour"` // running now: only what is already past its deadline
	}
	domains := map[string]*count{}
	views := make([]view, 0, min(len(list), maxListed))
	for _, o := range list {
		t.Open++
		t.add(o.Severity)
		if o.Status == Open {
			t.Unassigned++
		}
		if o.EscalatedAt != nil && o.Status == Open {
			t.Escalated++
		}
		t.LossCents += o.Loss(now, a.Store.Policy.Horizon)
		if o.DueAt == nil || !o.DueAt.After(now) {
			t.CentsPerHour += o.CentsPerHour
		}
		if domains[o.Domain] == nil {
			domains[o.Domain] = &count{}
		}
		domains[o.Domain].add(o.Severity)
		if len(views) < maxListed {
			views = append(views, a.view(o, now))
		}
	}
	for _, l := range Links(list[:len(views)]) {
		x, y := &views[l.A], &views[l.B]
		x.Related = append(x.Related, related{y.OccurrenceID, y.Code, y.Kind, y.Label, l.Key})
		y.Related = append(y.Related, related{x.OccurrenceID, x.Code, x.Kind, x.Label, l.Key})
	}
	platform.WriteJSON(w, http.StatusOK, map[string]any{
		"at": platform.Timestamp(now), "horizonMinutes": int(a.Store.Policy.Horizon.Minutes()), "totals": t, "domains": domains,
		"occurrences": views, "truncated": len(list) > len(views), "services": services,
	})
}

func services(ctx context.Context, q querier) ([]serviceView, error) {
	rows, err := q.Query(ctx, `SELECT name, status, since, latency_ms, missing FROM service_status ORDER BY name`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (serviceView, error) {
		var s serviceView
		var since time.Time
		err := row.Scan(&s.Name, &s.Status, &since, &s.LatencyMs, &s.Missing)
		s.Since = platform.Timestamp(since)
		if s.Missing == nil {
			s.Missing = []string{}
		}
		return s, err
	})
}

var statuses = map[string]bool{"": true, Open: true, Acknowledged: true, Closed: true}

// history is every occurrence, newest first, by pages.
func (a *API) history(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	for key := range q {
		if key != "status" && key != "limit" && key != "before" {
			platform.WriteError(w, http.StatusBadRequest, "parâmetro desconhecido")
			return
		}
	}
	if !statuses[q.Get("status")] {
		platform.WriteError(w, http.StatusBadRequest, "situação desconhecida")
		return
	}
	limit, err1 := number(q.Get("limit"), 50, 1, 200)
	before, err2 := number(q.Get("before"), math.MaxInt64, 1, math.MaxInt64)
	if err := errors.Join(err1, err2); err != nil {
		platform.WriteError(w, http.StatusBadRequest, "limit deve ficar entre 1 e 200, e before é um número de ocorrência")
		return
	}
	list, err := a.Store.list(r.Context(), a.Service.Pool,
		`WHERE ($1 = '' OR o.status = $1) AND o.occurrence_no < $2 ORDER BY o.occurrence_no DESC LIMIT $3`, q.Get("status"), before, limit)
	if err != nil {
		platform.Fail(w, a.Store.Log, err)
		return
	}
	now := a.Now().UTC()
	out := make([]view, 0, len(list))
	for _, o := range list {
		out = append(out, a.view(o, now))
	}
	resp := map[string]any{"occurrences": out}
	if int64(len(out)) == limit {
		resp["nextBefore"] = list[len(list)-1].No
	}
	platform.WriteJSON(w, http.StatusOK, resp)
}

func number(s string, def, lo, hi int64) (int64, error) {
	if s == "" {
		return def, nil
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < lo || n > hi {
		return 0, errors.New("fora do intervalo")
	}
	return n, nil
}

type stepView struct {
	StepNo        int     `json:"stepNo"`
	Change        string  `json:"change"`
	Severity      string  `json:"severity"`
	At            string  `json:"at"`
	ByKind        string  `json:"byKind"`
	ByName        string  `json:"byName"`
	Justification *string `json:"justification"`
}

func pathID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !platform.UUIDRe.MatchString(id) {
		platform.WriteError(w, http.StatusBadRequest, "identificador inválido")
		return "", false
	}
	return id, true
}

func (a *API) one(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	o, err := a.Store.byID(ctx, a.Service.Pool, id)
	if err != nil {
		platform.Fail(w, a.Store.Log, err)
		return
	}
	rows, err := a.Service.Pool.Query(ctx, `
		SELECT step_no, change, severity, at, by_kind, by_name, justification FROM occurrence_steps WHERE occurrence_id = $1::text::uuid ORDER BY step_no`, id)
	if err != nil {
		platform.Fail(w, a.Store.Log, err)
		return
	}
	steps, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (stepView, error) {
		var s stepView
		var at time.Time
		err := row.Scan(&s.StepNo, &s.Change, &s.Severity, &at, &s.ByKind, &s.ByName, &s.Justification)
		s.At = platform.Timestamp(at)
		return s, err
	})
	if err != nil {
		platform.Fail(w, a.Store.Log, err)
		return
	}
	platform.WriteJSON(w, http.StatusOK, map[string]any{"occurrence": a.view(*o, a.Now().UTC()), "steps": steps})
}

const reportPoints = 24 // points of each curve, whatever the period

// reportLine is one kind of problem in the period. Stage tells which work was slow (STAGE_SLOW only).
type reportLine struct {
	Kind           string   `json:"kind"`
	Domain         string   `json:"domain"`
	Stage          string   `json:"stage"`
	Opened         int      `json:"opened"`     // in the period
	OpenNow        int      `json:"openNow"`    // whenever it began
	Unassigned     int      `json:"unassigned"` // open now and with nobody
	Escalated      int      `json:"escalated"`
	MedianSeconds  *float64 `json:"medianCloseSeconds"`
	LongestSeconds *float64 `json:"longestSeconds"`
	Points         []int    `json:"points"` // how many began in each slice of the period
}

type learning struct {
	Stage   string `json:"stage"`
	Samples int    `json:"samples"`
}

// report measures the answer of the operation, not of a person: what went wrong in each domain, how long
// until somebody took it and until it was over. It also says what could not be checked, because no news from
// a service that is down is not good news.
func (a *API) report(w http.ResponseWriter, r *http.Request) {
	hours, err := number(r.URL.Query().Get("hours"), 24, 1, 24*90)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "hours deve ficar entre 1 e 2160")
		return
	}
	now := a.Now().UTC()
	since := now.Add(-time.Duration(hours) * time.Hour)
	slice := float64(hours) * 3600 / reportPoints
	out, err := a.measure(r.Context(), since, now, slice)
	if err != nil {
		platform.Fail(w, a.Store.Log, err)
		return
	}
	out["hours"], out["since"], out["at"] = hours, platform.Timestamp(since), platform.Timestamp(now)
	out["pointSeconds"], out["minSamples"] = slice, a.Store.Policy.MinSamples
	out["watchingSince"] = platform.Timestamp(a.Store.Since)
	platform.WriteJSON(w, http.StatusOK, out)
}

// measure counts from the beginning of the period, or from when the central started to watch: what it
// rebuilt from older events was never on anybody's screen, and its times would say nothing about the answer.
func (a *API) measure(ctx context.Context, start, now time.Time, slice float64) (map[string]any, error) {
	since := start
	if a.Store.Since.After(since) {
		since = a.Store.Since
	}
	// One snapshot: the lines, the curves and the totals must agree with each other.
	tx, err := a.Service.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(context.Background()) //nolint:errcheck
	var t struct {
		Opened        int      `json:"opened"`
		Closed        int      `json:"closed"`
		OpenNow       int      `json:"openNow"`
		Unassigned    int      `json:"unassigned"`
		Escalated     int      `json:"escalated"`
		Dismissed     int      `json:"dismissed"`
		AckSeconds    *float64 `json:"medianAckSeconds"`
		AckP90Seconds *float64 `json:"p90AckSeconds"`
		EndSeconds    *float64 `json:"medianCloseSeconds"`
	}
	if err := tx.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE opened_at >= $1), count(*) FILTER (WHERE opened_at >= $1 AND status = 'CLOSED'),
		       count(*) FILTER (WHERE status <> 'CLOSED'), count(*) FILTER (WHERE status = 'OPEN'),
		       count(*) FILTER (WHERE opened_at >= $1 AND escalated_at IS NOT NULL),
		       count(*) FILTER (WHERE opened_at >= $1 AND closed_as = 'DISMISSED'),
		       percentile_cont(0.5) WITHIN GROUP (ORDER BY extract(epoch FROM acknowledged_at - opened_at)) FILTER (WHERE opened_at >= $1)::float8,
		       percentile_cont(0.9) WITHIN GROUP (ORDER BY extract(epoch FROM acknowledged_at - opened_at)) FILTER (WHERE opened_at >= $1)::float8,
		       percentile_cont(0.5) WITHIN GROUP (ORDER BY extract(epoch FROM closed_at - opened_at)) FILTER (WHERE opened_at >= $1)::float8
		  FROM occurrences WHERE opened_at >= $1 OR status <> 'CLOSED'`, since).
		Scan(&t.Opened, &t.Closed, &t.OpenNow, &t.Unassigned, &t.Escalated, &t.Dismissed, &t.AckSeconds, &t.AckP90Seconds, &t.EndSeconds); err != nil {
		return nil, err
	}
	const stage = `CASE WHEN kind = 'STAGE_SLOW' THEN split_part(subject, '/', 1) ELSE '' END`
	rows, err := tx.Query(ctx, `
		SELECT kind, domain, `+stage+` AS stage, count(*) FILTER (WHERE opened_at >= $1), count(*) FILTER (WHERE status <> 'CLOSED'),
		       count(*) FILTER (WHERE status = 'OPEN'), count(*) FILTER (WHERE opened_at >= $1 AND escalated_at IS NOT NULL),
		       percentile_cont(0.5) WITHIN GROUP (ORDER BY extract(epoch FROM closed_at - opened_at))::float8,
		       max(extract(epoch FROM greatest(coalesce(closed_at, $2), opened_at) - opened_at))::float8
		  FROM occurrences WHERE opened_at >= $1 OR status <> 'CLOSED' GROUP BY 1, 2, 3 ORDER BY 4 DESC, 1, 3`, since, now)
	if err != nil {
		return nil, err
	}
	lines, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (reportLine, error) {
		l := reportLine{Points: make([]int, reportPoints)}
		err := row.Scan(&l.Kind, &l.Domain, &l.Stage, &l.Opened, &l.OpenNow, &l.Unassigned, &l.Escalated, &l.MedianSeconds, &l.LongestSeconds)
		return l, err
	})
	if err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, `
		SELECT kind, `+stage+`, least(floor(extract(epoch FROM opened_at - $4) / $2)::int, $3 - 1), count(*)::int
		  FROM occurrences WHERE opened_at >= $1 GROUP BY 1, 2, 3`, since, slice, reportPoints, start)
	if err != nil {
		return nil, err
	}
	var kind, name string
	var point, n int
	if _, err := pgx.ForEachRow(rows, []any{&kind, &name, &point, &n}, func() error {
		for i := range lines {
			if lines[i].Kind == kind && lines[i].Stage == name {
				lines[i].Points[point] += n
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, `SELECT stage, count(*)::int FROM stage_durations GROUP BY 1 ORDER BY 1 LIMIT 100`)
	if err != nil {
		return nil, err
	}
	learned, err := pgx.CollectRows(rows, pgx.RowToStructByPos[learning])
	if err != nil {
		return nil, err
	}
	svc, err := services(ctx, tx)
	if err != nil {
		return nil, err
	}
	return map[string]any{"totals": t, "lines": lines, "learning": learned, "services": svc}, nil
}

// Changes ------------------------------------------------------------------------------------------

func (a *API) change(w http.ResponseWriter, r *http.Request, fn func(ctx context.Context, tx pgx.Tx, now time.Time) (*Occurrence, error)) {
	var o *Occurrence
	err := a.Service.Change(r.Context(), func(ctx context.Context, tx pgx.Tx, now time.Time) error {
		var err error
		o, err = fn(ctx, tx, now)
		return err
	})
	if err != nil {
		platform.Fail(w, a.Store.Log, err)
		return
	}
	platform.WriteJSON(w, http.StatusOK, map[string]any{"occurrence": a.view(*o, a.Now().UTC())})
}

func (a *API) acknowledge(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct{}
	if !platform.ReadJSON(w, r, &in) {
		return
	}
	a.change(w, r, func(ctx context.Context, tx pgx.Tx, now time.Time) (*Occurrence, error) {
		return a.Store.Acknowledge(ctx, tx, id, now, platform.Person(r))
	})
}

func (a *API) close(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		As            string `json:"as"`
		Justification string `json:"justification"`
	}
	if !platform.ReadJSON(w, r, &in) {
		return
	}
	if in.As != Resolved && in.As != Dismissed {
		platform.WriteError(w, http.StatusBadRequest, "encerramento inválido (RESOLVED ou DISMISSED)")
		return
	}
	note, ok := platform.Justification(w, in.Justification, true)
	if !ok {
		return
	}
	manager := platform.ClaimsFrom(r.Context()).HasAnyRole("manager")
	a.change(w, r, func(ctx context.Context, tx pgx.Tx, now time.Time) (*Occurrence, error) {
		return a.Store.CloseByPerson(ctx, tx, id, in.As, now, platform.Person(r), manager, note)
	})
}
