package telemetry

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"torre.example/services/internal/platform"
)

// API is internal (backend network only). Every route needs a token (platform.RequireAuth) and one of the
// panel's profiles. The TV mode's service account (profile viewer) reads the zones and nothing else
// (docs/decisoes/0020-modo-tv.md).
type API struct {
	Pool   *pgxpool.Pool
	Reg    *Registry
	Ingest *Ingest
	Now    func() time.Time
}

const profileNotice = "Parâmetros de demonstração, não limites regulatórios."

var uuidRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func (a *API) Register(mux *http.ServeMux) {
	people := []string{"operator", "quality", "manager"}
	peopleOrTV := []string{"operator", "quality", "manager", "viewer"}
	mux.HandleFunc("GET /zones", platform.RequireRole(a.zones, peopleOrTV...))
	mux.HandleFunc("GET /zones/{code}/readings", platform.RequireRole(a.readings, people...))
	mux.HandleFunc("GET /excursions", platform.RequireRole(a.excursions, people...))
	mux.HandleFunc("GET /excursions/{id}", platform.RequireRole(a.excursion, people...))
	mux.HandleFunc("GET /stats", platform.RequireRole(a.stats, people...))
}

type profileView struct {
	Name                 string  `json:"name"`
	MinC                 float64 `json:"minC"`
	MaxC                 float64 `json:"maxC"`
	MaxOutOfRangeSeconds int     `json:"maxOutOfRangeSeconds"`
	NoSignalAfterSeconds int     `json:"noSignalAfterSeconds"`
}

type excursionView struct {
	ID                   string   `json:"excursionId"`
	ZoneCode             string   `json:"zoneCode"`
	Status               string   `json:"status"`
	ProfileName          string   `json:"profileName"`
	MinC                 float64  `json:"minC"`
	MaxC                 float64  `json:"maxC"`
	MaxOutOfRangeSeconds int      `json:"maxOutOfRangeSeconds"`
	FirstOutOfRangeAt    string   `json:"firstOutOfRangeAt"`
	OpenedAt             string   `json:"openedAt"`
	PeakC                float64  `json:"peakC"`
	SensorIDs            []string `json:"sensorIds"`
	BackInRangeSince     *string  `json:"backInRangeSince"`
	ClosedAt             *string  `json:"closedAt"`
}

const excursionCols = `id::text, zone_code, status, profile_name, min_c::float8, max_c::float8,
	max_out_of_range_seconds, first_out_of_range_at, opened_at, peak_c::float8, sensor_ids,
	back_in_range_since, closed_at`

func scanExcursion(row pgx.CollectableRow) (excursionView, error) {
	var v excursionView
	var first, opened time.Time
	var back, closed *time.Time
	err := row.Scan(&v.ID, &v.ZoneCode, &v.Status, &v.ProfileName, &v.MinC, &v.MaxC, &v.MaxOutOfRangeSeconds,
		&first, &opened, &v.PeakC, &v.SensorIDs, &back, &closed)
	v.FirstOutOfRangeAt, v.OpenedAt = ts(first), ts(opened)
	v.BackInRangeSince, v.ClosedAt = tsPtr(back), tsPtr(closed)
	return v, err
}

func (a *API) zones(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	now := a.Now().UTC()
	calib, err := CalibrationExpired(ctx, a.Pool)
	if err != nil {
		platform.WriteError(w, http.StatusServiceUnavailable, "banco indisponível")
		return
	}
	type divergenceView struct {
		Active bool     `json:"active"`
		DeltaC *float64 `json:"deltaC"`
		LimitC float64  `json:"limitC"`
	}
	type zoneView struct {
		Code          string           `json:"code"`
		Name          string           `json:"name"`
		Status        string           `json:"status"`
		Profile       profileView      `json:"profile"`
		Sensors       []SnapshotSensor `json:"sensors"`
		OpenExcursion *excursionView   `json:"openExcursion"`
		Divergence    divergenceView   `json:"divergence"`
	}
	out := []zoneView{}
	for _, z := range a.Reg.Zones {
		p := a.Reg.Profile(z.Code)
		readings, err := loadReadings(ctx, a.Pool, z.Code, now.Add(-p.NoSignalAfter-time.Minute))
		if err != nil {
			platform.WriteError(w, http.StatusServiceUnavailable, "banco indisponível")
			return
		}
		views := SensorsNow(z.SensorIDs, readings, p, now, calib)
		rows, err := a.Pool.Query(ctx, `SELECT `+excursionCols+` FROM excursions WHERE zone_code = $1 AND status = 'OPEN'`, z.Code)
		if err != nil {
			platform.WriteError(w, http.StatusServiceUnavailable, "banco indisponível")
			return
		}
		open, err := pgx.CollectRows(rows, scanExcursion)
		if err != nil {
			platform.WriteError(w, http.StatusServiceUnavailable, "banco indisponível")
			return
		}
		zv := zoneView{
			Code: z.Code, Name: z.Name, Status: ZoneStatus(views, len(open) > 0, p),
			Profile: profileView{Name: p.Name, MinC: p.MinC, MaxC: p.MaxC,
				MaxOutOfRangeSeconds: int(p.MaxOut / time.Second), NoSignalAfterSeconds: int(p.NoSignalAfter / time.Second)},
			Sensors:    snapshotSensors(views),
			Divergence: divergenceView{LimitC: z.DivergenceLimitC},
		}
		if len(open) > 0 {
			zv.OpenExcursion = &open[0]
		}
		var delta float64
		if err := a.Pool.QueryRow(ctx, `SELECT active, delta_c::float8 FROM divergence_state WHERE zone_code = $1`,
			z.Code).Scan(&zv.Divergence.Active, &delta); err == nil {
			zv.Divergence.DeltaC = &delta
		} else if !errors.Is(err, pgx.ErrNoRows) {
			platform.WriteError(w, http.StatusServiceUnavailable, "banco indisponível")
			return
		}
		out = append(out, zv)
	}
	platform.WriteJSON(w, http.StatusOK, map[string]any{
		"at": ts(now), "notice": profileNotice, "zones": out,
	})
}

// readings: GET /zones/{code}/readings?minutes=30&bucketSeconds=10 (time_bucket per sensor).
func (a *API) readings(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	z, ok := a.Reg.ZoneByCode[code]
	if !ok {
		platform.WriteError(w, http.StatusNotFound, "zona desconhecida")
		return
	}
	minutes, ok1 := intParam(r, "minutes", 30, 1, 1440)
	bucket, ok2 := intParam(r, "bucketSeconds", 10, 1, 3600)
	if !ok1 || !ok2 {
		platform.WriteError(w, http.StatusBadRequest, "minutes deve estar entre 1 e 1440 e bucketSeconds entre 1 e 3600")
		return
	}
	if minutes*60/bucket > 2000 {
		platform.WriteError(w, http.StatusBadRequest, "intervalo grande demais para esse bucketSeconds (máximo 2000 pontos)")
		return
	}
	ctx := r.Context()
	since := a.Now().UTC().Add(-time.Duration(minutes) * time.Minute)
	rows, err := a.Pool.Query(ctx, `
		SELECT time_bucket(make_interval(secs => $2), sensor_time) AS bucket, sensor_id,
		       avg(celsius)::float8, min(celsius)::float8, max(celsius)::float8, count(*)
		  FROM readings WHERE zone_code = $1 AND sensor_time >= $3
		 GROUP BY bucket, sensor_id ORDER BY bucket, sensor_id`, code, float64(bucket), since)
	if err != nil {
		platform.WriteError(w, http.StatusServiceUnavailable, "banco indisponível")
		return
	}
	type point struct {
		At       string  `json:"at"`
		SensorID string  `json:"sensorId"`
		AvgC     float64 `json:"avgC"`
		MinC     float64 `json:"minC"`
		MaxC     float64 `json:"maxC"`
		Count    int64   `json:"count"`
	}
	points, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (point, error) {
		var p point
		var at time.Time
		err := row.Scan(&at, &p.SensorID, &p.AvgC, &p.MinC, &p.MaxC, &p.Count)
		p.At, p.AvgC = ts(at), round2(p.AvgC)
		return p, err
	})
	if err != nil {
		platform.WriteError(w, http.StatusServiceUnavailable, "banco indisponível")
		return
	}
	exRows, err := a.Pool.Query(ctx, `SELECT `+excursionCols+` FROM excursions
		WHERE zone_code = $1 AND (closed_at IS NULL OR closed_at >= $2) ORDER BY opened_at`, code, since)
	if err != nil {
		platform.WriteError(w, http.StatusServiceUnavailable, "banco indisponível")
		return
	}
	exs, err := pgx.CollectRows(exRows, scanExcursion)
	if err != nil {
		platform.WriteError(w, http.StatusServiceUnavailable, "banco indisponível")
		return
	}
	p := a.Reg.Profile(z.Code)
	platform.WriteJSON(w, http.StatusOK, map[string]any{
		"zoneCode": code, "minC": p.MinC, "maxC": p.MaxC, "notice": profileNotice,
		"bucketSeconds": bucket, "points": points, "excursions": exs,
	})
}

// excursions: GET /excursions?zone=CF-01&status=OPEN&limit=50
func (a *API) excursions(w http.ResponseWriter, r *http.Request) {
	zone := r.URL.Query().Get("zone")
	status := r.URL.Query().Get("status")
	limit, ok := intParam(r, "limit", 50, 1, 500)
	if !ok || (zone != "" && a.Reg.ZoneByCode[zone] == nil) || (status != "" && status != "OPEN" && status != "CLOSED") {
		platform.WriteError(w, http.StatusBadRequest, "parâmetros inválidos: zone (zona conhecida), status (OPEN ou CLOSED), limit (1 a 500)")
		return
	}
	rows, err := a.Pool.Query(r.Context(), `SELECT `+excursionCols+` FROM excursions
		WHERE ($1 = '' OR zone_code = $1) AND ($2 = '' OR status = $2)
		ORDER BY opened_at DESC LIMIT $3`, zone, status, limit)
	if err != nil {
		platform.WriteError(w, http.StatusServiceUnavailable, "banco indisponível")
		return
	}
	list, err := pgx.CollectRows(rows, scanExcursion)
	if err != nil {
		platform.WriteError(w, http.StatusServiceUnavailable, "banco indisponível")
		return
	}
	platform.WriteJSON(w, http.StatusOK, map[string]any{"excursions": list})
}

func (a *API) excursion(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !uuidRe.MatchString(id) {
		platform.WriteError(w, http.StatusBadRequest, "id inválido")
		return
	}
	rows, err := a.Pool.Query(r.Context(), `SELECT `+excursionCols+` FROM excursions WHERE id = $1`, id)
	if err != nil {
		platform.WriteError(w, http.StatusServiceUnavailable, "banco indisponível")
		return
	}
	list, err := pgx.CollectRows(rows, scanExcursion)
	if err != nil {
		platform.WriteError(w, http.StatusServiceUnavailable, "banco indisponível")
		return
	}
	if len(list) == 0 {
		platform.WriteError(w, http.StatusNotFound, "excursão não encontrada")
		return
	}
	platform.WriteJSON(w, http.StatusOK, list[0])
}

func (a *API) stats(w http.ResponseWriter, r *http.Request) {
	var rejectedTotal int64
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	_ = a.Pool.QueryRow(ctx, `SELECT count(*) FROM rejected_readings`).Scan(&rejectedTotal)
	platform.WriteJSON(w, http.StatusOK, map[string]any{
		"sinceStart": map[string]int64{
			"received":   a.Ingest.Received.Load(),
			"stored":     a.Ingest.Stored.Load(),
			"duplicates": a.Ingest.Duplicates.Load(),
			"outOfOrder": a.Ingest.OutOfOrder.Load(),
			"rejected":   a.Ingest.Rejected.Load(),
		},
		"rejectedStored": rejectedTotal,
	})
}

func intParam(r *http.Request, name string, def, lo, hi int) (int, bool) {
	s := r.URL.Query().Get(name)
	if s == "" {
		return def, true
	}
	v, err := strconv.Atoi(s)
	if err != nil || v < lo || v > hi {
		return 0, false
	}
	return v, true
}
