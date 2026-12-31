package yard

import (
	"testing"
	"time"
)

var (
	rule2026 = Rule{ValidFrom: "2026-04-14", FreeMinutes: 300, CentsPerTonneHour: 250, Source: "teste"}
	rule2025 = Rule{ValidFrom: "2025-04-14", FreeMinutes: 300, CentsPerTonneHour: 241, Source: "teste"}
	policy   = Policy{WarnBefore: 60 * Minute, CostHorizon: 60 * Minute, RefusalCooldown: 30 * Minute, CallOverdue: 20 * Minute}
	t0       = time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
)

func TestNothingIsDueUpToFiveHoursInclusive(t *testing.T) {
	for _, e := range []Elapsed{0, Minute, 299 * Minute, 300 * Minute} {
		if c := rule2026.Charge(e, 30_000); c != (Charge{}) {
			t.Fatalf("%d min: cobrança %+v", e.Minutes(), c)
		}
	}
}

func TestBothReadingsOfTheLaw(t *testing.T) {
	cases := []struct {
		name       string
		elapsed    Elapsed
		capacityKg int
		want       Charge
	}{
		// One millisecond past the limit starts an hour ("ou fração").
		{"início da 6ª hora", 300*Minute + 1, 30_000, Charge{1, 7_500, 6, 45_000}},
		{"6 horas exatas", 6 * Hour, 30_000, Charge{1, 7_500, 6, 45_000}},
		{"6 h 01", 6*Hour + Minute, 30_000, Charge{2, 15_000, 7, 52_500}},
		{"9 horas, carreta de 30 t", 9 * Hour, 30_000, Charge{4, 30_000, 9, 67_500}},
		{"tonelagem quebrada", 6 * Hour, 27_500, Charge{1, 6_875, 6, 41_250}},
		{"meio centavo sobe", 6 * Hour, 3_002, Charge{1, 751, 6, 4_503}},
	}
	for _, c := range cases {
		if got := rule2026.Charge(c.elapsed, c.capacityKg); got != c.want {
			t.Errorf("%s: %+v, esperado %+v", c.name, got, c.want)
		}
	}
}

func TestTheRuleIsTheOneInForceOnTheArrivalDateOfTheSite(t *testing.T) {
	site, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	rules := []Rule{rule2026, rule2025}
	// 02:30 UTC of April 14 is still April 13 at the site.
	r, ok := RuleFor(rules, time.Date(2026, 4, 14, 2, 30, 0, 0, time.UTC), site)
	if !ok || r.CentsPerTonneHour != 241 {
		t.Fatalf("véspera da mudança: %+v", r)
	}
	r, ok = RuleFor(rules, time.Date(2026, 4, 14, 3, 0, 0, 0, time.UTC), site)
	if !ok || r.CentsPerTonneHour != 250 {
		t.Fatalf("dia da mudança: %+v", r)
	}
	if _, ok = RuleFor(rules, time.Date(2020, 1, 1, 12, 0, 0, 0, time.UTC), site); ok {
		t.Fatal("não há regra antes de 2025 no cadastro")
	}
}

func TestTheFastClockChangesTheWaitOnlyOnTheWall(t *testing.T) {
	fast := Clock{Speed: 180}
	if got := fast.Between(t0, t0.Add(100*time.Second)); got != 5*Hour {
		t.Fatalf("100 s a 180x: %d min", got.Minutes())
	}
	if got := fast.Real(5 * Hour); got != 100*time.Second {
		t.Fatalf("5 h a 180x duram %s", got)
	}
	if got := (Clock{Speed: 1}).Between(t0.Add(time.Second), t0); got != 0 {
		t.Fatalf("relógio do leitor atrasado não vira tempo negativo: %d", got)
	}
}

func waiting(id string, waited Elapsed, capacityKg, expected int) Visit {
	return Visit{ID: id, Status: Waiting, ArrivedAt: t0.Add(-Clock{1}.Real(waited)), CapacityKg: capacityKg,
		ExpectedMinutes: expected, ClockSpeed: 1, Rule: rule2026, Operation: "UNLOAD"}
}

func TestRiskWarnsWhileThereIsStillTimeToAct(t *testing.T) {
	cases := []struct {
		name   string
		waited Elapsed
		want   string
	}{
		// 90-minute operation: the last moment to dock is 3 h 30 after the arrival.
		{"recém-chegado", 10 * Minute, RiskOK},
		{"2 h 29", 149 * Minute, RiskOK},
		{"2 h 30: falta 1 h para o último momento de encostar", 150 * Minute, RiskAttention},
		{"3 h 30: último momento", 210 * Minute, RiskAttention},
		{"3 h 31: não termina mais a tempo", 211 * Minute, RiskLate},
		{"5 h exatas: ainda sem custo", 300 * Minute, RiskLate},
		{"passou das 5 h", 300*Minute + 1, RiskExceeded},
	}
	for _, c := range cases {
		a := waiting("a", c.waited, 30_000, 90).Assess(t0, policy)
		if a.Risk != c.want {
			t.Errorf("%s: %s, esperado %s", c.name, a.Risk, c.want)
		}
	}
	a := waiting("a", 60*Minute, 30_000, 90).Assess(t0, policy)
	if want := t0.Add(150 * time.Minute); !a.DockBy.Equal(want) {
		t.Fatalf("encostar até %s, esperado %s", a.DockBy, want)
	}
	if want := t0.Add(240 * time.Minute); !a.LimitAt.Equal(want) {
		t.Fatalf("limite às %s, esperado %s", a.LimitAt, want)
	}
}

func TestRiskDuringTheOperation(t *testing.T) {
	docked := func(waited, worked Elapsed) Visit {
		v := waiting("a", waited, 30_000, 90)
		at := t0.Add(-Clock{1}.Real(worked))
		v.Status, v.DockedAt = Docked, &at
		return v
	}
	cases := []struct {
		name           string
		waited, worked Elapsed
		want           string
	}{
		{"no ritmo", 200 * Minute, 30 * Minute, RiskOK},
		{"passou do previsto, ainda dentro do limite", 200 * Minute, 95 * Minute, RiskAttention},
		{"vai terminar depois do limite", 250 * Minute, 30 * Minute, RiskLate},
		{"passou das 5 h na doca", 310 * Minute, 80 * Minute, RiskExceeded},
	}
	for _, c := range cases {
		if a := docked(c.waited, c.worked).Assess(t0, policy); a.Risk != c.want {
			t.Errorf("%s: %s, esperado %s", c.name, a.Risk, c.want)
		}
	}
}

func TestTheClockStopsAtTheRelease(t *testing.T) {
	v := waiting("a", 10*Hour, 30_000, 90)
	released := v.ArrivedAt.Add(4 * time.Hour)
	v.Status, v.ReleasedAt = Released, &released
	a := v.Assess(t0, policy)
	if a.Elapsed != 4*Hour || a.Risk != RiskOK || a.Charge != (Charge{}) {
		t.Fatalf("liberado em 4 h e contado como %d min, %s, %+v", a.Elapsed.Minutes(), a.Risk, a.Charge)
	}
}

func TestAStayNeverGoesBackExceptForACallThatWasUndone(t *testing.T) {
	all := []string{Waiting, Called, Docked, Released, Departed}
	want := map[string]bool{
		"WAITING>CALLED": true, "WAITING>DOCKED": true, "WAITING>DEPARTED": true,
		"CALLED>WAITING": true, "CALLED>DOCKED": true, "CALLED>DEPARTED": true,
		"DOCKED>RELEASED": true, "DOCKED>DEPARTED": true, "RELEASED>DEPARTED": true,
	}
	for _, from := range all {
		for _, to := range all {
			if got := canGo(from, to); got != want[from+">"+to] {
				t.Errorf("%s para %s: %v", from, to, got)
			}
		}
	}
}
