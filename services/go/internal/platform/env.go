// Package platform holds the code shared by the Go services: configuration from environment
// variables, CloudEvents envelope, Kafka client, transactional outbox and health endpoints.
package platform

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Env reads configuration only from environment variables (Azure requirement).
type Env struct{ missing []string }

func (e *Env) Required(key string) string {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		e.missing = append(e.missing, key)
	}
	return v
}

func (e *Env) Optional(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func (e *Env) Duration(key string, def time.Duration) time.Duration {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		e.missing = append(e.missing, key+" (duração inválida)")
		return def
	}
	return d
}

func (e *Env) Bool(key string, def bool) bool {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		e.missing = append(e.missing, key+" (booleano inválido)")
		return def
	}
	return b
}

// Err reports every missing or invalid variable at once.
func (e *Env) Err() error {
	if len(e.missing) == 0 {
		return nil
	}
	return fmt.Errorf("configuração ausente ou inválida: %s", strings.Join(e.missing, ", "))
}
