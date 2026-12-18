package game

import "testing"

func TestAIProfileFallbackFromName(t *testing.T) {
	e := &Empire{Name: "Crimson Horde"} // no AIProfile set (old-save case)
	if got := e.aiProfile(); got == "" {
		t.Error("aiProfile should derive a non-empty profile from the name")
	}
	// stable across calls
	if e.aiProfile() != e.aiProfile() {
		t.Error("aiProfile must be deterministic for a given name")
	}
}

func TestAIDiplomatAcceptsDefensePact(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	ai := w.AddHuman("ai", "AI") // any empire; we drive aiHandleDiplomacy directly
	ai.AIProfile = AIProfileDiplomat
	human := w.AddHuman("h", "Human")
	w.ProposeTreaty(human, ai, "Full Defense Alliance")

	w.aiHandleDiplomacy(ai)

	if !w.HasTreaty(ai, human, "Full Defense Alliance") {
		t.Error("diplomat AI should have accepted the Full Defense Alliance")
	}
	if len(ai.TreatyOffers) != 0 {
		t.Errorf("offers should be cleared after handling, got %d", len(ai.TreatyOffers))
	}
}

func TestAIAggressorRejectsDefensePact(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	ai := w.AddHuman("ai", "AI")
	ai.AIProfile = AIProfileAggressor
	human := w.AddHuman("h", "Human")
	w.ProposeTreaty(human, ai, "Full Defense Alliance")

	w.aiHandleDiplomacy(ai)

	if w.HasTreaty(ai, human, "Full Defense Alliance") {
		t.Error("aggressor AI should NOT accept a Full Defense Alliance")
	}
	if len(ai.TreatyOffers) != 0 {
		t.Error("declined offer should be discarded, not left pending")
	}
	want := "AI rejected your Full Defense Alliance proposal."
	if len(human.Events) != 1 || human.Events[0].Text != want {
		t.Errorf("proposer's events = %v, want [%q]", human.Events, want)
	}
}

func TestAIAggressorAcceptsTradePact(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	ai := w.AddHuman("ai", "AI")
	ai.AIProfile = AIProfileAggressor
	human := w.AddHuman("h", "Human")
	w.ProposeTreaty(human, ai, "Tariff Trade Agreement")

	w.aiHandleDiplomacy(ai)

	if !w.HasTreaty(ai, human, "Tariff Trade Agreement") {
		t.Error("aggressor AI should accept a self-serving trade agreement")
	}
}

// warWorld builds a 2-empire world (no seeded AI) for deterministic war tests:
// one aggressor and one victim, both out of protection at full morale.
func warWorld(t *testing.T) (*World, *Empire, *Empire) {
	t.Helper()
	cfg := DefaultConfig()
	w := NewWorldSeed(cfg, 1)
	agg := w.AddHuman("agg", "Aggressor")
	agg.AIProfile = AIProfileAggressor
	agg.Protection, agg.Morale = 0, 100
	vic := w.AddHuman("vic", "Victim")
	vic.Protection, vic.Morale = 0, 100
	vic.Troopers, vic.Turrets, vic.Tanks, vic.Jets, vic.Carriers = 100, 0, 0, 0, 0
	vic.Regions = RegionMix{Desert: 50}
	vic.syncLand()
	return w, agg, vic
}

func TestAIAggressorAttacksWeakNeighbor(t *testing.T) {
	w, agg, vic := warWorld(t)
	agg.Troopers, agg.Tanks = 5000, 500 // overwhelming offense
	before := vic.Land

	w.aiWageWar(agg)

	if vic.Land >= before {
		t.Errorf("aggressor should have captured land: before=%d after=%d", before, vic.Land)
	}
}

func TestAIAggressorHoldsWhenOutmatched(t *testing.T) {
	w, agg, vic := warWorld(t)
	agg.Troopers = 50 // far too weak to win
	vic.Troopers, vic.Turrets = 3000, 2000
	before := vic.Land

	w.aiWageWar(agg)

	if vic.Land != before {
		t.Errorf("aggressor should not attack when outmatched: before=%d after=%d", before, vic.Land)
	}
}

func TestAINonAggressorDoesNotStartWar(t *testing.T) {
	w, agg, vic := warWorld(t)
	agg.AIProfile = AIProfileDiplomat
	agg.Troopers, agg.Tanks = 5000, 500 // strong, but not warlike
	before := vic.Land

	w.aiWageWar(agg)

	if vic.Land != before {
		t.Errorf("non-aggressor should not start a war: before=%d after=%d", before, vic.Land)
	}
}

func TestAIAggressorRespectsProtection(t *testing.T) {
	w, agg, vic := warWorld(t)
	agg.Troopers, agg.Tanks = 5000, 500
	vic.Protection = 20 // shielded — no longer a valid target
	before := vic.Land

	w.aiWageWar(agg)

	if vic.Land != before {
		t.Errorf("aggressor must not attack a protected realm: before=%d after=%d", before, vic.Land)
	}
}

func TestAIAggressorBuysAgents(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	e := w.AddHuman("agg", "Aggressor")
	e.AIProfile = AIProfileAggressor
	e.Regions = RegionMix{Agricultural: 50}
	e.syncLand()
	e.People = 1000
	e.Troopers, e.Turrets, e.Tanks, e.Agents = 0, 0, 0, 0
	e.Food = 1_000_000
	e.Gold = 500_000
	e.Protection = 0 // past protection: the aggressor buys agents for covert ops (under protection it expands land)

	w.aiManageEconomy(e)

	if e.Agents == 0 {
		t.Error("aggressor should buy agents for covert ops, got 0")
	}
}

// An attack no longer carries a covert strike in front of it. BRE queues every
// effect covert operation and resolves it at daily maintenance, so an agent sent
// this turn cannot soften the realm being invaded this turn — and an AI that
// still sent one would be spending a fee and an agent for nothing. The pre-war
// demoralize the AI used to run here belongs to aiCovertOps, a day earlier.
func TestAIAttackSendsNoAgentAhead(t *testing.T) {
	w, agg, vic := warWorld(t)
	agg.Troopers, agg.Tanks = 5000, 500 // clearly favored
	agg.Agents = 50
	agg.Gold = 1_000_000
	vic.Morale = 100
	beforeLand, beforeAgents, beforeGold := vic.Land, agg.Agents, agg.Gold

	w.aiWageWar(agg)

	if vic.Land >= beforeLand {
		t.Fatalf("precondition: the attack should still have happened, land %d->%d", beforeLand, vic.Land)
	}
	if len(w.CovertQueue) != 0 {
		t.Errorf("the war path queued %d covert operations, want 0", len(w.CovertQueue))
	}
	if agg.Agents != beforeAgents || agg.Gold != beforeGold {
		t.Errorf("the war path spent covert resources: agents %d->%d, gold %d->%d",
			beforeAgents, agg.Agents, beforeGold, agg.Gold)
	}
	if vic.Morale != 100 {
		t.Errorf("the target's morale moved before the battle: %d", vic.Morale)
	}
}

// Expansion must not collapse the moment New Realm Protection lapses. Two AIs
// identical except for Protection (one shielded, one exposed), both food-healthy
// and budget-limited, should buy the SAME amount of land in a turn: the exposed
// one additionally funds a defensive force, but that must come out of what's left
// AFTER expansion, not out of the expansion budget. Regression guard for the
// "strong first day, stalls afterward" behavior — the AI was skimming half its
// gold for military before the land step, starving the compounding land engine
// right when protection ended.
func TestAIExpansionSurvivesProtectionLapse(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	build := func(owner string, protection int) *Empire {
		e := w.AddHuman(owner, owner)
		e.AISkill = AISkillSharp                // no dull throttle
		e.AIProfile = AIProfileDiplomat         // non-aggressor: no agent buys to muddy the compare
		e.Regions = RegionMix{Agricultural: 50} // food-healthy: reaches the land step
		e.syncLand()
		e.People = 1000
		e.Food = 1_000_000
		e.Gold = 500_000 // below the per-turn region cap, so the budget (not the cap) sets land bought
		e.Protection = protection
		e.Investments = nil
		return e
	}
	protected := build("prot", 20) // shielded: skips military, all surplus to land
	exposed := build("expo", 0)    // out of protection: also builds a force
	protBefore, expoBefore := protected.Land, exposed.Land

	w.aiManageEconomy(protected)
	w.aiManageEconomy(exposed)

	protBought, expoBought := protected.Land-protBefore, exposed.Land-expoBefore
	if protBought <= 0 {
		t.Fatalf("precondition: protected AI should expand, bought %d", protBought)
	}
	if expoBought < protBought {
		t.Errorf("expansion collapsed when protection lapsed: protected bought %d, exposed bought %d "+
			"(exposed should expand at least as much, funding military from the remainder)",
			protBought, expoBought)
	}
}

// A dull-skill AI throttles its land-buying, so it expands less than a sharp one
// from the same position (both still expand). Two tiers give a game a mix of
// strong and weak rivals.
func TestAIDullExpandsLessThanSharp(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	build := func(skill string) *Empire {
		e := w.AddHuman(skill, skill)
		e.AISkill = skill
		e.Regions = RegionMix{Agricultural: 50} // food-healthy: goes straight to land
		e.syncLand()
		e.People = 1000
		e.Food = 1_000_000
		e.Gold = 500_000  // budget-limited (below the per-turn region cap), so the throttle shows
		e.Protection = 20 // under protection: expand, no military spend
		e.Investments = nil
		return e
	}
	sharp, dull := build(AISkillSharp), build(AISkillDull)
	sharpBefore, dullBefore := sharp.Land, dull.Land
	w.aiManageEconomy(sharp)
	w.aiManageEconomy(dull)
	sharpBought, dullBought := sharp.Land-sharpBefore, dull.Land-dullBefore
	if dullBought <= 0 {
		t.Errorf("dull AI should still expand, bought %d", dullBought)
	}
	if dullBought >= sharpBought {
		t.Errorf("dull AI should expand less than sharp: dull bought %d, sharp bought %d", dullBought, sharpBought)
	}
}

// A Max Tax Rate of 0 held every player to 0% while the AI went on taxing at
// its normal rate, because aiSetTax read 0 as "no cap configured" (#203). Zero
// is a ceiling of zero for both sides.
func TestAIObeysAZeroTaxCeiling(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxTaxRate = 0
	w := NewWorldSeed(cfg, 1)
	ai := w.AddHuman("ai", "AI")
	ai.AIProfile = AIProfileAggressor
	ai.Tax = 25 // a rate to be pulled DOWN, so a no-op would fail rather than pass
	w.aiSetTax(ai)
	if ai.Tax != 0 {
		t.Errorf("AI taxed at %d%% under a Max Tax Rate of 0", ai.Tax)
	}
	// The ceiling still binds where it is not zero, and still lets a lower rate be.
	w.Config.MaxTaxRate = 10
	w.aiSetTax(ai)
	if ai.Tax != 10 {
		t.Errorf("AI taxed at %d%% under a Max Tax Rate of 10, want the ceiling", ai.Tax)
	}
}

// Pins the food-shortage branch of aiManageEconomy: it buys AGRICULTURAL land,
// through BuyRegions, so it pays the climbing holdings-based price and lands in
// RegionsBoughtThisTurn. Agricultural is what separates it from the ordinary
// expansion that runs next — aiNextRegionType never picks that type.
func TestAIBuysFoodLandAtTheClimbingPrice(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	e := w.AddHuman("ai", "Hungry")
	e.AIProfile = AIProfileAggressor
	e.Regions = RegionMix{Urban: 5000} // big, and produces no food
	e.syncLand()
	e.Protection = 0
	// A populace far past what the land feeds, so the shortfall asks for more
	// regions than AIAgriBuyMax, and gold for only a fraction of that cap —
	// which puts both clamps in the path rather than just the first one.
	e.People = 3_000_000
	// Stocked past the food buffer so step 1 buys nothing and the gold spent
	// below is land alone; production still cannot cover consumption, which is
	// what sends it to the land-buying branch.
	e.Food = w.FoodDue(e) * AIFoodBufferTurns * 2
	e.LandAvailable = 10_000
	e.Gold = 7_000_000

	// Drive the economy step directly: routing through aiPlay leaves whether
	// this branch runs to the seed, and a test that skips proves nothing.
	if w.FoodGrown(e) >= w.FoodDue(e) {
		t.Fatalf("fixture is not in food shortage: grows %d, owes %d", w.FoodGrown(e), w.FoodDue(e))
	}
	shortfall := (w.FoodDue(e)-w.FoodGrown(e))/FoodAgriBase + 1
	afford := w.MaxAffordableRegions(e)
	if shortfall <= AIAgriBuyMax {
		t.Fatalf("fixture leaves the AIAgriBuyMax clamp unexercised: shortfall is %d regions, cap %d", shortfall, AIAgriBuyMax)
	}
	if afford <= 0 || afford >= AIAgriBuyMax {
		t.Fatalf("fixture leaves the affordability clamp unexercised: affords %d of %d", afford, AIAgriBuyMax)
	}
	goldBefore, landBefore := e.Gold, e.Land
	w.aiManageEconomy(e)

	bought := e.Land - landBefore
	if bought <= 0 {
		t.Fatalf("a starving baron with %d gold bought no land", goldBefore)
	}
	if e.Regions.Agricultural != bought {
		t.Fatalf("bought %d regions but %d are Agricultural — this is ordinary expansion, not the food branch",
			bought, e.Regions.Agricultural)
	}
	if bought != afford {
		t.Errorf("bought %d regions, want the %d it could afford", bought, afford)
	}
	spent := goldBefore - e.Gold
	// The flat-price bug would have charged about RegionPriceBase per region.
	// At 5,000 regions the real climb is orders of magnitude above that.
	cheapest := int64(bought) * int64(RegionPriceBase) * 2
	if spent < cheapest {
		t.Errorf("bought %d regions for %d gold — a flat price, not the climbing one (%d+ expected)",
			bought, spent, cheapest)
	}
	if e.RegionsBoughtThisTurn < bought {
		t.Errorf("bought %d regions but RegionsBoughtThisTurn is %d — the per-turn cap cannot see them",
			bought, e.RegionsBoughtThisTurn)
	}
}

// Max Local Attacks/Day binds a computer baron as it binds a player, and an
// attack it makes is counted against it.
func TestAIObeysMaxLocalAttacks(t *testing.T) {
	w, agg, vic := warWorld(t)
	w.Config.MaxLocalAttacks = 1
	agg.Troopers, agg.Tanks = 5000, 500
	before := vic.Land

	w.aiWageWar(agg)
	if vic.Land >= before || agg.LocalAttacksToday != 1 {
		t.Fatalf("first attack: land %d -> %d, LocalAttacksToday %d; want an attack counted once", before, vic.Land, agg.LocalAttacksToday)
	}
	after := vic.Land
	w.aiWageWar(agg)
	if vic.Land != after {
		t.Errorf("a computer baron past its daily limit attacked again: land %d -> %d", after, vic.Land)
	}
}

// A computer baron with idle gold invests what the maturity date still holds,
// rather than nothing, when the date is nearly full.
func TestAIInvestsWhatTheDateHolds(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	e := w.AddHuman("ai", "Aitopia")
	e.Gold = 900_000_000
	e.Investments = []Investment{{Amount: 1, Return: MaxReturnsPerDate - 1_000_000, MaturesDay: w.GameDay + MinInvestDays}}
	room := w.MaxInvestPrincipal(e, MinInvestDays)
	if room <= 0 {
		t.Fatalf("test setup: no room left on the date (%d)", room)
	}

	w.aiInvestIdle(e)

	if len(e.Investments) != 2 {
		t.Fatalf("no investment was made; the date still held %d", room)
	}
	if got := e.Investments[1].Amount; got <= 0 || got > room {
		t.Errorf("invested %d, want 1..%d", got, room)
	}
}

func TestAILocalAttacksCappedPerDay(t *testing.T) {
	w, agg, vic := warWorld(t)
	vic.Regions = RegionMix{Desert: 400} // enough land that no attack runs into the capture floor
	vic.syncLand()
	w.Config.IdleDaysRemove = 0 // maintenance would erase these never-played test realms
	agg.Troopers, agg.Tanks = 50000, 5000
	for i := 0; i < AIMaxLocalAttacksPerDay+4; i++ {
		w.aiWageWar(agg)
	}
	if agg.LocalAttacksToday != AIMaxLocalAttacksPerDay || w.BattlesTotal != AIMaxLocalAttacksPerDay {
		t.Fatalf("day 1: counter %d, battles %d, want %d each",
			agg.LocalAttacksToday, w.BattlesTotal, AIMaxLocalAttacksPerDay)
	}
	w.DailyMaintenance("2026-09-01")
	w.DailyMaintenance("2026-09-02")
	if agg.LocalAttacksToday != 0 {
		t.Fatalf("counter should reset with the day, got %d", agg.LocalAttacksToday)
	}
	before := w.BattlesTotal
	w.aiWageWar(agg)
	if w.BattlesTotal != before+1 || agg.LocalAttacksToday != 1 {
		t.Errorf("day 2: battles %d -> %d, counter %d, want one more attack",
			before, w.BattlesTotal, agg.LocalAttacksToday)
	}
}

func TestAISysopLocalCapLowerThanAIsWins(t *testing.T) {
	w, agg, _ := warWorld(t)
	w.Config.MaxLocalAttacks = 1
	agg.Troopers, agg.Tanks = 50000, 5000
	for i := 0; i < 4; i++ {
		w.aiWageWar(agg)
	}
	if agg.LocalAttacksToday != 1 {
		t.Errorf("counter %d, want 1 under a sysop cap of 1", agg.LocalAttacksToday)
	}
}

// aiTurnWhere sets e's turn to the first one on which the AI's draw for salt
// comes in under pct, so a chance-gated step can be tested deterministically.
func aiTurnWhere(t *testing.T, w *World, e *Empire, salt, pct int) {
	t.Helper()
	for turn := range 1000 {
		e.TurnsPlayed = turn
		if w.aiDraw(e, salt, 100) < pct {
			return
		}
	}
	t.Fatalf("no turn in 1000 draws under %d%% for salt %d", pct, salt)
}

// An aggressor may attack its own Full Defense Alliance partner, paying the
// oath-breaker's price, when it has no other realm to fight.
func TestAIAggressorBreaksAnAllianceToAttack(t *testing.T) {
	w, agg, vic := warWorld(t)
	agg.Troopers, agg.Tanks = 5000, 500
	w.setRelation(agg.Name, vic.Name, fullDefenseAlliance)
	aiTurnWhere(t, w, agg, 95, AIBreachPct)
	before := vic.Land

	w.aiWageWar(agg)

	if w.AreAllied(agg, vic) {
		t.Error("the alliance survived the attack")
	}
	if vic.Land >= before {
		t.Errorf("no land taken: %d -> %d", before, vic.Land)
	}
}

// With no regular attack open to it, an aggressor that can spare the gold buys
// a missile.
func TestAIAggressorFiresAMissile(t *testing.T) {
	w, agg, _ := warWorld(t)
	agg.Troopers, agg.Tanks, agg.Jets, agg.Bombers = 0, 0, 0, 0 // nothing to attack with
	agg.Gold = 10_000_000_000
	aiTurnWhere(t, w, agg, 96, AIStrikePct)
	gold := agg.Gold

	w.aiWageWar(agg)

	if agg.Gold >= gold {
		t.Fatal("no missile was bought")
	}
	if agg.LocalAttacksToday != 1 {
		t.Errorf("the strike counted as %d attacks, want 1", agg.LocalAttacksToday)
	}
}

// A diplomat never attacks a realm, but it raids a pirate faction it can beat.
func TestAIDiplomatRaidsPirates(t *testing.T) {
	w, dip, _ := warWorld(t)
	dip.AIProfile = AIProfileDiplomat
	dip.Troopers, dip.Tanks = 100_000, 50_000
	loot := 0
	for _, p := range w.Pirates {
		loot += p.LootTroopers + p.LootTanks + p.LootTurrets
	}
	if loot == 0 {
		t.Fatal("the pirates hold nothing to raid")
	}

	w.aiWageWar(dip)

	after := 0
	for _, p := range w.Pirates {
		after += p.LootTroopers + p.LootTanks + p.LootTurrets
	}
	if after >= loot || dip.LocalAttacksToday != 1 {
		t.Errorf("pirate holdings %d -> %d, attacks %d; want a raid", loot, after, dip.LocalAttacksToday)
	}
}

// A faction stripped of its defenders still holds gold. Scaling the force to
// the margin over a Defense of 0 would commit nothing and lose; the raid must
// send enough to win.
func TestAIRaidsADefenselessFactionWithEnoughToWin(t *testing.T) {
	w, dip, _ := warWorld(t)
	dip.AIProfile = AIProfileDiplomat
	dip.Troopers, dip.Tanks = 1_000, 100
	for i := range w.Pirates {
		p := &w.Pirates[i]
		p.LootTroopers, p.LootTanks, p.LootTurrets, p.Gold = 0, 0, 0, 900_000
	}
	gold := dip.Gold

	w.aiWageWar(dip)

	if dip.Gold <= gold {
		t.Errorf("gold %d -> %d; want the raid won and the loot taken", gold, dip.Gold)
	}
}
