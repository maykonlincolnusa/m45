package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"
)

// Check is one readiness condition; it returns nil when ready.
type Check struct {
	Name string
	Fn   func(ctx context.Context) error
	// Warning: the problem is reported, but the service still answers and stays ready.
	Warning bool
}

// RegisterHealth adds /health/live (process up) and /health/ready (every dependency reachable).
func RegisterHealth(mux *http.ServeMux, checks []Check) {
	mux.HandleFunc("GET /health/live", func(w http.ResponseWriter, _ *http.Request) {
		WriteJSON(w, http.StatusOK, map[string]string{"status": "UP"})
	})
	mux.HandleFunc("GET /health/ready", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		result := map[string]string{}
		status := http.StatusOK
		for _, c := range checks {
			if err := c.Fn(ctx); err != nil {
				// Anonymous endpoint: only UP/DOWN here, the reason goes to the log.
				result[c.Name] = "DOWN"
				if c.Warning {
					continue
				}
				slog.Warn("prontidão: dependência indisponível", "check", c.Name, "err", err)
				status = http.StatusServiceUnavailable
			} else {
				result[c.Name] = "UP"
			}
		}
		overall := "UP"
		if status != http.StatusOK {
			overall = "DOWN"
		}
		WriteJSON(w, status, map[string]any{"status": overall, "checks": result})
	})
}

// HealthcheckCommand is the container healthcheck (distroless images have no shell or curl).
func HealthcheckCommand(addr string) int {
	client := http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://" + addr + "/health/ready")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "status", resp.StatusCode)
		return 1
	}
	return 0
}

func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func WriteError(w http.ResponseWriter, status int, msg string) {
	WriteJSON(w, status, map[string]string{"error": msg})
}
