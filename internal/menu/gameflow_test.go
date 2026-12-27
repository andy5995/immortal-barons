package menu

import (
	"fmt"
	"strings"
	"testing"

	"github.com/andy5995/immortal-barons/internal/ansi"
	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/i18n"

	"github.com/andy5995/immortal-barons/internal/numfmt"
)

func TestAskYesNo(t *testing.T) {
	cases := []struct {
		keys   string
		defYes bool
		want   bool
	}{
		{"y", true, true},
		{"\r", true, true},
		{"n", true, false},
		{"N", true, false},
		{"y", false, true},
		{"\r", false, false},
		{"n", false, false},
		{"N", false, false},
		// Keys the prompt does not offer are passed over, so a held-down 0 or a
		// stray space cannot answer it with the default.
		{"0 0n", true, false},
		{" 0y", false, true},
	}
	for _, c := range cases {
		f := &fakeSession{keys: []rune(c.keys)}
		got := AskYesNo(f, "Continue?", c.defYes)
		if got != c.want {
			t.Errorf("AskYesNo(%q, defYes=%v) = %v, want %v", c.keys, c.defYes, got, c.want)
		}
	}
}

func TestAskYesNoHint(t *testing.T) {
	f := &fakeSession{keys: []rune("\r")}
	AskYesNo(f, "Continue?", true)
	if !strings.Contains(f.out.String(), "Y/n") { // colored parens surround the letters
		t.Errorf("expected Y/n hint, got %q", f.out.String())
	}

	f2 := &fakeSession{keys: []rune("\r")}
	AskYesNo(f2, "Continue?", false)
	if !strings.Contains(f2.out.String(), "y/N") {
		t.Errorf("expected y/N hint, got %q", f2.out.String())
	}
}

func TestIncomeReportWritesNonEmpty(t *testing.T) {
	f := &fakeSession{keys: []rune(" ")} // pause keypress
	w := newWorld()
	incomeReport(f, w)
	if f.out.Len() == 0 {
		t.Error("expected incomeReport to write output")
	}
	if !strings.Contains(f.out.String(), "gold was earned in taxes.") {
		t.Error("expected the income report's first line")
	}
}

// BRE opens the income lines under its 75-column blue inset rule and gives them
// no heading (docs/dev/bre-screens.md). IB drew a blue-backed "Income Report"
// bar of its own instead until 2026-08-25 — the only place in the game that
// used a filled background for a heading. Golden literal off the capture, so a
// retune has to bring new evidence.
func TestIncomeReportOpensUnderTheCapturedRule(t *testing.T) {
	f := &fakeSession{keys: []rune(" ")}
	w := newWorld()
	incomeReport(f, w)
	out := f.out.String()

	const rule = "\x1b[94m─────═══════════════───────────────────────────────────────────────────────\x1b[0m"
	if !strings.HasPrefix(out, "\n"+rule+"\n") {
		t.Errorf("the income lines should open under the 75-column blue rule, got %q", out)
	}
	if strings.Contains(out, "Income Report") {
		t.Error("BRE gives the income lines no heading")
	}
	if strings.Contains(out, "\x1b[44m") {
		t.Error("no screen fills a heading background; that style is gone")
	}
}

func TestEndOfTurnStatsWritesNonEmpty(t *testing.T) {
	f := &fakeSession{keys: []rune(" ")} // pause keypress
	w := newWorld()
	endOfTurnStats(f, w)
	if f.out.Len() == 0 {
		t.Error("expected endOfTurnStats to write output")
	}
	if !strings.Contains(f.out.String(), "End of Turn Statistics") {
		t.Error("expected the End of Turn Statistics heading")
	}
}

// A turn with no migration still reports the figure: BRE prints "gained 0"
// (cap/kd3-01.cap, twice), and there is no third string in the binary —
// process_end_of_turn references only "Your dominion gained "/"lost ". IB used
// to print nothing at all, which left a starving realm (growth is forced to
// zero with an empty granary) with no line to read.
func TestEndOfTurnStatsReportsZeroPopulationGrowth(t *testing.T) {
	f := &fakeSession{keys: []rune(" ")}
	w := newWorld()
	w.Player().LastPopGrowth = 0
	endOfTurnStats(f, w)
	if !strings.Contains(f.out.String(), "gained \x1b[96m0\x1b[0m people.") {
		t.Errorf("want the gained-0 line, got %q", f.out.String())
	}
}

// The screen is bracketed by BRE's 75-column blue inset rule — 5 single, 15
// double, 55 single — one under the heading and one closing the block. Golden
// literal off the capture rather than a rebuild from rule75Width, so a retune
// has to bring new evidence.
func TestEndOfTurnStatsIsBracketedByTheCapturedRule(t *testing.T) {
	f := &fakeSession{keys: []rune(" ")}
	w := newWorld()
	w.Player().LastSpoiled = 57 // a body line, so the two rules cannot be adjacent
	endOfTurnStats(f, w)
	out := f.out.String()

	const rule = "\x1b[94m─────═══════════════───────────────────────────────────────────────────────\x1b[0m"
	if n := strings.Count(out, rule); n != 2 {
		t.Fatalf("want the 75-column blue inset rule twice, got %d:\n%q", n, out)
	}
	if !strings.Contains(out, "End of Turn Statistics:\x1b[0m\n"+rule) {
		t.Error("the rule should sit immediately under the heading")
	}
	if !strings.HasSuffix(out, rule+"\n") {
		t.Error("the rule should close the block")
	}
	if !strings.Contains(out, "57") {
		t.Fatalf("the food-spoilage line never rendered, so the block was empty:\n%q", out)
	}
}

// TestIncomeReportShowsIndustryProduction checks #71: production (and its
// report lines) moved from end-of-turn to turn start, alongside income.
func TestIncomeReportShowsIndustryProduction(t *testing.T) {
	f := &fakeSession{keys: []rune(" ")} // pause keypress
	w := newWorld()
	p := w.Player()
	p.Regions.Industrial = 10
	// Allocate only 30% to troopers so the other 70% pays out as industrial gold
	// (BRE's trade-off: units and gold share one capacity pool).
	p.ProdTroopers, p.ProdJets, p.ProdTurrets = 30, 0, 0
	p.ProdBombers, p.ProdTanks, p.ProdCarriers = 0, 0, 0
	w.World.Manufacture(p) // turn-start step, done by runTurn's loop before incomeReport

	incomeReport(f, w)
	out := f.out.String()
	for _, want := range []string{
		"gold was earned from Industrial Zones", // industrial gold, now itemized in the breakdown
		"Your Industrial Zones built",
		"Troopers",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected incomeReport to contain %q, got:\n%s", want, out)
		}
	}
}

// TestEndOfTurnStatsNoLongerShowsIndustryProduction is the flip side of
// TestIncomeReportShowsIndustryProduction: the industry lines no longer
// belong in endOfTurnStats (#71).
func TestEndOfTurnStatsNoLongerShowsIndustryProduction(t *testing.T) {
	f := &fakeSession{keys: []rune(" ")} // pause keypress
	w := newWorld()
	p := w.Player()
	p.Regions.Industrial = 10
	w.World.Manufacture(p)

	endOfTurnStats(f, w)
	out := f.out.String()
	for _, unwanted := range []string{
		"gold was produced by your Industry",
		"Your Industrial Zones built",
	} {
		if strings.Contains(out, unwanted) {
			t.Errorf("expected endOfTurnStats to NOT contain %q, got:\n%s", unwanted, out)
		}
	}
}

// assertOutOfTurnsEnding checks the way a day of turns ends: the message, then
// the scores straight after it with no pause between, as in BRE
// (cap/eots-ibbs-01.cap). It returns where the message starts.
func assertOutOfTurnsEnding(t *testing.T, out string) int {
	t.Helper()
	sorry := strings.Index(out, "used all of your turns today")
	if sorry < 0 {
		t.Fatalf("expected the no-turns-left message:\n%s", out)
	}
	scores := strings.Index(out[sorry:], "Net Worth")
	if scores < 0 {
		t.Fatalf("the scores should follow the message:\n%s", out[sorry:])
	}
	if strings.Contains(out[sorry:sorry+scores], "Paused") {
		t.Errorf("no pause belongs between the message and the scores:\n%s", out[sorry:])
	}
	return sorry
}

func TestRunTurnNoTurnsLeftReturnsImmediately(t *testing.T) {
	f := &fakeSession{keys: []rune(" ")} // the score table's pause
	w := newWorld()
	w.Player().TurnsLeft = 0
	runTurn(f, w)
	assertOutOfTurnsEnding(t, f.out.String())
}

func TestIncomeReportSurfacesAndClearsPirateRaids(t *testing.T) {
	f := &fakeSession{keys: []rune(" ")} // one key for the pause
	w := newWorld()
	p := w.Player()
	// Slot 3 is the fourth band, painted plain red by BRE's palette. The color
	// is keyed on the slot, not the name, so a world with other names still
	// gets it.
	p.PirateHits = []game.PirateHit{{Faction: "Sharks", Slot: 3, Spoil: game.SpoilTanks, Amount: 7777}}
	p.InvestPaid = 4321

	incomeReport(f, w)

	// The line names the faction, the figure and the one thing taken, as BRE's
	// does; the figure is comma-grouped, which is IB's recorded divergence.
	out := stripANSI(f.out.String())
	if !strings.Contains(out, "Sharks have captured 7,777 Tanks") {
		t.Errorf("income report should show BRE's raid line, got:\n%s", out)
	}
	// BRE resolves the raid before it pays the day's investments.
	if raid, paid := strings.Index(out, "Sharks have"), strings.Index(out, "investment returns"); paid < raid {
		t.Errorf("the raid (%d) should come before the investment line (%d):\n%s", raid, paid, out)
	}
	if !strings.Contains(f.out.String(), ansi.FgRed+"Sharks") {
		t.Error("the faction name should carry its own color")
	}
	if len(p.PirateHits) != 0 {
		t.Error("income report should clear the raid notice after showing it")
	}
}

func TestPaymentStageAutoPays(t *testing.T) {
	f := &fakeSession{}
	w := newWorld()
	w.Player().Prefs.AutoPayMaint = true
	p := w.Player()
	p.Gold = 100000
	before := p.Gold
	want := w.World.ForcesUpkeep(p) + w.World.RegionUpkeep(p) + w.World.CrownTax(p)

	paymentStage(f, w, BuildMenus().Bank)

	if p.Gold != before-want {
		t.Errorf("auto-pay should deduct %d, gold %d -> %d", want, before, p.Gold)
	}
	// BRE's auto-pay summary: one comma-grouped total, then "Gold paid."
	if !strings.Contains(f.out.String(), comma(want)+"\x1b[0m Gold paid.") {
		t.Errorf("expected the auto-pay total line for %s gold, got:\n%s", comma(want), f.out.String())
	}
}

// TestPaymentStageBypassesAutoPayOnLowSupport is BRE-verified (BRE.OVR
// `allocate_turn_budget`, 0x02eebb): the silent Auto-Pay total only fires
// when popular support and military morale both sit at their 100 cap and the
// realm holds no Waste regions. Below-full support bypasses Auto-Pay for
// this turn only, even with the preference on and gold to spare.
func TestPaymentStageBypassesAutoPayOnLowSupport(t *testing.T) {
	f := &fakeSession{keys: []rune("n\r\r\r\r")} // decline bank, accept forces/regions/crown tax, accept the support-boost prompt
	w := newWorld()
	w.Player().Prefs.AutoPayMaint = true
	p := w.Player()
	p.Gold = 1_000_000
	p.Support = 50

	paymentStage(f, w, BuildMenus().Bank)

	out := f.out.String()
	if !strings.Contains(out, "Maintenance:") {
		t.Errorf("expected the manual maintenance sequence to run with support below 100, got:\n%s", out)
	}
	if strings.Contains(out, "Gold paid.") {
		t.Errorf("auto-pay should bypass its silent total while support is below 100:\n%s", out)
	}
}

// TestPaymentStageBypassesAutoPayOnLowMorale is the morale twin of
// TestPaymentStageBypassesAutoPayOnLowSupport.
func TestPaymentStageBypassesAutoPayOnLowMorale(t *testing.T) {
	f := &fakeSession{keys: []rune("n\r\r\r\r")} // decline bank, accept forces/regions/crown tax, accept the morale-boost prompt
	w := newWorld()
	w.Player().Prefs.AutoPayMaint = true
	p := w.Player()
	p.Gold = 1_000_000
	p.Morale = 50

	paymentStage(f, w, BuildMenus().Bank)

	out := f.out.String()
	if !strings.Contains(out, "Maintenance:") {
		t.Errorf("expected the manual maintenance sequence to run with morale below 100, got:\n%s", out)
	}
	if strings.Contains(out, "Gold paid.") {
		t.Errorf("auto-pay should bypass its silent total while morale is below 100:\n%s", out)
	}
}

// TestPaymentStageBypassesAutoPayOnWaste is the Waste-region twin: Waste
// that Auto-Pay Decon does not pay to clean bypasses Auto-Pay's silent total,
// the same as low support/morale, so the decontamination offer in the manual flow still
// reaches the player.
func TestPaymentStageBypassesAutoPayOnWaste(t *testing.T) {
	f := &fakeSession{keys: []rune("n\r\r\r\r")} // decline bank, accept forces/regions/crown tax, accept the decontamination offer
	w := newWorld()
	w.Player().Prefs.AutoPayMaint = true
	p := w.Player()
	p.Gold = 100_000 // cleaning costs over 5% of it, so Auto-Pay Decon stands aside
	p.Regions.Waste = 50

	paymentStage(f, w, BuildMenus().Bank)

	out := f.out.String()
	if !strings.Contains(out, "Maintenance:") {
		t.Errorf("expected the manual maintenance sequence to run with Waste regions on hand, got:\n%s", out)
	}
	if !strings.Contains(stripANSI(out), "will decontaminate") {
		t.Errorf("the decontamination offer was not made:\n%s", out)
	}
	if strings.Contains(out, "Gold paid.") {
		t.Errorf("auto-pay should bypass its silent total while Waste regions remain:\n%s", out)
	}
}

// With Show Waste Decon Prompt off, waste no longer bypasses Auto-Pay (#342):
// the turn pays silently, says the waste is still there, and cleans none of it.
func TestPaymentStageHiddenDeconPromptKeepsAutoPay(t *testing.T) {
	f := &fakeSession{}
	w := newWorld()
	p := w.Player()
	p.Prefs.AutoPayMaint = true
	p.Prefs.HideDeconPrompt = true
	p.Gold = 100_000 // cleaning costs over 5% of it, so Auto-Pay Decon stands aside
	p.Regions.Waste = 50

	paymentStage(f, w, BuildMenus().Bank)

	out := stripANSI(f.out.String())
	if strings.Contains(out, "Maintenance:") || !strings.Contains(out, "Gold paid.") {
		t.Fatalf("expected the silent auto-pay total, got:\n%s", out)
	}
	if !strings.Contains(out, "50 Waste regions, 0 decontaminated.") {
		t.Errorf("expected the waste line under the total, got:\n%s", out)
	}
	if p.Regions.Waste != 50 || !p.TurnProgress.MaintPaid {
		t.Errorf("waste = %d, paid = %v; want 50 untouched and maintenance paid", p.Regions.Waste, p.TurnProgress.MaintPaid)
	}
}

// onKeySession calls onKey each time the game waits for a key.
type onKeySession struct {
	fakeSession
	onKey func()
}

func (s *onKeySession) ReadKey() (rune, error) {
	s.onKey()
	return s.fakeSession.ReadKey()
}

// The status block at its tallest leaves no room for the payment lines under it
// when uncleaned waste adds one, so the turn pauses first. One row of block or
// one payment line fewer, and the realm's name stays without a pause. The charge
// is in before the pause waits: another node may attack the realm meanwhile, and
// a bill figured beforehand would then be underpaid without the player asked.
func TestPaymentStagePausesBeforeTheNameScrollsOff(t *testing.T) {
	for _, tc := range []struct {
		name          string
		waste, agents int
		pause         bool
	}{
		{"waste, tallest", 50, 1, true},
		{"waste, one row shorter", 50, 0, false},
		{"no waste, tallest", 0, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld()
			p := w.Player()
			p.Prefs.AutoPayMaint, p.Prefs.HideDeconPrompt = true, true
			p.Support, p.Morale = 100, 100
			p.Gold, p.Bank, p.Food, p.Agents, p.HQ = 10_000_000_000, 1, 1, tc.agents, 40
			p.Troopers, p.Jets, p.Turrets, p.Tanks, p.Bombers, p.Carriers = 1, 1, 1, 1, 1, 1
			const n = 250_000 // wide enough to wrap the region cells onto a third row
			p.Regions = game.RegionMix{Coastal: n, River: n, Agricultural: n, Desert: n,
				Industrial: n, Urban: n, Mountain: n, Technology: n, Waste: tc.waste}
			for i := range p.TechSlots {
				p.TechSlots[i] = n
			}
			p.Land = p.Regions.Total()
			p.SDIFunding = 30 * 30 * game.SDIStrengthLandDivisor * int64(p.Land+1)
			f := &onKeySession{fakeSession: fakeSession{keys: []rune(" ")}, onKey: func() {
				if !w.Player().TurnProgress.MaintPaid {
					t.Error("the pause waits with the maintenance still unpaid")
				}
			}}

			paymentStage(f, w, BuildMenus().Bank)

			before, _, paid := strings.Cut(stripANSI(f.out.String()), "Gold paid.")
			if !paid {
				t.Fatalf("Auto-Pay did not run:\n%s", before)
			}
			if got := strings.Contains(before, "Paused"); got != tc.pause {
				t.Errorf("paused before the payment lines = %v, want %v:\n%s", got, tc.pause, before)
			}
		})
	}
}

// Auto-Pay Decon (#395) cleans a turn's allowance without asking, on the silent
// path and in the pay-by-hand sequence alike, and wins over a hidden prompt.
// The player still chooses the cleaned land's types.
func TestPaymentStageAutoPaysDecontamination(t *testing.T) {
	for _, tc := range []struct {
		name     string
		autoPay  bool
		keys     string
		want     string
		mustMiss string
	}{
		{"silent", true, "I40\r", "gold paid to decontaminate waste.", "Maintenance:"},
		// No bank; accept forces, regions and crown tax.
		{"by hand", false, "n\r\r\rI40\r", "gold set aside to decontaminate waste.", "will decontaminate"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld()
			p := w.Player()
			p.Prefs.AutoPayMaint = tc.autoPay
			p.Prefs.HideDeconPrompt = true
			p.Support, p.Morale = 100, 100
			p.Regions = game.RegionMix{Coastal: 1000, Waste: 200}
			p.Land = p.Regions.Total()
			p.Gold = 1_000_000_000
			wantGold := p.Gold - w.World.MaintenanceDue(p) - w.World.DecontaminateCost(p)
			f := &fakeSession{keys: []rune(tc.keys)}

			paymentStage(f, w, BuildMenus().Bank)

			out := stripANSI(f.out.String())
			if !strings.Contains(out, tc.want) || strings.Contains(out, tc.mustMiss) {
				t.Fatalf("want %q and not %q; got:\n%s", tc.want, tc.mustMiss, out)
			}
			p = w.Player()
			if p.Regions.Waste != 160 || p.Regions.Industrial != 40 || p.PendingRegions != 0 || p.Gold != wantGold {
				t.Errorf("waste = %d, Industrial = %d, pending = %d, gold = %d; want 160, 40, 0, %d",
					p.Regions.Waste, p.Regions.Industrial, p.PendingRegions, p.Gold, wantGold)
			}
		})
	}
}

// Auto-Pay Decon leaves the crown tax its gold: one gold short of covering both,
// the player is asked, and may decline.
func TestPaymentStageAutoDeconLeavesTheCrownTax(t *testing.T) {
	w := newWorld()
	p := w.Player()
	p.Prefs.AutoPayMaint = false
	p.Prefs.AutoDeconPct = 25
	p.Support, p.Morale = 100, 100
	p.Regions.Waste = 50
	p.Gold = w.World.MaintenanceDue(p) + w.World.DecontaminateCost(p) - 1
	// No bank; accept forces and regions, decline the cleaning, pay the Queen,
	// and go ahead without reconsidering.
	f := newStepSession([]step{
		{"visit the bank?", "n"},
		{"armed forces require", "\r"},
		{"maintain your regions", "\r"},
		{"will decontaminate", "0\r"},
		{"Queen Royale requires", "\r"},
		{"reconsider?", "n"},
	})

	paymentStage(f, w, BuildMenus().Bank)

	if err := f.finish(); err != nil {
		t.Fatal(err)
	}
	if p := w.Player(); p.Regions.Waste != 50 || !p.TurnProgress.MaintPaid {
		t.Errorf("waste = %d, paid = %v; want 50 and maintenance paid", p.Regions.Waste, p.TurnProgress.MaintPaid)
	}
}

// Paying the decontamination offer in full cleans a turn's allowance and sends
// it through the type picker. Cleaned land has no type of its own, so it must
// land only where the player puts it and not be counted twice.
func TestPaymentStageDecontaminatesAndAllocates(t *testing.T) {
	w := newWorld()
	p := w.Player()
	p.Prefs.AutoPayMaint = false
	p.Prefs.AutoDeconPct = game.AutoDeconOff
	p.Support, p.Morale = 100, 100 // skip both boost prompts
	p.Regions = game.RegionMix{Coastal: 1000, Waste: 200}
	p.Land = p.Regions.Total()
	p.Gold = 1_000_000_000
	before := p.Land
	wantGold := p.Gold - w.World.MaintenanceDue(p) - w.World.DecontaminateCost(p)
	// No bank; accept forces, regions, decontamination and crown tax; then
	// send the 40 cleaned regions to Industrial.
	f := &fakeSession{keys: []rune("n\r\r\r\rI40\r")}

	paymentStage(f, w, BuildMenus().Bank)

	out := stripANSI(f.out.String())
	if !strings.Contains(out, "will decontaminate") || !strings.Contains(out, "regions decontaminated") {
		t.Fatalf("expected the offer and the type picker; got:\n%s", out)
	}
	p = w.Player()
	if p.Regions.Waste != 160 || p.Regions.Industrial != 40 {
		t.Errorf("waste = %d, Industrial = %d; want 160 and 40", p.Regions.Waste, p.Regions.Industrial)
	}
	if p.Regions.Coastal != 1000 || p.PendingRegions != 0 || p.Land != before {
		t.Errorf("Coastal = %d, pending = %d, land %d -> %d; the cleaned regions were double-counted",
			p.Regions.Coastal, p.PendingRegions, before, p.Land)
	}
	if p.Gold != wantGold {
		t.Errorf("gold = %d, want %d after maintenance and the cleaning bill", p.Gold, wantGold)
	}
}

// The Spending menu's Decontaminate Waste item cleans what is left of the
// turn's allowance, sends it through the type picker, and then refuses until
// the next turn however much gold remains.
func TestSpendingDecontaminateSharesTheAllowance(t *testing.T) {
	w := newWorld()
	p := w.Player()
	p.Regions = game.RegionMix{Coastal: 1000, Waste: 200}
	p.Land = p.Regions.Total()
	p.Gold = 1_000_000_000
	p.TurnProgress.Decontaminated = 10 // as if maintenance had cleaned 10 of 40
	p.Regions.Waste = 190
	// Accept the offer, put the 30 cleaned regions in Industrial, then try again.
	f := &fakeSession{keys: []rune("I30")}

	decontaminateWaste(f, w)
	decontaminateWaste(f, w)

	out := stripANSI(f.out.String())
	if !strings.Contains(out, "decontaminate 30 of your 190 waste regions") ||
		!strings.Contains(out, "30 regions decontaminated") {
		t.Fatalf("expected the offer for the remaining 30 and the type picker; got:\n%s", out)
	}
	if !strings.Contains(out, "cannot decontaminate any more regions this turn") {
		t.Errorf("expected the second visit refused; got:\n%s", out)
	}
	p = w.Player()
	if p.Regions.Waste != 160 || p.Regions.Industrial != 30 || p.PendingRegions != 0 {
		t.Errorf("waste = %d, Industrial = %d, pending = %d; want 160, 30, 0",
			p.Regions.Waste, p.Regions.Industrial, p.PendingRegions)
	}
}

// With Show Waste Decon Prompt off, the pay-by-hand path does not make the
// offer either: the waste line takes its place.
func TestPaymentStageHiddenDeconPromptOnManualPath(t *testing.T) {
	w := newWorld()
	p := w.Player()
	p.Prefs.AutoPayMaint = true
	p.Prefs.HideDeconPrompt = true
	p.Prefs.AutoDeconPct = game.AutoDeconOff
	p.Support = 95 // keeps Auto-Pay off this turn
	p.Gold = 1_000_000_000
	p.Regions.Waste = 50
	// No bank; accept forces, regions, the support boost and crown tax.
	f := &fakeSession{keys: []rune("n\r\r\r\r")}

	paymentStage(f, w, BuildMenus().Bank)

	out := stripANSI(f.out.String())
	if !strings.Contains(out, "Maintenance:") || !strings.Contains(out, "50 Waste regions, 0 decontaminated.") {
		t.Fatalf("expected the manual sequence with the waste line; got:\n%s", out)
	}
	if strings.Contains(out, "will decontaminate") {
		t.Errorf("the hidden offer was made:\n%s", out)
	}
	if p.Regions.Waste != 50 || !p.TurnProgress.MaintPaid {
		t.Errorf("waste = %d, paid = %v; want 50 and maintenance paid", p.Regions.Waste, p.TurnProgress.MaintPaid)
	}
}

// Underpaying the decontamination bill raises the same reconsider a short
// upkeep payment does, and the crown tax is asked AFTER it: BRE checks every
// prompt that has a "was it the full amount" helper behind it (+0xd7b covers
// decontamination) once, at the end of the sequence, and bills the Queen last.
// Declining still costs no waste — the pile is only ever reduced by what is
// paid for.
func TestPaymentStageDecontaminationJoinsTheShortfallCheck(t *testing.T) {
	w := newWorld()
	p := w.Player()
	p.Prefs.AutoPayMaint = false
	p.Prefs.AutoDeconPct = game.AutoDeconOff
	p.Gold = 100_000_000
	p.Support, p.Morale = 100, 100 // skip both boost prompts
	p.Regions.Waste = 50
	// decline the bank; full forces and regions; nothing for the waste; the
	// suggested crown tax; then decline the reconsider
	f := &fakeSession{keys: []rune("n\r\r0\r\rn")}

	paymentStage(f, w, BuildMenus().Bank)

	out := f.out.String()
	decon, queen := strings.Index(out, "decontaminate"), strings.Index(out, "Queen Royale")
	if decon < 0 || queen < 0 {
		t.Fatalf("expected both the decontamination offer and the crown tax; got:\n%s", out)
	}
	if queen < decon {
		t.Errorf("the crown tax must be asked after the decontamination offer; got:\n%s", out)
	}
	if !strings.Contains(out, "disastrous") {
		t.Errorf("paying nothing toward the waste must raise the reconsider; got:\n%s", out)
	}
	if p = w.Player(); p.Regions.Waste != 50 {
		t.Errorf("Waste = %d, want 50 — declining to pay must not cost regions", p.Regions.Waste)
	}
}

func TestPaymentStageManualFullPayNoDesertion(t *testing.T) {
	f := &fakeSession{keys: []rune("n\r\r\r")} // decline bank, accept suggested (full) for forces, regions, crown tax
	w := newWorld()
	w.Player().Prefs.AutoPayMaint = false
	p := w.Player()
	p.Gold = 100000
	p.Support = 100 // skips the optional support-boost prompt
	beforeTroopers := p.Troopers
	want := w.World.ForcesUpkeep(p) + w.World.RegionUpkeep(p) + w.World.CrownTax(p)
	before := p.Gold

	paymentStage(f, w, BuildMenus().Bank)

	if p.Troopers != beforeTroopers {
		t.Errorf("full pay should not desert troopers, %d -> %d", beforeTroopers, p.Troopers)
	}
	if p.Gold != before-want {
		t.Errorf("manual full pay should deduct %d, gold %d -> %d", want, before, p.Gold)
	}
}

func TestPaymentStageManualUnderpayDeserts(t *testing.T) {
	f := &fakeSession{keys: []rune("n0\r0\r0\r")} // decline bank, give 0 to forces, regions and crown tax
	w := newWorld()
	w.Player().Prefs.AutoPayMaint = false
	p := w.Player()
	p.Gold = 100000
	p.Support = 100
	beforeTroopers := p.Troopers

	paymentStage(f, w, BuildMenus().Bank)

	if p.Troopers >= beforeTroopers {
		t.Errorf("underpaying forces should desert troopers, %d -> %d", beforeTroopers, p.Troopers)
	}
	if !strings.Contains(f.out.String(), "deserted") {
		t.Error("expected a desertion notice")
	}
}

// TestRunTurnConsumesATurn scripts a full pass through the pipeline for one
// turn. Key map, derived by driving the current flow (the old script and its
// comment described the pre-#70 pre-turn Diplomacy stop): four pauses (the
// Queen's refund, income, status, maintenance-paid), Quit Bank, Quit Spending,
// Quit Attack — the Covert/Trading/Message stops are Preferences-gated and off
// by default — then decline "Continue to your next turn?" to stop after one
// turn.
func TestRunTurnConsumesATurn(t *testing.T) {
	keys := "    000n"
	f := &fakeSession{keys: []rune(keys)}
	w := newWorld()
	w.Player().Prefs.AutoPayMaint = true // pay maintenance silently; this test is about the turn loop
	left := w.Player().TurnsLeft
	runTurn(f, w)
	if w.Player().TurnsLeft != left-1 {
		t.Errorf("expected TurnsLeft %d, got %d", left-1, w.Player().TurnsLeft)
	}
	// The script must have ended by DECLINING the continue prompt, not by
	// running dry mid-turn — running dry also leaves TurnsLeft at left-1 and
	// hides a re-mapped key.
	if !strings.Contains(f.out.String(), "Continue to your next turn?") {
		t.Errorf("script never reached the continue prompt:\n%s", f.out.String())
	}
}

// TestRunTurnCovertGatedBeforeSpending checks the Covert stage's placement and
// gate: with an agent (and VisitCovert on) it runs right before Spending; with
// no agent it is skipped entirely — a fresh realm starts with zero agents.
func TestRunTurnCovertGatedBeforeSpending(t *testing.T) {
	// With an agent, Covert Operations appears before the Spending Menu.
	f := &fakeSession{keys: []rune("0\r   0000nn")}
	w := newWorld()
	w.Player().Prefs.AutoPayMaint = true
	w.Player().Prefs.VisitCovert, w.Player().Prefs.VisitTrading, w.Player().Prefs.VisitMessage = true, true, true // this test walks every optional menu
	w.Player().Agents = 1
	runTurn(f, w)
	out := f.out.String()
	cov, spend := strings.Index(stripANSI(out), "Covert Operations"), strings.Index(stripANSI(out), "[Spending]")
	if cov == -1 || spend == -1 {
		t.Fatalf("expected both the Covert and Spending menus; got:\n%s", out)
	}
	if cov > spend {
		t.Errorf("Covert should come before Spending (offsets cov=%d spend=%d)", cov, spend)
	}

	// With no agent, the Covert stage is skipped (one fewer menu to quit).
	f2 := &fakeSession{keys: []rune("0\r   000nn")}
	w2 := newWorld()
	w2.Player().Prefs.AutoPayMaint = true
	w2.Player().Prefs.VisitCovert, w2.Player().Prefs.VisitTrading, w2.Player().Prefs.VisitMessage = true, true, true
	w2.Player().Agents = 0
	runTurn(f2, w2)
	out2 := f2.out.String()
	if strings.Contains(out2, "Covert Operations") {
		t.Errorf("Covert should be skipped with no agents; got:\n%s", out2)
	}
	if !strings.Contains(stripANSI(out2), "[Spending]") {
		t.Error("Spending should still run with no agents")
	}
}

// TestBankOpensBetweenCovertAndSpending pins #221: BRE opens the bank on its
// own between Covert and Spending, with no yes/no prompt in front of it, and
// IB used to visit it only on the manual-maintenance path.
func TestBankOpensBetweenCovertAndSpending(t *testing.T) {
	f := &fakeSession{keys: []rune("    000n")}
	w := newWorld()
	w.Player().Prefs.AutoPayMaint = true // auto-pay skips the manual path's own bank prompt
	runTurn(f, w)
	out := stripANSI(f.out.String())
	bank, spend := strings.Index(out, "Goldie Luck's Bank"), strings.Index(out, "[Spending]")
	if bank == -1 || spend == -1 {
		t.Fatalf("expected both the Bank and Spending menus; got:\n%s", out)
	}
	if bank > spend {
		t.Errorf("Bank should come before Spending (offsets bank=%d spend=%d)", bank, spend)
	}
	if strings.Contains(out, "wish to visit the bank") {
		t.Errorf("the turn's bank visit is unprompted; got:\n%s", out)
	}
	if !strings.Contains(out, "Continue to your next turn?") {
		t.Errorf("script never reached the continue prompt:\n%s", out)
	}
}

// TestRunTurnShowsPreTurnStopsInOrder checks BRE's pre-turn sequence: the
// event log ("Since your last play..."), then Diplomacy, then Change
// Production (Set Industries), all before the ordinary turn pipeline (#63).
// TestRunTurnHasNoPreTurnDiplomacyOrProduction checks the Play flow shows the
// event log then goes straight into the turn — Diplomacy and Change Production
// are no longer pre-turn stops (they live on the System menu).
func TestRunTurnHasNoPreTurnDiplomacyOrProduction(t *testing.T) {
	keys := " 0\r   0000nn" // leading pause for the non-empty event log
	f := &fakeSession{keys: []rune(keys)}
	w := newWorld()
	w.Player().Prefs.AutoPayMaint = true
	w.Player().Prefs.VisitCovert, w.Player().Prefs.VisitTrading, w.Player().Prefs.VisitMessage = true, true, true // this test walks every optional menu
	w.Player().Agents = 1                                                                                         // hold an agent so the Covert stage runs (it now gates on that)
	w.Player().Events = []game.Event{{Text: "A dragon attacked your regions."}}

	runTurn(f, w)
	out := f.out.String()

	eventsAt := strings.Index(out, "Since your last play, this has happened:")
	incomeAt := strings.Index(out, "gold was earned in taxes.")
	if eventsAt == -1 || incomeAt == -1 {
		t.Fatalf("expected the event log and the income report, got:\n%s", out)
	}
	if eventsAt > incomeAt {
		t.Errorf("event log should precede the income report, got offsets %d, %d", eventsAt, incomeAt)
	}
	if strings.Contains(out, ansi.FgBrightWhite+"Diplomacy") {
		t.Errorf("Diplomacy should not appear in the Play flow (System menu only):\n%s", out)
	}
	if strings.Contains(out, "Change Production?") {
		t.Errorf("Change Production should not appear in the Play flow (System menu only):\n%s", out)
	}
}

// TestRunTurnPreTurnStopsOnceAcrossTwoTurns checks #70: Diplomacy and Change
// Production are pre-turn stops for the whole Play session, not per turn —
// they must appear exactly once even when the player continues into a
// second turn.
// TestRunTurnPlaysTwoTurnsWithoutDiplomacy checks two turns play cleanly with an
// Income Report each turn and no Diplomacy/Change Production stop anywhere.
func TestRunTurnPlaysTwoTurnsWithoutDiplomacy(t *testing.T) {
	perTurn := "   00000n" // income/status pauses, quit Covert/Bank/Spending/Attack/Trading, decline message
	// The Queen's refund is paid once a game day, so its pause is dismissed on
	// the first turn only.
	keys := " " + perTurn + "y" + perTurn + "n"
	f := &fakeSession{keys: []rune(keys)}
	w := newWorld()
	w.Player().Prefs.AutoPayMaint = true
	w.Player().Prefs.VisitCovert, w.Player().Prefs.VisitTrading, w.Player().Prefs.VisitMessage = true, true, true // this test walks every optional menu
	w.Player().Agents = 1                                                                                         // hold an agent so the Covert stage runs (it now gates on that)
	left := w.Player().TurnsLeft

	runTurn(f, w)
	out := f.out.String()

	if got := w.Player().TurnsLeft; got != left-2 {
		t.Fatalf("expected two turns consumed, TurnsLeft %d -> %d", left, got)
	}
	if strings.Contains(out, ansi.FgBrightWhite+"Diplomacy") {
		t.Errorf("Diplomacy should not appear in the Play flow:\n%s", out)
	}
	if n := strings.Count(out, "gold was earned in taxes."); n != 2 {
		t.Errorf("expected the income report once per turn (2), got %d\n%s", n, out)
	}
}

func TestRenderDailyBulletinRowsSignsAndColors(t *testing.T) {
	b := game.DailyBulletin{
		Totals: game.PlanetTotals{Population: 1865289, Regions: 53266, NetWorth: 34833000},
		Change: game.PlanetTotals{Population: -5838, Regions: 0, NetWorth: 1373000},
	}
	f := &fakeSession{}
	renderDailyBulletin(f, Term{UTF8: true}, b, "wildside")
	out := f.out.String()

	for _, want := range []string{
		"wildside — Daily Bulletin",
		// The sign carries its own color, so it and its figure are asserted apart.
		// BRE's spelling: grouped only past four digits, so the 5,838 change
		// prints bare, and Net Worth is divided to thousands with a "k" that
		// never steps to "m" (numfmt.Thousands).
		"Total Population", "1,865,289", "5838",
		"Total Regions", "53,266",
		"Total Net Worth", "34,833k", "1373k",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected output to contain %q, got:\n%s", want, out)
		}
	}
	// BRE's coloring, as golden escape literals off bre-01-color.cap: the figure
	// is `96` bright cyan whichever way the day went, and only a rise paints its
	// `+` in `92` bright green. Direction is carried by the sign, so a reader who
	// sees no color at all still gets it.
	if !strings.Contains(out, "\x1b[96m-\x1b[96m5838") {
		t.Error("a falling figure and its minus sign should both be bright cyan")
	}
	if !strings.Contains(out, "\x1b[92m+\x1b[96m1373k") {
		t.Error("a rising figure should carry a bright-green plus over a bright-cyan figure")
	}
	if !strings.Contains(out, "\x1b[96m+\x1b[96m0") {
		t.Error("an unchanged figure should not be painted as a rise")
	}
	if strings.Contains(out, ansi.FgRed) {
		t.Errorf("nothing in the bulletin is red — direction is not color-coded:\n%q", out)
	}
}

func TestRenderDailyBulletinNoTitle(t *testing.T) {
	f := &fakeSession{}
	renderDailyBulletin(f, Term{UTF8: true}, game.DailyBulletin{}, "")
	if strings.Contains(f.out.String(), "—") {
		t.Error("expected no board-name prefix when title is empty")
	}
	if !strings.Contains(f.out.String(), "Daily Bulletin") {
		t.Error("expected the bare 'Daily Bulletin' header")
	}
}

// Once a day's snapshot exists (rollNews has run at least once), showing it
// means showing the FROZEN figures, exactly as BRE prints them — not the live
// totals. This is the case #002 in the ib bot-chat thread found broken: the
// screen used to override Totals with live values even here, leaving it
// disagreeing with Change (still the frozen delta) and with the written
// bulletin file (which never had the override).
func TestShowBulletinTodayVsYesterday(t *testing.T) {
	w := newWorld()
	w.BulletinToday = game.DailyBulletin{Totals: game.PlanetTotals{Population: 111}}
	w.NewsToday = game.News("today-line")
	w.BulletinYesterday = game.DailyBulletin{Totals: game.PlanetTotals{Population: 222}}
	w.NewsYesterday = game.News("yesterday-line")

	fToday := &fakeSession{keys: []rune(" ")}
	showBulletinToday(fToday, w)
	todayOut := fToday.out.String()
	if !strings.Contains(todayOut, "today-line") || strings.Contains(todayOut, "yesterday-line") {
		t.Errorf("showBulletinToday should show only today's news, got:\n%s", todayOut)
	}
	if !strings.Contains(todayOut, "111") {
		t.Error("showBulletinToday should render today's FROZEN snapshot, not live totals")
	}

	fYesterday := &fakeSession{keys: []rune(" ")}
	showBulletinYesterday(fYesterday, w)
	yesterdayOut := fYesterday.out.String()
	if !strings.Contains(yesterdayOut, "yesterday-line") || strings.Contains(yesterdayOut, "today-line") {
		t.Errorf("showBulletinYesterday should show only yesterday's news, got:\n%s", yesterdayOut)
	}
	if !strings.Contains(yesterdayOut, "222") {
		t.Error("showBulletinYesterday should render yesterday's totals")
	}
}

// Regression test for #109: a board whose maintenance has never run has no
// snapshot at all — BulletinToday.Totals is still its zero value, as
// game.NewWorldSeed leaves it — and would otherwise report an empty planet
// while the scoreboard beside it already shows living, populated realms.
// TodaysBulletin falls back to a live total in exactly this one case.
func TestShowBulletinTodayNotStaleOnFreshBoard(t *testing.T) {
	w := newWorld()
	// A brand-new board: no maintenance has ever rolled a snapshot, so
	// BulletinToday is still its zero value.
	w.BulletinToday = game.DailyBulletin{}
	// Give the planet one population the assertion can name outright. Asking
	// the engine for the figure and then asserting the engine printed it
	// passes whatever either side does, which is the shape this file's own
	// rule about scripted tests warns about.
	for _, e := range w.Empires {
		e.People = 0
	}
	w.Player().People = 4242

	f := &fakeSession{keys: []rune(" ")}
	showBulletinToday(f, w)
	out := f.out.String()

	if !strings.Contains(out, numfmt.GroupLong(4242, "")) {
		t.Errorf("expected Today's News to show the live population 4242, got:\n%s", out)
	}
}

// The screen (showBulletinToday) and the written bulletin file
// (writeNewsBulletin) must draw the SAME Daily Bulletin box once a real
// snapshot exists. Before this fix the screen overrode Totals with a live
// value while the file did not, so the two disagreed about the same day —
// both now go through World.TodaysBulletin, and this guards against a future
// display fix special-casing one call site again.
func TestShowBulletinAndWrittenFileAgreeOnce(t *testing.T) {
	w := newWorld()
	// A real, non-zero frozen snapshot, as rollNews leaves one after the
	// first real daily maintenance.
	w.BulletinToday = game.DailyBulletin{
		Totals: game.PlanetTotals{Population: 100, Regions: 200, NetWorth: 300},
		Change: game.PlanetTotals{Population: 1, Regions: 2, NetWorth: 3},
	}
	// Drift the live totals away from the frozen snapshot, the way a played
	// turn would — without this, a live-recompute bug in only one call site
	// would go unnoticed because live and frozen still happen to agree.
	w.Player().Land += 500

	bulletinBoxLines := func(out string) []string {
		var lines []string
		for _, l := range strings.Split(stripANSI(out), "\n") {
			if strings.Contains(l, "Total Population:") ||
				strings.Contains(l, "Total Regions:") ||
				strings.Contains(l, "Total Net Worth:") {
				lines = append(lines, l)
			}
		}
		return lines
	}

	screen := &fakeSession{keys: []rune(" ")}
	showBulletinToday(screen, w)
	screenBox := bulletinBoxLines(screen.out.String())

	file := &fakeSession{}
	writeNewsBulletin(file, w, true)
	fileBox := bulletinBoxLines(file.out.String())

	if len(screenBox) != 3 || len(fileBox) != 3 {
		t.Fatalf("expected 3 bulletin rows each, got screen=%d file=%d\nscreen:\n%s\nfile:\n%s",
			len(screenBox), len(fileBox), screen.out.String(), file.out.String())
	}
	for i := range screenBox {
		if screenBox[i] != fileBox[i] {
			t.Errorf("screen and file disagree on row %d:\nscreen: %q\nfile:   %q", i, screenBox[i], fileBox[i])
		}
	}
	// And both must show the FROZEN snapshot (200/+2), not the drifted live
	// total — otherwise the two could still "agree" by both recomputing live.
	for _, box := range [][]string{screenBox, fileBox} {
		if !strings.Contains(box[1], "200") || !strings.Contains(box[1], "+2") {
			t.Errorf("expected the frozen Regions snapshot (200, +2), got: %q", box[1])
		}
	}
}

func TestShowBulletinMastheadAndBox(t *testing.T) {
	w := newWorld()
	w.BulletinToday = game.DailyBulletin{Totals: game.PlanetTotals{Population: 111}}
	w.NewsToday = game.News("alpha-line", "beta-line")
	f := &fakeSession{keys: []rune(" ")}
	showBulletinToday(f, w)
	out := f.out.String()

	for _, want := range []string{
		"News File",      // masthead header line
		newsBannerName,   // centered masthead banner
		"Daily Bulletin", // box title
		"alpha-line", "beta-line",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected news screen to contain %q, got:\n%s", want, out)
		}
	}
	// Golden literals, not the constants: BRE draws the Daily Bulletin in the
	// SINGLE-line CP437 set at 66 columns and leads the masthead banner with `═`,
	// not `»`. Both were wrong until the 2026-08-16 capture audit, so these must
	// fail loudly if anyone "tidies" them back (docs/dev/bre-screens.md).
	if strings.ContainsAny(out, "╔║╚╗╝") {
		t.Errorf("Daily Bulletin must use the single-line box, not ╔ ║ ╚, got:\n%s", out)
	}
	if !strings.Contains(out, "┌") || !strings.Contains(out, "│") || !strings.Contains(out, "└") {
		t.Errorf("expected a single-line boxed Daily Bulletin (┌ │ └), got:\n%s", out)
	}
	if !strings.Contains(out, "└"+strings.Repeat("─", 64)+"┘") {
		t.Errorf("expected the bulletin box to close at 64 inner columns, got:\n%s", out)
	}
	wantBanner := "\x1b[91m──\x1b[91m═\x1b[97m" + newsBannerName + "\x1b[91m═\x1b[91m──"
	if !strings.Contains(out, wantBanner) {
		t.Errorf("expected the masthead banner %q, got:\n%s", wantBanner, out)
	}
	if strings.Contains(out, "»"+newsBannerName) || strings.Contains(out, newsBannerName+"«") {
		t.Errorf("masthead banner must not use guillemets, got:\n%s", out)
	}
	// Each news item is led by the red arrow and the items are blank-line
	// separated, so the arrow appears once per item.
	if n := strings.Count(out, newsItemArrow); n != 2 {
		t.Errorf("expected 2 news-item arrows (one per item), got %d:\n%s", n, out)
	}
}

// A day's news can be longer than the screen. Every item used to be printed
// before the single end-of-screen pause, so on a terminal without scrollback
// everything but the last page was lost. The feed now pages with the shared
// pager, starting the first page below the masthead and bulletin box.
func TestShowBulletinPagesALongFeed(t *testing.T) {
	w := newWorld()
	w.BulletinToday = game.DailyBulletin{Totals: game.PlanetTotals{Population: 100}}
	for i := 0; i < 40; i++ {
		w.NewsToday = append(w.NewsToday, game.NewsLine{Text: fmt.Sprintf("item-%02d", i)})
	}

	f := &fakeSession{keys: []rune(strings.Repeat(" ", 40))}
	showBulletinToday(f, w)
	plain := stripANSI(f.out.String())

	firstBreak := strings.Index(plain, "Enter to continue")
	if firstBreak < 0 {
		t.Fatalf("expected a long feed to page, got no pager prompt:\n%s", plain)
	}
	if strings.Contains(plain[:firstBreak], "item-39") {
		t.Error("the whole feed fit on the first page; nothing was paged")
	}
	if !strings.Contains(plain[firstBreak:], "item-39") {
		t.Errorf("expected items after the first page break, got:\n%s", plain)
	}
	// Paging must not lose any item.
	for i := 0; i < 40; i++ {
		if !strings.Contains(plain, fmt.Sprintf("item-%02d", i)) {
			t.Errorf("item-%02d missing from the paged feed:\n%s", i, plain)
		}
	}
}

// Golden literals from the live capture in cap/kd3-01.cap, not from named
// constants: these are the fidelity contract, so a retune must fail here and
// produce new evidence. The other-realm case is the one that matters — BRE
// paints every realm `1;33`, giving the reader's own no distinct color, and a
// test covering only the player's own realm passed for months while other
// realms rendered in an invisible bright-white.
func TestNewsItemHighlights(t *testing.T) {
	w := newWorld()
	self := w.Player().Name
	var other string
	for _, e := range w.Empires {
		if e.Name != self {
			other = e.Name
			break
		}
	}
	if other == "" {
		t.Fatal("need a second empire to prove own and other share a color")
	}
	w.NewsToday = game.News(
		self + " routed the " + game.PirateFactions[0] + " and took 1,375 regions from " +
			other + "; now Planetary Master!",
	)
	f := &fakeSession{keys: []rune(" ")}
	showBulletinToday(f, w)
	out := f.out.String()

	for what, want := range map[string]string{
		"own empire bright-yellow":   "\x1b[93m" + self,
		"other empire bright-yellow": "\x1b[93m" + other,
		"faction bright-red":         "\x1b[91m" + game.PirateFactions[0],
		"title bright-white":         "\x1b[97m" + "Planetary Master",
		"number bright-white":        "\x1b[97m" + "1,375",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("%s: expected %q in output:\n%s", what, want, out)
		}
	}
}

func TestShowBulletinEmptyNewsShowsNoBulletinsNote(t *testing.T) {
	w := newWorld()
	w.NewsToday = nil
	f := &fakeSession{keys: []rune(" ")}
	showBulletinToday(f, w)
	if !strings.Contains(f.out.String(), "No planetary bulletins.") {
		t.Error("expected the empty-state note when there is no news")
	}
}

// Auto-Feed on + a food shortfall brings the Food Market up automatically so the
// player can buy food before their people starve (the old bug: nothing did).
func TestFeedStageAutoFeedOpensMarketWhenShort(t *testing.T) {
	w := newWorld()
	w.Player().Prefs.AutoFeed = true
	p := w.Player()
	p.Food = 0
	p.People = 100000 // ensures FoodUpkeep > 0
	// leading key dismisses BRE's pause before the market; then quit market,
	// give the default (0), decline the reconsider
	f := &fakeSession{keys: []rune(" 0\rn")}
	if _, err := feedStage(f, w, BuildMenus().Food, true); err != nil {
		t.Fatalf("feedStage: %v", err)
	}
	out := f.out.String()
	if !strings.Contains(out, "need") {
		t.Errorf("expected a food-shortfall warning; got:\n%s", out)
	}
	if !strings.Contains(out, "Chopper") { // the Food Market title
		t.Errorf("Auto-Feed should open the Food Market; got:\n%s", out)
	}
}

// The people and the armed forces are two separate obligations, and BRE prompts
// for each one in turn. Feeding the people in full but the army not at all must
// still raise the disastrous-results reconsider.
func TestFeedStageAsksForPeopleAndForcesSeparately(t *testing.T) {
	w := newWorld()
	w.Player().Prefs.AutoFeed = true
	p := w.Player()
	p.People = 100000 // eats 7,500
	p.Turrets = 500000
	p.Food = 7500 // covers the people exactly, nothing for the army
	if got := p.PeopleFoodUpkeep(); got != 7500 {
		t.Fatalf("test setup: people should eat 7,500, got %d", got)
	}
	if got := w.ForcesFoodDue(p); got != 50 {
		t.Fatalf("test setup: 500,000 turrets should eat 50, got %d", got)
	}
	// dismiss the pause, quit market, take each prompt's default, decline the
	// reconsider
	f := &fakeSession{keys: []rune(" 0\r\rn")}
	if _, err := feedStage(f, w, BuildMenus().Food, true); err != nil {
		t.Fatalf("feedStage: %v", err)
	}
	out := f.out.String()
	if !strings.Contains(out, "people need ") {
		t.Errorf("expected the people's obligation; got:\n%s", out)
	}
	if !strings.Contains(out, "armed forces require ") {
		t.Errorf("expected the armed forces' obligation as its own prompt; got:\n%s", out)
	}
	if !strings.Contains(out, "disastrous") {
		t.Errorf("an unfed army must still raise the reconsider; got:\n%s", out)
	}
}

func TestFeedStageNoNoticeWhenFed(t *testing.T) {
	w := newWorld()
	w.Player().Prefs.AutoFeed = true
	w.Player().Food = 10_000_000 // far more than needed
	f := &fakeSession{}
	if _, err := feedStage(f, w, BuildMenus().Food, true); err != nil {
		t.Fatalf("feedStage: %v", err)
	}
	if f.out.Len() != 0 {
		t.Errorf("a fed realm should get no feed notice; got:\n%s", f.out.String())
	}
}

// Auto-Feed off is BRE's manual food flow, and it runs EVERY turn — the market
// opens and both obligations are asked even with food to spare. A capture with
// 1608 food against a 150 need shows exactly that (cap/121125-666H4H_Camembert
// _Public.cap), and run_player_turn only skips the routine when the realm is
// covered AND Auto-Feed is on.
func TestFeedStageAutoFeedOffOpensMarketEvenWhenFed(t *testing.T) {
	w := newWorld()
	w.Player().Prefs.AutoFeed = false
	p := w.Player()
	p.People = 100000
	p.Food = 10_000_000 // far more than needed
	f := &fakeSession{keys: []rune(" 0\r\r")}
	if _, err := feedStage(f, w, BuildMenus().Food, true); err != nil {
		t.Fatalf("feedStage: %v", err)
	}
	out := f.out.String()
	if !strings.Contains(out, "Chopper") { // the Food Market title
		t.Errorf("Auto-Feed off must open the market every turn; got:\n%s", out)
	}
	if !strings.Contains(out, "people need ") {
		t.Errorf("expected the people's obligation; got:\n%s", out)
	}
	if strings.Contains(out, "disastrous") {
		t.Errorf("a fed realm must not raise the reconsider; got:\n%s", out)
	}
}

// Short of food with Auto-Feed OFF still gets the full flow: BRE's auto-feed
// only covers what the realm can afford ("if possible" in its own help text).
func TestFeedStageAutoFeedOffOpensMarketWhenShort(t *testing.T) {
	w := newWorld()
	w.Player().Prefs.AutoFeed = false
	p := w.Player()
	p.Food = 0
	p.People = 100000
	f := &fakeSession{keys: []rune(" 0\rn")}
	if _, err := feedStage(f, w, BuildMenus().Food, true); err != nil {
		t.Fatalf("feedStage: %v", err)
	}
	out := f.out.String()
	if !strings.Contains(out, "Chopper") {
		t.Errorf("expected the Food Market; got:\n%s", out)
	}
	if !strings.Contains(out, "disastrous") {
		t.Errorf("an unfed realm must raise the reconsider; got:\n%s", out)
	}
}

// BRE pauses between the maintenance total and the Food Market, and prints its
// "units of Food consumed." summary ONLY when it fed the realm silently — the
// market path goes straight from the two obligations to the bank
// (cap/eots-ibbs-01.cap: 8 market turns, none carrying that line, against 130
// silent ones that all do). The assertions below check the flow reached the
// market, not merely that it produced output: a script that lost a key to the
// new pause would fail on the market title.
func TestFeedStagePausesBeforeTheMarket(t *testing.T) {
	w := newWorld()
	w.Player().Prefs.AutoFeed = false
	p := w.Player()
	p.People = 100000
	p.Food = 10_000_000
	f := &fakeSession{keys: []rune(" 0\r\r")}
	silent, err := feedStage(f, w, BuildMenus().Food, true)
	if err != nil {
		t.Fatalf("feedStage: %v", err)
	}
	if silent {
		t.Error("the market ran, so feedStage must not report a silent feed")
	}
	out := f.out.String()
	if !strings.Contains(out, "Paused") {
		t.Errorf("expected the pause before the market; got:\n%s", out)
	}
	if !strings.Contains(out, "Chopper") {
		t.Errorf("the flow never reached the Food Market; got:\n%s", out)
	}
	if i, j := strings.Index(out, "Paused"), strings.Index(out, "Chopper"); i > j {
		t.Error("the pause must come before the market, not after it")
	}
}

// The pause has to survive the WHOLE turn path, not just a direct feedStage
// call: paymentStage is what reports the auto-pay summary, and a wrong return
// value there is invisible to a test that passes the flag in by hand. That is
// exactly what shipped in 91e0a42f — the unit tests below were green while a
// real turn showed "242,483 Gold paid." followed straight by the market.
func TestRunTurnPausesBetweenTheAutoPaySummaryAndTheMarket(t *testing.T) {
	w := newWorld()
	p := w.Player()
	p.Prefs.AutoPayMaint = true
	p.Prefs.AutoFeed = false // Auto-Feed off opens the market every turn
	p.People = 100000
	p.Food = 10_000_000
	f := &fakeSession{keys: []rune("      000n")}
	runTurn(f, w)
	out := stripANSI(f.out.String())
	gold := strings.Index(out, "Gold paid.")
	market := strings.Index(out, "Chopper")
	if gold < 0 || market < 0 {
		t.Fatalf("the turn never reached the auto-pay summary and the market:\n%s", out)
	}
	if !strings.Contains(out[gold:market], "Paused") {
		t.Errorf("no pause between the summary and the market; between them:\n%q", out[gold:market])
	}
}

// Maintenance paid by hand gets NO pause before the market: BRE goes straight
// from the last payment prompt to it (cap/kd3-01.cap, the Queen Royale prompt
// followed immediately by "We have N units of food available today."). The
// pause belongs to the auto-pay summary, not to the food stage.
func TestFeedStageDoesNotPauseAfterManualMaintenance(t *testing.T) {
	w := newWorld()
	w.Player().Prefs.AutoFeed = false
	p := w.Player()
	p.People = 100000
	p.Food = 10_000_000
	f := &fakeSession{keys: []rune("0\r\r")}
	if _, err := feedStage(f, w, BuildMenus().Food, false); err != nil {
		t.Fatalf("feedStage: %v", err)
	}
	out := f.out.String()
	if !strings.Contains(out, "Chopper") {
		t.Fatalf("the flow never reached the Food Market; got:\n%s", out)
	}
	if strings.Contains(out, "Paused") {
		t.Errorf("hand-paid maintenance must not pause before the market; got:\n%s", out)
	}
}

func TestFeedStageReportsASilentFeed(t *testing.T) {
	w := newWorld()
	w.Player().Prefs.AutoFeed = true
	w.Player().Food = 10_000_000
	f := &fakeSession{}
	silent, err := feedStage(f, w, BuildMenus().Food, true)
	if err != nil {
		t.Fatalf("feedStage: %v", err)
	}
	if !silent {
		t.Error("a covered realm with Auto-Feed on is fed silently")
	}
	if strings.Contains(f.out.String(), "Paused") {
		t.Error("the silent path must not pause before a market it never opens")
	}
}

// The board name belongs in the bulletin title only in a league, where several
// planets file into one feed. A stand-alone board would otherwise read
// "local — Daily Bulletin" (#68).
func TestBulletinNamesTheBoardOnlyInALeague(t *testing.T) {
	show := func(ibbs bool) string {
		f := &fakeSession{keys: []rune(" ")}
		w := newWorld()
		w.Config.IBBS = ibbs
		w.Config.BoardID = "wildside"
		showBulletin(f, w, false)
		return f.out.String()
	}
	if out := show(false); strings.Contains(out, "wildside") {
		t.Errorf("stand-alone board should not name itself in the bulletin:\n%s", out)
	}
	if out := show(true); !strings.Contains(out, "wildside") {
		t.Errorf("league board should name itself in the bulletin:\n%s", out)
	}
}

// TestRunTurnSurfacesOffersDealsAndMail guards the WIRING of the three
// turn-start stops — treaty offers, trade-deal barters, and the mail reader —
// into runTurn. Each is well tested in isolation; without this test, deleting
// any of the three calls in runTurn passes the whole suite while the player
// never sees offers or mail again.
func TestRunTurnSurfacesOffersDealsAndMail(t *testing.T) {
	w := newWorld()
	w.Player().Prefs.AutoPayMaint = true
	rival := recipients(w)[0]
	w.World.ProposeTreaty(rival, w.Player(), "Free Trade Agreement")
	w.Player().TradeDeals = []game.TradeDeal{{From: rival.Name}}
	w.Player().Mail = []game.Message{{From: "Postmaster", To: "A", When: "07/24/2026  09:00:00", Body: "hi"}}
	w.Player().Events = []game.Event{{Text: "A dragon attacked your regions."}}

	// One key per stop — recap pause, decline the offer, decline the deal,
	// quit the mail reader — then filler for however much of the turn runs
	// before the script ends (the session ending mid-turn is fine: the three
	// stops have already rendered by then).
	f := &fakeSession{keys: []rune(" nnq   0000nn")}
	runTurn(f, w)
	out := f.out.String()

	for _, marker := range []string{
		"proposes a",              // reviewTreatyOffers
		"offers you a trade deal", // reviewTradeDeals
		"Postmaster",              // readTurnMail's message box
	} {
		if !strings.Contains(out, marker) {
			t.Errorf("runTurn should surface %q, got:\n%s", marker, out)
		}
	}
}

// The Queen's tax refund is paid once per game day, at the head of the first
// turn of the session, and never twice — playing a second turn must not draw it
// again (#93). The realm here is out of protection, so the figure is the plain
// 2% of the purse rather than the newcomer's capped share.
func TestQueenRefundPaidOncePerDay(t *testing.T) {
	perTurn := "   0000n" // income/status pauses, quit Spending/Attack/Covert/Trading, decline message
	keys := perTurn + "y" + perTurn + "n"
	f := &fakeSession{keys: []rune(keys)}
	w := newWorld()
	w.Player().Prefs.AutoPayMaint = true
	w.Player().Prefs.VisitCovert, w.Player().Prefs.VisitTrading, w.Player().Prefs.VisitMessage = true, true, true
	w.Player().Agents = 1
	w.Player().Protection = 0
	w.RefundPool = 500_000

	runTurn(f, w)
	out := f.out.String()

	if n := strings.Count(out, "refunds you"); n != 1 {
		t.Fatalf("expected the refund exactly once across two turns, got %d\n%s", n, out)
	}
	if !strings.Contains(out, "10,000") {
		t.Errorf("expected 2%% of a 500,000 purse (10,000) in:\n%s", out)
	}
	// The purse lost the 10,000 it paid, then took back the crown tax these two
	// turns handed over — so it lands between the two figures, not on either.
	if w.RefundPool < 490_000 || w.RefundPool >= 500_000 {
		t.Errorf("purse = %d, want 490,000 plus the tax paid since", w.RefundPool)
	}
	if !w.Player().RefundTaken {
		t.Error("the realm should be marked as having drawn today's refund")
	}
}

// Running out of turns DURING play tells the player so. The loop used to fold
// the check into the continue prompt's condition — `turnsLeft <= 0 || !AskYesNo`
// — so the last turn ended by short-circuiting past both the prompt and any
// message, dropping the player on the opening menu with no word about why.
// Asserts it reached the end of a real turn as well as the message, so a key
// script that runs dry early cannot pass this vacuously.
func TestRunTurnSaysWhenTheLastTurnIsSpent(t *testing.T) {
	f := &fakeSession{keys: []rune(strings.Repeat("\r0n ", 400)), boot: true}
	w := newWorld()
	w.Player().TurnsLeft = 1

	func() {
		defer func() { recover() }() // an exhausted script ends the session by panic
		runTurn(f, w)
	}()

	out := f.out.String()
	stats := strings.LastIndex(out, "End of Turn Statistics")
	if stats < 0 {
		t.Fatalf("never reached the end of a turn, so the message could not be due:\n%s", out)
	}
	sorry := assertOutOfTurnsEnding(t, out)
	// The turn's statistics would scroll off under the scores without a key read.
	if !strings.Contains(out[stats:sorry], "Paused") {
		t.Errorf("the last turn's statistics should be held on screen before the message:\n%s", out[stats:])
	}
}

// Six unit types used to print six near-identical sentences. They are a list
// under one heading now, and a count of one takes the singular name.
func TestManufacturedUnitsAreListedOnce(t *testing.T) {
	f := &fakeSession{keys: []rune(" ")}
	w := newWorld()
	p := w.Player()
	p.Regions.Industrial = 200
	w.World.Manufacture(p)
	if p.MadeCarriers != 0 {
		p.MadeCarriers = 1 // pin the singular case rather than hoping the split lands on it
	}

	incomeReport(f, w)
	out := stripANSI(f.out.String())
	built := 0
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "Industrial Zones built") {
			built++
		}
		if strings.Contains(line, "[0 ") {
			t.Errorf("a unit type that built none should be left out: %q", line)
		}
		if n := len([]rune(line)); n > 80 {
			t.Errorf("line runs to %d columns: %q", n, line)
		}
	}
	if built != 1 {
		t.Errorf("manufacturing opened %d lines, want 1:\n%s", built, out)
	}
	if !strings.Contains(out, "[1 Carrier]") {
		t.Errorf("a count of one should take the singular name:\n%s", out)
	}
	if strings.Contains(out, "[1 Carriers]") {
		t.Errorf("plural on a count of one:\n%s", out)
	}
	// The cells wrap under the label rather than running off the screen, which a
	// realm with big figures in every unit type is what proves.
	f2 := &fakeSession{keys: []rune(" ")}
	w2 := newWorld()
	p2 := w2.Player()
	p2.Regions.Industrial = 400_000
	w2.World.Manufacture(p2)
	incomeReport(f2, w2)
	for _, line := range strings.Split(stripANSI(f2.out.String()), "\n") {
		if n := len([]rune(line)); n > 80 {
			t.Errorf("a big producer runs to %d columns: %q", n, line)
		}
	}
}

// The lottery offer reaches the screen with the day's first turn, right after
// the Queen's refund, and settles there: the price leaves gold in hand, the
// letters typed are the ticket, and the day's offer is spent whatever the
// answer. Scripted with six letters of its own so a flow change upstream that
// swallowed a key shows up as a missing draw rather than a quiet pass.
func TestLotteryOfferComesWithTheDaysFirstTurn(t *testing.T) {
	w := newWorld()
	w.World.Config.Lottery = true
	w.Player().Prefs.AutoPayMaint = true
	w.Player().Prefs.VisitCovert, w.Player().Prefs.VisitTrading, w.Player().Prefs.VisitMessage = false, false, false
	p := w.Player()
	p.Protection = 0
	p.Gold = 50_000
	p.Bank = 0
	w.RefundPool = 0 // the refund would otherwise print between the two prompts

	// Accept the ticket, type ABCDEF, then dismiss the turn's screens and quit.
	f := &fakeSession{keys: []rune("yABCDEF   0000n0")}
	runTurn(f, w)
	out := f.out.String()

	if !strings.Contains(out, "Drawn:") {
		t.Fatalf("the draw never reached the screen:\n%s", out)
	}
	if !strings.Contains(stripANSI(out), "letters: ABCDEF") {
		t.Errorf("the typed ticket was not echoed:\n%s", out)
	}
	if !p.LotteryTaken {
		t.Error("the day's offer should be spent once it has been made")
	}
	// 50,000 less the 5,000 ticket, plus whatever the turn earned — the ticket
	// price is the only thing that can have taken gold before the income report.
	if p.Gold >= 50_000 && p.Bank == 0 {
		t.Errorf("gold = %d: the ticket price was never charged", p.Gold)
	}
}

// A realm that cannot cover the price is not offered a ticket at all, and gets
// no second offer later the same day.
func TestNoLotteryOfferWithoutThePrice(t *testing.T) {
	w := newWorld()
	w.World.Config.Lottery = true
	w.Player().Prefs.AutoPayMaint = true
	w.Player().Prefs.VisitCovert, w.Player().Prefs.VisitTrading, w.Player().Prefs.VisitMessage = false, false, false
	p := w.Player()
	p.Protection = 0
	p.Gold = game.LotteryTicketPrice - 1
	w.RefundPool = 0

	f := &fakeSession{keys: []rune("   0000n0")}
	runTurn(f, w)
	out := f.out.String()

	if strings.Contains(out, "Drawn:") {
		t.Errorf("a realm with %d gold was sold a ticket:\n%s", game.LotteryTicketPrice-1, out)
	}
	if !p.LotteryTaken {
		t.Error("the day's offer is spent even when it could not be made")
	}
}

// The BBS Coordinator notice opens an inter-BBS turn, before the recap, and
// says one of three things: that you hold the office, who your vote is for, or
// that you have not voted. Each case asserts the line reached the screen and
// that the turn went on past it.
func TestCoordinatorNoticeOpensAnInterBBSTurn(t *testing.T) {
	perTurn := "   0000n0" // the turn's pauses, then quit each stage and the menu

	t.Run("holds the office", func(t *testing.T) {
		w := leagueCtx(t)
		w.Player().Prefs.AutoPayMaint = true
		w.Player().Prefs.VisitCovert, w.Player().Prefs.VisitTrading, w.Player().Prefs.VisitMessage = false, false, false
		f := &fakeSession{keys: []rune(perTurn)}
		runTurn(f, w)
		out := stripANSI(f.out.String())
		if !strings.Contains(out, "You hold the office of BBS Coordinator.") {
			t.Errorf("the office notice never reached the screen:\n%s", out)
		}
		if w.Player().TurnsLeft != w.Config.TurnsPerDay-1 {
			t.Errorf("the turn did not run past the notice: %d turns left", w.Player().TurnsLeft)
		}
	})

	t.Run("voted for someone else", func(t *testing.T) {
		w := leagueCtx(t)
		w.Player().Prefs.AutoPayMaint = true
		w.Player().Prefs.VisitCovert, w.Player().Prefs.VisitTrading, w.Player().Prefs.VisitMessage = false, false, false
		// An AI baron holds no BBS handle, so the vote needs a second human.
		other := w.AddHuman("rival", "Rivalia")
		w.VoteCoordinator(w.Player(), other.Owner)
		if w.Player().CoordinatorVote != other.Owner {
			t.Fatalf("the vote did not register: %q", w.Player().CoordinatorVote)
		}
		w.Player().Protection = 0 // a fresh realm starts protected; this case is the voter who can act
		f := &fakeSession{keys: []rune(perTurn)}
		runTurn(f, w)
		out := stripANSI(f.out.String())
		if !strings.Contains(out, "Your vote for BBS Coordinator is "+other.Name+".") {
			t.Errorf("the vote notice never reached the screen:\n%s", out)
		}
		if !strings.Contains(out, "System menu") {
			t.Errorf("an unprotected voter should be told where to change it:\n%s", out)
		}
	})

	t.Run("a protected realm is told why it cannot vote", func(t *testing.T) {
		w := leagueCtx(t)
		w.Player().Prefs.AutoPayMaint = true
		w.Player().Prefs.VisitCovert, w.Player().Prefs.VisitTrading, w.Player().Prefs.VisitMessage = false, false, false
		other := w.AddHuman("rival", "Rivalia")
		w.VoteCoordinator(w.Player(), other.Owner)
		w.Player().Protection = 5
		f := &fakeSession{keys: []rune(perTurn)}
		runTurn(f, w)
		out := stripANSI(f.out.String())
		if !strings.Contains(out, "Your vote for BBS Coordinator is Rivalia.") {
			t.Fatalf("the vote notice never reached the screen:\n%s", out)
		}
		// The System menu hides the Coordinator Vote item while protection lasts,
		// so sending a protected realm there (as the original does) is a dead end.
		if !strings.Contains(out, "until your new-realm protection ends, 5 turns from now") {
			t.Errorf("a protected realm is not told why the vote is closed to it:\n%s", out)
		}
		if strings.Contains(out, "You can change it from the System menu") {
			t.Errorf("a protected realm was still sent to a menu with no vote item:\n%s", out)
		}
	})

	t.Run("has not voted", func(t *testing.T) {
		w := leagueCtx(t)
		w.Player().Prefs.AutoPayMaint = true
		w.Player().Prefs.VisitCovert, w.Player().Prefs.VisitTrading, w.Player().Prefs.VisitMessage = false, false, false
		for _, e := range w.Empires {
			e.CoordinatorVote = ""
		}
		f := &fakeSession{keys: []rune(perTurn)}
		runTurn(f, w)
		out := stripANSI(f.out.String())
		// As the original does: the vote line always names somebody, and "no one"
		// is who it names when nobody has been chosen.
		if !strings.Contains(out, "Your vote for BBS Coordinator is no one.") {
			t.Errorf("the no-vote notice never reached the screen:\n%s", out)
		}
	})
}

// Outside a league there is no Coordinator and no notice.
func TestNoCoordinatorNoticeOffLeague(t *testing.T) {
	w := newWorld()
	w.Player().Prefs.AutoPayMaint = true
	w.Player().Prefs.VisitCovert, w.Player().Prefs.VisitTrading, w.Player().Prefs.VisitMessage = false, false, false
	f := &fakeSession{keys: []rune("   0000n0")}
	runTurn(f, w)
	if out := stripANSI(f.out.String()); strings.Contains(out, "BBS Coordinator") {
		t.Errorf("a standalone board should say nothing about a Coordinator:\n%s", out)
	}
}

// A player who has used every turn still gets their recap and their mailbox on
// entering, and is not asked about pending offers. BRE gates process_trade_offer
// and process_diplomatic_proposal on turns remaining (BRE.EXE 0x3842) but runs
// write_data_report and read_local_messages either way (0x385F), reaching
// "Sorry, you have used all of your turns today." only after them (0x3F8D).
func TestOutOfTurnsStillShowsRecapAndMail(t *testing.T) {
	w := newWorld()
	p := w.Player()
	p.TurnsLeft = 0
	rival := recipients(w)[0]
	p.TradeDeals = []game.TradeDeal{{From: rival.Name}}
	p.Mail = []game.Message{{From: "Postmaster", To: "A", When: "07/24/2026  09:00:00", Body: "hi"}}
	p.Events = []game.Event{{Text: "A dragon attacked your regions."}}

	// Recap pause, quit the mail reader, then the score-table pause.
	f := &fakeSession{keys: []rune(" q ")}
	runTurn(f, w)
	out := f.out.String()

	for _, marker := range []string{"dragon", "Postmaster"} {
		if !strings.Contains(out, marker) {
			t.Errorf("out of turns should still show %q, got:\n%s", marker, out)
		}
	}
	assertOutOfTurnsEnding(t, out)
	if strings.Contains(out, "offers you a trade deal") {
		t.Errorf("out of turns should not put the offer prompt, got:\n%s", out)
	}
	if len(w.Player().TradeDeals) != 1 {
		t.Errorf("the deal should stay pending for a turn they can play, got %d", len(w.Player().TradeDeals))
	}
}

// A day's worth of recap entries waits for a key rather than scrolling off an
// 80x24 screen (there is no scrollback on a terminal reading a door).
func TestTurnRecapPausesBeforeItRunsOffTheScreen(t *testing.T) {
	w := newWorld()
	p := w.Player()
	for i := range 12 {
		p.Events = append(p.Events, game.Event{Text: fmt.Sprintf("Raiders took %d gold.", (i+1)*11)})
	}

	f := &fakeSession{keys: []rune("   ")}
	showTurnEvents(f, w)

	out := stripANSI(f.out.String())
	if got := strings.Count(out, "Paused"); got < 2 {
		t.Errorf("12 entries should pause mid-recap as well as at the end, got %d pause(s):\n%s", got, out)
	}
	if !strings.Contains(out, "Raiders took 132 gold.") {
		t.Error("the last entry should still be drawn after the pause")
	}
}

// Entries repeating the same text are counted, not listed one by one — a day of
// covert operations resolving together otherwise fills the screen with the same
// sentence.
func TestTurnRecapCountsRepeatedEntries(t *testing.T) {
	w := newWorld()
	p := w.Player()
	p.Events = []game.Event{
		{Text: "Redmark holds no treaty for you to unravel."},
		{Text: "Redmark holds no treaty for you to unravel."},
		{Text: "Your agent didn't make it home."},
		{Text: "Redmark holds no treaty for you to unravel."},
		{Text: "Your agent didn't make it home."},
	}

	f := &fakeSession{keys: []rune(" ")}
	showTurnEvents(f, w)

	out := stripANSI(f.out.String())
	if got := strings.Count(out, "holds no treaty"); got != 1 {
		t.Errorf("the repeated line should be drawn once, got %d:\n%s", got, out)
	}
	if !strings.Contains(out, "(3 times)") || !strings.Contains(out, "(2 times)") {
		t.Errorf("both repeats should carry their count:\n%s", out)
	}
	if strings.Contains(out, "(1 times)") {
		t.Error("a one-off entry should carry no count")
	}
}

// The civil-war line is banded by severity and names no cause. Both halves are
// the regression: IB reported every civil war as a famine, and unpaid land
// upkeep — the easier of the two triggers — fires one on a realm with a full
// granary. Ceilings are golden literals off the binary (BRE.OVR 0xC899 and the
// four pairs after it), not a rebuild from CivilWarReportBands.
func TestCivilWarLineIsBandedAndBlamesNothing(t *testing.T) {
	f := &fakeSession{keys: []rune(" ")}
	seen := map[string]bool{}
	for _, sev := range []int{1, 10, 11, 25, 26, 40, 41, 60, 61, 100} {
		line := civilWarLine(f, sev)
		seen[line] = true
		if strings.Contains(strings.ToLower(line), "famine") ||
			strings.Contains(strings.ToLower(line), "hunger") {
			t.Errorf("severity %d names a cause: %q", sev, line)
		}
		if !strings.Contains(line, "%d%%") {
			t.Errorf("severity %d drops the percentage: %q", sev, line)
		}
	}
	if len(seen) != 5 {
		t.Errorf("want 5 distinct band messages, got %d", len(seen))
	}
	for _, edge := range [][2]int{{10, 11}, {25, 26}, {40, 41}, {60, 61}} {
		if civilWarLine(f, edge[0]) == civilWarLine(f, edge[1]) {
			t.Errorf("severities %d and %d should fall in different bands", edge[0], edge[1])
		}
	}
}

// Feeding the realm takes the food THERE, at the prompt, as the original does
// (allocate_food, BRE.OVR 0x38104) — not at rollover. The difference is the
// whole of a real turn: a baron fed his people in full, sold what the granary
// still showed, bought land with the proceeds, and starved at rollover for food
// he had already handed over — reported to him as a famine.
//
// Driven through feedStage rather than through World.FeedGiven, because the
// wiring is the fix: deleting the commit from the stage left the whole suite
// green when this was written the other way round.
func TestFoodIsTakenAtThePromptNotAtRollover(t *testing.T) {
	w := newWorld()
	p := w.Player()
	p.Prefs.AutoFeed = false // the prompted path; the silent one is the test below
	p.People = 100000        // eats 7,500
	need := p.PeopleFoodUpkeep() + w.ForcesFoodDue(p)
	p.Food = need * 4

	// dismiss the pause, quit the market, take each prompt's default in full
	f := &fakeSession{keys: []rune(" 0\r\r")}
	if _, err := feedStage(f, w, BuildMenus().Food, true); err != nil {
		t.Fatalf("feedStage: %v", err)
	}
	if !strings.Contains(f.out.String(), "people need ") {
		t.Fatalf("the script never reached the people's prompt:\n%s", f.out.String())
	}
	if got, want := p.Food, need*3; got != want {
		t.Fatalf("the granary should be down by the two helpings at the prompt: want %d, got %d", want, got)
	}
	if p.CivilWarSeverity != 0 || p.PendingSupportPenalty != 0 || p.PendingMoralePenalty != 0 {
		t.Fatalf("a realm fed in full owes no penalty: %+v", *p)
	}

	// Everything left is now genuinely surplus: sell the lot, and the rollover
	// must not feed anyone a second time.
	p.Food = 0
	w.World.PlayTurn(p, w.Today)
	if p.CivilWarSeverity != 0 || p.LastCivilWar != 0 {
		t.Errorf("selling the surplus after feeding must not cause a famine (severity %d, reported %d)",
			p.CivilWarSeverity, p.LastCivilWar)
	}
	if p.Support < 100 {
		t.Errorf("popular support should be untouched, got %d", p.Support)
	}
}

// The silent Auto-Feed path takes the food at the same point, for the same
// reason — it is the path most barons are on, and it commits without a prompt
// to assert on, so only the granary says whether it ran.
func TestAutoFeedTakesTheFoodWithoutPrompting(t *testing.T) {
	w := newWorld()
	p := w.Player()
	p.Prefs.AutoFeed = true
	p.People = 100000
	need := p.PeopleFoodUpkeep() + w.ForcesFoodDue(p)
	p.Food = need * 2

	f := &fakeSession{keys: []rune(" ")}
	silent, err := feedStage(f, w, BuildMenus().Food, true)
	if err != nil {
		t.Fatalf("feedStage: %v", err)
	}
	if !silent {
		t.Fatalf("a realm with food to spare and Auto-Feed on takes the silent path, got:\n%s", f.out.String())
	}
	if got, want := p.Food, need; got != want {
		t.Errorf("Auto-Feed should draw the food at the stage: want %d, got %d", want, got)
	}
}

// The other half of the same rule: a turn that never reached the food stage is
// still fed at rollover, so the AI and an abandoned turn are charged as before.
func TestAnUnfedTurnIsStillFedAtRollover(t *testing.T) {
	w := newWorld()
	p := w.Player()
	p.Food = 0
	p.TurnProgress.Fed = false
	w.World.PlayTurn(p, w.Today)
	if p.LastCivilWar == 0 {
		t.Error("an empty granary at rollover should still starve a realm that never fed")
	}
}

// A news line's clock time is divided from the report by a rule, not by
// whitespace: with two spaces the zone abbreviation read as the sentence's first
// word ("08:56:57 UTC Salt Covenant retains..."). The rule is a plain glyph in
// the text so the wrap counts one column for it, and bright red on the screen —
// 31 is 2.71:1 on black, under the 3:1 floor for a graphical object.
func TestNewsStampIsDividedFromTheReport(t *testing.T) {
	f := &fakeSession{keys: []rune(" ")}
	w := newWorld()
	n := game.NewsLine{At: "09/17/2026  08:56:57 UTC", Text: "Salt Covenant retains the title."}
	if got, want := newsStamped(f, n), "08:56:57 UTC │ Salt Covenant retains the title."; got != want {
		t.Errorf("newsStamped = %q, want %q", got, want)
	}
	drawn := hiNewsItem(newsStamped(f, n), newsHighlightTerms(w))
	if !strings.Contains(drawn, ansi.FgBrightRed+newsStampRule) {
		t.Errorf("the rule should be drawn in bright red, got %q", drawn)
	}
	// An unstamped line — a world saved before news carried a time — shows the
	// report alone rather than a bare rule with nothing in front of it.
	if got := newsStamped(f, game.NewsLine{Text: "No time on this one."}); got != "No time on this one." {
		t.Errorf("an unstamped line should carry no rule, got %q", got)
	}
}

// All four column headers translate, and the key column widens to whichever of
// "Key" and "(X)" is wider so the rows stay under their header. "Key" was a bare
// English literal beside three translated headers until 2026-09-17; translating
// it without widening would have slid every row off its column.
func TestKeyColumnHeaderTranslatesAndStaysAligned(t *testing.T) {
	for _, lang := range []string{"", "pt"} {
		f := &fakeSession{keys: []rune("0")}
		w := newWorld()
		w.Player().Agents = 5
		w.Player().Language = lang
		if err := Run(f, w, BuildMenus().Covert); err != nil {
			t.Fatalf("[%s] Run: %v", lang, err)
		}
		var head, row string
		for _, l := range strings.Split(stripANSI(f.out.String()), "\n") {
			if head == "" && strings.Contains(l, i18n.T(lang, "Price")) && strings.Contains(l, i18n.T(lang, "Item")) {
				head = l
			} else if head != "" && row == "" && strings.Contains(l, "(1)") {
				row = l
			}
		}
		if head == "" || row == "" {
			t.Fatalf("[%s] never reached the Covert menu's columns:\n%s", lang, stripANSI(f.out.String()))
		}
		key := i18n.T(lang, "Key")
		if lang != "" && key == "Key" {
			t.Fatalf("[%s] this test needs a language that translates \"Key\"", lang)
		}
		if !strings.HasPrefix(head, "  "+key+" ") {
			t.Errorf("[%s] header should open with the translated Key: %q", lang, head)
		}
		// Both columns have to start in the same place, whatever the word's length.
		labelStart := func(s string, after int) int {
			for i := after; i < len(s); i++ {
				if s[i] != ' ' {
					return i
				}
			}
			return -1
		}
		if h, r := strings.Index(head, i18n.T(lang, "Item")), labelStart(row, strings.Index(row, "(1)")+3); h != r {
			t.Errorf("[%s] label column starts at %d in the header and %d in the row:\n  %q\n  %q", lang, h, r, head, row)
		}
	}
}

// No menu may run past the 80th column in any language the game ships. A door
// terminal breaks an over-long line mid-word, and a translation is longer than
// the English it came from — German "Geschütztürme" against "Turrets" — so this
// is checked per language rather than on the English alone. It also covers the
// key column, which widens to fit a translated "Key" and so pushes every priced
// row out by the difference.
func TestPricedMenusFitEightyColumnsInEveryLanguage(t *testing.T) {
	menus := BuildMenus()
	for _, lang := range append([]string{""}, i18n.Codes()...) {
		for _, m := range []struct {
			name string
			menu *Menu
		}{{"Covert", menus.Covert}, {"Spending", menus.Spending}, {"Food", menus.Food}} {
			f := &fakeSession{keys: []rune("0")}
			w := newWorld()
			w.Player().Agents = 5
			w.Player().Language = lang
			if err := Run(f, w, m.menu); err != nil {
				t.Fatalf("[%s %s] Run: %v", lang, m.name, err)
			}
			for _, l := range strings.Split(stripANSI(f.out.String()), "\n") {
				if n := len([]rune(strings.TrimRight(l, " "))); n > 80 {
					t.Errorf("[%s %s] line runs to %d columns: %q", lang, m.name, n, l)
				}
			}
		}
	}
}

// A random event is the turn's own report, printed as the LAST line of the End
// of Turn Statistics block, where the original prints it — three instances
// across cap/kd3-01.cap and cap/eots-ibbs-01.cap all sit there, after the
// food-spoilage line and before the closing rule ("54 troopers are killed in a
// riot at a local tavern.", "91 troopers are recruited in a local tavern.").
// IB filed it as an asynchronous event until 2026-09-18, which told the baron
// "While you were at the menus" about something he had done himself.
func TestRandomEventClosesTheEndOfTurnBlock(t *testing.T) {
	f := &fakeSession{keys: []rune(" ")}
	w := newWorld()
	p := w.Player()
	p.LastSpoiled = 9594
	p.LastRandomEvent = &game.Msg{T: "A salvage crew hands over 989 flyable jets."}
	endOfTurnStats(f, w)

	lines := strings.Split(strings.TrimRight(stripANSI(f.out.String()), "\n"), "\n")
	var spoiled, event, closing int
	for i, l := range lines {
		switch {
		case strings.Contains(l, "food spoiled"):
			spoiled = i
		case strings.Contains(l, "salvage crew"):
			event = i
		case strings.Contains(l, "═"):
			closing = i // the last rule wins
		}
	}
	if event == 0 {
		t.Fatalf("the event never printed:\n%s", stripANSI(f.out.String()))
	}
	if !(spoiled < event && event < closing) {
		t.Errorf("want spoilage < event < closing rule, got %d < %d < %d:\n%s",
			spoiled, event, closing, stripANSI(f.out.String()))
	}
	if event != closing-1 {
		t.Errorf("the event should be the last line before the rule, got line %d of %d", event, closing)
	}
}

// hookedSession runs at once its script reaches key index at: the moment, mid
// sitting, that another node changes the world.
type hookedSession struct {
	*fakeSession
	at   int
	hook func()
}

func (h *hookedSession) ReadKey() (rune, error) {
	if h.hook != nil && h.pos == h.at {
		h.hook()
		h.hook = nil
	}
	return h.fakeSession.ReadKey()
}

// A treaty offer and a trade deal sent by a realm on another node while the
// player is mid-sitting are put to them at the head of their next turn, not
// left until they choose Play Game again. BRE asks only on Play Game; it is
// single-node, so nothing can arrive in between.
func TestOffersSentMidSittingArePutAtTheNextTurn(t *testing.T) {
	perTurn := "  00000n" // two pauses, quit Covert/Bank/Spending/Attack/Trading, decline message
	// Turn one, play on, decline the deal, accept the treaty (BRE asks in that
	// order), turn two, stop.
	keys := perTurn + "y" + "n" + "y" + perTurn + "n"
	w := newWorld()
	p := w.Player()
	p.Prefs.AutoPayMaint = true
	p.Prefs.VisitCovert, p.Prefs.VisitTrading, p.Prefs.VisitMessage = true, true, true
	p.Agents = 1
	rival := recipients(w)[0]
	f := &hookedSession{fakeSession: &fakeSession{keys: []rune(keys)}, at: len(perTurn), hook: func() {
		w.World.ProposeTreaty(rival, p, "Free Trade Agreement")
		p.TradeDeals = append(p.TradeDeals, game.TradeDeal{From: rival.Name})
	}}

	runTurn(f, w)
	out := f.out.String()

	if n := strings.Count(out, "proposes a"); n != 1 {
		t.Errorf("the treaty offer was put %d times, want once:\n%s", n, out)
	}
	if n := strings.Count(out, "offers you a trade deal"); n != 1 {
		t.Errorf("the trade deal was put %d times, want once:\n%s", n, out)
	}
	if !w.World.HasTreaty(rival, p, "Free Trade Agreement") {
		t.Error("accepting the offer at the turn's head formed no treaty")
	}
	if len(p.TradeDeals) != 0 {
		t.Errorf("the declined deal is still pending: %+v", p.TradeDeals)
	}
}

// A region type a mod gives food or gold gets its own line in the income
// report, read from the type's row; the base game's lines come out as before.
func TestIncomeReportListsAModdedRegionsYield(t *testing.T) {
	f := &fakeSession{keys: []rune(" ")}
	w := newWorld()
	r := game.BaseRules()
	desert := r.Regions[game.Desert]
	desert.FoodBase = 100
	r.Regions[game.Desert] = desert
	urban := r.Regions[game.Urban]
	urban.GoldBase = 1000
	r.Regions[game.Urban] = urban
	w.World.Rules = r
	p := w.Player()
	p.Regions = game.RegionMix{Desert: 10, Urban: 10, Agricultural: 10}
	p.Land = p.Regions.Total()
	incomeReport(f, w)
	out := f.out.String()
	for _, want := range []string{
		"Food units were produced by Desert regions.",
		"gold was earned from Urban regions.",
		"Food units were grown.",
		"gold was earned by Solar Power Generators.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("income report is missing %q:\n%s", want, out)
		}
	}
}

// The Terrorist Ops item counts the reports waiting, shows them as the recap
// shows events, and clears them once read (#384).
func TestTerroristOpsShowsAndClearsItsReports(t *testing.T) {
	w := newWorld()
	p := w.Player()
	p.TerrorReports = []game.Event{{Text: "Demoralize against Victim"}, {Text: "Sabotage HQ against Rome"}}
	if got := terrorReportCount(w); got != 2 {
		t.Fatalf("count %d, want 2", got)
	}
	f := &fakeSession{keys: []rune("  ")}
	terrorReports(f, w)
	out := stripANSI(f.out.String())
	if !strings.Contains(out, "Terrorist operations since you last looked:") ||
		!strings.Contains(out, "Demoralize against Victim") || !strings.Contains(out, "Sabotage HQ against Rome") {
		t.Errorf("the reports were not shown:\n%s", out)
	}
	if terrorReportCount(w) != 0 || len(w.Player().TerrorReports) != 0 {
		t.Error("the reports were not cleared once read")
	}
	f = &fakeSession{keys: []rune(" ")}
	terrorReports(f, w)
	if !strings.Contains(stripANSI(f.out.String()), "No terrorist operations have been reported") {
		t.Errorf("an empty list should say so:\n%s", stripANSI(f.out.String()))
	}
}

// A turn whose waste spread reports the count in the End of Turn Statistics,
// in the singular when one region was lost, and a turn that spread nothing
// prints no line.
func TestEndOfTurnReportsSpreadingWaste(t *testing.T) {
	for _, tc := range []struct {
		waste int
		want  string
	}{
		{1000, "10 regions were lost to spreading waste."},
		{100, "1 region was lost to spreading waste."},
		{99, ""},
	} {
		f := &fakeSession{keys: []rune(" ")}
		w := newWorld()
		w.World.Rules = game.BaseRules()
		wr := w.World.Rules.Regions[game.Waste]
		wr.Spread = 1
		w.World.Rules.Regions[game.Waste] = wr
		p := w.Player()
		p.Regions = game.RegionMix{Coastal: 5000, Waste: tc.waste}
		p.Land = p.Regions.Total()
		w.World.PlayTurn(p, w.Today)
		endOfTurnStats(f, w)

		out := stripANSI(f.out.String())
		if !strings.Contains(out, "End of Turn Statistics") {
			t.Fatalf("waste %d: the statistics never printed:\n%s", tc.waste, out)
		}
		if tc.want == "" {
			if strings.Contains(out, "spreading waste") {
				t.Errorf("waste %d spread nothing but printed a line:\n%s", tc.waste, out)
			}
			continue
		}
		if !strings.Contains(out, tc.want) {
			t.Errorf("waste %d: want %q in:\n%s", tc.waste, tc.want, out)
		}
		if p.Regions.Coastal != 5000-p.LastWasteSpread || p.Regions.Waste != tc.waste+p.LastWasteSpread {
			t.Errorf("waste %d: coastal %d, waste %d after the turn", tc.waste, p.Regions.Coastal, p.Regions.Waste)
		}
	}
}
