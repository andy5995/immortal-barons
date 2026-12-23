package game

import (
	"fmt"
	"strings"
	"testing"
)

func newAttackerAndTarget(t *testing.T) (*World, *Empire, *Empire) {
	t.Helper()
	cfg := DefaultConfig()
	w := NewWorldSeed(cfg, 1)
	w.AddAIEmpires(1)
	a := w.AddHuman("att", "Attacker")
	a.Protection = 0
	a.Gold = 10_000_000 // enough to afford covert/WMD op costs; gold-asserting tests reset it
	d := w.Empires[0]
	d.Protection = 0
	return w, a, d
}

func TestNuclearStrike(t *testing.T) {
	w, a, d := newAttackerAndTarget(t)
	a.Gold = 10_000_000
	// A realm needs real size for the strike to bite: the damage is a percentage
	// of the target's regions, truncated, so a 15-region starter realm can shrug
	// off a missile entirely (as it does in the original).
	d.Regions = defaultRegionMix(500)
	d.syncLand()
	beforeLand := d.Land
	beforeEvents := len(d.Events)

	report, err := w.NuclearStrike(a, d)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.IsZero() {
		t.Error("expected a non-empty attacker report")
	}
	if a.Gold != 10_000_000-w.NukeCost(d) {
		t.Errorf("gold not deducted: got %d", a.Gold)
	}
	// A nuke ruins land, it does not remove it: the total is untouched and the
	// difference shows up as waste.
	if d.Land != beforeLand {
		t.Errorf("land should be unchanged, before=%d after=%d", beforeLand, d.Land)
	}
	if d.Regions.Waste <= 0 {
		t.Errorf("expected waste regions, got %d", d.Regions.Waste)
	}
	if d.Regions.Total() != d.Land {
		t.Errorf("region mix out of sync: total=%d land=%d", d.Regions.Total(), d.Land)
	}
	if len(d.Events) != beforeEvents+1 {
		t.Fatalf("expected one victim event, got %d new", len(d.Events)-beforeEvents)
	}
	if !strings.Contains(d.Events[len(d.Events)-1].Text, "nuclear") {
		t.Errorf("victim event should mention nuclear: %q", d.Events[len(d.Events)-1].Text)
	}
}

func TestNuclearStrikeCantAfford(t *testing.T) {
	w, a, d := newAttackerAndTarget(t)
	a.Gold = 0
	beforeLand := d.Land
	beforeEvents := len(d.Events)

	_, err := w.NuclearStrike(a, d)
	if err != ErrCantAfford {
		t.Fatalf("expected ErrCantAfford, got %v", err)
	}
	if d.Land != beforeLand {
		t.Errorf("target land should be unchanged, before=%d after=%d", beforeLand, d.Land)
	}
	if len(d.Events) != beforeEvents {
		t.Errorf("target should have no new events")
	}
}

func TestChemicalStrike(t *testing.T) {
	w, a, d := newAttackerAndTarget(t)
	a.Gold, a.Bank = 100_000_000, 0
	d.Regions = defaultRegionMix(500)
	d.syncLand()
	d.People, d.Morale, d.Support = 20_000, 100, 90
	beforeLand := d.Land

	cost := w.ChemCost(d)
	report, err := w.ChemicalStrike(a, d)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.IsZero() {
		t.Error("expected a non-empty attacker report")
	}
	if a.Gold != 100_000_000-cost {
		t.Errorf("gold not deducted: got %d", a.Gold)
	}
	// A flat fifth of the population, with no roll behind it — golden literals,
	// so a retune has to bring new evidence rather than follow the constants.
	if d.People != 16_000 {
		t.Errorf("people = %d, want 16000 (a fifth of 20000 gassed)", d.People)
	}
	if d.Morale != 75 {
		t.Errorf("morale = %d, want 75 (100 x 3/4)", d.Morale)
	}
	if d.Support != 60 {
		t.Errorf("support = %d, want 60 (90 x 2/3)", d.Support)
	}
	// Land is ruined, not removed: the total holds and the difference is waste.
	if d.Land != beforeLand {
		t.Errorf("land should be unchanged, before=%d after=%d", beforeLand, d.Land)
	}
	if d.Regions.Waste <= 0 {
		t.Errorf("expected waste regions, got %d", d.Regions.Waste)
	}
	if d.Regions.Total() != d.Land {
		t.Errorf("region mix out of sync: total=%d land=%d", d.Regions.Total(), d.Land)
	}
	// Troopers are the biological weapon's business, not this one's.
	if d.Troopers != 100 {
		t.Errorf("troopers = %d, want the untouched 100", d.Troopers)
	}
}

// The missile is priced off the target's people AND its land, and the two terms
// are golden literals read out of the original.
func TestChemCostReadsPeopleAndLand(t *testing.T) {
	// 200 BRE population units (20 IB people to each) and 500 regions.
	if got, want := (&World{}).ChemCostForTarget(200*PopBREUnitScale, 500), int64(200*94+500*2037); got != want {
		t.Errorf("chemical price = %d, want %d", got, want)
	}
	if got := (&World{}).ChemCostForTarget(1_000_000*PopBREUnitScale, 1_000_000); got != 50_000_000 {
		t.Errorf("price against a huge realm = %d, want the 50,000,000 cap", got)
	}
}

func TestBiologicalStrike(t *testing.T) {
	w, a, d := newAttackerAndTarget(t)
	a.Gold, a.Bank = 100_000_000, 0
	d.People, d.Troopers, d.Morale, d.Support = 20_000, 10_000, 100, 90
	beforeLand := d.Land
	beforeWaste := d.Regions.Waste

	cost := w.BioCost(d)
	report, err := w.BiologicalStrike(a, d)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.IsZero() {
		t.Error("expected a non-empty attacker report")
	}
	if a.Gold != 100_000_000-cost {
		t.Errorf("gold not deducted: got %d", a.Gold)
	}
	// 9-13% of the people and 12-20% of the troopers.
	if d.People < 20_000-2_600 || d.People > 20_000-1_800 {
		t.Errorf("people = %d, want 9-13%% of 20000 killed", d.People)
	}
	if d.Troopers < 10_000-2_000 || d.Troopers > 10_000-1_200 {
		t.Errorf("troopers = %d, want 12-20%% of 10000 killed", d.Troopers)
	}
	if d.Morale != 50 {
		t.Errorf("morale = %d, want 50 (halved)", d.Morale)
	}
	if d.Support != 60 {
		t.Errorf("support = %d, want 60 (90 x 2/3)", d.Support)
	}
	// The plague touches no land at all — not even by ruining it.
	if d.Land != beforeLand {
		t.Errorf("land should be unchanged, before=%d after=%d", beforeLand, d.Land)
	}
	if d.Regions.Waste != beforeWaste {
		t.Errorf("waste = %d, want the untouched %d", d.Regions.Waste, beforeWaste)
	}
}

// The biological missile is priced off all three of the figures it hurts.
func TestBioCostReadsTroopersPeopleAndLand(t *testing.T) {
	got := (&World{}).BioCostForTarget(1_000, 200*PopBREUnitScale, 500)
	if want := int64(1000*23 + 200*434 + 500*1237); got != want {
		t.Errorf("biological price = %d, want %d", got, want)
	}
	if got := (&World{}).BioCostForTarget(1, 1_000_000*PopBREUnitScale, 1_000_000); got != 50_000_000 {
		t.Errorf("price against a huge realm = %d, want the 50,000,000 cap", got)
	}
}

// No missile can finish a realm off: the chemical and biological strikes take
// percentages, and the nuclear one leaves every region on the target's books.
func TestStrikesCannotEliminateARealm(t *testing.T) {
	for seed := int64(1); seed <= 20; seed++ {
		cfg := DefaultConfig()
		w := NewWorldSeed(cfg, seed)
		w.AddAIEmpires(1)
		a := w.AddHuman("att", "Attacker")
		a.Protection, a.Gold = 0, 1_000_000_000
		d := w.Empires[0]
		d.Protection = 0
		d.Regions = defaultRegionMix(40)
		d.syncLand()
		d.People, d.Troopers = 60, 3

		for range 20 {
			a.Gold = 1_000_000_000
			if _, err := w.ChemicalStrike(a, d); err != nil {
				t.Fatalf("seed %d: chemical: %v", seed, err)
			}
			if _, err := w.BiologicalStrike(a, d); err != nil {
				t.Fatalf("seed %d: biological: %v", seed, err)
			}
			if _, err := w.NuclearStrike(a, d); err != nil {
				t.Fatalf("seed %d: nuclear: %v", seed, err)
			}
		}
		if !d.Alive {
			t.Errorf("seed %d: a realm was eliminated by missiles alone", seed)
		}
		if d.Land != 40 {
			t.Errorf("seed %d: land = %d, want the untouched 40", seed, d.Land)
		}
	}
}

// The bank is not reached past: a missile the gold in hand cannot cover is
// refused with the savings untouched, and the menu offers the bank from there.
// The original spends the bank itself — see payArmsDealer on the divergence.
func TestMissileLeavesTheBankAlone(t *testing.T) {
	w, a, d := newAttackerAndTarget(t)
	cost := w.NukeCost(d)
	a.Gold, a.Bank = cost-1_000, 5_000

	if _, err := w.NuclearStrike(a, d); err != ErrCantAfford {
		t.Fatalf("expected ErrCantAfford, got %v", err)
	}
	if a.Gold != cost-1_000 || a.Bank != 5_000 {
		t.Errorf("gold/bank = %d/%d, want %d/5000 untouched", a.Gold, a.Bank, cost-1_000)
	}
}

// Gold in hand has to cover it.
func TestMissileRefusedWhenGoldFallsShort(t *testing.T) {
	w, a, d := newAttackerAndTarget(t)
	a.Gold, a.Bank = 1, 1

	if _, err := w.NuclearStrike(a, d); err != ErrCantAfford {
		t.Fatalf("expected ErrCantAfford, got %v", err)
	}
}

func TestRaidFactionWinLose(t *testing.T) {
	w, a, _ := newAttackerAndTarget(t)

	// An overwhelming force against the easiest faction (Humans, index 0) wins
	// against a landed faction: the captured land is parked untyped in the
	// raid's own save, and the count is returned for the menu picker (#21).
	a.Troopers = 1_000_000
	a.Jets = 0
	a.Tanks = 0
	w.Pirates[0].Land = 400 // ensure the faction holds land to capture
	beforeLand := a.Land

	report, captured := raidText(w, a, 0, 1_000_000, 0, 0)
	if report == "" {
		t.Error("expected a non-empty report")
	}
	if captured <= 0 {
		t.Errorf("expected a positive captured-land count on a win, got %d", captured)
	}
	// Held untyped in the raid's own save, so the picker has it to place.
	if a.PendingRegions != captured || a.Land != beforeLand {
		t.Errorf("pending = %d, Land = %d; want %d, %d: the captured land must be parked before the picker runs",
			a.PendingRegions, a.Land, captured, beforeLand)
	}
	if a.Land != a.Regions.Total() {
		t.Errorf("Land/Regions invariant broken: Land=%d Regions.Total()=%d", a.Land, a.Regions.Total())
	}

	// A token force against the last faction (Ammonians, index 8) loses
	// and the committed troopers drop. Committed big enough that a 2-6% loss
	// does not round to zero.
	a.Troopers = 10_000
	beforeTroopers := a.Troopers

	w.Pirates[8].LootTanks = 1 << 20 // far beyond what is sent, so the loss is certain
	report, _ = raidText(w, a, 8, 10_000, 0, 0)
	if report == "" {
		t.Error("expected a non-empty report")
	}
	if a.Troopers >= beforeTroopers {
		t.Errorf("expected troopers lost on a loss, before=%d after=%d", beforeTroopers, a.Troopers)
	}
}

// The decontamination allowance is the original's: a fifth of the pile, floored
// at WasteDecontamFloor, and never more waste than the realm actually holds.
func TestDecontaminateAllowance(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	e := w.AddHuman("a", "Ashfields")

	for _, tc := range []struct{ waste, want int }{
		{0, 0},   // nothing ruined, nothing to clean
		{4, 4},   // below the floor: capped by what is held
		{40, 10}, // a fifth would be 8, so the floor of 10 wins
		{500, 100},
	} {
		e.Regions = RegionMix{Coastal: 1000, Waste: tc.waste}
		e.syncLand()
		if got := w.DecontaminateAllowance(e); got != tc.want {
			t.Errorf("allowance with %d waste = %d, want %d", tc.waste, got, tc.want)
		}
	}
}

func TestDecontaminateRestoresLand(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	e := w.AddHuman("a", "Ashfields")
	e.Regions = RegionMix{Coastal: 1000, Waste: 500}
	e.syncLand()
	e.Gold = 1_000_000_000

	before := e.Land
	cost := w.DecontaminateCost(e)
	cleaned := w.Decontaminate(e, cost)

	if cleaned != 100 {
		t.Errorf("cleaned %d regions, want the whole 100-region allowance", cleaned)
	}
	if e.Regions.Waste != 400 {
		t.Errorf("waste = %d, want 400", e.Regions.Waste)
	}
	if e.Land != before {
		t.Errorf("land changed during decontamination: %d -> %d", before, e.Land)
	}
	if e.Gold != 1_000_000_000-cost {
		t.Errorf("gold = %d, want %d", e.Gold, 1_000_000_000-cost)
	}
}

// Cleaning in steps within a turn draws on one allowance: the share is of the
// pile the turn began with, so a second visit cannot clean a fresh fifth of
// what is left.
func TestDecontaminateAllowanceIsPerTurn(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	e := w.AddHuman("a", "Ashfields")
	e.Regions = RegionMix{Coastal: 1000, Waste: 500}
	e.syncLand()
	e.Gold = 1_000_000_000

	price := w.DecontaminatePrice(e)
	if got := w.Decontaminate(e, price*30); got != 30 {
		t.Fatalf("first cleaning = %d, want 30", got)
	}
	if got := w.DecontaminateAllowance(e); got != 70 {
		t.Errorf("allowance after 30 of 100 = %d, want 70", got)
	}
	if got := w.Decontaminate(e, e.Gold); got != 70 {
		t.Errorf("second cleaning = %d, want the remaining 70", got)
	}
	if got := w.DecontaminateAllowance(e); got != 0 {
		t.Errorf("allowance once spent = %d, want 0", got)
	}
	e.TurnProgress = TurnProgress{}
	if got := w.DecontaminateAllowance(e); got != 80 {
		t.Errorf("next turn's allowance on 400 waste = %d, want 80", got)
	}
}

// Paying part of the bill cleans proportionally less rather than nothing.
func TestDecontaminatePartialPayment(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	e := w.AddHuman("a", "Ashfields")
	e.Regions = RegionMix{Coastal: 1000, Waste: 500}
	e.syncLand()
	e.Gold = 1_000_000_000

	price := w.DecontaminatePrice(e)
	if cleaned := w.Decontaminate(e, price*7); cleaned != 7 {
		t.Errorf("cleaned %d regions for seven regions' worth of gold, want 7", cleaned)
	}
}

// A realm holding no waste is never billed and never prompted.
func TestDecontaminateWithoutWaste(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	e := w.AddHuman("a", "Ashfields")
	e.Gold = 1_000_000

	if got := w.DecontaminateCost(e); got != 0 {
		t.Errorf("cost with no waste = %d, want 0", got)
	}
	if got := w.Decontaminate(e, 1_000_000); got != 0 {
		t.Errorf("cleaned %d regions with no waste, want 0", got)
	}
	if e.Gold != 1_000_000 {
		t.Errorf("gold was spent with nothing to clean: %d", e.Gold)
	}
}

// The missile is priced off the target, and the price stops climbing at the cap.
func TestNukeCostScalesWithTarget(t *testing.T) {
	if got, want := (&World{}).NukeCostForLand(1000), int64(1000*3543); got != want {
		t.Errorf("price for 1000 regions = %d, want %d", got, want)
	}
	if got := (&World{}).NukeCostForLand(1_000_000); got != 50_000_000 {
		t.Errorf("price for a huge realm = %d, want the 50,000,000 cap", got)
	}
}

// The damage band is 5-9% of the target's regions, centerd on 7 — assert the
// band as golden literals rather than as the constants, so a retune has to
// produce new evidence rather than following the code.
func TestNuclearStrikeDamageBand(t *testing.T) {
	cfg := DefaultConfig()
	for seed := int64(1); seed <= 40; seed++ {
		w := NewWorldSeed(cfg, seed)
		w.AddAIEmpires(1)
		a := w.AddHuman("att", "Attacker")
		a.Protection, a.Gold = 0, 1_000_000_000
		d := w.Empires[0]
		d.Protection = 0
		d.Regions = RegionMix{Agricultural: 1000}
		d.syncLand()

		if _, err := w.NuclearStrike(a, d); err != nil {
			t.Fatalf("seed %d: unexpected error: %v", seed, err)
		}
		if d.Regions.Waste < 50 || d.Regions.Waste > 90 {
			t.Errorf("seed %d: ruined %d of 1000 regions, want 50-90", seed, d.Regions.Waste)
		}
	}
}

// A struck AI realm cleans itself up. Without this the damage is permanent
// against an AI and temporary against a human, which is the wrong way round.
func TestAIDecontaminatesAfterAStrike(t *testing.T) {
	cfg := DefaultConfig()
	w := NewWorldSeed(cfg, 7)
	w.AddAIEmpires(1)
	ai := w.Empires[0]
	ai.Regions = RegionMix{Coastal: 800, Agricultural: 200, Waste: 200}
	ai.syncLand()
	ai.Gold = 1_000_000_000

	before := ai.Regions.Waste
	w.aiDecontaminate(ai)

	if ai.Regions.Waste >= before {
		t.Errorf("AI did not decontaminate: waste %d -> %d", before, ai.Regions.Waste)
	}
	if ai.Land != ai.Regions.Total() {
		t.Errorf("Land/Regions invariant broken: Land=%d total=%d", ai.Land, ai.Regions.Total())
	}
}

// A broke AI leaves the waste alone rather than spending its food reserve on it.
func TestAIKeepsItsReserveOverDecontamination(t *testing.T) {
	cfg := DefaultConfig()
	w := NewWorldSeed(cfg, 7)
	w.AddAIEmpires(1)
	ai := w.Empires[0]
	ai.Regions = RegionMix{Coastal: 800, Waste: 200}
	ai.syncLand()
	ai.Gold = 0

	w.aiDecontaminate(ai)

	if ai.Regions.Waste != 200 {
		t.Errorf("a broke AI cleaned waste anyway: %d left of 200", ai.Regions.Waste)
	}
	if ai.Gold != 0 {
		t.Errorf("a broke AI spent %d gold it did not have", -ai.Gold)
	}
}

// A nuclear strike scores for the attacker on a draw, not on a share of the
// damage — so even a strike that ruins nothing pays. The ceiling is asserted as
// a golden literal, not as the constant.
func TestNuclearStrikeScoresTheAttacker(t *testing.T) {
	seen := map[int]bool{}
	cfg := DefaultConfig()
	for seed := int64(1); seed <= 25; seed++ {
		w := NewWorldSeed(cfg, seed)
		w.AddAIEmpires(1)
		a := w.AddHuman("att", "Attacker")
		a.Protection, a.Gold, a.Score = 0, 1_000_000_000, 0
		d := w.Empires[0]
		d.Protection = 0
		d.Regions = RegionMix{Agricultural: 1000}
		d.syncLand()

		if _, err := w.NuclearStrike(a, d); err != nil {
			t.Fatalf("seed %d: unexpected error: %v", seed, err)
		}
		// Random(900): the immediate the routine loads is the roll's ceiling,
		// which the pirate raid's identical site proves (+0x1334 adds 100 to the
		// same call's result). Golden literal, not the constant.
		if a.Score < 0 || a.Score >= 900 {
			t.Errorf("seed %d: scored %d, want a draw over [0, 900)", seed, a.Score)
		}
		seen[a.Score] = true
	}
	if len(seen) < 2 {
		t.Errorf("the award never varied across 25 seeds (%v) — it is not being rolled", seen)
	}
}

// Cleaned land is restored before the owner is asked what to hold it as: the
// gold is already spent, so it must never sit in limbo waiting on a picker that
// a dropped session would never run.
func TestDecontaminateRestoresBeforeTheOwnerChooses(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	e := w.AddHuman("a", "Ashfields")
	e.Regions = RegionMix{Coastal: 1000, Waste: 500}
	e.syncLand()
	e.Gold = 1_000_000_000

	cleaned := w.Decontaminate(e, w.DecontaminateCost(e))

	if cleaned != 100 {
		t.Fatalf("cleaned %d regions, want 100", cleaned)
	}
	if e.Regions.Coastal != 1100 {
		t.Errorf("Coastal = %d, want the 100 cleaned regions restored on top of 1000", e.Regions.Coastal)
	}
	if e.Regions.Waste != 400 {
		t.Errorf("waste = %d, want 400", e.Regions.Waste)
	}
	if e.Land != 1500 {
		t.Errorf("land = %d, want 1500 — cleaning moves land between types, it does not create or destroy it", e.Land)
	}
}

// The price scales off FOOD technology, not maintenance technology: the
// original divides by technology_factor(2.0, slot 0), the agricultural pair.
func TestDecontaminatePriceUsesFoodTechnology(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	e := w.AddHuman("a", "Ashfields")
	e.Regions = RegionMix{Coastal: 1000, Waste: 500}
	e.syncLand()

	plain := w.DecontaminatePrice(e)
	if want := int64(w.LandPrice(e)) / 2; plain != want {
		t.Errorf("unteched price = %d, want half the land price (%d)", plain, want)
	}

	// Research into the shared slot 0 must move the price; the maintenance slot
	// must not. Asserting both is what would catch the wrong helper being wired
	// back in, since either one alone looks plausible.
	e.TechSlots[TechSlotMaint] = 5000
	if got := w.DecontaminatePrice(e); got != plain {
		t.Errorf("maintenance research changed the price: %d -> %d", plain, got)
	}
	e.TechSlots[TechSlotGold] = 5000
	if got := w.DecontaminatePrice(e); got >= plain {
		t.Errorf("food research did not cut the price: %d -> %d", plain, got)
	}
}

// Waste captured in a regular attack reaches the winner as clean, untyped land:
// BRE removes it from the loser with the rest and adds the whole count to the
// winner's pool (BRE.OVR 0x0103db). IB holds the whole count as Coastal until
// the picker retypes it, and the two realms still hold every region.
func TestCaptureFromARuinedRealmTakesWasteAsCleanLand(t *testing.T) {
	cfg := DefaultConfig()
	w := NewWorldSeed(cfg, 3)
	w.AddAIEmpires(1)
	a := w.AddHuman("att", "Attacker")
	a.Protection = 0
	a.Troopers, a.Tanks = 500_000, 50_000
	d := w.Empires[0]
	d.Protection = 0
	d.Regions = RegionMix{Coastal: 500, Waste: 500}
	d.syncLand()
	d.Troopers, d.Tanks, d.Turrets = 1, 0, 0

	beforeTotal := a.Land + d.Land
	beforeWaste := a.Regions.Waste
	_, captured := w.Attack(a, d, AttackForce{Troopers: 500_000, Tanks: 50_000})

	if captured != 100 {
		t.Errorf("captured = %d, want 100 (10%% of 1000)", captured)
	}
	if d.Regions.Waste != 450 {
		t.Errorf("defender waste = %d, want 450 (half the capture came from waste)", d.Regions.Waste)
	}
	if a.Regions.Waste != beforeWaste {
		t.Errorf("attacker waste %d -> %d; captured waste must reach the picker", beforeWaste, a.Regions.Waste)
	}
	if got := a.Land + d.Land; got != beforeTotal {
		t.Errorf("land total = %d, want %d", got, beforeTotal)
	}
	if a.Land != a.Regions.Total() {
		t.Errorf("Land/Regions invariant broken: Land=%d total=%d", a.Land, a.Regions.Total())
	}
}

// A mod's [missiles] figures reach each local missile's price and misfire
// roll. A sure misfire still costs the gold, leaves the target untouched and
// tells both sides and the planet.
func TestModdedLocalMissiles(t *testing.T) {
	sure := Misfire{1, 1}
	for _, c := range []struct {
		kind   EffectKind
		noun   string
		set    func(m *MissileRules)
		strike func(w *World, a, d *Empire) (Msg, error)
		price  int64
	}{
		{EffectNuclear, "nuclear missile", func(m *MissileRules) { m.NuclearPerRegion, m.Nuclear = 1_000, sure },
			(*World).NuclearStrike, 500_000},
		{EffectChemical, "chemical missile", func(m *MissileRules) { m.ChemicalPerPop, m.ChemicalPerRegion, m.Chemical = 0, 1_000, sure },
			(*World).ChemicalStrike, 500_000},
		{EffectBiological, "biological missile", func(m *MissileRules) {
			m.BiologicalPerTrooper, m.BiologicalPerPop, m.BiologicalPerRegion, m.Biological = 0, 0, 1_000, sure
		}, (*World).BiologicalStrike, 500_000},
	} {
		w, a, d := newAttackerAndTarget(t)
		w.Rules = BaseRules()
		c.set(&w.Rules.Missiles)
		d.Regions = defaultRegionMix(500)
		d.syncLand()
		people, troopers := d.People, d.Troopers

		report, err := c.strike(w, a, d)
		if err != nil {
			t.Fatalf("%s: %v", c.kind, err)
		}
		if a.Gold != 10_000_000-c.price {
			t.Errorf("%s: gold = %d, want %d spent", c.kind, a.Gold, c.price)
		}
		if d.Regions.Waste != 0 || d.People != people || d.Troopers != troopers {
			t.Errorf("%s: a misfire touched the target", c.kind)
		}
		if want := fill(localMisfireYours, "missile", c.noun, "target", d.Name); report.English() != want {
			t.Errorf("%s: firer read %q, want %q", c.kind, report, want)
		}
		if want := fill(misfireTheirs, "missile", c.noun, "from", a.Name); d.Events[len(d.Events)-1].Text != want {
			t.Errorf("%s: target read %q, want %q", c.kind, d.Events[len(d.Events)-1].Text, want)
		}
		news := w.NewsToday[len(w.NewsToday)-1].Text
		if want := fmt.Sprintf(misfireNews, a.Name, c.noun, d.Name); news != want {
			t.Errorf("%s: planet news %q, want %q", c.kind, news, want)
		}
	}
}

// Auto-Pay Decon (#395) pays the whole bill or nothing: when it is within the
// player's percent of gold in hand and what maintenance leaves covers it.
func TestAutoDeconCost(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	e := w.AddHuman("alice", "Avalon")
	e.Regions.Waste = 50
	e.syncLand()
	cost := w.DecontaminateCost(e)
	for _, tc := range []struct {
		name       string
		pct        int
		gold, left int64
		want       int64
	}{
		{"exactly 5%", 5, cost * 20, cost * 20, cost},
		{"just over 5%", 5, cost*20 - 1, cost * 19, 0},
		{"the same bill at 10%", 10, cost*20 - 1, cost * 19, cost},
		{"maintenance leaves too little", 25, cost * 20, cost - 1, 0},
		{"off", AutoDeconOff, cost * 1000, cost * 1000, 0},
	} {
		e.Prefs.AutoDeconPct = tc.pct
		if got := w.AutoDeconCost(e, tc.gold, tc.left); got != tc.want {
			t.Errorf("%s: got %d, want %d", tc.name, got, tc.want)
		}
	}
}
