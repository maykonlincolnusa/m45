package platform

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// OIDCConfig: the token is the user's own, issued to the panel. The issuer is the public URL the browser
// sees; the metadata and the signing keys are read through the internal network.
type OIDCConfig struct {
	Issuer      string
	MetadataURL string
	Audience    string
}

// Verifier validates RS256 access tokens against the provider's published keys (JWKS).
// Only RS256 is accepted: "none" and HMAC algorithms are refused before any key is looked at.
type Verifier struct {
	cfg    OIDCConfig
	client *http.Client
	log    *slog.Logger

	mu        sync.RWMutex
	keys      map[string]*rsa.PublicKey
	fetchedAt time.Time
}

func NewVerifier(cfg OIDCConfig, log *slog.Logger) *Verifier {
	return &Verifier{cfg: cfg, client: &http.Client{Timeout: 5 * time.Second}, log: log, keys: map[string]*rsa.PublicKey{}}
}

// Claims of an authenticated request.
type Claims struct {
	Subject  string
	Username string
	Roles    []string
}

func (v *Verifier) Verify(ctx context.Context, raw string) (*Claims, error) {
	type tokenClaims struct {
		jwt.RegisteredClaims
		PreferredUsername string   `json:"preferred_username"`
		Roles             []string `json:"roles"`
	}
	var c tokenClaims
	_, err := jwt.ParseWithClaims(raw, &c, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		if kid == "" {
			return nil, errors.New("token sem kid")
		}
		return v.key(ctx, kid)
	},
		jwt.WithValidMethods([]string{"RS256"}),
		jwt.WithIssuer(v.cfg.Issuer),
		jwt.WithAudience(v.cfg.Audience),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
		jwt.WithLeeway(30*time.Second),
	)
	if err != nil {
		return nil, err
	}
	if c.Subject == "" {
		return nil, errors.New("token sem sub")
	}
	return &Claims{Subject: c.Subject, Username: c.PreferredUsername, Roles: c.Roles}, nil
}

// key returns the public key with this kid, refreshing the JWKS at most every 30 s (key rotation).
func (v *Verifier) key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	v.mu.RLock()
	k, ok := v.keys[kid]
	recent := time.Since(v.fetchedAt) < 30*time.Second
	v.mu.RUnlock()
	if ok {
		return k, nil
	}
	if recent {
		return nil, fmt.Errorf("chave %q desconhecida", kid)
	}
	if err := v.refresh(ctx); err != nil {
		return nil, err
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	if k, ok := v.keys[kid]; ok {
		return k, nil
	}
	return nil, fmt.Errorf("chave %q desconhecida", kid)
}

func (v *Verifier) refresh(ctx context.Context) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if time.Since(v.fetchedAt) < 30*time.Second {
		return nil
	}
	v.fetchedAt = time.Now()
	var meta struct {
		JWKSURI string `json:"jwks_uri"`
	}
	if err := v.getJSON(ctx, v.cfg.MetadataURL, &meta); err != nil {
		return fmt.Errorf("metadados OIDC: %w", err)
	}
	var set struct {
		Keys []struct {
			Kid string `json:"kid"`
			Kty string `json:"kty"`
			Use string `json:"use"`
			Alg string `json:"alg"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if err := v.getJSON(ctx, meta.JWKSURI, &set); err != nil {
		return fmt.Errorf("JWKS: %w", err)
	}
	keys := map[string]*rsa.PublicKey{}
	for _, k := range set.Keys {
		if k.Kty != "RSA" || (k.Use != "" && k.Use != "sig") || (k.Alg != "" && k.Alg != "RS256") {
			continue
		}
		n, err1 := base64.RawURLEncoding.DecodeString(k.N)
		e, err2 := base64.RawURLEncoding.DecodeString(k.E)
		if err1 != nil || err2 != nil || len(e) > 4 {
			continue
		}
		keys[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
	}
	if len(keys) == 0 {
		return errors.New("JWKS sem chave RS256 de assinatura")
	}
	v.keys = keys
	v.log.Info("chaves OIDC carregadas", "keys", len(keys))
	return nil
}

func (v *Verifier) getJSON(ctx context.Context, url string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := v.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out)
}

// RequireAuth wraps the API: every route except /health/* needs a valid bearer token. Unknown routes
// also answer 401 without a token, so the API does not reveal which routes exist.
func (v *Verifier) RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/health/") {
			next.ServeHTTP(w, r)
			return
		}
		raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || raw == "" {
			w.Header().Set("WWW-Authenticate", `Bearer`)
			WriteError(w, http.StatusUnauthorized, "autenticação obrigatória")
			return
		}
		claims, err := v.Verify(r.Context(), strings.TrimSpace(raw))
		if err != nil {
			// The reason goes to the log only at debug level and never with the token itself.
			v.log.Debug("token recusado", "err", err)
			w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
			WriteError(w, http.StatusUnauthorized, "token inválido")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), claimsKey{}, claims)))
	})
}

type claimsKey struct{}

// ClaimsFrom returns the claims RequireAuth put in the request context (nil outside it).
func ClaimsFrom(ctx context.Context) *Claims {
	c, _ := ctx.Value(claimsKey{}).(*Claims)
	return c
}

// HasAnyRole reports whether the token carries at least one of the roles.
func (c *Claims) HasAnyRole(roles ...string) bool {
	if c == nil {
		return false
	}
	for _, have := range c.Roles {
		for _, want := range roles {
			if have == want {
				return true
			}
		}
	}
	return false
}

// RequireRole answers 403 unless the authenticated user has one of the roles. The profile is checked
// here, on the server, whatever the panel shows or hides.
func RequireRole(h http.HandlerFunc, roles ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !ClaimsFrom(r.Context()).HasAnyRole(roles...) {
			WriteError(w, http.StatusForbidden, "perfil sem permissão para esta consulta")
			return
		}
		h(w, r)
	}
}
