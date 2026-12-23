package platform

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const testIssuer = "http://localhost:8180/realms/torre"

func jwksServer(t *testing.T, key *rsa.PrivateKey, kid string) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/meta":
			_ = json.NewEncoder(w).Encode(map[string]string{"jwks_uri": srv.URL + "/jwks"})
		case "/jwks":
			_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
				"kid": kid, "kty": "RSA", "use": "sig", "alg": "RS256",
				"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
				"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
			}}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func sign(t *testing.T, key *rsa.PrivateKey, kid string, claims jwt.MapClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	tok.Header["kid"] = kid
	s, err := tok.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func validClaims() jwt.MapClaims {
	now := time.Now()
	return jwt.MapClaims{"iss": testIssuer, "aud": []string{"torre-bff"}, "sub": "u-1", "preferred_username": "operador.demo",
		"roles": []string{"operator"}, "iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix()}
}

func TestVerifier(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	srv := jwksServer(t, key, "k1")
	v := NewVerifier(OIDCConfig{Issuer: testIssuer, MetadataURL: srv.URL + "/meta", Audience: "torre-bff"},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx := context.Background()

	c, err := v.Verify(ctx, sign(t, key, "k1", validClaims()))
	if err != nil || c.Username != "operador.demo" || c.Roles[0] != "operator" {
		t.Fatalf("token válido recusado: %v %+v", err, c)
	}

	with := func(k string, val any) jwt.MapClaims { m := validClaims(); m[k] = val; return m }
	refused := map[string]string{
		"outra chave":    sign(t, other, "k1", validClaims()),
		"kid estranho":   sign(t, key, "k9", validClaims()),
		"emissor errado": sign(t, key, "k1", with("iss", "http://evil/realms/torre")),
		"audiência":      sign(t, key, "k1", with("aud", []string{"torre-inventory"})),
		"vencido":        sign(t, key, "k1", with("exp", time.Now().Add(-2*time.Minute).Unix())),
		"sem exp":        sign(t, key, "k1", func() jwt.MapClaims { m := validClaims(); delete(m, "exp"); return m }()),
		"sem sub":        sign(t, key, "k1", with("sub", "")),
		"lixo":           "abc.def.ghi",
	}
	none, _ := jwt.NewWithClaims(jwt.SigningMethodNone, validClaims()).SignedString(jwt.UnsafeAllowNoneSignatureType)
	refused["alg none"] = none
	hs, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, validClaims()).SignedString(key.N.Bytes())
	refused["HS256 com a chave pública"] = hs
	for name, tok := range refused {
		if _, err := v.Verify(ctx, tok); err == nil {
			t.Errorf("%s: token aceito", name)
		}
	}
}

func TestRequireAuth(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	srv := jwksServer(t, key, "k1")
	v := NewVerifier(OIDCConfig{Issuer: testIssuer, MetadataURL: srv.URL + "/meta", Audience: "torre-bff"},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health/live", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) })
	mux.HandleFunc("GET /zones", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) })
	h := v.RequireAuth(mux)
	call := func(path, auth string) int {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	cases := []struct {
		path, auth string
		want       int
	}{
		{"/health/live", "", 200},
		{"/zones", "", 401},
		{"/zones", "Basic abc", 401},
		{"/zones", "Bearer x.y.z", 401},
		{"/nao-existe", "", 401}, // does not reveal which routes exist
		{"/zones", "Bearer " + sign(t, key, "k1", validClaims()), 200},
	}
	for _, c := range cases {
		if got := call(c.path, c.auth); got != c.want {
			t.Errorf("%s %q: %d, esperado %d", c.path, c.auth, got, c.want)
		}
	}
}

func TestRequireRole(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	srv := jwksServer(t, key, "k1")
	v := NewVerifier(OIDCConfig{Issuer: testIssuer, MetadataURL: srv.URL + "/meta", Audience: "torre-bff"},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /verify", RequireRole(func(w http.ResponseWriter, r *http.Request) {
		if ClaimsFrom(r.Context()).Username == "" {
			t.Error("claims ausentes no contexto")
		}
		w.WriteHeader(200)
	}, "manager", "quality"))
	h := v.RequireAuth(mux)
	call := func(roles []string) int {
		claims := validClaims()
		claims["roles"] = roles
		req := httptest.NewRequest(http.MethodGet, "/verify", nil)
		req.Header.Set("Authorization", "Bearer "+sign(t, key, "k1", claims))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	for _, c := range []struct {
		roles []string
		want  int
	}{
		{[]string{"operator"}, 403},
		{nil, 403},
		{[]string{"quality"}, 200},
		{[]string{"operator", "manager"}, 200},
	} {
		if got := call(c.roles); got != c.want {
			t.Errorf("perfis %v: %d, esperado %d", c.roles, got, c.want)
		}
	}
	// Outside RequireAuth there are no claims: the role check refuses.
	rec := httptest.NewRecorder()
	RequireRole(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) }, "manager")(rec,
		httptest.NewRequest(http.MethodGet, "/verify", nil))
	if rec.Code != 403 {
		t.Errorf("sem RequireAuth: %d, esperado 403", rec.Code)
	}
}
