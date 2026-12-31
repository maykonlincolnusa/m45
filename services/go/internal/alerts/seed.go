package alerts

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"
)

// LoadPolicy reads the "alerts" section of the site's configuration. The demonstration profile only
// shortens how long somebody has to take an occurrence.
func LoadPolicy(path, profile string) (Policy, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Policy{}, err
	}
	var file struct {
		Alerts struct {
			HorizonMinutes int `json:"horizonMinutes"`
			Profiles       map[string]struct {
				AcknowledgeSeconds map[string]int `json:"acknowledgeSeconds"`
			} `json:"profiles"`
			Slow struct {
				MinSamples int     `json:"minSamples"`
				Deviations float64 `json:"deviations"`
			} `json:"slow"`
		} `json:"alerts"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return Policy{}, fmt.Errorf("%s: %w", path, err)
	}
	c := file.Alerts
	chosen, ok := c.Profiles[profile]
	if !ok {
		return Policy{}, fmt.Errorf("perfil %q não existe em alerts.profiles", profile)
	}
	if c.HorizonMinutes < 1 || c.Slow.MinSamples < 3 || c.Slow.Deviations <= 0 {
		return Policy{}, errors.New("alerts: horizonMinutes, slow.minSamples (3 ou mais) e slow.deviations são obrigatórios")
	}
	p := Policy{
		Horizon: time.Duration(c.HorizonMinutes) * time.Minute, Acknowledge: map[string]time.Duration{},
		MinSamples: c.Slow.MinSamples, Deviations: c.Slow.Deviations,
	}
	for severity, seconds := range chosen.AcknowledgeSeconds {
		if _, known := rank[severity]; !known || seconds < 1 {
			return Policy{}, fmt.Errorf("alerts: prazo inválido para %q", severity)
		}
		p.Acknowledge[severity] = time.Duration(seconds) * time.Second
	}
	return p, nil
}
