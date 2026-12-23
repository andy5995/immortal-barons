package game

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

// missileOps are the three missiles with the dial and the row each lands as in
// these tests; the Sabre is aimed until it lands on its food row.
var missileOps = []struct {
	op   SpecialOp
	kind EffectKind
}{{OpNuclear, EffectIPNuclear}, {OpChemical, EffectIPChemical}, {OpSabre, EffectSabreFood}}

// landMissile fires op at a realm of 1000 regions, 40 of them waste, on the far
// board until one lands as kind, and returns the answer and that realm.
func landMissile(t *testing.T, op SpecialOp, kind EffectKind, food int, edit func(fx *AttackEffects)) (AttackResult, *World, *Empire) {
	t.Helper()
	for seed := int64(1); seed < 400; seed++ {
		cfg := DefaultConfig()
		cfg.BoardID = "far"
		w := NewWorldSeed(cfg, seed)
		d := w.AddHuman("d", "Rome")
		d.Protection = 0
		d.Regions = RegionMix{Coastal: 500, Agricultural: 460, Waste: 40}
		d.syncLand()
		d.People, d.Food = 100_000, food
		d.Troopers, d.Turrets, d.Tanks, d.SDIFunding = 0, 0, 0, 0
		if edit != nil {
			moddedIP(w, kind, edit)
		}
		res := w.resolveRemoteSpecialOp(RemoteSpecialOp{ID: 1, FromBoard: "home", FromEmpire: "Alethia",
			TargetEmpire: "Rome", Op: op, Dial: 7})
		landed := res.Outcome == OutcomeWon || res.Outcome == OutcomeNegligible
		if op == OpSabre {
			text := ""
			if len(d.Events) > 0 {
				text = d.Events[len(d.Events)-1].Text
			}
			landed = landed && (res.Missile != nil && res.Missile.Kind == kind || edit == nil && strings.Contains(text, "food supply"))
		}
		if landed {
			return res, w, d
		}
	}
	t.Fatal("no missile landed on any seed")
	return AttackResult{}, nil, nil
}

// A game without mods sends exactly what it did before a missile's answer could
// carry anything for one.
func TestAnUnmoddedMissileCarriesNoModData(t *testing.T) {
	for _, m := range missileOps {
		res, _, _ := landMissile(t, m.op, m.kind, 5000, nil)
		b, err := json.Marshal(res)
		must(t, err)
		if strings.Contains(string(b), "Missile") {
			t.Errorf("%s: the answer carries mod data: %s", m.op, b)
		}
	}
}

// A mod's missile captures land and costs the realm that fired it people: the
// land leaves the target, never as waste, and both reach the firer with the
// answer, in time or late, once (#422).
func TestAMissilesCaptureAndBlowbackComeHome(t *testing.T) {
	edit := func(fx *AttackEffects) {
		fx.Target.Capture = Roll{Pct: 10}
		fx.Attacker.People = Roll{Pct: 5}
	}
	for _, m := range missileOps {
		for _, late := range []bool{false, true} {
			res, _, d := landMissile(t, m.op, m.kind, 5000, edit)
			if d.Land != 900 || d.Regions.Waste < 40 {
				t.Errorf("%s: the target holds %d regions, %d waste; want 900 and at least 40", m.op, d.Land, d.Regions.Waste)
			}
			if ev := lastEvent(t, d); !strings.Contains(ev, "Alethia of home captured 100 of your regions.") {
				t.Errorf("%s: the target read %q", m.op, ev)
			}

			w, e := identityWorld(t)
			moddedIP(w, m.kind, edit)
			e.People = 10_000
			must(t, w.SendSpecialOp(e, "far", "Rome", m.op, 7))
			res.ID = w.InFlight[0].ID
			if late {
				giveUp(t, w)
			}
			w.receive(Packet{FromBoard: "far", Results: []AttackResult{res}})
			w.receive(Packet{FromBoard: "far", Results: []AttackResult{res}})
			if e.PendingRegions != 100 || e.People != 9500 {
				t.Errorf("%s late %v: %d regions to place and %d people, want 100 and 9500", m.op, late, e.PendingRegions, e.People)
			}
			if ev := lastEvent(t, e); !strings.Contains(ev, "Your own losses: 500 people.") || !strings.Contains(ev, "You captured 100 of Rome's regions.") {
				t.Errorf("%s late %v: the firer read %q", m.op, late, ev)
			}
		}
	}
}

// A Sabre that took nothing but land hit its target.
func TestASabreThatOnlyCapturesIsAHit(t *testing.T) {
	res, _, d := landMissile(t, OpSabre, EffectSabreFood, 0, func(fx *AttackEffects) { fx.Target.Capture = Roll{Pct: 10} })
	if !res.Won || res.Outcome != OutcomeWon || res.Missile.Captured != 100 {
		t.Errorf("result %+v, want a hit with 100 regions", res)
	}
	if got, want := lastEvent(t, d), "Alethia of home's S3-Sabre hit your realm. Alethia of home captured 100 of your regions."; got != want {
		t.Errorf("the target read %q, want %q", got, want)
	}
}

// The firing board credits what the missile it sent can have brought.
func TestAMissilesAnswerIsHeldToWhatWasSent(t *testing.T) {
	capture := func(fx *AttackEffects) { fx.Target.Capture = Roll{Pct: 10} }
	for _, c := range []struct {
		name    string
		rules   EffectKind
		outcome AttackOutcome
		sent    MissileEffect
		want    int
	}{
		// The league's mods were replaced while the answer was on its way.
		{"no capture in the rules any more", EffectIPChemical, OutcomeWon, MissileEffect{Kind: EffectIPNuclear, Captured: 50}, 50},
		{"another missile's kind", EffectIPChemical, OutcomeWon, MissileEffect{Kind: EffectIPChemical, Captured: 50}, 0},
		{"below zero", EffectIPNuclear, OutcomeWon, MissileEffect{Kind: EffectIPNuclear, Captured: -50}, 0},
		{"no such kind", EffectIPNuclear, OutcomeWon, MissileEffect{Kind: "bogus", Captured: 50}, 0},
		{"shot down", EffectIPNuclear, OutcomeIntercepted, MissileEffect{Kind: EffectIPNuclear, Captured: 50}, 0},
		{"past the most a realm can hold", EffectIPNuclear, OutcomeWon, MissileEffect{Kind: EffectIPNuclear, Captured: math.MaxInt}, 2_147_483_647},
	} {
		w, e := identityWorld(t)
		moddedIP(w, c.rules, capture)
		must(t, w.SendSpecialOp(e, "far", "Rome", OpNuclear, 0))
		w.receive(Packet{FromBoard: "far", Results: []AttackResult{{ID: w.InFlight[0].ID, TargetBoard: "far",
			TargetEmpire: "Rome", Kind: string(OpNuclear), Won: c.outcome == OutcomeWon, Outcome: c.outcome, Missile: &c.sent}}})
		if e.PendingRegions != c.want {
			t.Errorf("%s: credited %d regions, want %d", c.name, e.PendingRegions, c.want)
		}
	}
}
