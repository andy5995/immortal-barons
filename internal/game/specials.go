package game

// Strike/SDI gold costs (ChemCost, BioCost, AnnihilatorCost and the nuclear
// pricing constants) live in balance.go, as do the SDI figures; the nuclear
// price itself is computed per target, by NukeCostForLand below.

// The SDI program is a pot of gold rather than a level bought outright: gold
// goes in a turn at a time against an allowance, the pot carries an upkeep every
// turn, and the strength is read off the total and the land it has to cover.
// Every figure here is the original's — see the SDI block in balance.go.

// SDIMaintenance is the upkeep e owes on its program this turn.
func (w *World) SDIMaintenance(e *Empire) int64 { return pctOf(e.SDIFunding, SDIMaintPct) }

// SDIFundingPerRegion is the program's spending spread over the land it covers,
// which the original prints on the same screen. Its own line read 0 at every
// captured funding level because it divides the funding it stores — whole
// thousands — by the region count and then prints a literal ",000", so anything
// under a thousand gold per region shows as zero. IB prints the gold figure the
// label describes instead; a deliberate divergence, not a fix to a defect.
func (w *World) SDIFundingPerRegion(e *Empire) int64 {
	if e.Land <= 0 {
		return 0
	}
	return e.SDIFunding / int64(e.Land)
}

// SDISpendAllowance is the most gold e may still put into the program this turn:
// a share of what was in it when the turn began, capped and never less than the
// floor, less whatever has gone in since. Reckoned from the turn's opening total
// rather than the running one, as the original sets it once a turn: a share of
// the running total let each deposit raise the allowance for the next (#290).
func (w *World) SDISpendAllowance(e *Empire) int64 {
	atTurnStart := max(0, e.SDIFunding-e.TurnProgress.SDIFunded)
	allowed := min(pctOf(atTurnStart, SDISpendPct), SDIMaxSpend)
	if allowed < SDIMinSpend {
		allowed = SDIMinSpend
	}
	return max(0, allowed-e.TurnProgress.SDIFunded)
}

// FundSDI puts gold into the program, in whole thousands and no more than the
// turn's allowance allows. Returns the new SDI strength.
func (w *World) FundSDI(e *Empire, gold int64) (int, error) {
	gold = min(gold, w.SDISpendAllowance(e))
	gold -= gold % SDIIncrement
	if gold <= 0 {
		return e.SDI, nil
	}
	if e.Gold < gold {
		return 0, ErrCantAfford
	}
	e.Gold -= gold
	e.SDIFunding += gold
	e.TurnProgress.SDIFunded += gold
	e.syncSDI()
	return e.SDI, nil
}

// PaySDI settles the turn's upkeep with the gold given. Paying short scales the
// program back to what was funded — the original was never observed underpaying
// it, so the shortfall rule is IB's: without one the upkeep would be optional,
// and a program nobody maintains would defend as well as one they do.
func (w *World) PaySDI(e *Empire, gold int64) {
	due := w.SDIMaintenance(e)
	gold = min(gold, e.Gold)
	if gold < 0 {
		gold = 0
	}
	e.Gold -= gold
	if gold >= due || due <= 0 {
		return
	}
	// int64 throughout: a program funded into the millions times a part-payment
	// in the thousands passes 2^31, which wrapped to a negative funding total on
	// a 32-bit door.
	e.SDIFunding = e.SDIFunding * gold / due
	e.syncSDI()
}

// syncSDI recomputes the strength from the funding total and the land it has to
// cover. Every place that changes SDIFunding — or the region count — must call
// it, which is why syncLand does too.
func (e *Empire) syncSDI() {
	e.SDI = SDIStrength(e.SDIFunding, e.Land)
}

// SDIStrength is the shield percentage a program of `funding` gold buys a realm
// holding `land` regions (see the SDI block in balance.go for the provenance).
// The square root is taken over integers: trunc(sqrt(x)) is the largest n with
// n*n <= x, so flooring the division first cannot change the answer, and this
// stays exact on the 32-bit door builds where a float would not.
func SDIStrength(funding int64, land int) int {
	if funding <= 0 {
		return 0
	}
	per := funding / (SDIStrengthLandDivisor * (int64(land) + 1))
	return min(SDIMax, int(isqrt(per)))
}

// isqrt is the integer square root of a non-negative value, by Newton's method.
func isqrt(n int64) int64 {
	if n < 2 {
		return max(0, n)
	}
	x := n
	y := (x + 1) / 2
	for y < x {
		x = y
		y = (x + n/x) / 2
	}
	return x
}

// EnsureSDIFunding backfills the funding pool on a save written before the
// program kept one. Without it the first thing to call syncSDI would read a
// zero pool and wipe an SDI the player had already paid for.
func (e *Empire) EnsureSDIFunding() {
	if e.SDIFunding == 0 && e.SDI > 0 {
		// Invert the strength curve: the funding that buys this percentage over
		// the land the realm holds now.
		lvl := int64(e.SDI)
		e.SDIFunding = lvl * lvl * SDIStrengthLandDivisor * (int64(e.Land) + 1)
	}
	e.syncSDI() // funding is the authoritative figure once it exists
}

// The arms dealer prices every missile off the TARGET, so the three functions
// below take the target's figures rather than an *Empire: the attack screen can
// then quote a price straight from its snapshotted target list, without
// re-resolving the rival under the world lock.

// NukeCostForLand is what a nuclear missile aimed at a realm of `land` regions
// costs — a bigger realm needs a bigger missile, up to the shared cap.
func (w *World) NukeCostForLand(land int) int64 {
	return min(int64(land)*w.rules().Missiles.NuclearPerRegion, StrikeCostCap)
}

// ChemCostForTarget is what a chemical missile aimed at a realm of `people`
// people holding `land` regions costs. The population term is what makes a
// crowded realm expensive to gas.
func (w *World) ChemCostForTarget(people, land int) int64 {
	m := w.rules().Missiles
	return min(brePop(people)*m.ChemicalPerPop+int64(land)*m.ChemicalPerRegion, StrikeCostCap)
}

// BioCostForTarget is what a biological missile aimed at a realm of `troopers`
// troopers and `people` people holding `land` regions costs. All three of the
// figures it hurts are in its price.
func (w *World) BioCostForTarget(troopers, people, land int) int64 {
	m := w.rules().Missiles
	return min(int64(troopers)*m.BiologicalPerTrooper+
		brePop(people)*m.BiologicalPerPop+
		int64(land)*m.BiologicalPerRegion, StrikeCostCap)
}

// brePop converts IB's head count into the original's unit, which is one
// million people. Every per-population PRICE below was read out of a binary
// that counts in millions, so it has to be applied to the converted figure;
// the damage percentages need no conversion, being unit-free.
func brePop(people int) int64 { return int64(people) / PopBREUnitScale }

// NukeCost is what a nuclear missile aimed at d costs.
func (w *World) NukeCost(d *Empire) int64 { return w.NukeCostForLand(d.Land) }

// ChemCost is what a chemical missile aimed at d costs.
func (w *World) ChemCost(d *Empire) int64 { return w.ChemCostForTarget(d.People, d.Land) }

// BioCost is what a biological missile aimed at d costs.
func (w *World) BioCost(d *Empire) int64 {
	return w.BioCostForTarget(d.Troopers, d.People, d.Land)
}

// payArmsDealer settles a missile's price against gold in hand.
//
// A DELIBERATE DIVERGENCE since 2026-09-12. The original draws on the bank as
// well — its affordability test compares the price against gold PLUS bank, and
// the deduction takes whatever gold in hand cannot cover straight out of the
// bank rather than refusing the sale. IB refuses instead and the menu offers the
// bank (offerBank), so savings are spent by an answer the player gave rather
// than by a purchase that reached past what they were holding. Do not "fix" this
// back to the original's rule without asking.
func payArmsDealer(a *Empire, cost int64) error {
	if a.Gold < cost {
		return ErrCantAfford
	}
	a.Gold -= cost
	return nil
}

// ruinToWaste turns pct of d's regions into waste and returns how many. The
// removal spreads over every type the target holds, waste included, so land
// already ruined absorbs part of the strike, and the same count goes straight
// back on as waste — the realm's total never moves. Both the nuclear and the
// chemical missile reach this through one shared helper in the original.
func ruinToWaste(d *Empire, pct int) int { return ruinToWasteCapped(d, pct, 0) }

// ruinToWasteCapped is ruinToWaste with a ceiling on the regions taken; a cap of
// zero or less means none. The arriving missiles carry the original's own cap,
// the local ones have no such clamp.
func ruinToWasteCapped(d *Empire, pct, cap int) int {
	want := pctOf(d.Land, pct)
	if cap > 0 && want > cap {
		want = cap
	}
	ruined := d.Regions.remove(want).Total()
	d.Regions.Waste += ruined
	d.syncLand()
	return ruined
}

// spreadWaste ruins the share of e's productive regions a mod's waste spread
// sets (#364): Spread percent of its waste, rounded down, never more than it
// holds that is not waste yet. They are taken from every other type in
// proportion and become waste. It runs at the end of the turn, after the
// turn's decontamination, so cleaned waste does not spread. The base rules
// set no spread.
func (w *World) spreadWaste(e *Empire) {
	e.LastWasteSpread = 0
	if e.Regions.Waste <= 0 {
		return
	}
	pct := w.regionOf(e, Waste).Spread
	if pct <= 0 {
		return
	}
	n := int(int64(e.Regions.Waste) * int64(pct) / 100)
	ruined := e.Regions.removeProductive(n).Total()
	e.Regions.Waste += ruined
	e.syncLand()
	e.LastWasteSpread = ruined
}

// roundDiv is a/b rounded to nearest with halves going away from zero, which is
// what the original's Real48 round does (verified against the linked runtime:
// 1.5 rounds to 2, 2.5 to 3). Callers pass non-negative values.
func roundDiv(a, b int) int { return (2*a + b) / (2 * b) }

// NuclearStrike ruins a band of the defender's regions, converting them to
// waste. In the base rules no land changes hands and nobody dies: the defender
// keeps every region on its books, still pays upkeep on them, and earns
// nothing from them until they are decontaminated (see DecontaminateAllowance).
// What a strike does is the nuclear row of Rules.Attacks (attack_effects.go),
// which a mod may change.
//
// The strike is not intercepted. Nothing in the original's local nuclear path
// consults the target's SDI or turrets — SDI shoots down interplanetary
// missiles, not a neighbor's.
func (w *World) NuclearStrike(a, d *Empire) (string, error) {
	return w.localStrike(EffectNuclear, a, d, w.NukeCost(d))
}

// DecontaminateAllowance is the most waste regions e may still clean this turn:
// a share of the pile, floored so a small mess is never left to trickle, never
// more waste than it actually holds, less what has been cleaned since the turn
// began. The share is of the pile before this turn's cleaning, so the
// maintenance prompt and the Spending menu draw on one allowance and cleaning in
// steps cannot clean more than cleaning at once.
func (w *World) DecontaminateAllowance(e *Empire) int {
	if e.Regions.Waste <= 0 {
		return 0
	}
	done := e.TurnProgress.Decontaminated
	pile := e.Regions.Waste + done
	allowed := min(max(pile/WasteDecontamDivisor, WasteDecontamFloor), pile)
	return max(0, min(allowed-done, e.Regions.Waste))
}

// DecontaminatePrice is the gold each cleaned region costs — the going region
// price, halved, and reduced further by technology.
//
// The factor is the FOOD one, unintuitively: the original divides by
// `technology_factor(2.0, slot 0)`, which is the pair its agricultural yield
// uses, not the (1.4, slot 3) pair its maintenance costs use. Reading the four
// sibling call sites is what settled it — the cost being maintenance-shaped is
// not evidence about which research pays for it.
//
// One truncation, not two: the original divides the price by twice the factor
// in a single real expression, so halving first would round a second time.
func (w *World) DecontaminatePrice(e *Empire) int64 {
	return int64(w.LandPrice(e)) * TechFactorUnit /
		(WasteDecontamPriceDiv * int64(e.TechFoodFactor()))
}

// DecontaminateCost is the bill for cleaning what is left of this turn's
// allowance.
func (w *World) DecontaminateCost(e *Empire) int64 {
	return int64(w.DecontaminateAllowance(e)) * w.DecontaminatePrice(e)
}

// AutoDeconCost is what the Auto-Pay Decon preference pays this turn, IB's own
// (#395): the bill for the whole allowance when that is within the player's
// percent of gold, their gold in hand before maintenance, and left, what
// maintenance leaves of it, covers it. Otherwise 0: it never pays part.
func (w *World) AutoDeconCost(e *Empire, gold, left int64) int64 {
	cost := w.DecontaminateCost(e)
	if e.Prefs.AutoDeconPct <= 0 || cost > left || cost*100 > gold*int64(e.Prefs.AutoDeconPct) {
		return 0
	}
	return cost
}

// Decontaminate spends `gold` on cleaning waste and returns the regions
// restored. Paying short cleans proportionally less rather than nothing — the
// original divides the gold given by the full bill and scales the count by it,
// so a baron who cannot cover the whole allowance still makes progress.
//
// Cleaned land has no type of its own in the original, which parks it in a pool
// of unallocated regions until the owner names the types. Here it comes back as
// Coastal, which is where the AI keeps it; a caller with a player behind it
// moves it to the pool in the same save (ParkUntyped) and runs the picker.
func (w *World) Decontaminate(e *Empire, gold int64) int {
	price := w.DecontaminatePrice(e)
	gold = min(gold, e.Gold)
	if gold <= 0 || price <= 0 {
		return 0
	}
	n := min(int(gold/price), w.DecontaminateAllowance(e))
	if n <= 0 {
		return 0
	}
	e.Gold -= int64(n) * price
	e.Regions.Waste -= n
	e.Regions.Coastal += n
	e.TurnProgress.Decontaminated += n
	e.syncLand()
	return n
}

// ChemicalStrike ruins a narrower band of the defender's regions than a nuke
// does, and gasses a flat fifth of its people on top. Morale and popular
// support both fall as well, which is the part that outlasts the casualties:
// a gassed realm produces and fights worse for as long as it takes to win the
// two back. These are the base rules' effects; a mod may change them
// (attack_effects.go).
//
// Like the nuclear strike it is not intercepted — nothing in the original's
// local chemical path reads the target's SDI, turrets or tanks — and it cannot
// eliminate a realm: the land stays on the target's books as waste, and a
// percentage of a population never reaches zero.
func (w *World) ChemicalStrike(a, d *Empire) (string, error) {
	return w.localStrike(EffectChemical, a, d, w.ChemCost(d))
}

// BiologicalStrike kills people and troopers and halves military morale. In the
// base rules it leaves the land alone entirely — the original's routine never
// reaches the region-to-waste helper the other two share — and, like them, it
// cannot eliminate a realm. A mod may change these effects (attack_effects.go).
func (w *World) BiologicalStrike(a, d *Empire) (string, error) {
	return w.localStrike(EffectBiological, a, d, w.BioCost(d))
}
