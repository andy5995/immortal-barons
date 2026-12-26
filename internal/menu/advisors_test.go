package menu

import (
	"strings"
	"testing"

	"github.com/andy5995/immortal-barons/internal/ansi"
	"github.com/andy5995/immortal-barons/internal/game"
)

// The Technology advisor closes with BRE's set-apart NOTE, not another body
// line: a bright-cyan "NOTE:" and a cyan body hanging under it
// (docs/dev/bre-screens.md). IB folded it into ordinary white prose until
// 2026-08-15, which lost both the label and the color.
func TestTechnologyAdvisorClosesWithBREsNoteBlock(t *testing.T) {
	f := &fakeSession{}
	w := newWorld()
	w.With(func() {
		p := w.Player()
		p.Regions.Technology = 40
		for i := range p.TechSlots {
			p.TechSlots[i] = 4000
		}
	})
	renderAdvisor(f, w, advisorTechnology)
	out := f.out.String()

	if !strings.Contains(out, ansi.FgBrightCyan+"NOTE:") {
		t.Errorf("the NOTE label is not bright cyan:\n%s", out)
	}
	if !strings.Contains(out, ansi.FgCyan+"Technology levels are relative") {
		t.Errorf("the NOTE body is not cyan:\n%s", out)
	}
	// It is the LAST thing the advisor says, as it is in the capture: only IB's
	// closing rule follows it.
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) < 3 || !strings.Contains(lines[len(lines)-2], ansi.FgCyan) {
		t.Errorf("the NOTE does not close the report:\n%s", out)
	}
	// A percentage line still reads BRE's way: white aspect name, yellow figure.
	if !strings.Contains(out, ansi.FgBrightWhite+"military forces") {
		t.Errorf("the aspect name lost its bright-white emphasis:\n%s", out)
	}
}

// The Technology advisor gives the research land's share and how much of the
// full effect has been reached. A level equal to total regions + 1 is 1 - 1/e.
func TestTechnologyAdvisorReportsShareAndPotential(t *testing.T) {
	report := func(tech, level int) string {
		w := newWorld()
		w.With(func() {
			p := w.Player()
			p.Regions = game.RegionMix{Coastal: 999 - tech, Technology: tech}
			for i := range p.TechSlots {
				p.TechSlots[i] = level
			}
		})
		f := &fakeSession{}
		renderAdvisor(f, w, advisorTechnology)
		return strings.Join(strings.Fields(stripANSI(f.out.String())), " ")
	}
	const share, potential = "Technology regions are 3.2% of our land", "reached 63.2% of the full potential"
	if out := report(32, 1000); !strings.Contains(out, share) || !strings.Contains(out, potential) {
		t.Errorf("want %q and %q, got:\n%s", share, potential, out)
	}
	// 4 x round((32^2/999)^0.75) = 4 points a turn, so 1000/(4/15) turns carry
	// each e-fold: ln(e^-1/0.1) = 1.3026 of them to 90%, ln 2 to 50%.
	if out := report(32, 1000); !strings.Contains(out, "reach 90% in about 4,885 turns") {
		t.Errorf("want the turns to 90%%, got:\n%s", out)
	}
	if out := report(32, 0); !strings.Contains(out, "reach 50% in about 2,600 turns") {
		t.Errorf("want the turns to 50%%, got:\n%s", out)
	}
	if out := report(5, 0); !strings.Contains(out, "too small for our research to advance") ||
		!strings.Contains(out, "More Technology regions would") || strings.Contains(out, "will build up") {
		t.Errorf("a share that earns nothing: want it named, with advice and no promise, got:\n%s", out)
	}
	// Research land sold: the share goes, the banked potential stays.
	if out := report(0, 1000); strings.Contains(out, "of our land.") || strings.Contains(out, "At this rate") || !strings.Contains(out, potential) {
		t.Errorf("halted research: want only %q, got:\n%s", potential, out)
	}
}

// The Military advisor quotes the Mountain industry boost, which is a share of
// the realm rather than a count — the dilution is the part a player cannot see
// anywhere else.
func TestMilitaryAdvisorReportsTheMountainIndustryBoost(t *testing.T) {
	f := &fakeSession{}
	w := newWorld()
	w.With(func() {
		p := w.Player()
		p.Regions = game.RegionMix{Mountain: 10, Industrial: 90} // 10% mountains
	})
	renderAdvisor(f, w, advisorMilitary)
	if out := f.out.String(); !strings.Contains(out, ansi.FgBrightWhite+"130") {
		t.Errorf("no mountain boost figure:\n%s", out)
	}

	f = &fakeSession{}
	w.With(func() {
		w.Player().Regions = game.RegionMix{Mountain: 50, Industrial: 50}
	})
	renderAdvisor(f, w, advisorMilitary)
	if out := f.out.String(); !strings.Contains(out, "at their limit, "+ansi.FgBrightWhite+"150") {
		t.Errorf("the capped boost is not reported as capped:\n%s", out)
	}
}

// The Military advisor warns of a carrier shortage only once the carriers cannot
// lift 80% of the jets — BRE's threshold (#239) — and not merely when a few jets
// would be left on deck.
func TestMilitaryAdvisorCarrierWarningThreshold(t *testing.T) {
	for _, tc := range []struct {
		carriers int
		warn     bool
	}{{8, false}, {7, true}} {
		w := newWorld()
		w.With(func() { p := w.Player(); p.Jets, p.Carriers = 1000, tc.carriers })
		f := &fakeSession{}
		renderAdvisor(f, w, advisorMilitary)
		got := strings.Contains(stripANSI(f.out.String()), "more jets than our carriers")
		if got != tc.warn {
			t.Errorf("1000 jets, %d carriers: carrier warning shown = %v, want %v", tc.carriers, got, tc.warn)
		}
	}
}

// Desertion starts below 40 morale, so the advisor warns of it there and not
// above.
func TestMilitaryAdvisorDesertionWarningThreshold(t *testing.T) {
	for _, tc := range []struct {
		morale int
		warn   bool
	}{{40, false}, {39, true}} {
		w := newWorld()
		w.With(func() { w.Player().Morale = tc.morale })
		f := &fakeSession{}
		renderAdvisor(f, w, advisorMilitary)
		got := strings.Contains(stripANSI(f.out.String()), "may desert")
		if got != tc.warn {
			t.Errorf("morale %d: desertion warning shown = %v, want %v", tc.morale, got, tc.warn)
		}
	}
}

// The force table shortens its counts to k and m and counts forces away on a
// group attack, both as the original's report does (#239).
func TestMilitaryAdvisorForceTableShortensAndCountsAwayForces(t *testing.T) {
	w := newWorld()
	w.With(func() {
		p := w.Player()
		p.Troopers, p.Tanks = 24310, 9000
		w.GroupAttacks = append(w.GroupAttacks, game.GroupAttack{
			Contributors: []game.Contribution{{Owner: p.Owner, AttackForce: game.AttackForce{Tanks: 1500}}},
		})
	})
	f := &fakeSession{}
	renderAdvisor(f, w, advisorMilitary)
	out := stripANSI(f.out.String())
	for _, want := range []string{"[24k Troopers]", "[10k Tanks]", "1,500 units are away on attacks"} {
		if !strings.Contains(out, want) {
			t.Errorf("force table missing %q:\n%s", want, out)
		}
	}
}

// A mod that gives another type the production boost or the research weight
// is not told it holds none: the "we hold no" advice follows the rules, not the
// type's name.
func TestAdvisorsFollowModdedRegionRules(t *testing.T) {
	w := newWorld()
	w.With(func() {
		w.World.Rules = game.BaseRules()
		d := w.World.Rules.Regions[game.Desert]
		d.ProductionBoost, d.Research = 2, 1
		w.World.Rules.Regions[game.Desert] = d
		w.Player().Regions = game.RegionMix{Desert: 10, Industrial: 90}
	})
	f := &fakeSession{}
	renderAdvisor(f, w, advisorMilitary)
	if out := f.out.String(); strings.Contains(out, "We hold no") || !strings.Contains(out, ansi.FgBrightWhite+"120") ||
		!strings.Contains(out, "Desert") || strings.Contains(out, "Mountain") {
		t.Errorf("a modded boost on deserts: want its figure, credited to Desert, got:\n%s", out)
	}
	f = &fakeSession{}
	renderAdvisor(f, w, advisorTechnology)
	if out := f.out.String(); strings.Contains(out, "We have no") || !strings.Contains(out, "Our Desert regions are new") {
		t.Errorf("modded research on deserts: want the deserts named as new, got:\n%s", out)
	}
	// With the realm's deserts gone, the advice names the types that would help,
	// Mountain still among them.
	w.With(func() { w.Player().Regions = game.RegionMix{Industrial: 100} })
	f = &fakeSession{}
	renderAdvisor(f, w, advisorMilitary)
	if out := stripANSI(f.out.String()); !strings.Contains(out, "Mountain and Desert") {
		t.Errorf("want both boosting types named, got:\n%s", out)
	}
}

// The turn report keeps the original's label while Industrial alone builds,
// and names the types a mod has building otherwise.
func TestManufacturedLabelNamesTheBuilders(t *testing.T) {
	made := make([]int, len(game.MilitaryGoods))
	made[0] = 5
	for _, c := range []struct {
		producers []*game.Region
		want      string
	}{
		{[]*game.Region{game.Industrial}, "Your Industrial Zones built:"},
		{[]*game.Region{game.Desert}, "Your Desert regions built:"},
		{[]*game.Region{game.Coastal, game.Desert, game.Industrial}, "Your Coastal, Desert and Industrial regions built:"},
	} {
		f := &fakeSession{}
		manufacturedUnits(f, made, c.producers)
		if !strings.Contains(f.out.String(), c.want) {
			t.Errorf("producers %v: want %q, got:\n%s", c.producers, c.want, f.out.String())
		}
	}
}

// A mod that gives every type a production boost names them all, and the
// advice still wraps inside the advisor box.
func TestAdvisorNamesManyBoostingTypesWithinTheBox(t *testing.T) {
	w := newWorld()
	w.With(func() {
		w.World.Rules = game.BaseRules()
		for _, g := range game.RegionTypes {
			if g == game.Waste {
				continue
			}
			r := w.World.Rules.Regions[g]
			r.ProductionBoost = 1
			w.World.Rules.Regions[g] = r
		}
		w.Player().Regions = game.RegionMix{}
	})
	f := &fakeSession{}
	renderAdvisor(f, w, advisorMilitary)
	out := f.out.String()
	if !strings.Contains(out, "Technology") {
		t.Fatalf("the last boosting type is not named:\n%s", out)
	}
	for _, line := range strings.Split(out, "\n") {
		if n := len([]rune(stripANSI(line))); n > 76 {
			t.Errorf("line of %d columns: %q", n, stripANSI(line))
		}
	}
}

// The HeadQuarters advice names the units a mod's hq_bonus strengthens.
func TestHQAdviceNamesTheBoostedUnits(t *testing.T) {
	w := newWorld()
	w.With(func() {
		w.World.Rules = game.BaseRules()
		tr := w.World.Rules.Units[game.Trooper]
		tr.HQBonus = 1
		w.World.Rules.Units[game.Trooper] = tr
		w.Player().HQ = 0
	})
	f := &fakeSession{}
	renderAdvisor(f, w, advisorMilitary)
	if out := strings.Join(strings.Fields(stripANSI(f.out.String())), " "); !strings.Contains(out, "strengthen our Troopers and Tanks") {
		t.Errorf("want troopers and tanks named, got:\n%s", out)
	}
}
