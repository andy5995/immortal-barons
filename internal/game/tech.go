package game

import "math"

// tech.go — the Technology research slots and the factors they scale. The
// curve and which slot feeds which effect are BRE-verified; the figures are in
// balance.go.

// techFactor is the multiplier slot `slot` currently grants, given that effect's
// ceiling in hundredths (150 == x1.50), returned in TechFactorUnit fixed point.
//
// BRE: factor = 1 + (cap-1) * (1 - exp(-level / (totalRegions+1))). The
// denominator is why expanding dilutes technology, and why the same research
// reads as more effective in a smaller realm.
func (e *Empire) techFactor(slot, capPct int) int {
	if capPct <= 100 {
		return TechFactorUnit
	}
	f := 1 + (float64(capPct)/100-1)*e.techReach(slot)
	return int(f * TechFactorUnit)
}

// techReach is how far slot's level has carried its effects toward their
// ceilings, 0 to 1: the 1 - exp(-level / (totalRegions+1)) of techFactor.
func (e *Empire) techReach(slot int) float64 {
	lvl := e.TechSlots[slot]
	total := e.Regions.Total()
	if lvl <= 0 || total < 0 {
		return 0
	}
	return 1 - math.Exp(-min(float64(lvl)/float64(total+1), TechExpClamp))
}

// The eight Technology effects. Three of them share slot 0 with different
// ceilings, exactly as the original does.
func (e *Empire) TechGoldFactor() int { return e.techFactor(TechSlotGold, TechCapGold) }

func (e *Empire) TechFoodFactor() int { return e.techFactor(TechSlotGold, TechCapFood) }

func (e *Empire) TechUnitFactor() int { return e.techFactor(TechSlotGold, TechCapUnits) }

func (e *Empire) TechSDIFactor() int { return e.techFactor(TechSlotSDI, TechCapSDI) }

func (e *Empire) TechTaxFactor() int { return e.techFactor(TechSlotTax, TechCapTax) }

func (e *Empire) TechMaintFactor() int { return e.techFactor(TechSlotMaint, TechCapMaint) }

func (e *Empire) TechDecayFactor() int { return e.techFactor(TechSlotDecay, TechCapDecay) }

func (e *Empire) TechMilitaryFactor() int {
	return e.techFactor(TechSlotMilitary, TechCapMilitary)
}

// techRaise scales v up by a Technology factor; techLower scales it down (used
// for costs and decay, which the original divides by the factor rather than
// multiplying).
// int64 intermediates: both multiply by a factor around 10,000, so any v past
// ~215,000 overflows int32 on a 32-bit build. Region upkeep reaches that at 235
// regions — one report on a 32-bit door showed a 710-region realm billed
// -210,763 gold. The 64-bit build was never affected, which is why it survived
// so long. Same for NetWorth (see World.NetWorth).
func techRaise[T number](v T, factor int) T { return T(int64(v) * int64(factor) / TechFactorUnit) }

func techLower[T number](v T, factor int) T { return T(int64(v) * TechFactorUnit / int64(factor)) }

// TechPercent renders a factor the way the in-game advisor does: a raised effect
// as round(100*f), a lowered one as round(100/f).
func TechPercent(factor int, lowered bool) int {
	if lowered {
		return (TechFactorUnit*100 + factor/2) / factor
	}
	return (factor*100 + TechFactorUnit/2) / TechFactorUnit
}

// TechPotentialTenths is how far research has carried the realm toward every
// effect's ceiling, in tenths of a percent: the mean techReach of the slots
// that have an effect. Points land at random, so any one effect may sit a
// little above or below it. IB's own figure; the original shows none.
func (e *Empire) TechPotentialTenths() int { return int(math.Round(1000 * e.techPotential())) }

func (e *Empire) techPotential() float64 {
	slots := []int{TechSlotGold, TechSlotSDI, TechSlotTax, TechSlotMaint, TechSlotDecay, TechSlotMilitary}
	var sum float64
	for _, slot := range slots {
		sum += e.techReach(slot)
	}
	return sum / float64(len(slots))
}

// TurnsToTechPotential is how many more turns of the present research bring e
// to pct percent of its potential, if its land and its treaties hold still: 0
// when it is there already, and ok false when it earns no research at all.
// Each slot gains points/TechSlotCount a turn on average, which shrinks what is
// left of every slot by the same ratio, so the mean solves directly.
func (w *World) TurnsToTechPotential(e *Empire, pct int) (turns int, ok bool) {
	left, goal := 1-e.techPotential(), 1-float64(pct)/100
	if left <= goal {
		return 0, true
	}
	points := w.researchPoints(e)
	if points <= 0 {
		return 0, false
	}
	perTurn := float64(points) / TechSlotCount / float64(e.Regions.Total()+1)
	return int(math.Ceil(math.Log(left/goal) / perTurn)), true
}

// advanceTech runs one turn of research. Called once per turn played.
//
// Each point lands in a slot chosen uniformly at random, and nine of the fifteen
// slots do nothing — the waste is the mechanic, not a bug.
//
// With no Technology regions there are no points: research stops and the banked
// levels FREEZE. They are never decremented anywhere.
func (w *World) advanceTech(e *Empire) {
	for range w.researchPoints(e) {
		e.TechSlots[w.rng.Intn(TechSlotCount)]++
	}
}

// researchPoints is the points one turn of e's research earns, its Technology
// Agreement partners' share included.
//
// BINARY-VERIFIED against BRE.OVR process_economic_production (unit ovr_033b64
// +0x2fe): points are quadratic in Technology regions and only inverse-linear in
// realm size, so a dense tech block in a small realm out-researches the same
// block in a large one.
//
// The partner term is the same expression over the SAME denominator — the
// researcher's own total regions, not the partner's — bounded by the smaller of
// the two Technology REGION counts, and it does not get the multiplier. The
// original walks realms A..Y, skips its own slot, takes the relation from the
// researcher's own row, and skips a partner that holds no Technology or whose
// record slot is not in use; alliesOf's Alive filter is that second gate. Both
// terms round separately before they are summed.
func (w *World) researchPoints(e *Empire) int {
	tech := w.researchRegions(e)
	total := e.Regions.Total()
	if tech <= 0 || total <= 0 {
		return 0
	}
	points := TechResearchMul * techResearchPoints(tech, total)
	for _, ally := range w.alliesOf(e, technologyAgreement) {
		points += techResearchPoints(min(tech, w.researchRegions(ally)), total)
	}
	return points
}

// researchRegions is the realm's research count: each type's Research weight
// times its count, which under the base rules is its Technology regions. It is
// held to the realm's land, the most the base game can reach: advanceTech
// draws once per point, so a weight that let the count pass the land would
// slow every turn of a large realm.
func (w *World) researchRegions(e *Empire) int {
	rows := w.regionsOf(e)
	var n int64
	for _, g := range RegionTypes {
		n += int64(rows[g].Research) * int64(*g.Count(&e.Regions))
	}
	return fitInt(min(n, int64(e.Regions.Total())))
}

// techResearchPoints is round((n^2 / total)^0.75), the original's own shape. It
// computes the power as exp(ln(x) * 3 / 4) and rounds half away from zero, which
// is what math.Pow and math.Round do here.
func techResearchPoints(n, total int) int {
	if n <= 0 || total <= 0 {
		return 0
	}
	return int(math.Round(math.Pow(float64(n)*float64(n)/float64(total), 0.75)))
}
