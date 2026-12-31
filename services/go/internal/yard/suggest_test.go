package yard

import (
	"fmt"
	"math/rand"
	"testing"
)

var (
	coldDock = Dock{Code: "DOCA-01", Refrigerated: true}
	dryDock2 = Dock{Code: "DOCA-02"}
	dryDock3 = Dock{Code: "DOCA-03"}
)

func refrigerated(v Visit) Visit { v.Refrigerated = true; return v }

func one(t *testing.T, got []Proposal) Proposal {
	t.Helper()
	if len(got) != 1 {
		t.Fatalf("esperava uma sugestão, vieram %d: %+v", len(got), got)
	}
	return got[0]
}

func TestTheTruckThatCostsMoreToDelayGoesFirst(t *testing.T) {
	small := waiting("pequeno", 6*Hour, 3_000, 30)
	large := waiting("carreta", 6*Hour-Minute, 30_000, 90)
	got := one(t, Suggest(t0, []Dock{dryDock2}, []Visit{small, large}, nil, policy))
	if got.VisitID != "carreta" || got.Reason != ReasonCostOfDelay || got.AvoidsCents != 7_500 {
		t.Fatalf("%+v", got)
	}
}

func TestBeforeAnyCostTheOneWithLeastTimeLeftGoesFirst(t *testing.T) {
	// The bitrem arrived later, but its operation takes 120 minutes: it has less time left to dock.
	truck := waiting("truck", 60*Minute, 14_000, 60)
	bitrem := waiting("bitrem", 30*Minute, 38_000, 120)
	got := one(t, Suggest(t0, []Dock{dryDock2}, []Visit{truck, bitrem}, nil, policy))
	if got.VisitID != "bitrem" || got.Reason != ReasonClosestToLimit || got.AvoidsCents != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestASmallTruckIsNotForgottenInAnOverloadedYard(t *testing.T) {
	small := waiting("pequeno", 10*Hour, 3_000, 30)
	large := waiting("carreta", 7*Hour, 30_000, 90)
	got := one(t, Suggest(t0, []Dock{dryDock2}, []Visit{large, small}, nil, policy))
	if got.VisitID != "pequeno" || got.Reason != ReasonLongestWait {
		t.Fatalf("%+v", got)
	}
}

func TestRefrigeratedCargoOnlyGoesToARefrigeratedDock(t *testing.T) {
	cold := refrigerated(waiting("frio", 4*Hour, 14_000, 60))
	if got := Suggest(t0, []Dock{dryDock2, dryDock3}, []Visit{cold}, nil, policy); len(got) != 0 {
		t.Fatalf("carga refrigerada em doca seca: %+v", got)
	}
	// The dry truck is more urgent, but the only refrigerated dock is kept for the refrigerated one.
	dry := waiting("seco", 9*Hour, 38_000, 120)
	got := one(t, Suggest(t0, []Dock{coldDock}, []Visit{dry, cold}, nil, policy))
	if got.VisitID != "frio" {
		t.Fatalf("%+v", got)
	}
	// With no refrigerated truck around, the dry truck may use it, after the dry docks.
	got = one(t, Suggest(t0, []Dock{coldDock}, []Visit{dry}, nil, policy))
	if got.VisitID != "seco" || got.DockCode != "DOCA-01" {
		t.Fatalf("%+v", got)
	}
	got = one(t, Suggest(t0, []Dock{coldDock, dryDock3}, []Visit{dry}, nil, policy))
	if got.DockCode != "DOCA-03" {
		t.Fatalf("caminhão seco ocupou a doca refrigerada com doca seca livre: %+v", got)
	}
}

func TestATruckWithHeldCargoDoesNotTakeADock(t *testing.T) {
	held := waiting("retido", 6*Hour, 30_000, 90)
	held.Operation, held.OrderNumber, held.OrderStatus = "LOAD", "PED-000101", "BLOCKED"
	free := waiting("livre", 10*Minute, 3_000, 30)
	got := one(t, Suggest(t0, []Dock{dryDock2}, []Visit{held, free}, nil, policy))
	if got.VisitID != "livre" {
		t.Fatalf("%+v", got)
	}
	held.OrderStatus = "READY"
	got = one(t, Suggest(t0, []Dock{dryDock2}, []Visit{held, free}, nil, policy))
	if got.VisitID != "retido" {
		t.Fatalf("com o pedido liberado, volta a ter prioridade: %+v", got)
	}
}

func TestARefusedPairIsNotSuggestedAgain(t *testing.T) {
	a, b := waiting("a", 4*Hour, 30_000, 90), waiting("b", 1*Hour, 30_000, 90)
	refused := map[string]bool{pair("DOCA-02", "a"): true}
	got := one(t, Suggest(t0, []Dock{dryDock2}, []Visit{a, b}, refused, policy))
	if got.VisitID != "b" {
		t.Fatalf("%+v", got)
	}
}

// Whatever the yard looks like, no truck and no dock appears twice, refrigerated cargo never goes to a dry
// dock, and no dock stays idle while a truck that could use it waits.
func TestSuggestionsAreAlwaysConsistent(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	for round := range 3000 {
		var docks []Dock
		for i := range 1 + rng.Intn(6) {
			docks = append(docks, Dock{Code: fmt.Sprintf("DOCA-%02d", i+1), Refrigerated: rng.Intn(3) == 0})
		}
		var visits []Visit
		byID := map[string]Visit{}
		for i := range rng.Intn(12) {
			v := waiting(fmt.Sprintf("v%d", i), Elapsed(rng.Intn(800))*Minute, 1_000+rng.Intn(40_000), 30+rng.Intn(100))
			v.Refrigerated = rng.Intn(3) == 0
			if rng.Intn(5) == 0 {
				v.Operation, v.OrderStatus = "LOAD", "BLOCKED"
			}
			visits = append(visits, v)
			byID[v.ID] = v
		}
		got := Suggest(t0, docks, visits, nil, policy)
		seenDock, seenVisit := map[string]bool{}, map[string]bool{}
		refrigeratedDock := map[string]bool{}
		for _, d := range docks {
			refrigeratedDock[d.Code] = d.Refrigerated
		}
		for _, p := range got {
			v := byID[p.VisitID]
			if seenDock[p.DockCode] || seenVisit[p.VisitID] {
				t.Fatalf("rodada %d: doca ou caminhão repetido: %+v", round, got)
			}
			if v.Refrigerated && !refrigeratedDock[p.DockCode] || v.CargoHeld() {
				t.Fatalf("rodada %d: sugestão impossível: %+v", round, p)
			}
			seenDock[p.DockCode], seenVisit[p.VisitID] = true, true
		}
		for _, d := range docks {
			for _, v := range visits {
				if seenDock[d.Code] || seenVisit[v.ID] || v.CargoHeld() {
					continue
				}
				if v.Refrigerated && d.Refrigerated || !v.Refrigerated && !d.Refrigerated {
					t.Fatalf("rodada %d: %s livre com %s esperando", round, d.Code, v.ID)
				}
			}
		}
	}
}

func TestAnOpenSuggestionStaysUntilItIsImpossibleOrClearlyWorse(t *testing.T) {
	a := waiting("a", 2*Hour, 30_000, 90)
	b := waiting("b", 2*Hour+10*Minute, 30_000, 90)
	open := []Open{{ID: "s1", DockCode: "DOCA-02", VisitID: "a", Reason: ReasonClosestToLimit}}
	// b has less time left, but nobody pays anything yet: the screen does not change.
	plan := Replan(t0, []Dock{dryDock2}, []Visit{a, b}, open, nil, policy)
	if len(plan.Expire) != 0 || len(plan.Create) != 0 || len(plan.Update) != 0 {
		t.Fatalf("a sugestão mudou sem motivo: %+v", plan)
	}
	// c would cost money to delay: it takes the place.
	c := waiting("c", 7*Hour, 30_000, 90)
	plan = Replan(t0, []Dock{dryDock2}, []Visit{a, b, c}, open, nil, policy)
	if len(plan.Expire) != 1 || len(plan.Create) != 1 || plan.Create[0].VisitID != "c" {
		t.Fatalf("%+v", plan)
	}
	// The dock was taken: the suggestion is gone, and there is no other dock to suggest.
	plan = Replan(t0, nil, []Visit{a, b}, open, nil, policy)
	if len(plan.Expire) != 1 || len(plan.Create) != 0 {
		t.Fatalf("%+v", plan)
	}
	// A second dock is freed: the suggestion stays and the other truck gets its own.
	plan = Replan(t0, []Dock{dryDock2, dryDock3}, []Visit{a, b}, open, nil, policy)
	if len(plan.Expire) != 0 || len(plan.Create) != 1 || plan.Create[0].VisitID != "b" || plan.Create[0].DockCode != "DOCA-03" {
		t.Fatalf("%+v", plan)
	}
}

func TestADryTruckGivesTheRefrigeratedDockBack(t *testing.T) {
	dry, cold := waiting("seco", 2*Hour, 30_000, 90), refrigerated(waiting("frio", 5*Minute, 14_000, 60))
	open := []Open{{ID: "s1", DockCode: "DOCA-01", VisitID: "seco", Reason: ReasonClosestToLimit}}
	plan := Replan(t0, []Dock{coldDock}, []Visit{dry, cold}, open, nil, policy)
	if len(plan.Expire) != 1 || len(plan.Create) != 1 || plan.Create[0].VisitID != "frio" {
		t.Fatalf("%+v", plan)
	}
}

// The plan can be applied one round after the other and settles: with nothing new, nothing changes.
func TestReplanSettles(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	for round := range 2000 {
		docks := []Dock{coldDock, dryDock2, dryDock3}
		var visits []Visit
		for i := range rng.Intn(9) {
			v := waiting(fmt.Sprintf("v%d", i), Elapsed(rng.Intn(700))*Minute, 1_000+rng.Intn(40_000), 30+rng.Intn(100))
			v.Refrigerated = rng.Intn(3) == 0
			visits = append(visits, v)
		}
		var open []Open
		apply := func(p Plan) {
			keep := open[:0:0]
			for _, o := range open {
				gone := false
				for _, x := range p.Expire {
					gone = gone || x.ID == o.ID
				}
				for _, u := range p.Update {
					if u.ID == o.ID {
						o = u
					}
				}
				if !gone {
					keep = append(keep, o)
				}
			}
			for _, c := range p.Create {
				keep = append(keep, Open{ID: c.DockCode + c.VisitID, DockCode: c.DockCode, VisitID: c.VisitID, Reason: c.Reason, AvoidsCents: c.AvoidsCents})
			}
			open = keep
			docksSeen, visitsSeen := map[string]bool{}, map[string]bool{}
			for _, o := range open {
				if docksSeen[o.DockCode] || visitsSeen[o.VisitID] {
					t.Fatalf("rodada %d: duas sugestões abertas para a mesma doca ou caminhão: %+v", round, open)
				}
				docksSeen[o.DockCode], visitsSeen[o.VisitID] = true, true
			}
		}
		for range 4 {
			apply(Replan(t0, docks, visits, open, nil, policy))
		}
		if p := Replan(t0, docks, visits, open, nil, policy); len(p.Expire)+len(p.Create)+len(p.Update) != 0 {
			t.Fatalf("rodada %d: as sugestões não estabilizam: %+v", round, p)
		}
	}
}
