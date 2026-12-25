package game

import "testing"

// weaponSwitches is each switch with the same-planet missile and the Special
// Operation it takes out of the game.
var weaponSwitches = []struct {
	name   string
	off    WeaponsOff
	strike EffectKind
	op     SpecialOp
}{
	{"nuclear", WeaponsOff{Nuclear: true}, EffectNuclear, OpNuclear},
	{"chemical", WeaponsOff{Chemical: true}, EffectChemical, OpChemical},
	{"biological", WeaponsOff{Biological: true}, EffectBiological, ""},
	{"food market", WeaponsOff{BombFood: true}, "", OpBombFood},
	{"trading market", WeaponsOff{BombMarket: true}, "", OpBombMarket},
	{"trade routes", WeaponsOff{BombRoutes: true}, "", OpBombRoutes},
	{"undermine", WeaponsOff{Undermine: true}, "", OpUndermine},
}

// Each switch refuses its own weapon in every form it has, at no cost, and
// leaves every other weapon alone (#362).
func TestWeaponSwitchRefusesItsWeaponAlone(t *testing.T) {
	for _, tc := range weaponSwitches {
		t.Run(tc.name, func(t *testing.T) {
			strikes := map[EffectKind]func(*World, *Empire, *Empire) (Msg, error){
				EffectNuclear: (*World).NuclearStrike, EffectChemical: (*World).ChemicalStrike,
				EffectBiological: (*World).BiologicalStrike,
			}
			for kind, fire := range strikes {
				w := NewWorldSeed(DefaultConfig(), 1)
				w.Config.WeaponsOff = tc.off
				a, d := w.AddHuman("a", "Alpha"), w.AddHuman("b", "Bravo")
				a.Gold = 1_000_000_000
				_, err := fire(w, a, d)
				if kind != tc.strike {
					if err != nil {
						t.Errorf("%s strike refused: %v", kind, err)
					}
					continue
				}
				if err != ErrWeaponDisabled {
					t.Errorf("%s strike: %v, want ErrWeaponDisabled", kind, err)
				}
				if a.Gold != 1_000_000_000 {
					t.Errorf("a refused %s strike cost %d gold", kind, 1_000_000_000-a.Gold)
				}
			}
			for _, op := range []SpecialOp{OpBombFood, OpBombMarket, OpBombRoutes, OpUndermine, OpNuclear, OpChemical, OpSabre} {
				from, _, attacker, target := specialOpWorlds(t)
				from.Config.WeaponsOff = tc.off
				err := from.SendSpecialOp(attacker, "Bravo BBS", target.Name, op, 5)
				if op != tc.op {
					if err != nil {
						t.Errorf("%s refused: %v", op, err)
					}
					continue
				}
				if err != ErrWeaponDisabled {
					t.Errorf("%s: %v, want ErrWeaponDisabled", op, err)
				}
				if attacker.Gold != 10_000_000_000 || attacker.Bombers != 500 || len(from.Outbox) != 0 {
					t.Errorf("a refused %s spent something or queued a packet", op)
				}
			}
		})
	}
}

// A weapon sent from a board that still allows it does nothing where it is
// switched off, and the answer tells the sender why.
func TestArrivingWeaponThatIsOffIsRefused(t *testing.T) {
	for _, tc := range weaponSwitches {
		if tc.op == "" {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			from, to, attacker, target := specialOpWorlds(t)
			to.Config.WeaponsOff = tc.off
			to.FoodMarketSupply = 4000
			target.People = 100_000
			target.Investments = []Investment{{Amount: 1_000_000, Return: 1_000_000, MaturesDay: to.GameDay + 1}}
			landNextBombingRun(to)
			attacker.Gold = 1_000_000_000 // under the money cap, so a refund fits
			if err := from.SendSpecialOp(attacker, "Bravo BBS", target.Name, tc.op, 0); err != nil {
				t.Fatal(err)
			}
			events := len(attacker.Events)

			answer := to.receive(from.Outbox[0])

			if target.Regions.Waste != 0 || target.People != 100_000 || to.FoodMarketSupply != 4000 ||
				target.Investments[0].Amount != 1_000_000 {
				t.Errorf("the refused weapon did damage")
			}
			if len(answer.Results) != 1 || answer.Results[0].Outcome != "refused" {
				t.Fatalf("answer %+v, want one refused result", answer.Results)
			}
			if !newsHas(to, "That weapon is not part of this game.") {
				t.Errorf("the target's planet read %v", to.NewsToday)
			}

			from.applyResultHome(answer.Results[0], nil)

			if len(from.InFlight) != 0 {
				t.Error("the op is still in flight after its refusal arrived")
			}
			if !newsHas(from, "Bravo BBS refused Alpha Baron's ") {
				t.Errorf("the sender's planet read %v", from.NewsToday)
			}
			// Everything it cost comes home, so the sender is told in person too.
			if len(attacker.Events) != events+1 {
				t.Errorf("sender got %d events, want 1", len(attacker.Events)-events)
			}
			if attacker.Gold != 1_000_000_000 || attacker.Bombers != 500 {
				t.Errorf("sender holds %d gold and %d Bombers, want all of both back", attacker.Gold, attacker.Bombers)
			}
		})
	}
}

func newsHas(w *World, text string) bool {
	for _, n := range w.NewsToday {
		if contains(n.Text, text) {
			return true
		}
	}
	return false
}

// A computer baron picks among the missiles left, and spends its attack
// elsewhere when none is.
func TestAIPicksOnlyMissilesInTheGame(t *testing.T) {
	w, agg, _ := warWorld(t)
	aiTurnWhere(t, w, agg, 96, AIStrikePct)
	w.Config.WeaponsOff = WeaponsOff{Nuclear: true, Biological: true}
	if m, ok := w.aiPickMissile(agg); !ok || m.name != "chemical" {
		t.Errorf("picked %q (%v), want chemical, the only one on", m.name, ok)
	}
	w.Config.WeaponsOff.Chemical = true
	if m, ok := w.aiPickMissile(agg); ok {
		t.Errorf("picked %q with every missile off", m.name)
	}
}

// A league test baron's rotation goes only through the operations left.
func TestLeagueAISendsOnlyOpsInTheGame(t *testing.T) {
	from, _, attacker, _ := specialOpWorlds(t)
	from.Config.MissileOps = false
	from.Config.WeaponsOff = WeaponsOff{BombFood: true, BombMarket: true, Undermine: true}
	for round := range 3 {
		attacker.Bombers = 500
		if err := from.aiLeagueSpecial(attacker, []string{"Bravo BBS"}, round); err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
	}
	for _, op := range from.Outbox[0].SpecialOps {
		if op.Op != OpBombRoutes {
			t.Errorf("sent %s, want only %s", op.Op, OpBombRoutes)
		}
	}
	from.Config.WeaponsOff.BombRoutes = true
	if err := from.aiLeagueSpecial(attacker, []string{"Bravo BBS"}, 0); err != errAILeagueIdle {
		t.Errorf("with every operation off: %v, want errAILeagueIdle", err)
	}
}
