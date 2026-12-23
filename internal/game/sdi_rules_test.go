package game

import "testing"

// A mod's SDI figures reach the upkeep, the allowance, the strength of a program
// already funded, and what the strength does to an arriving attack or missile.
func TestModdedSDI(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	d := w.AddHuman("def", "Carthage")
	d.Regions = RegionMix{Coastal: 99}
	d.syncLand()
	d.SDIFunding = 2_500_000 // 50% over 100 regions in the base game
	if got := w.SDIStrength(d); got != 50 {
		t.Fatalf("base strength = %d, want 50", got)
	}
	force := []Contribution{{Owner: "att", AttackForce: AttackForce{Jets: 1_000, Bombers: 1_000}}}
	atk := RemoteAttack{Offense: force[0].offense(), Kind: NormalAttack, Contributors: force}

	w.Rules = BaseRules()
	w.Rules.SDI = SDIRules{UpkeepPct: 10, AllowancePct: 40, AllowanceMin: 100, AllowanceMax: 900_000, Step: 100,
		StrengthLandDivisor: 40, StrengthMax: 20, JetReduction: 100, BomberReduction: 50, MissileIntercept: 0}
	if got := w.SDIMaintenance(d); got != 250_000 {
		t.Errorf("upkeep = %d, want 250,000", got)
	}
	if got := w.SDISpendAllowance(d); got != 900_000 {
		t.Errorf("allowance = %d, want the cap of 900,000", got)
	}
	if got := w.SDIStrength(d); got != 20 {
		t.Errorf("strength = %d, want 25 held to 20", got)
	}
	if got := w.offenseAgainstSDI(atk, d); got != atk.Offense*80/100 {
		t.Errorf("offense = %d, want 80%% of %d", got, atk.Offense)
	}
	if got := w.arrivingBombers(atk, d); got != 900 {
		t.Errorf("bombers = %d, want 900", got)
	}
	d.Gold = 1_000
	if _, err := w.FundSDI(d, 250); err != nil || d.SDIFunding != 2_500_200 {
		t.Errorf("funding = %d (%v), want 200 added", d.SDIFunding, err)
	}
	for range 500 {
		if _, why := w.stopArrivingMissile(d, OpNuclear, "Selby of Home"); why == specialIntercepted {
			t.Fatal("a program that intercepts nothing shot a missile down")
		}
	}
}

// Paying short scales a program of any size: its funding times a part-payment
// passes an int64.
func TestPaySDIShortfallSurvivesAHugeProgram(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	e := w.AddHuman("me", "Mine")
	e.SDIFunding, e.Gold = 100_000_000_000, 2_000_000_000
	w.PaySDI(e, e.Gold) // half of the 4 billion due
	if e.SDIFunding != 50_000_000_000 {
		t.Errorf("funding = %d, want half", e.SDIFunding)
	}
}
