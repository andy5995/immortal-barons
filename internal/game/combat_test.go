package game

import (
	"strings"
	"testing"

	"github.com/andy5995/immortal-barons/internal/i18n"
)

func TestAttackRecordsVictimEvent(t *testing.T) {
	cfg := DefaultConfig()
	w := NewWorldSeed(cfg, 1)
	w.AddAIEmpires(1)
	a := w.AddHuman("att", "Attacker")
	a.Troopers = 100000 // overwhelming, deterministic win
	d := w.Empires[0]
	d.Protection = 0

	before := len(d.Events)
	w.Attack(a, d, FullForce(a))
	if len(d.Events) != before+1 {
		t.Fatalf("victim should get one event, got %d new", len(d.Events)-before)
	}
	if !strings.Contains(d.Events[len(d.Events)-1].Text, a.Name) {
		t.Errorf("event should name the attacker: %q", d.Events[len(d.Events)-1].Text)
	}
	if !strings.Contains(d.Events[len(d.Events)-1].Text, "attacked you") {
		t.Errorf("event should be victim-perspective: %q", d.Events[len(d.Events)-1].Text)
	}
	// And it names what was lost by unit type, as the original's report does,
	// rather than one total ("lost N units").
	ev := d.Events[len(d.Events)-1].Text
	for _, want := range []string{" Troopers", " Turrets"} {
		if !strings.Contains(ev, want) {
			t.Errorf("the victim's event does not itemise %q: %q", want, ev)
		}
	}
	if strings.Contains(ev, "units") {
		t.Errorf("the victim's event still totals the losses: %q", ev)
	}
	// And what the attacker lost, which BRE never tells a defender.
	if !strings.Contains(ev, a.Name+" lost ") || !strings.Contains(ev, " Troopers.") {
		t.Errorf("the victim's event does not say what the attacker lost: %q", ev)
	}
}

// A battle ends the moment one side has lost the share it will accept, so the
// side that breaks off pays that share — the 20% Medium Attack Damage figure
// read out of the binary — and only overshoots it by the single blow that
// carried it past. Asserted against the golden 20 rather than the constant, so
// a retune has to bring new evidence.
func TestTheLoserPaysTheRetreatShare(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	for _, ratio := range []struct {
		name   string
		ap, dp int
	}{
		{"even", 10000, 10000},
		{"five to one", 50000, 10000},
		{"overwhelming", 5_000_000, 10000},
	} {
		won, aLost, dLost := w.battleAttrition(float64(ratio.ap), float64(ratio.dp), 20)
		if !won {
			t.Errorf("%s: the stronger side should win", ratio.name)
		}
		if dLost < 0.20 || dLost > 0.22 {
			t.Errorf("%s: loser lost %.3f, want the 0.20 retreat share plus at most one blow", ratio.name, dLost)
		}
		if aLost >= dLost {
			t.Errorf("%s: winner lost %.3f, loser %.3f — the winner must pay less", ratio.name, aLost, dLost)
		}
	}
}

// The winner's bill is set by the strength ratio, which is the whole reason the
// fight is simulated instead of rated: an even match costs the winner nearly as
// much as the loser, an overwhelming one costs it almost nothing. A fixed
// winner rate — what IB had — cannot express either end. Averaged over seeds
// because one battle is one trajectory.
func TestALopsidedWinIsCheaperThanAnEvenOne(t *testing.T) {
	mean := func(ap, dp int) float64 {
		total := 0.0
		for seed := int64(1); seed <= 20; seed++ {
			w := NewWorldSeed(DefaultConfig(), seed)
			_, aLost, _ := w.battleAttrition(float64(ap), float64(dp), 20)
			total += aLost
		}
		return total / 20
	}
	even, lopsided := mean(10000, 10000), mean(5_000_000, 10000)
	if even <= lopsided {
		t.Errorf("an even fight cost the winner %.4f and a lopsided one %.4f; the ratio must drive it", even, lopsided)
	}
	if lopsided > 0.05 {
		t.Errorf("a 500:1 attacker lost %.4f of its force; a rout should be close to free", lopsided)
	}
}

// A side driven to nothing is a total loss, not a fractional one.
func TestAnAnnihilatedSideLosesEverything(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	if _, _, dLost := w.battleAttrition(1_000_000, 0, 20); dLost != 1 {
		t.Errorf("a defender with no forces lost %.3f, want 1", dLost)
	}
}

// A won Normal attack captures max(floor, ~10% of the loser's regions) — a
// bigger share of a small realm, ~10% of a large one (BRE live).
func TestRegularAttackCaptureFloorAndPercent(t *testing.T) {
	newFight := func(defenderLand int) (*World, *Empire, *Empire) {
		w := NewWorldSeed(DefaultConfig(), 1)
		a := &Empire{Name: "A", Troopers: 1_000_000, Morale: 100, Alive: true}
		d := &Empire{Name: "D", Troopers: 1, Morale: 100, Land: defenderLand,
			Regions: RegionMix{Mountain: defenderLand}, People: 1_000_000, Alive: true}
		return w, a, d
	}

	// Golden literals, not the balance constants: the 10% and the 15-region
	// floor are live-verified against BRE (see balance.go), so retuning either
	// constant must FAIL here and force new evidence — a want computed from the
	// constant would follow the retune silently.

	// Large defender: ~10% (500 → capture 50).
	w, a, d := newFight(500)
	w.Attack(a, d, FullForce(a))
	if got := 500 - d.Land; got != 50 {
		t.Errorf("large defender: captured %d, want 50 (10%%, BRE-verified)", got)
	}

	// Small defender: the floor dominates (100 regions → 10% = 10 < floor 15).
	w, a, d = newFight(100)
	w.Attack(a, d, FullForce(a))
	if got := 100 - d.Land; got != 15 {
		t.Errorf("small defender: captured %d, want the floor 15 (BRE-verified)", got)
	}
}

// A won attack places the winner's land as Coastal (#58): the defender loses
// its regions, the attacker holds them in the same save, and Attack returns the
// count for the picker to retype.
func TestAttackHoldsCaptureAsCoastal(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	a := &Empire{Name: "A", Troopers: 1_000_000, Morale: 100, Alive: true}
	d := &Empire{Name: "D", Turrets: 1, Morale: 100, Land: 500,
		Regions: RegionMix{Mountain: 500}, People: 1_000_000, Alive: true}

	_, captured := w.Attack(a, d, FullForce(a))
	if captured <= 0 {
		t.Fatalf("won attack should return a positive captured count, got %d", captured)
	}
	if d.Land != 500-captured {
		t.Errorf("defender should lose %d regions: 500 -> %d", captured, d.Land)
	}
	if a.Land != captured || a.Regions.Coastal != captured {
		t.Errorf("the %d captured regions should be held as Coastal, got Land=%d Coastal=%d", captured, a.Land, a.Regions.Coastal)
	}
}

// A won attack pays per REGION captured, and nothing else in a battle moves
// Score: the loser is not docked, and a repelled attack pays the defender
// nothing. BRE writes only the acting player's Score field, ever
// (resolve_regular_attack, BRE.OVR 0x0102b0 / 0x010405).
func TestAttackScoreIsPerRegionCaptured(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	a := &Empire{Name: "A", Troopers: 100000, Morale: 100, Alive: true}
	d := &Empire{Name: "D", Turrets: 1000, Morale: 100, Land: 100,
		Regions: RegionMix{Mountain: 100}, Gold: 1000, People: 1000, Alive: true, Score: 1_000_000}

	_, captured := w.Attack(a, d, FullForce(a))
	if captured <= 0 {
		t.Fatalf("the attack captured %d regions; the test proves nothing", captured)
	}
	// 82 as a golden literal, not the constant — a retune must fail this.
	if want := captured * 82; a.Score != want {
		t.Errorf("attacker Score = %d, want %d (%d regions x 82)", a.Score, want, captured)
	}
	if d.Score != 1_000_000 {
		t.Errorf("defender Score = %d, want it untouched at 1,000,000", d.Score)
	}
}

// Wiping a realm out pays better per region than merely beating it.
func TestTotalConquestScoresHigherPerRegion(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	a := &Empire{Name: "A", Troopers: 100000, Morale: 100, Alive: true}
	// Small enough that one win takes everything it has.
	d := &Empire{Name: "D", Morale: 100, Land: 3, Regions: RegionMix{Mountain: 3},
		People: 1000, Alive: true}

	_, captured := w.Attack(a, d, FullForce(a))
	if d.Alive {
		t.Fatalf("the defender survived with %d land; the test proves nothing", d.Land)
	}
	if want := captured * 192; a.Score != want {
		t.Errorf("conquering Score = %d, want %d (%d regions x 192)", a.Score, want, captured)
	}
}

// A repelled attack leaves both scores where they were.
func TestRepelledAttackMovesNoScore(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	a := &Empire{Name: "A", Troopers: 200_000, Morale: 100, Alive: true, Score: 1_000_000}
	d := &Empire{Name: "D", Turrets: 800_000, Morale: 100, Land: 100, People: 1000, Alive: true, Score: 500}

	w.Attack(a, d, FullForce(a))

	if a.Score != 1_000_000 {
		t.Errorf("repelled attacker Score = %d, want it untouched", a.Score)
	}
	if d.Score != 500 {
		t.Errorf("successful defender Score = %d, want it untouched — BRE pays nothing for defending", d.Score)
	}
}

func TestAttackPostsPlanetaryNews(t *testing.T) {
	cfg := DefaultConfig()
	w := NewWorldSeed(cfg, 1)
	w.AddAIEmpires(1)
	a := w.AddHuman("att", "Attacker")
	a.Troopers = 100000 // overwhelming, deterministic win
	d := w.Empires[0]
	d.Protection = 0

	before := len(w.NewsToday)
	w.Attack(a, d, FullForce(a))
	if len(w.NewsToday) != before+1 {
		t.Fatalf("attack should post one planetary news line, got %d new", len(w.NewsToday)-before)
	}
	if last := w.NewsToday[len(w.NewsToday)-1].Text; !strings.Contains(last, "Attacker") {
		t.Errorf("news should name the attacker: %q", last)
	}
}

// A regular attack only commits (and only risks) the chosen force; held-back
// units stay home, and the offense scales with what's sent (#: force selection).
func TestAttackUsesOnlyCommittedForce(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	a := w.AddHuman("a", "Alpha")
	d := w.AddHuman("d", "Delta")
	a.Troopers, a.Morale = 200, 100
	d.Morale = 100

	// Offense scales with the committed force (no HQ/Tech → 1 per trooper).
	if got := w.groundOffense(AttackForce{Troopers: 50}, a); got != 50 {
		t.Errorf("committed offense = %d, want 50", got)
	}
	if got := w.groundOffense(FullForce(a), a); got != 200 {
		t.Errorf("full offense = %d, want 200", got)
	}

	// Commit only 50. Losses come out of the commitment and nothing else, so the
	// 150 held back are safe whatever the battle costs.
	//
	// The retreat share is NOT a cap. It is where the loop stops, and the losing
	// side always overshoots it by its last round — so a little over 20% of the
	// 50 is correct and exactly 20% would be the bug this suite exists to catch.
	w.Attack(a, d, AttackForce{Troopers: 50})
	lost := 200 - a.Troopers
	if lost > 50 {
		t.Errorf("lost %d from a 50-trooper commitment; the held-back 150 were hit", lost)
	}
	if a.Troopers < 150 {
		t.Errorf("the 150 held-back troopers should be safe, got %d", a.Troopers)
	}
	if lost < 50*20/100 {
		t.Errorf("committed losses = %d, below the 20%% retreat share the loser must reach", lost)
	}
}

// A regular attack takes LAND, not money: BRE plunders no gold on a Regular
// Attack (breins.txt/attack.hlp/overlay all say regions only). Gold is untouched.
func TestRegularAttackTakesNoGold(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	a := &Empire{Name: "A", Troopers: 100000, Morale: 100, Alive: true, Gold: 500}
	d := &Empire{Name: "D", Turrets: 10, Morale: 100, Land: 100,
		Regions: RegionMix{Mountain: 100}, Gold: 1000, People: 100000, Alive: true}
	w.Attack(a, d, FullForce(a))
	if a.Gold != 500 {
		t.Errorf("attacker gold changed: got %d, want 500 (a win takes land, not gold)", a.Gold)
	}
	if d.Gold != 1000 {
		t.Errorf("defender gold changed: got %d, want 1000 (no plunder on a regular attack)", d.Gold)
	}
}

// A total conquest — the capture that reduces the defender to its last region —
// absorbs the loser's surviving military into the conqueror and leaves the loser
// with none. Strength alone doesn't wipe an empire out; being ground down to one
// region does. BRE's BRCRUSH reward.
func TestTotalConquestAbsorbsMilitary(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	a := &Empire{Name: "A", Troopers: 1_000_000, Morale: 100, Alive: true}
	d := &Empire{Name: "D", Troopers: 500, Jets: 40, Turrets: 30, Tanks: 20, Carriers: 5, Bombers: 10,
		Morale: 100, Land: 1, Regions: RegionMix{Mountain: 1}, People: 100, Alive: true}

	w.Attack(a, d, FullForce(a))

	if d.Alive {
		t.Fatalf("an overwhelming attack should conquer the defender")
	}
	if n := d.Troopers + d.Jets + d.Turrets + d.Tanks + d.Carriers + d.Bombers; n != 0 {
		t.Errorf("conquered empire should keep no military, got %d units total", n)
	}
	// Defender's post-battle survivors (after its loser-rate loss) transfer to the
	// attacker: carriers and bombers aren't hit by the battle loss, so all 5/10 carry over.
	if a.Carriers != 5 || a.Bombers != 10 {
		t.Errorf("attacker should absorb the defender's 5 carriers and 10 bombers, got C%d B%d", a.Carriers, a.Bombers)
	}
	// The winner keeps its own survivors and absorbs the loser's. An attacker
	// this far ahead is hardly ever the side taking the hit, so it should come
	// home with far more than the 800,000 a 20% retreat share would leave, and it
	// cannot end up with more than everyone started with.
	if a.Troopers <= 950_000 {
		t.Errorf("a 2000:1 attacker lost %d of 1,000,000 troopers; a lopsided win should be nearly free",
			1_000_000-a.Troopers)
	}
	if a.Troopers > 1_000_500 {
		t.Errorf("attacker troopers = %d, more than both sides brought", a.Troopers)
	}
}

// A beaten defender's HeadQuarters is knocked back 5-7 points and can be
// flattened by repeated defeats (BRE.OVR 0xFFA2). Golden band, not a mirror of
// the constants: the point is that a HeadQuarters is not permanent.
func TestLostDefenceDamagesHQ(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 3)
	a := w.AddHuman("me", "Mine")
	d := w.AddHuman("you", "Yours")
	for _, e := range []*Empire{a, d} {
		e.Protection, e.Morale = 0, 100
	}
	a.Troopers, a.Tanks = 5_000_000, 500_000 // overwhelming, so the attacker wins
	d.Troopers, d.Turrets, d.Tanks, d.Land = 10, 0, 0, 100
	d.HQ = 100

	before := d.HQ
	w.Attack(a, d, AttackForce{Troopers: 5_000_000, Tanks: 500_000})
	lost := before - d.HQ
	if lost < 5 || lost > 7 {
		t.Fatalf("a lost defense cost the HeadQuarters %d points, want 5..7", lost)
	}

	// Repeated defeats flatten it, and it never goes negative.
	for i := 0; i < 40; i++ {
		d.Troopers = 10
		w.Attack(a, d, AttackForce{Troopers: 5_000_000, Tanks: 500_000})
	}
	if d.HQ != 0 {
		t.Errorf("HeadQuarters = %d after 40 defeats, want 0", d.HQ)
	}
}

// The damage is gated on the attacker WINNING (BRE.OVR 0xFF82 tests the
// resolver's win flag before subtracting), so a repelled attack must leave the
// defender's HeadQuarters untouched. Several seeds, because the resolver can
// upset any single fight.
func TestRepelledAttackLeavesHQAlone(t *testing.T) {
	repelled := 0
	for seed := int64(1); seed <= 8; seed++ {
		w := NewWorldSeed(DefaultConfig(), seed)
		a := w.AddHuman("me", "Mine")
		d := w.AddHuman("you", "Yours")
		for _, e := range []*Empire{a, d} {
			e.Protection, e.Morale = 0, 100
		}
		a.Troopers = 10
		d.Troopers, d.Turrets, d.Land = 5_000_000, 500_000, 100
		d.HQ = 100

		report, _ := w.Attack(a, d, AttackForce{Troopers: 10})
		if !strings.Contains(report, "Defeat!") {
			continue // an upset; the win path is the other test's business
		}
		repelled++
		if d.HQ != 100 {
			t.Errorf("seed %d: a repelled attack cost the HeadQuarters %d points, want 0", seed, 100-d.HQ)
		}
	}
	if repelled == 0 {
		t.Fatal("no attack was repelled; the test never reached the branch it covers")
	}
}

// A lost regular attack costs the attacker 5-9 morale points (Random(5)+5,
// resolve_regular_attack +0x1ca5), floored at zero; the defender's morale is
// untouched. Golden band over several seeds.
func TestLostAttackCostsAttackerMorale(t *testing.T) {
	lost := 0
	for seed := int64(1); seed <= 8; seed++ {
		w := NewWorldSeed(DefaultConfig(), seed)
		a := w.AddHuman("me", "Mine")
		d := w.AddHuman("you", "Yours")
		for _, e := range []*Empire{a, d} {
			e.Protection, e.Morale = 0, 80
		}
		a.Troopers = 10
		d.Troopers, d.Turrets, d.Land = 5_000_000, 500_000, 100

		report, _ := w.Attack(a, d, AttackForce{Troopers: 10})
		if !strings.Contains(report, "Defeat!") {
			continue
		}
		lost++
		if drop := 80 - a.Morale; drop < 5 || drop > 9 {
			t.Errorf("seed %d: a lost attack cost %d morale, want 5..9", seed, drop)
		}
		if d.Morale != 80 {
			t.Errorf("seed %d: defender morale = %d, want 80 untouched", seed, d.Morale)
		}

		a.Morale, a.Troopers = 3, 10
		w.Attack(a, d, AttackForce{Troopers: 10})
		if a.Morale != 0 {
			t.Errorf("seed %d: morale 3 after a second loss = %d, want the floor 0", seed, a.Morale)
		}
	}
	if lost == 0 {
		t.Fatal("no attack was lost; the test never reached the branch it covers")
	}
}

// A winning attacker's morale is left alone: the original's win path has no
// morale write.
func TestWonAttackLeavesAttackerMorale(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 3)
	a := w.AddHuman("me", "Mine")
	d := w.AddHuman("you", "Yours")
	for _, e := range []*Empire{a, d} {
		e.Protection, e.Morale = 0, 80
	}
	a.Troopers, a.Tanks = 5_000_000, 500_000
	d.Troopers, d.Land = 10, 100
	report, _ := w.Attack(a, d, AttackForce{Troopers: 5_000_000, Tanks: 500_000})
	if !strings.Contains(report, "Victory!") {
		t.Fatalf("expected a win:\n%s", report)
	}
	if a.Morale != 80 {
		t.Errorf("attacker morale after a win = %d, want 80", a.Morale)
	}
}

// TestCapturedJetsVersusTurrets reproduces a live BRE v0.988 game, captured
// 2026-08-24: a realm with 3 jets and nothing else attacked one holding 112
// turrets, 15 regions and no other units, at full morale and Attack Damage
// Medium. The original printed:
//
//	You lost 0 Troopers, 0 Jets, 0 Tanks, and 0 Bombers.
//	You destroyed 0 Troopers, 2 Turrets, 0 Tanks, and 0 Jets.
//	You lost the battle!
//
// Both figures are golden literals and each pins something different. Zero jets
// lost only comes out if the strengths stay fractional — a truncated 6.6 costs a
// jet. Two turrets only comes out if the defense carries NO per-region bonus:
// with one the figure is odd for every possible number of rounds.
//
// It also settles what turrets do. 112 of them shot down none of 3 jets, so they
// are not the "counterpart to jets" the strategy guides call them; the defense is
// one undifferentiated pool and nothing on the ground singles out an aircraft.
func TestCapturedJetsVersusTurrets(t *testing.T) {
	const (
		jets    = 3
		turrets = 112
	)
	ap := float64(jets) * 2 * float64(moraleFactor(100)) / 100    // jet offense 2
	dp := float64(turrets) * 2 * float64(moraleFactor(100)) / 100 // turret defense 2
	if ap != 6.6 || dp != 246.4 {
		t.Fatalf("strengths are %v and %v, want 6.6 and 246.4 — the capture's inputs moved", ap, dp)
	}
	// One exchange is all this battle can last: the attacker is under its own
	// retreat threshold the first time it is hit.
	a := ap*BattleRoundSurvival - BattleRoundFlatLoss
	if a > ap*0.80 {
		t.Fatalf("attacker survived its first hit (%v > %v); the capture ended in one exchange", a, ap*0.80)
	}
	if got := shareOf(jets, lossFraction(ap, a)); got != 0 {
		t.Errorf("jets lost = %d, want 0 (the original reported none)", got)
	}
	d := dp*BattleRoundSurvival - BattleRoundFlatLoss
	if got := shareOf(turrets, lossFraction(dp, d)); got != 2 {
		t.Errorf("turrets destroyed = %d, want 2 (the original reported two)", got)
	}
}

// The battle report is written by the engine, which cannot reach internal/menu,
// so it translates through i18n keyed on the empire's own Language. Two things
// can go wrong and neither shows up in an English run:
//
// A missing translation must fall back to the English msgid, never to an empty
// line. And a catalog whose msgstr has different format verbs than its msgid
// makes Sprintf emit "%!d(MISSING)" into what a player reads — which is why this
// walks every language that ships a catalog rather than just the seeded two.
func TestCombatReportTranslatesInEveryLanguage(t *testing.T) {
	langs := append([]string{""}, i18n.Codes()...)
	for _, lang := range langs {
		w := NewWorldSeed(DefaultConfig(), 4)
		a := w.AddHuman("a", "Alpha")
		d := w.AddHuman("d", "Delta")
		a.Protection, d.Protection = 0, 0
		a.Language, d.Language = lang, lang
		a.Troopers, a.Bombers, a.Morale = 5_000, 10, 100
		d.Troopers, d.Turrets, d.Jets, d.Morale = 10, 10, 50, 100

		report, _ := w.Attack(a, d, AttackForce{Troopers: 5_000, Bombers: 10})
		if strings.TrimSpace(report) == "" {
			t.Errorf("language %q produced an empty battle report", lang)
		}
		if strings.Contains(report, "%!") {
			t.Errorf("language %q: format verbs in a catalog string do not match its msgid: %q", lang, report)
		}
		// The defender reads its own copy off the recap, in its own language.
		if len(d.Events) == 0 {
			t.Errorf("language %q: the defender was told nothing", lang)
		}
		for _, e := range d.Events {
			if strings.Contains(e.Text, "%!") {
				t.Errorf("language %q: bad format verbs in a filed event: %q", lang, e.Text)
			}
		}
	}
}

// Bombers bleed at the same fraction as the rest of the committed force, and
// nothing else happens to them: the original's resolver applies ONE loss
// fraction to troopers, jets, tanks and bombers in turn (proc +0x1581..+0x1631).
// IB flew them on a bombing run of its own until #200 — anti-air losses from
// turrets and grounded-jet kills that no routine in the original performs.
func TestBombersBleedWithTheRestOfTheForce(t *testing.T) {
	cfg := DefaultConfig()
	w := NewWorldSeed(cfg, 1)
	w.AddAIEmpires(1)
	a := w.AddHuman("att", "Attacker")
	a.Troopers, a.Bombers = 100_000, 100_000
	d := w.Empires[0]
	d.Protection = 0
	d.Troopers, d.Turrets, d.Jets = 50_000, 50_000, 5_000
	jetsBefore := d.Jets

	report, _ := w.Attack(a, d, AttackForce{Troopers: 100_000, Bombers: 100_000})
	if !strings.Contains(report, "Your casualties") {
		t.Fatalf("never reached the battle:\n%s", report)
	}
	troopersLost, bombersLost := 100_000-a.Troopers, 100_000-a.Bombers
	if troopersLost == 0 {
		t.Fatal("no battle was fought; the test proves nothing")
	}
	if bombersLost != troopersLost {
		t.Errorf("lost %d bombers against %d troopers from equal commitments; one fraction must cover both", bombersLost, troopersLost)
	}
	if strings.Contains(report, "airfield") || strings.Contains(report, "anti-air") {
		t.Errorf("the report still describes a bombing run:\n%s", report)
	}
	// The defender's jets fall only with the general attrition, never to a
	// separate bomber strike: with 100,000 bombers a bombing run would have
	// emptied the airfield outright.
	if d.Jets == 0 && jetsBefore > 0 {
		t.Errorf("every defending jet was destroyed; a bombing run ran")
	}
}

// A total conquest is the capture taking every region, nothing else. IB also
// crowned one when the defender was left with no people, until #200.
func TestConquestIsTheLandAlone(t *testing.T) {
	cfg := DefaultConfig()
	w := NewWorldSeed(cfg, 1)
	w.AddAIEmpires(1)
	a := w.AddHuman("att", "Attacker")
	a.Troopers = 1_000_000
	d := w.Empires[0]
	d.Protection = 0
	d.People = 0 // starved out, but still holding land
	d.Regions = RegionMix{Desert: 5_000}
	d.syncLand()
	report, _ := w.Attack(a, d, FullForce(a))
	if !strings.Contains(report, "Victory") {
		t.Fatalf("the attacker did not win; the test never reached the capture:\n%s", report)
	}
	if d.Land > 0 && !d.Alive {
		t.Errorf("a realm still holding %d regions was crushed on having no people", d.Land)
	}
	if d.Land > 0 && strings.Contains(report, "crushed") {
		t.Errorf("the report claims a total conquest while the loser holds %d regions:\n%s", d.Land, report)
	}
}

// The allies line groups past four digits, as the original's does. The casualty
// lines beside it group every figure, which the original does not; that one is
// a deliberate divergence (TestCasualtyListsGroupFigures).
func TestAllyLineGroupsPastFourDigits(t *testing.T) {
	cfg := DefaultConfig()
	w := NewWorldSeed(cfg, 3)
	a := w.AddHuman("att", "Attacker")
	d := w.AddHuman("def", "Defender")
	ally := w.AddHuman("ally", "Ally")
	for _, e := range []*Empire{a, d, ally} {
		e.Protection = 0
		e.Regions = RegionMix{Agricultural: 2000}
		e.syncLand()
	}
	// Four digits after the 30% cut stay bare; five and up group.
	ally.Troopers = 40_000 // 30% = 12,000 — groups
	ally.Tanks = 20_000    // 30% =  6000  — bare
	w.ProposeTreaty(ally, d, fullDefenseAlliance)
	if !w.AcceptTreaty(d, ally.Name, fullDefenseAlliance) {
		t.Fatal("the alliance was not formed, so there is no ally line to check")
	}

	a.Troopers, a.Tanks = 90_000, 90_000
	d.Troopers, d.Tanks = 50_000, 50_000
	report, _ := w.Attack(a, d, AttackForce{Troopers: a.Troopers, Tanks: a.Tanks})

	if !strings.Contains(report, "12,000 troopers") {
		t.Errorf("a five-digit ally figure was not grouped:\n%s", report)
	}
	if !strings.Contains(report, "6000 tanks") {
		t.Errorf("a four-digit ally figure was grouped; the original leaves it bare:\n%s", report)
	}
}

// Battle losses run into the millions, so both casualty lists group their
// figures. BRE prints them bare; this is a deliberate divergence, recorded in
// docs/dev/bre-screens.md beside the allies-line note. A type that was not in
// the battle is left out; one that was shows its loss, 0 included.
func TestCasualtyListsGroupFigures(t *testing.T) {
	u := UnitLoss{Troopers: 614200, Jets: 210866, Turrets: 807547, Tanks: 2472438, Bombers: 337940}
	if got, want := defenderCas(u, u).English(), "614,200 Troopers, 807,547 Turrets, 2,472,438 Tanks, and 210,866 Jets"; got != want {
		t.Errorf("defender casualties = %q, want %q", got, want)
	}
	if got, want := attackerCasualties(AttackForce{Troopers: 1, Jets: 1, Tanks: 1, Bombers: 1}, u).English(), "614,200 Troopers, 210,866 Jets, 2,472,438 Tanks, and 337,940 Bombers"; got != want {
		t.Errorf("attacker casualties = %q, want %q", got, want)
	}
	if got, want := attackerCasualties(AttackForce{Troopers: 20503, Jets: 100000, Bombers: 50}, UnitLoss{Troopers: 1230, Jets: 3000}).English(), "1,230 Troopers, 3,000 Jets, and 0 Bombers"; got != want {
		t.Errorf("attacker casualties with unsent types = %q, want %q", got, want)
	}
	if got, want := defenderCas(UnitLoss{}, UnitLoss{}).English(), "nothing"; got != want {
		t.Errorf("no casualties = %q, want %q", got, want)
	}
}

// The carriers' lift is never formed as carriers × JetsPerCarrier, which wraps
// negative on a 32-bit build past about 21.4 million carriers. Run under
// GOARCH=386 to see the difference.
func TestUsableJetsDoesNotWrap(t *testing.T) {
	for _, c := range []struct{ jets, carriers, want int }{
		{MaxUnits, 25_000_000, MaxUnits},
		{MaxUnits, 21_474_837, MaxUnits},
		{MaxUnits, 21_474_836, 2_147_483_600},
		{MaxUnits, 0, 0},
		{1_000, 3, 300},
		{1_000, 10, 1_000},
		{1_001, 10, 1_000},
		{0, 0, 0},
	} {
		e := &Empire{Jets: c.jets, Carriers: c.carriers}
		if got := UsableJets(e); got != c.want {
			t.Errorf("%d jets, %d carriers: UsableJets = %d, want %d", c.jets, c.carriers, got, c.want)
		}
	}
}
