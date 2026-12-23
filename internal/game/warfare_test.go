package game

import (
	"encoding/json"
	"testing"
)

// The program takes gold a turn at a time, in whole thousands, and no more than
// the turn's allowance permits.
func TestFundSDIRespectsTheTurnAllowance(t *testing.T) {
	w, a, _ := newAttackerAndTarget(t)
	a.Gold = 100_000_000

	if _, err := w.FundSDI(a, 400_000); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// A fresh program's allowance is the floor, so only that much goes in.
	if a.SDIFunding != SDIMinSpend {
		t.Errorf("funding = %d, want the allowance %d", a.SDIFunding, SDIMinSpend)
	}
	if want := int64(100_000_000 - SDIMinSpend); a.Gold != want {
		t.Errorf("gold = %d, want %d", a.Gold, want)
	}
	// The allowance is spent for the turn.
	if got := w.SDISpendAllowance(a); got != 0 {
		t.Errorf("allowance left = %d, want 0", got)
	}
	if _, err := w.FundSDI(a, 250_000); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if a.SDIFunding != SDIMinSpend {
		t.Errorf("a second payment got past the allowance: funding = %d", a.SDIFunding)
	}
}

// Odd gold is rounded down to a whole thousand, as the screen's note says.
func TestFundSDIRoundsToWholeThousands(t *testing.T) {
	w, a, _ := newAttackerAndTarget(t)
	a.Gold = 100_000_000

	if _, err := w.FundSDI(a, 1_750); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if a.SDIFunding != 1_000 {
		t.Errorf("funding = %d, want 1000", a.SDIFunding)
	}
}

// setSDI funds e's program to a strength of pct over the land it holds now.
func setSDI(e *Empire, pct int) {
	e.SDIFunding = int64(pct*pct) * SDIStrengthLandDivisor * int64(e.Land+1)
}

// Strength stops at the cap however much gold the program holds.
func TestFundSDICapsAtMax(t *testing.T) {
	w, a, _ := newAttackerAndTarget(t)
	a.Gold = 1_000_000_000
	// The funding that buys the cap over the land this realm holds, and then some.
	a.SDIFunding = int64(SDIMax*SDIMax) * SDIStrengthLandDivisor * int64(a.Land+1)

	level, err := w.FundSDI(a, SDIMinSpend)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if level != SDIMax {
		t.Errorf("expected SDI capped at %d, got %d", SDIMax, level)
	}
}

func TestFundSDICantAfford(t *testing.T) {
	w, a, _ := newAttackerAndTarget(t)
	a.Gold = 100

	_, err := w.FundSDI(a, SDIMinSpend)
	if err != ErrCantAfford {
		t.Fatalf("expected ErrCantAfford, got %v", err)
	}
	if a.Gold != 100 {
		t.Errorf("gold should be unchanged, got %d", a.Gold)
	}
}

// The upkeep and the allowance against the figures BRE printed, as golden
// literals rather than as the constants — the point of the fidelity contract is
// that a retune has to answer to new evidence (docs/dev/bre-screens.md).
func TestSDIUpkeepAndAllowanceMatchBRE(t *testing.T) {
	w, a, _ := newAttackerAndTarget(t)
	for _, c := range []struct{ funding, maint, allowance int64 }{
		{0, 0, 250_000},
		{250_000, 10_000, 250_000},
		{1_250_000, 50_000, 250_000},
		{1_500_000, 60_000, 300_000},
		{2_592_000, 103_680, 518_400},
		{7_078_000, 283_120, 1_415_600},
	} {
		a.SDIFunding = c.funding
		a.TurnProgress.SDIFunded = 0
		if got := w.SDIMaintenance(a); got != c.maint {
			t.Errorf("upkeep on %d = %d, want %d", c.funding, got, c.maint)
		}
		if got := w.SDISpendAllowance(a); got != c.allowance {
			t.Errorf("allowance on %d = %d, want %d", c.funding, got, c.allowance)
		}
	}
}

// The funding-to-strength curve against the same captured game, as golden
// literals. Every screen in that capture was read at 8,321 regions — the
// Terrorist Ops price on the surrounding menu is regions x 64, which pins the
// figure — and all sixteen land exactly.
func TestSDIStrengthMatchesCapturedScreens(t *testing.T) {
	const land = 8_321
	for _, c := range []struct {
		funding int64
		want    int
	}{
		{0, 0},
		{250_000, 1},
		{500_000, 2},
		{750_000, 3},
		{1_000_000, 3},
		{1_250_000, 3},
		{1_500_000, 4},
		{1_800_000, 4},
		{2_160_000, 5},
		{2_592_000, 5},
		{3_110_000, 6},
		{3_732_000, 6},
		{4_478_000, 7},
		{5_373_000, 8},
		{5_899_000, 8},
		{7_078_000, 9},
	} {
		if got := baseSDIRules().strength(c.funding, land); got != c.want {
			t.Errorf("%d gold over %d regions = %d%%, want %d%%", c.funding, land, got, c.want)
		}
	}
}

// Land divides the shield, so the same program covers a bigger realm worse.
func TestSDIStrengthThinsOverMoreLand(t *testing.T) {
	if got := baseSDIRules().strength(7_078_000, 100); got != 83 {
		t.Errorf("7,078,000 over 101 regions = %d%%, want 83%%", got)
	}
	if got := baseSDIRules().strength(7_078_000, 8_321); got != 9 {
		t.Errorf("7,078,000 over 8,322 regions = %d%%, want 9%%", got)
	}
}

// An arriving individual strike loses 30% of its jets' contribution to a full
// shield, and 20% of the bombers that reach the airfields. The two land in
// different places: bombers carry no offense at all, so the shield's effect on
// them shows up in the air battle's bomber count instead.
func TestSDIBluntsArrivingJetsAndBombers(t *testing.T) {
	f := AttackForce{Troopers: 1_000, Jets: 1_000, Tanks: 1_000, Bombers: 1_000}
	c := Contribution{AttackForce: f} // unstamped: tanks flat at 4, morale 100%
	whole := c.offense()
	if want := 1_000 + 1_000*2 + 1_000*4; whole != want {
		t.Fatalf("offense = %d, want %d: bombers must not add strength", whole, want)
	}
	jetLoss := 1_000 * 2 * 30 / 100
	if got, want := c.offenseAgainstSDI(SDIMax, baseSDIRules()), whole-jetLoss; got != want {
		t.Errorf("offense against a full shield = %d, want %d", got, want)
	}
	if got := c.offenseAgainstSDI(0, baseSDIRules()); got != whole {
		t.Errorf("no shield changed the offense: %d, want %d", got, whole)
	}
	if got, want := f.bombersAgainstSDI(SDIMax, baseSDIRules()), 1_000-1_000*20/100; got != want {
		t.Errorf("bombers reaching the airfields through a full shield = %d, want %d", got, want)
	}
	if got := f.bombersAgainstSDI(0, baseSDIRules()); got != 1_000 {
		t.Errorf("no shield changed the bomber count: %d, want 1000", got)
	}
}

// A group attack faces no shield at all: the original averages the planet's
// shields and then divides by 100 a second time, which can never reach 1.
func TestGroupAttackIgnoresTheDefendersSDI(t *testing.T) {
	cfg := DefaultConfig()
	cfg.IBBS = true
	w := NewWorldSeed(cfg, 1)
	d := w.AddHuman("def", "Carthage")
	setSDI(d, SDIMax)
	f := AttackForce{Jets: 1_000, Bombers: 1_000}
	contributors := []Contribution{{Owner: "att", AttackForce: f}}
	whole := contributors[0].offense()
	group := RemoteAttack{Offense: whole, Group: true, Contributors: contributors}
	if got := w.offenseAgainstSDI(group, d); got != whole {
		t.Errorf("a group attack was blunted to %d, want its whole %d", got, whole)
	}
	solo := RemoteAttack{Offense: whole, Kind: NormalAttack, Contributors: contributors}
	if got := w.offenseAgainstSDI(solo, d); got >= whole {
		t.Errorf("an individual strike was not blunted: %d, want less than %d", got, whole)
	}
}

// Paying the upkeep short scales the program back to what was funded.
func TestPaySDIShortfallShrinksTheProgram(t *testing.T) {
	w, a, _ := newAttackerAndTarget(t)
	a.SDIFunding = 1_000_000
	a.Gold = 100_000

	w.PaySDI(a, 20_000) // half of the 40,000 due
	if a.SDIFunding != 500_000 {
		t.Errorf("funding after paying half = %d, want 500000", a.SDIFunding)
	}
	if a.Gold != 80_000 {
		t.Errorf("gold = %d, want 80000", a.Gold)
	}
}

func TestNuclearStrikeIgnoresSDI(t *testing.T) {
	cfg := DefaultConfig()

	// The defenders need REAL regions, not a bare Land figure: the strike ends
	// in syncLand, which recomputes Land from the mix, so a fixture that only
	// sets Land measures the fixture's lie.
	w1 := NewWorldSeed(cfg, 42)
	w1.AddAIEmpires(1)
	a1 := w1.AddHuman("att", "Attacker")
	a1.Gold = 100_000_000
	d1 := w1.Empires[0]
	d1.Protection, a1.Protection = 0, 0
	d1.Regions = RegionMix{Agricultural: 1000}
	d1.syncLand()

	w2 := NewWorldSeed(cfg, 42)
	w2.AddAIEmpires(1)
	a2 := w2.AddHuman("att", "Attacker")
	a2.Gold = 100_000_000
	d2 := w2.Empires[0]
	d2.Protection, a2.Protection = 0, 0
	d2.Regions = RegionMix{Agricultural: 1000}
	d2.syncLand()
	setSDI(d2, SDIMax)

	if _, err := w1.NuclearStrike(a1, d1); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, err := w2.NuclearStrike(a2, d2); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// A local nuclear strike is not intercepted — the original's routine never
	// reads the target's SDI. Both worlds share seed 42 and an identical call
	// sequence, so a mitigation reintroduced here would split these two figures.
	if d1.Regions.Waste != d2.Regions.Waste {
		t.Errorf("SDI changed nuclear damage: no-SDI ruined %d, max-SDI ruined %d",
			d1.Regions.Waste, d2.Regions.Waste)
	}
	if d1.Regions.Waste <= 0 {
		t.Errorf("expected the strike to ruin regions, ruined %d", d1.Regions.Waste)
	}
	// Ruined, not removed: the land stays on the books and keeps costing upkeep.
	if d1.Land != 1000 {
		t.Errorf("land should be unchanged at 1000, got %d", d1.Land)
	}
}

// A save written before the program kept a funding pool keeps the SDI it paid
// for: the backfill runs on load, so the program is not read as empty.
func TestEnsureSDIFundingKeepsALegacyLevel(t *testing.T) {
	e := &Empire{}
	if err := json.Unmarshal([]byte(`{"SDI":4}`), e); err != nil { // the key those saves hold
		t.Fatal(err)
	}
	e.EnsureSDIFunding()
	if got := (&World{}).SDIStrength(e); got != 4 {
		t.Errorf("a legacy SDI of 4 became %d", got)
	}
}

// One allowance per turn, not per visit: re-entering the SDI screen keeps
// drawing on the same allowance until the turn ends, so a baron cannot walk in
// and out of it funding the shield as much as their gold allows.
func TestSDIAllowanceIsPerTurnNotPerVisit(t *testing.T) {
	w, a, _ := newAttackerAndTarget(t)
	a.Gold = 100_000_000
	a.TurnsLeft = 5
	a.Prefs.DepositEndTurn = false // the second turn's funding is paid from gold in hand

	for visit := range 4 {
		if _, err := w.FundSDI(a, SDIMinSpend); err != nil {
			t.Fatalf("visit %d: %v", visit, err)
		}
	}
	if a.SDIFunding != SDIMinSpend {
		t.Errorf("four visits in one turn funded %d, want one allowance of %d", a.SDIFunding, SDIMinSpend)
	}

	w.PlayTurn(a, "2026-08-08")
	if got := w.SDISpendAllowance(a); got != SDIMinSpend {
		t.Errorf("allowance after the turn ended = %d, want it refilled to %d", got, SDIMinSpend)
	}
	if _, err := w.FundSDI(a, SDIMinSpend); err != nil {
		t.Fatal(err)
	}
	if a.SDIFunding != 2*SDIMinSpend {
		t.Errorf("funding after a second turn = %d, want %d", a.SDIFunding, 2*SDIMinSpend)
	}
}

// A realm defends an INVASION with different arithmetic than a neighbor's
// attack. Golden literals from the two builders, not the constants: BRE keeps a
// separate tank factor and a separate morale slope for an arriving strike, and
// IB used the local pair for both until 2026-08-24.
func TestInvasionUsesItsOwnDefenceArithmetic(t *testing.T) {
	// Tanks: local (350+HQ)/100, invasion (300+2*HQ)/100. They cross at HQ 50.
	for _, c := range []struct{ hq, local, remote int }{
		{0, 350, 300},
		{50, 400, 400},
		{100, 450, 500},
	} {
		if got := int((&World{}).unitStrength(Tank, 100, TankStrengthPctBase, c.hq)); got != c.local {
			t.Errorf("HQ %d%%: local tank strength = %d, want %d", c.hq, got, c.local)
		}
		if got := remoteTankStrength(100, c.hq); got != c.remote {
			t.Errorf("HQ %d%%: invasion tank strength = %d, want %d", c.hq, got, c.remote)
		}
	}
	// Morale: local 50+0.6m, invasion 50+m/1.75. Same floor, gentler slope.
	for _, c := range []struct{ morale, local, remote int }{
		{0, 50, 50},
		{100, 110, 107},
	} {
		if got := moraleFactor(c.morale); got != c.local {
			t.Errorf("morale %d: local factor = %d%%, want %d%%", c.morale, got, c.local)
		}
		if got := remoteMoraleFactor(c.morale); got != c.remote {
			t.Errorf("morale %d: invasion factor = %d%%, want %d%%", c.morale, got, c.remote)
		}
	}
	// And the two reach the field differently: Defense() leaves morale to its
	// caller, remoteDefense() folds it in.
	e := &Empire{Troopers: 1_000, Turrets: 1_000, Tanks: 1_000, HQ: 0, Morale: 100}
	if got, want := (&World{}).Defense(e), 1_000+2_000+3_500; got != want {
		t.Errorf("local defense = %d, want %d", got, want)
	}
	if got, want := e.remoteDefense(), (1_000+2_000+remoteTankStrength(1_000, 0))*107/100; got != want {
		t.Errorf("invasion defense = %d, want %d", got, want)
	}
}

// The sysop's Attack Rewards setting reaches an interplanetary strike, on its
// own ladder. Golden literals from resolve_received_invasion's switch, not from
// the local table: only the top rung differs, and that is the whole point.
func TestAttackRewardsReachInterplanetaryStrikes(t *testing.T) {
	for _, c := range []struct {
		level         Level
		local, remote int
	}{
		{None, AttackCaptureNonePct, 0},
		{Low, AttackCaptureLowPct, 5},
		{Medium, AttackCaptureMediumPct, 10},
		{High, 25, 15}, // the divergence: 25 at home, 15 on an invasion
	} {
		if got := c.level.AttackCapturePct(); got != c.local {
			t.Errorf("%s: local capture = %d%%, want %d%%", c.level, got, c.local)
		}
		if got := c.level.InterplanetaryCapturePct(); got != c.remote {
			t.Errorf("%s: interplanetary capture = %d%%, want %d%%", c.level, got, c.remote)
		}
	}

	// And it moves the land a strike actually takes. None must take nothing.
	land := func(level Level) int {
		cfg := DefaultConfig()
		cfg.AttackRewards = level
		w := NewWorldSeed(cfg, 3)
		victim := w.AddHuman("bob", "Rome")
		victim.Protection = 0
		victim.Regions = RegionMix{Desert: 40_000}
		victim.syncLand()
		return w.resolveRemoteAttack(RemoteAttack{
			ID: 1, FromBoard: "far", TargetEmpire: "Rome", Kind: NormalAttack,
			Offense:      50_000_000,
			Contributors: []Contribution{{Owner: "alice", AttackForce: AttackForce{Troopers: 1000}}},
		}).LandTaken
	}
	med, high, low, none := land(Medium), land(High), land(Low), land(None)
	// None zeroes the SHARE, but the floor still applies — max_i32 against 10 —
	// so a winning strike always carries off at least that. The local resolver
	// behaves the same way with its own floor of 15.
	if none != InterplanetaryCaptureFloor {
		t.Errorf("Attack Rewards None took %d regions, want the floor of %d", none, InterplanetaryCaptureFloor)
	}
	if !(low < med && med < high) {
		t.Errorf("land taken does not follow the ladder: none=%d low=%d medium=%d high=%d", none, low, med, high)
	}
	// A flat share of what the defender holds: an individual Normal strike at
	// Medium is the 10% ladder rung doubled for going alone.
	if want := 40_000 * 20 / 100; med != want {
		t.Errorf("an individual Normal strike at Medium took %d of 40,000 regions, want %d", med, want)
	}
}

// The allowance is set from the program as it stood when the turn began, so a
// deposit does not raise it for the next one, and it has the original's
// ceiling. BINARY-VERIFIED (BRE.EXE 0x6305-0x6386); #290 was the compounding.
func TestSDIAllowanceIsSetOnceATurn(t *testing.T) {
	w, a, _ := newAttackerAndTarget(t)
	a.Gold = 1_000_000_000
	a.SDIFunding = 2_000_000
	a.TurnProgress.SDIFunded = 0
	if got := w.SDISpendAllowance(a); got != 400_000 {
		t.Fatalf("allowance = %d, want 400000", got)
	}
	if _, err := w.FundSDI(a, 400_000); err != nil {
		t.Fatal(err)
	}
	if got := w.SDISpendAllowance(a); got != 0 {
		t.Errorf("after spending the whole allowance, %d is left; want 0 (no compounding)", got)
	}

	a.SDIFunding = 5_000_000_000
	a.TurnProgress.SDIFunded = 0
	if got := w.SDISpendAllowance(a); got != 250_000_000 {
		t.Errorf("allowance on 5 billion = %d, want the 250,000,000 ceiling", got)
	}
}
