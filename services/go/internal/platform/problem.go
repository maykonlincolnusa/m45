package platform

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Problem is a refusal that the person or the device can understand; everything else is a failure.
type Problem struct {
	Status int // HTTP status
	Msg    string
}

func (p Problem) Error() string { return p.Msg }

// Refuse builds a Problem.
func Refuse(status int, format string, args ...any) error {
	return Problem{Status: status, Msg: fmt.Sprintf(format, args...)}
}

// Fail answers a refusal with its text; anything else is logged and hidden.
func Fail(w http.ResponseWriter, log *slog.Logger, err error) {
	var p Problem
	switch {
	case errors.As(err, &p):
		WriteError(w, p.Status, p.Msg)
	case SQLState(err) == lockTimeout:
		w.Header().Set("Retry-After", "1")
		WriteError(w, http.StatusServiceUnavailable, "outra mudança está em andamento; tente de novo")
	default:
		log.Error("consulta ou mudança falhou", "err", err)
		WriteError(w, http.StatusInternalServerError, "erro interno")
	}
}

const lockTimeout = "55P03"

// SQLState is the PostgreSQL code of an error, or "".
func SQLState(err error) string {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return pg.Code
	}
	return ""
}

// refusedByData: the database refused the content itself (bad value, broken constraint). Trying again
// with the same content gives the same answer.
func refusedByData(err error) bool {
	code := SQLState(err)
	return strings.HasPrefix(code, "22") || strings.HasPrefix(code, "23")
}

// Change is a set of writes that must happen together. The instant is taken after the lock.
type Change func(ctx context.Context, tx pgx.Tx, now time.Time) error

// OneAtATime runs fn in a transaction, with one writer at a time under the same key in this database,
// however many replicas are running. For services that change a few times per second at most: a single
// queue removes whole families of races, and the constraints stay as the last line of defence.
func OneAtATime(ctx context.Context, pool *pgxpool.Pool, key int64, now func() time.Time, fn Change) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background()) //nolint:errcheck
	if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '3s'`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, key); err != nil {
		return err
	}
	if err := fn(ctx, tx, now().UTC()); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Actor is who did it: a person, a device, or the service itself.
type Actor struct {
	Kind  string   `json:"kind"`
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Roles []string `json:"roles,omitempty"`
}

// ServiceActor is what a service did by itself.
func ServiceActor(name string) Actor { return Actor{Kind: "system", ID: name, Name: name} }

// People are the profiles of persons; the TV mode's service account (viewer) is not one of them.
var People = []string{"operator", "quality", "manager"}

// Person is who sent this request, from the token.
func Person(r *http.Request) Actor {
	c := ClaimsFrom(r.Context())
	var roles []string
	for _, role := range People {
		if c.HasAnyRole(role) {
			roles = append(roles, role)
		}
	}
	return Actor{Kind: "user", ID: c.Subject, Name: c.Username, Roles: roles}
}

// Justification reads why a person did something; an optional one may be empty.
func Justification(w http.ResponseWriter, text string, required bool) (string, bool) {
	if text == "" && !required {
		return "", true
	}
	t, err := Text(text, 10, 500, "a justificativa")
	if err != nil {
		WriteError(w, http.StatusBadRequest, err.Error())
		return "", false
	}
	return t, true
}

// Opt turns "" into null.
func Opt(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// TimestampPtr formats an instant that may not exist.
func TimestampPtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := Timestamp(*t)
	return &s
}
