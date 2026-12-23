package telemetry

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Zone as configured: the active profile is chosen by TELEMETRY_PROFILE (padrao or demo).
type Zone struct {
	Code             string
	Name             string
	DivergenceLimitC float64
	Profiles         map[string]Profile
	SensorIDs        []string
}

type Registry struct {
	Zones       []Zone
	ZoneByCode  map[string]*Zone
	SensorZone  map[string]string
	ProfileName string
}

func (r *Registry) Profile(zoneCode string) Profile {
	return r.ZoneByCode[zoneCode].Profiles[r.ProfileName]
}

type seedFile struct {
	Zones []struct {
		Code             string  `json:"code"`
		Name             string  `json:"name"`
		DivergenceLimitC float64 `json:"divergenceLimitC"`
		Profiles         map[string]struct {
			MinC                 float64 `json:"minC"`
			MaxC                 float64 `json:"maxC"`
			MaxOutOfRangeSeconds int     `json:"maxOutOfRangeSeconds"`
			NoSignalAfterSeconds int     `json:"noSignalAfterSeconds"`
		} `json:"profiles"`
	} `json:"zones"`
	Sensors []struct {
		ID                   string `json:"id"`
		ZoneCode             string `json:"zoneCode"`
		CalibrationDueInDays int    `json:"calibrationDueInDays"`
	} `json:"sensors"`
}

// LoadSeed reads zones, profiles and sensors from seed/warehouse.json and stores them in the
// database. Zones and profiles are configuration and are updated; a sensor's calibration date is
// fixed at its first load (seed dates are relative to the load day).
func LoadSeed(ctx context.Context, pool *pgxpool.Pool, path, profileName string) (*Registry, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var seed seedFile
	if err := json.Unmarshal(raw, &seed); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	reg := &Registry{ZoneByCode: map[string]*Zone{}, SensorZone: map[string]string{}, ProfileName: profileName}
	for _, z := range seed.Zones {
		zone := Zone{Code: z.Code, Name: z.Name, DivergenceLimitC: z.DivergenceLimitC, Profiles: map[string]Profile{}}
		for name, p := range z.Profiles {
			zone.Profiles[name] = Profile{
				Name: name, MinC: p.MinC, MaxC: p.MaxC,
				MaxOut:        time.Duration(p.MaxOutOfRangeSeconds) * time.Second,
				NoSignalAfter: time.Duration(p.NoSignalAfterSeconds) * time.Second,
			}
		}
		if _, ok := zone.Profiles[profileName]; !ok {
			return nil, fmt.Errorf("zona %s não tem o perfil %q", z.Code, profileName)
		}
		reg.Zones = append(reg.Zones, zone)
	}
	sort.Slice(reg.Zones, func(i, j int) bool { return reg.Zones[i].Code < reg.Zones[j].Code })
	for i := range reg.Zones {
		reg.ZoneByCode[reg.Zones[i].Code] = &reg.Zones[i]
	}
	for _, s := range seed.Sensors {
		z, ok := reg.ZoneByCode[s.ZoneCode]
		if !ok {
			return nil, fmt.Errorf("sensor %s em zona desconhecida %s", s.ID, s.ZoneCode)
		}
		z.SensorIDs = append(z.SensorIDs, s.ID)
		reg.SensorZone[s.ID] = s.ZoneCode
	}
	for i := range reg.Zones {
		sort.Strings(reg.Zones[i].SensorIDs)
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(context.Background()) //nolint:errcheck
	for _, z := range reg.Zones {
		if _, err := tx.Exec(ctx, `
			INSERT INTO zones (code, name, divergence_limit_c) VALUES ($1, $2, $3)
			ON CONFLICT (code) DO UPDATE SET name = EXCLUDED.name,
			    divergence_limit_c = EXCLUDED.divergence_limit_c, updated_at = now()`,
			z.Code, z.Name, z.DivergenceLimitC); err != nil {
			return nil, err
		}
		for _, p := range z.Profiles {
			if _, err := tx.Exec(ctx, `
				INSERT INTO zone_profiles (zone_code, name, min_c, max_c, max_out_of_range_seconds, no_signal_after_seconds)
				VALUES ($1, $2, $3, $4, $5, $6)
				ON CONFLICT (zone_code, name) DO UPDATE SET min_c = EXCLUDED.min_c, max_c = EXCLUDED.max_c,
				    max_out_of_range_seconds = EXCLUDED.max_out_of_range_seconds,
				    no_signal_after_seconds = EXCLUDED.no_signal_after_seconds`,
				z.Code, p.Name, p.MinC, p.MaxC, int(p.MaxOut/time.Second), int(p.NoSignalAfter/time.Second)); err != nil {
				return nil, err
			}
		}
	}
	for _, s := range seed.Sensors {
		if _, err := tx.Exec(ctx, `
			INSERT INTO sensors (id, zone_code, calibration_due) VALUES ($1, $2, current_date + $3::int)
			ON CONFLICT (id) DO UPDATE SET zone_code = EXCLUDED.zone_code`,
			s.ID, s.ZoneCode, s.CalibrationDueInDays); err != nil {
			return nil, err
		}
	}
	return reg, tx.Commit(ctx)
}

// CalibrationExpired lists sensors whose calibration date has passed.
func CalibrationExpired(ctx context.Context, pool *pgxpool.Pool) (map[string]bool, error) {
	rows, err := pool.Query(ctx, `SELECT id, calibration_due < current_date FROM sensors`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		var expired bool
		if err := rows.Scan(&id, &expired); err != nil {
			return nil, err
		}
		out[id] = expired
	}
	return out, rows.Err()
}
