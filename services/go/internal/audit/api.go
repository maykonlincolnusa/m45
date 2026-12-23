package audit

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"torre.example/services/internal/platform"
)

// API serves the trail to the BFF. Every route needs the user's token (platform.RequireAuth) and the
// profile is checked here too: the timeline is open to the three profiles, the search, the detail of
// a record and the verification only to quality and manager.
type API struct {
	Store *Store
	Log   *slog.Logger

	verifying chan struct{} // one verification at a time
}

func (a *API) Register(mux *http.ServeMux) {
	a.verifying = make(chan struct{}, 1)
	everyone := []string{"operator", "quality", "manager"}
	auditors := []string{"quality", "manager"}
	mux.HandleFunc("GET /timeline/{correlationId}", platform.RequireRole(a.timeline, everyone...))
	mux.HandleFunc("GET /entries", platform.RequireRole(a.search, auditors...))
	mux.HandleFunc("GET /entries/{seq}", platform.RequireRole(a.entry, auditors...))
	mux.HandleFunc("GET /verify", platform.RequireRole(a.verify, auditors...))
}

// EntryView is an entry as the panel shows it.
type EntryView struct {
	Seq           int64           `json:"seq"`
	EventID       string          `json:"eventId"`
	Topic         string          `json:"topic"`
	Type          string          `json:"type"`
	Source        string          `json:"source"`
	Subject       string          `json:"subject"`
	CorrelationID string          `json:"correlationId"`
	Actor         Actor           `json:"actor"`
	Action        string          `json:"action"`
	Outcome       *string         `json:"outcome"`
	OccurredAt    string          `json:"occurredAt"`
	RecordedAt    string          `json:"recordedAt"`
	Data          json.RawMessage `json:"data"`
	PrevHash      string          `json:"prevHash"`
	Hash          string          `json:"hash"`
}

func view(e *Entry) EntryView {
	v := EntryView{Seq: e.Seq, EventID: e.EventID, Topic: e.Topic, Type: e.Type, Source: e.Source, Subject: e.Subject,
		CorrelationID: e.CorrelationID, Actor: e.Actor, Action: e.Action, OccurredAt: Millis(e.OccurredAt),
		RecordedAt: Millis(e.RecordedAt), PrevHash: e.PrevHash, Hash: e.Hash, Data: json.RawMessage(`null`)}
	if e.Outcome != "" {
		o := e.Outcome
		v.Outcome = &o
	}
	if e.Type == TypeInvalidMessage {
		if json.Valid([]byte(e.Content)) {
			v.Data = json.RawMessage(e.Content)
		}
		return v
	}
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if json.Unmarshal([]byte(e.Content), &env) == nil && len(env.Data) > 0 {
		v.Data = env.Data
	}
	return v
}

func (a *API) timeline(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("correlationId")
	if !uuidRe.MatchString(id) {
		platform.WriteError(w, http.StatusBadRequest, "correlationId deve ser um UUID")
		return
	}
	entries, err := a.query(r.Context(), `SELECT `+columns+` FROM audit_entries WHERE correlation_id = $1::uuid
		ORDER BY occurred_at, seq LIMIT 500`, id)
	if err != nil {
		a.fail(w, err)
		return
	}
	platform.WriteJSON(w, http.StatusOK, map[string]any{"correlationId": id, "entries": entries})
}

var typeFilterRe = regexp.MustCompile(`^torre\.[a-z]+(\.[a-z]+)+\.v[0-9]+$`)

func (a *API) search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	for key := range q {
		switch key {
		case "q", "type", "correlationId", "outcome", "actorKind", "before", "limit":
		default:
			platform.WriteError(w, http.StatusBadRequest, "parâmetro desconhecido: "+safeParam(key))
			return
		}
	}
	where := []string{"true"}
	args := []any{}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, strings.ReplaceAll(cond, "?", "$"+strconv.Itoa(len(args))))
	}
	if text := q.Get("q"); text != "" {
		if utf8.RuneCountInString(text) > 100 || hasControl(text) {
			platform.WriteError(w, http.StatusBadRequest, "q: até 100 caracteres, sem caracteres de controle")
			return
		}
		add(`(action ILIKE ? ESCAPE '\' OR actor_name ILIKE ? ESCAPE '\' OR subject ILIKE ? ESCAPE '\')`, "%"+escapeLike(text)+"%")
	}
	if t := q.Get("type"); t != "" {
		if !typeFilterRe.MatchString(t) || len(t) > 80 {
			platform.WriteError(w, http.StatusBadRequest, "type fora do padrão torre.<área>.<nome>.v<n>")
			return
		}
		add(`event_type = ?`, t)
	}
	if c := q.Get("correlationId"); c != "" {
		if !uuidRe.MatchString(c) {
			platform.WriteError(w, http.StatusBadRequest, "correlationId deve ser um UUID")
			return
		}
		add(`correlation_id = ?::uuid`, c)
	}
	if o := q.Get("outcome"); o != "" {
		if !outcomes[o] {
			platform.WriteError(w, http.StatusBadRequest, "outcome deve ser ALLOWED, DENIED ou FAILED")
			return
		}
		add(`outcome = ?`, o)
	}
	if k := q.Get("actorKind"); k != "" {
		if !actorKinds[k] {
			platform.WriteError(w, http.StatusBadRequest, "actorKind deve ser user ou system")
			return
		}
		add(`actor_kind = ?`, k)
	}
	if b := q.Get("before"); b != "" {
		before, err := strconv.ParseInt(b, 10, 64)
		if err != nil || before < 1 {
			platform.WriteError(w, http.StatusBadRequest, "before deve ser um número de sequência")
			return
		}
		add(`seq < ?`, before)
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
	args = append(args, limit)
	sql := `SELECT ` + columns + ` FROM audit_entries WHERE ` + strings.Join(where, " AND ") +
		` ORDER BY seq DESC LIMIT $` + strconv.Itoa(len(args))
	entries, err := a.query(r.Context(), sql, args...)
	if err != nil {
		a.fail(w, err)
		return
	}
	resp := map[string]any{"entries": entries}
	if len(entries) == limit {
		resp["nextBefore"] = entries[len(entries)-1].Seq
	}
	platform.WriteJSON(w, http.StatusOK, resp)
}

func (a *API) entry(w http.ResponseWriter, r *http.Request) {
	seq, err := strconv.ParseInt(r.PathValue("seq"), 10, 64)
	if err != nil || seq < 1 {
		platform.WriteError(w, http.StatusBadRequest, "seq deve ser um número de sequência")
		return
	}
	entries, err := a.query(r.Context(), `SELECT `+columns+` FROM audit_entries WHERE seq = $1`, seq)
	if err != nil {
		a.fail(w, err)
		return
	}
	if len(entries) == 0 {
		platform.WriteError(w, http.StatusNotFound, "registro não encontrado")
		return
	}
	platform.WriteJSON(w, http.StatusOK, entries[0])
}

func (a *API) verify(w http.ResponseWriter, r *http.Request) {
	select {
	case a.verifying <- struct{}{}:
		defer func() { <-a.verifying }()
	default:
		w.Header().Set("Retry-After", "2")
		platform.WriteError(w, http.StatusTooManyRequests, "já existe uma verificação em andamento")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	res, err := a.Store.Verify(ctx)
	if err != nil {
		a.fail(w, err)
		return
	}
	if !res.Valid {
		a.Log.Warn("cadeia de auditoria com problema", "seq", res.FirstBroken.Seq, "kind", res.FirstBroken.Kind)
	}
	platform.WriteJSON(w, http.StatusOK, res)
}

func (a *API) query(ctx context.Context, sql string, args ...any) ([]EntryView, error) {
	rows, err := a.Store.Pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []EntryView{}
	for rows.Next() {
		var e Entry
		if err := scanEntry(rows, &e); err != nil {
			return nil, err
		}
		out = append(out, view(&e))
	}
	return out, rows.Err()
}

// fail logs the cause and answers without internal detail.
func (a *API) fail(w http.ResponseWriter, err error) {
	a.Log.Error("consulta à trilha falhou", "err", err)
	platform.WriteError(w, http.StatusInternalServerError, "erro interno")
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func hasControl(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' || (r >= '\u202a' && r <= '\u202e') || (r >= '\u2066' && r <= '\u2069') {
			return true
		}
	}
	return false
}

// safeParam keeps an unknown parameter name short and printable before echoing it.
func safeParam(s string) string {
	var b strings.Builder
	for _, r := range s {
		if b.Len() >= 32 {
			break
		}
		if r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-') {
			b.WriteRune(r)
		} else {
			b.WriteRune('?')
		}
	}
	return b.String()
}
