package game

import (
	"strings"
	"testing"
)

// spreadWorld is a world whose waste spreads pct percent a turn.
func spreadWorld(t *testing.T, pct int) *World {
	t.Helper()
	w := NewWorldSeed(DefaultConfig(), 1)
	w.Rules = BaseRules()
	wr := w.Rules.Regions[Waste]
	wr.Spread = pct
	w.Rules.Regions[Waste] = wr
	if err := w.Rules.Validate(); err != nil {
		t.Fatal(err)
	}
	return w
}

// The issue's own example: 1,000 waste at 1% ruins 10 regions and holds 1,010,
// and the realm's land does not move. It runs as part of a played turn.
func TestWasteSpreadsAtEndOfTurn(t *testing.T) {
	w := spreadWorld(t, 1)
	e := w.AddHuman("a", "Ashfields")
	e.Regions = RegionMix{Coastal: 5000, Waste: 1000}
	e.syncLand()

	w.PlayTurn(e, "2026-12-21")
	if e.Regions.Waste != 1010 || e.LastWasteSpread != 10 {
		t.Errorf("waste %d, spread %d; want 1010 and 10", e.Regions.Waste, e.LastWasteSpread)
	}
	if e.Land != 6000 || e.Regions.Coastal != 4990 {
		t.Errorf("land %d, coastal %d; want 6000 and 4990", e.Land, e.Regions.Coastal)
	}
}

func TestWasteSpreadRoundsDownAndCaps(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		pct, waste, coastal  int
		wantRuined, wantLeft int
	}{
		{"99 waste at 1% spreads nothing", 1, 99, 1000, 0, 1000},
		{"a spread of 0 changes nothing", 0, 1000, 1000, 0, 1000},
		{"no more than the productive land", 100, 500, 200, 200, 0},
		{"no land left to ruin", 50, 500, 0, 0, 0},
	} {
		w := spreadWorld(t, tc.pct)
		e := w.AddHuman("a", "Ashfields")
		e.Regions = RegionMix{Coastal: tc.coastal, Waste: tc.waste}
		e.syncLand()
		w.spreadWaste(e)
		if e.LastWasteSpread != tc.wantRuined || e.Regions.Coastal != tc.wantLeft ||
			e.Regions.Waste != tc.waste+tc.wantRuined || e.Land != tc.waste+tc.coastal {
			t.Errorf("%s: ruined %d, coastal %d, waste %d, land %d", tc.name,
				e.LastWasteSpread, e.Regions.Coastal, e.Regions.Waste, e.Land)
		}
	}
}

// The ruined regions come from every productive type in proportion, and never
// from the waste itself.
func TestWasteSpreadTakesProductiveLandInProportion(t *testing.T) {
	w := spreadWorld(t, 10)
	e := w.AddHuman("a", "Ashfields")
	e.Regions = RegionMix{Coastal: 3000, Urban: 1000, Waste: 1000}
	e.syncLand()
	w.spreadWaste(e)
	if e.Regions.Coastal != 2925 || e.Regions.Urban != 975 || e.Regions.Waste != 1100 {
		t.Errorf("coastal %d, urban %d, waste %d; want 2925, 975 and 1100",
			e.Regions.Coastal, e.Regions.Urban, e.Regions.Waste)
	}
}

func TestSpreadIsWasteOnly(t *testing.T) {
	rr := baseRegionRules()[Coastal]
	rr.Spread = 1
	if errs := rr.Validate(Coastal); len(errs) != 1 || !strings.Contains(errs[0].Error(), "coastal: spread must be 0: only waste may set it") {
		t.Errorf("Validate = %v, want spread refused on coastal", errs)
	}
	wr := baseRegionRules()[Waste]
	wr.Spread = 101
	if errs := wr.Validate(Waste); len(errs) != 1 || !strings.Contains(errs[0].Error(), "spread 101 is outside 0 to 100") {
		t.Errorf("Validate = %v, want spread 101 refused", errs)
	}
}

// spreadBrain sets waste's spread for every realm.
type spreadBrain struct{ pct int }

func (b spreadBrain) Region(_ RegionView, row RegionRules) (RegionRules, error) {
	row.Spread = b.pct
	return row, nil
}
func (spreadBrain) Failed(error) {}

// A waste region script's spread is the one the realm plays by.
func TestWasteSpreadFollowsTheRegionBrain(t *testing.T) {
	w := spreadWorld(t, 1)
	w.Rules.RegionBrains = map[*Region]RegionBrain{Waste: spreadBrain{5}}
	e := w.AddHuman("a", "Ashfields")
	e.Regions = RegionMix{Coastal: 5000, Waste: 1000}
	e.syncLand()
	w.spreadWaste(e)
	if e.LastWasteSpread != 50 {
		t.Errorf("spread %d under a brain setting 5%%, want 50", e.LastWasteSpread)
	}
}
