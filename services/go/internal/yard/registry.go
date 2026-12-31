package yard

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"time"
	_ "time/tzdata" // the runtime image must not decide whether the site's time zone exists

	"github.com/jackc/pgx/v5/pgxpool"
)

// VehicleType: total capacity (what the law uses) and the planned length of the operation.
type VehicleType struct {
	Code             string `json:"code"`
	Name             string `json:"name"`
	CapacityKg       int    `json:"capacityKg"`
	OperationMinutes int    `json:"operationMinutes"`
}

type Named struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// Site is the yard's configuration, read from the seed. Segment rules are data, not code (docs/decisoes/0004).
type Site struct {
	Location     *time.Location
	Docks        []SiteDock
	ReaderDock   map[string]string // dock reader id -> dock
	Gates        map[string]bool
	VehicleTypes []VehicleType
	Carriers     []Named
	Owners       []Named
	Rules        []Rule
	Policy       Policy
	Clock        Clock

	types    map[string]VehicleType
	carriers map[string]string
	owners   map[string]string
}

type SiteDock struct {
	Code         string `json:"code"`
	Name         string `json:"name"`
	Refrigerated bool   `json:"refrigerated"`
	ReaderID     string `json:"readerId"`
}

type seedFile struct {
	Site struct {
		Timezone string `json:"timezone"`
	} `json:"site"`
	Owners []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"owners"`
	Docks []SiteDock `json:"docks"`
	Yard  struct {
		Gates        []struct{ ID string } `json:"gates"`
		VehicleTypes []VehicleType         `json:"vehicleTypes"`
		Carriers     []Named               `json:"carriers"`
		WaitingRules []Rule                `json:"waitingRules"`
		Policy       struct {
			WarnBeforeMinutes      int `json:"warnBeforeMinutes"`
			CostHorizonMinutes     int `json:"costHorizonMinutes"`
			RefusalCooldownMinutes int `json:"refusalCooldownMinutes"`
			CallOverdueMinutes     int `json:"callOverdueMinutes"`
		} `json:"policy"`
	} `json:"yard"`
}

// ParseSite validates the seed; a site without docks, rules or gates cannot run a yard.
func ParseSite(raw []byte, clock Clock) (*Site, error) {
	var f seedFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, err
	}
	loc, err := time.LoadLocation(f.Site.Timezone)
	if err != nil || f.Site.Timezone == "" {
		return nil, fmt.Errorf("fuso horário do local inválido: %q", f.Site.Timezone)
	}
	y := f.Yard
	if len(f.Docks) == 0 || len(y.Gates) == 0 || len(y.VehicleTypes) == 0 || len(y.Carriers) == 0 || len(y.WaitingRules) == 0 {
		return nil, fmt.Errorf("cadastro do pátio incompleto: docas %d, portarias %d, tipos de veículo %d, transportadoras %d, regras %d",
			len(f.Docks), len(y.Gates), len(y.VehicleTypes), len(y.Carriers), len(y.WaitingRules))
	}
	s := &Site{
		Location: loc, Docks: f.Docks, VehicleTypes: y.VehicleTypes, Carriers: y.Carriers, Rules: y.WaitingRules, Clock: clock,
		ReaderDock: map[string]string{}, Gates: map[string]bool{},
		types: map[string]VehicleType{}, carriers: map[string]string{}, owners: map[string]string{},
		Policy: Policy{
			WarnBefore:      Elapsed(y.Policy.WarnBeforeMinutes) * Minute,
			CostHorizon:     Elapsed(y.Policy.CostHorizonMinutes) * Minute,
			RefusalCooldown: Elapsed(y.Policy.RefusalCooldownMinutes) * Minute,
			CallOverdue:     Elapsed(y.Policy.CallOverdueMinutes) * Minute,
		},
	}
	if s.Policy.WarnBefore <= 0 || s.Policy.CostHorizon <= 0 || s.Policy.RefusalCooldown <= 0 || s.Policy.CallOverdue <= 0 {
		return nil, fmt.Errorf("política do pátio com tempo zerado ou negativo: %+v", y.Policy)
	}
	for _, d := range f.Docks {
		if _, dup := s.ReaderDock[d.ReaderID]; dup || d.ReaderID == "" {
			return nil, fmt.Errorf("leitor da doca %s ausente ou repetido", d.Code)
		}
		s.ReaderDock[d.ReaderID] = d.Code
	}
	sort.Slice(s.Docks, func(i, j int) bool { return s.Docks[i].Code < s.Docks[j].Code })
	for _, g := range y.Gates {
		s.Gates[g.ID] = true
	}
	for _, t := range y.VehicleTypes {
		if t.CapacityKg <= 0 || t.OperationMinutes <= 0 {
			return nil, fmt.Errorf("tipo de veículo %s sem capacidade ou tempo previsto", t.Code)
		}
		s.types[t.Code] = t
	}
	for _, c := range y.Carriers {
		s.carriers[c.Code] = c.Name
	}
	for _, o := range f.Owners {
		s.Owners = append(s.Owners, Named{Code: o.ID, Name: o.Name})
		s.owners[o.ID] = o.Name
	}
	for _, r := range s.Rules {
		if _, err := time.Parse(time.DateOnly, r.ValidFrom); err != nil || r.FreeMinutes <= 0 || r.CentsPerTonneHour < 0 || r.Source == "" {
			return nil, fmt.Errorf("regra de espera inválida: %+v", r)
		}
	}
	return s, nil
}

// LoadSite reads the seed and stores docks and rules. A dock keeps its situation (blocked or not). A rule
// already stored never changes: past stays were calculated with it, so a new amount needs a new date.
func LoadSite(ctx context.Context, pool *pgxpool.Pool, path string, clock Clock) (*Site, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	site, err := ParseSite(raw, clock)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(context.Background()) //nolint:errcheck
	for _, d := range site.Docks {
		if _, err := tx.Exec(ctx, `
			INSERT INTO docks (code, name, refrigerated) VALUES ($1, $2, $3)
			ON CONFLICT (code) DO UPDATE SET name = EXCLUDED.name, refrigerated = EXCLUDED.refrigerated`,
			d.Code, d.Name, d.Refrigerated); err != nil {
			return nil, err
		}
	}
	for _, r := range site.Rules {
		if _, err := tx.Exec(ctx, `
			INSERT INTO waiting_rules (valid_from, free_minutes, cents_per_tonne_hour, source)
			VALUES ($1::text::date, $2, $3, $4) ON CONFLICT (valid_from) DO NOTHING`,
			r.ValidFrom, r.FreeMinutes, r.CentsPerTonneHour, r.Source); err != nil {
			return nil, err
		}
		var same bool
		if err := tx.QueryRow(ctx, `
			SELECT free_minutes = $2 AND cents_per_tonne_hour = $3 FROM waiting_rules WHERE valid_from = $1::text::date`,
			r.ValidFrom, r.FreeMinutes, r.CentsPerTonneHour).Scan(&same); err != nil {
			return nil, err
		}
		if !same {
			return nil, fmt.Errorf("a regra de %s já foi gravada com outro valor: cadastre o novo valor com uma nova data", r.ValidFrom)
		}
	}
	return site, tx.Commit(ctx)
}

// Identifiers. The vehicle code belongs to the site: a real plate does not fit the pattern, so it cannot
// enter by mistake (a plate can identify a person).
var (
	vehicleRe = regexp.MustCompile(`^CAM-[0-9]{3,6}$`)
	orderRe   = regexp.MustCompile(`^PED-[0-9]{4,10}$`)
	uuidRe    = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

// Arrival is what the gate knows about a truck.
type Arrival struct {
	VehicleCode  string `json:"vehicleCode"`
	VehicleType  string `json:"vehicleType"`
	CapacityKg   int    `json:"capacityKg"`
	Refrigerated bool   `json:"refrigerated"`
	Operation    string `json:"operation"`
	CarrierCode  string `json:"carrierCode"`
	OwnerID      string `json:"ownerId"`
	OrderNumber  string `json:"orderNumber"`
}

// Check returns the reason an arrival cannot be accepted, or "".
func (s *Site) Check(a Arrival) string {
	switch {
	case !vehicleRe.MatchString(a.VehicleCode):
		return "código do veículo inválido (use CAM- e de 3 a 6 números; placa não entra)"
	case s.types[a.VehicleType].Code == "":
		return "tipo de veículo desconhecido"
	case a.CapacityKg < 500 || a.CapacityKg > 100_000:
		return "capacidade fora de 500 kg a 100 t"
	case a.Operation != "LOAD" && a.Operation != "UNLOAD":
		return "operação inválida (LOAD ou UNLOAD)"
	case s.carriers[a.CarrierCode] == "":
		return "transportadora desconhecida"
	case s.owners[a.OwnerID] == "":
		return "depositante desconhecido"
	case a.OrderNumber != "" && !orderRe.MatchString(a.OrderNumber):
		return "número de pedido inválido"
	case a.OrderNumber != "" && a.Operation != "LOAD":
		return "só um veículo que vem carregar tem pedido"
	}
	return ""
}
