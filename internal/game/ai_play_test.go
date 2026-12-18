package game

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

// Diplomats never attack (#71): their budget goes to defense instead, so they
// are passive by choice rather than by hoarding offense they never use.
func TestAIWarMarginByProfile(t *testing.T) {
	if got := aiWarMargin(AIProfileDiplomat); got != 0 {
		t.Errorf("a diplomat should never attack, got margin %d", got)
	}
	if aiWarMargin(AIProfileBalanced) <= aiWarMargin(AIProfileAggressor) {
		t.Error("a balanced realm should need a bigger edge than an aggressor before striking")
	}
}

// Every profile's five shares must sum to 100, or the AI silently spends less
// than its military budget.
func TestAIForceSharesSumTo100(t *testing.T) {
	for _, p := range []string{AIProfileDiplomat, AIProfileBalanced, AIProfileAggressor} {
		m := aiForceShares(p)
		if sum := m.trooper + m.turret + m.tank + m.jet + m.agent; sum != 100 {
			t.Errorf("%s shares sum to %d, want 100", p, sum)
		}
	}
	// A diplomat buys defense; an aggressor buys punch.
	if aiForceShares(AIProfileDiplomat).turret <= aiForceShares(AIProfileAggressor).turret {
		t.Error("a diplomat should buy more turret defense than an aggressor")
	}
	if aiForceShares(AIProfileAggressor).tank <= aiForceShares(AIProfileDiplomat).tank {
		t.Error("an aggressor should buy more tanks than a diplomat")
	}
}

// Jets cannot reach a battle without carriers, so the AI must buy the lift for
// the jets it holds (#72). Before this it bought none and its seeded jets were
// inert for the life of the realm.
func TestAIBuysCarriersForItsJets(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	e := w.AddHuman("me", "Mine")
	e.Jets, e.Carriers, e.Gold = 450, 0, 100_000_000

	w.aiBuyCarriers(e)

	want := (450 + JetsPerCarrier - 1) / JetsPerCarrier
	if e.Carriers != want {
		t.Errorf("carriers for 450 jets: want %d, got %d", want, e.Carriers)
	}
	if FullForce(e).Jets != 450 {
		t.Errorf("all 450 jets should be committable, got %d", FullForce(e).Jets)
	}
	// It must not keep buying hulls it does not need.
	before := e.Carriers
	w.aiBuyCarriers(e)
	if e.Carriers != before {
		t.Errorf("carriers over-bought: %d -> %d", before, e.Carriers)
	}
}

// The AI must not stockpile agents without bound (#57): as a flat share of the
// military budget they compounded into six-figure hoards on a large realm.
func TestAIAgentStockpileIsCapped(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	e := w.AddHuman("me", "Mine")
	e.AIProfile = AIProfileAggressor
	e.Regions = RegionMix{Coastal: 100}
	e.syncLand()
	e.Agents = e.Land * AIAgentsPerRegion // already at the cap
	e.Gold = 1_000_000_000

	before := e.Agents
	w.aiBuildForces(e)
	if e.Agents != before {
		t.Errorf("agents should stop at the cap: %d -> %d", before, e.Agents)
	}
}

// The AI sets its tax rate from the support model rather than sitting on the
// starting rate forever (#73), and backs off when support slips.
func TestAISetTaxRespondsToSupport(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	sharp := w.AddHuman("s", "Sharp")
	sharp.AISkill, sharp.Support = AISkillSharp, 100
	w.aiSetTax(sharp)
	if sharp.Tax != AITaxSharp {
		t.Errorf("a healthy sharp baron should tax at %d, got %d", AITaxSharp, sharp.Tax)
	}
	if sharp.Tax >= SupportTaxNeutral {
		t.Errorf("the chosen rate must stay under the neutral rate to keep gaining support, got %d", sharp.Tax)
	}

	dull := w.AddHuman("d", "Dull")
	dull.AISkill, dull.Support = AISkillDull, 100
	w.aiSetTax(dull)
	if dull.Tax >= sharp.Tax {
		t.Errorf("a dull baron should under-tax a sharp one: dull %d, sharp %d", dull.Tax, sharp.Tax)
	}

	sharp.Support = AISupportFloor - 1
	w.aiSetTax(sharp)
	if sharp.Tax != AITaxRecover || sharp.Tax >= LowTaxBonusBelow {
		t.Errorf("an unpopular realm should drop under the low-tax buy-back rate, got %d", sharp.Tax)
	}
}

// A realm may only buy land its Daily Land Creation allowance covers, and the
// purchase draws that allowance down (BRE.OVR 0x12D30 / 0x12EF9).
func TestLandAllowanceLimitsPurchases(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxRegions = 100000 // isolate the allowance from the per-turn buy cap
	w := NewWorldSeed(cfg, 1)
	e := w.AddHuman("me", "Mine")
	e.Gold = 1_000_000_000
	e.LandAvailable = 10

	if err := w.BuyRegions(e, &e.Regions.Coastal, 11); err != ErrNoLand {
		t.Errorf("buying past the allowance should fail with ErrNoLand, got %v", err)
	}
	if err := w.BuyRegions(e, &e.Regions.Coastal, 10); err != nil {
		t.Fatalf("buying exactly the allowance should succeed, got %v", err)
	}
	if e.LandAvailable != 0 {
		t.Errorf("allowance should be spent down to 0, got %d", e.LandAvailable)
	}
	if err := w.BuyRegions(e, &e.Regions.Coastal, 1); err != ErrNoLand {
		t.Errorf("an exhausted allowance should refuse further land, got %v", err)
	}
}

// Daily Land Creation tops every living realm's allowance up each day, which is
// what makes the config field mean something.
func TestDailyLandCreationTopsUpAllowance(t *testing.T) {
	cfg := DefaultConfig()
	w := NewWorldSeed(cfg, 1)
	e := w.AddHuman("me", "Mine")
	e.LandAvailable = 0
	w.LastMaintDate = "2026-07-31"

	w.DailyMaintenance("2026-08-01")

	if e.LandAvailable < cfg.LandPerDay {
		t.Errorf("a day of maintenance should grant %d land, got %d", cfg.LandPerDay, e.LandAvailable)
	}
}

// The AI runs covert operations of its own accord, not just one demoralize
// immediately before an attack (#57).
func TestAIAggressorRunsCovertOps(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	a := w.AddHuman("a", "Aggressor")
	a.AIProfile, a.Agents, a.Gold, a.Protection = AIProfileAggressor, 50, 1_000_000_000, 0
	a.Regions = RegionMix{Coastal: 500}
	a.syncLand()
	victim := w.AddHuman("v", "Victim")
	victim.Regions = RegionMix{Coastal: 10}
	victim.syncLand()
	victim.Protection, victim.Support = 0, 100

	// Drive several turns' worth of the chance gate so the op fires.
	fired := false
	for day := 0; day < 40 && !fired; day++ {
		w.GameDay = day
		before := victim.Support
		w.aiCovertOps(a)
		w.resolveCovertQueue() // the AI queues like a player; the effect lands at maintenance
		if victim.Support != before || len(victim.Events) > 0 {
			fired = true
		}
	}
	if !fired {
		t.Error("an aggressor with agents and gold never ran a covert op across 40 turns")
	}
}

// Covert targets are never treaty partners: an AI that knifes its own allies
// makes diplomacy meaningless.
func TestAICovertSparesAllies(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	a := w.AddHuman("a", "Aggressor")
	a.AIProfile = AIProfileAggressor
	ally := w.AddHuman("b", "Ally")
	ally.Protection = 0
	w.ProposeTreaty(a, ally, "Full Defense Alliance")
	w.AcceptTreaty(ally, a.Name, "Full Defense Alliance")
	if !w.HasTreaty(a, ally, "Full Defense Alliance") {
		t.Fatal("test setup: the defense pact did not form")
	}

	if got := w.aiCovertTarget(a); got == ally {
		t.Error("an AI should not run covert ops against its own defense-pact partner")
	}
}

// A pair of empires holds exactly ONE relation, matching BRE's enum (#88).
// Forming a new one replaces whatever stood before, so diplomacy is a choice
// rather than an accumulation.
func TestOneRelationPerPair(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	a := w.AddHuman("a", "Alpha")
	b := w.AddHuman("b", "Beta")

	form := func(ttype string) {
		w.ProposeTreaty(a, b, ttype)
		if !w.AcceptTreaty(b, a.Name, ttype) {
			t.Fatalf("setup: %s was not accepted", ttype)
		}
	}
	form("Full Defense Alliance")
	if !w.AreAllied(a, b) {
		t.Fatal("setup: the defense alliance did not take effect")
	}

	form("Tariff Trade Agreement")
	if got := w.TreatiesBetween(a, b); len(got) != 1 || got[0] != "Tariff Trade Agreement" {
		t.Errorf("a second pact should replace the first, got %v", got)
	}
	if w.AreAllied(a, b) {
		t.Error("trading away a defense alliance should end it")
	}
}

// Attacking a realm you hold a pact with tears the pact up, leaves the pair with
// NO relation, and charges the breaker a quarter of both support and morale.
// Golden literals, not the constants: 90 and 80 kept at three quarters are 66
// and 60 (the truncation is on the divide, so 90/4*3 is 66, not 67).
func TestAttackingAPartnerBreachesAndCostsSupportAndMorale(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	a := w.AddHuman("a", "Alpha")
	b := w.AddHuman("b", "Beta")
	w.ProposeTreaty(a, b, "Tariff Trade Agreement")
	w.AcceptTreaty(b, a.Name, "Tariff Trade Agreement")
	a.Support, a.Morale, a.Protection, b.Protection = 90, 80, 0, 0
	// An overwhelming attacker, so the battle is won: a LOST attack costs morale
	// of its own (LostAttackMorale*), which is not what this test measures.
	a.Troopers = 50_000_000
	b.Troopers, b.Turrets, b.Tanks, b.Jets = 10, 0, 0, 0

	w.Attack(a, b, FullForce(a))

	if got := w.Relation(a, b); got != "" {
		t.Errorf("a breached pact should leave no relation, got %q", got)
	}
	if a.Support != 66 {
		t.Errorf("breaching a pact should cost a quarter of support: 90 -> %d, want 66", a.Support)
	}
	if a.Morale != 60 {
		t.Errorf("breaching a pact should cost a quarter of morale: 80 -> %d, want 60", a.Morale)
	}
	// Attacking a realm you had no pact with is not a breach.
	c := w.AddHuman("c", "Gamma")
	c.Protection = 0
	c.Troopers, c.Turrets, c.Tanks, c.Jets = 10, 0, 0, 0
	a.Support, a.Morale = 90, 80
	w.Attack(a, c, FullForce(a))
	if a.Support != 90 || a.Morale != 80 {
		t.Errorf("attacking a non-partner is no breach, 90/80 -> %d/%d", a.Support, a.Morale)
	}
}

// A save written before #88 could stack several relations on one pair; loading
// must collapse each pair to a single one.
func TestEnsureTreatiesCollapsesStackedPairs(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	w.Treaties = []Treaty{
		{Type: "Full Defense Alliance", A: "Alpha", B: "Beta"},
		{Type: "Tariff Trade Agreement", A: "Alpha", B: "Beta"},
		{Type: "Free Trade Agreement", A: "Alpha", B: "Gamma"},
	}

	w.EnsureTreaties()

	if len(w.Treaties) != 2 {
		t.Fatalf("want one relation per pair (2 pairs), got %v", w.Treaties)
	}
	for _, tr := range w.Treaties {
		if tr.A == "Alpha" && tr.B == "Beta" && tr.Type != "Tariff Trade Agreement" {
			t.Errorf("the last recorded relation should win, got %q", tr.Type)
		}
	}
}

// The AI builds a mixed realm rather than buying one region type forever. It
// used to buy only Coastal, ending a 30-day game at ~99% Coastal with zero
// Industrial and only its five starting Mountains.
func TestAIRegionSharesSumTo100(t *testing.T) {
	for _, p := range []string{AIProfileDiplomat, AIProfileBalanced, AIProfileAggressor} {
		m := aiRegionShares(p)
		if sum := m.coastal + m.desert + m.mountain + m.industrial + m.river; sum != 100 {
			t.Errorf("%s region shares sum to %d, want 100", p, sum)
		}
	}
	if aiRegionShares(AIProfileAggressor).industrial <= aiRegionShares(AIProfileDiplomat).industrial {
		t.Error("an aggressor should build more industry than a diplomat: it manufactures its army")
	}
	// Mountain targets should not overshoot the industry-boost cap, which tops out
	// at Mountain/Total = MountainIndustryCapPct-100 over MountainIndustryNum*100.
	capShare := (MountainIndustryCapPct - 100) / MountainIndustryNum
	for _, p := range []string{AIProfileDiplomat, AIProfileBalanced, AIProfileAggressor} {
		if got := aiRegionShares(p).mountain; got > capShare+2 {
			t.Errorf("%s targets %d%% mountain, past the ~%d%% where the boost caps", p, got, capShare)
		}
	}
}

// The AI buys whichever type it is furthest short of, so a realm of nothing but
// Coastal expands into something else next.
func TestAIBuysTheTypeItIsShortOf(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	e := w.AddHuman("me", "Mine")
	e.AIProfile = AIProfileAggressor
	e.Regions = RegionMix{Coastal: 1000}
	e.syncLand()

	if got := e.aiNextRegionType(); got == &e.Regions.Coastal {
		t.Error("an all-Coastal realm should buy something other than Coastal next")
	}
	// Industry is the aggressor's largest target, so it should be first in line.
	if got := e.aiNextRegionType(); got != &e.Regions.Industrial {
		t.Error("an aggressor short of everything should buy Industrial first")
	}
}

// While the shop sells carriers, industry must not build them: aiBuyCarriers buys exactly the lift
// the jets need. BRE's even 15% default built roughly one carrier per twelve
// jets when one per hundred is needed.
func TestAIProductionBuildsNoCarriersWhileTheShopSells(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	for _, p := range []string{AIProfileDiplomat, AIProfileBalanced, AIProfileAggressor} {
		e := w.AddHuman("h"+p, "Realm "+p)
		e.AIProfile = p
		w.aiSetProduction(e)
		if e.ProdCarriers != 0 {
			t.Errorf("%s allocates %d%% to carriers; aiBuyCarriers owns that", p, e.ProdCarriers)
		}
		sum := e.ProdTroopers + e.ProdJets + e.ProdTurrets + e.ProdBombers + e.ProdTanks + e.ProdCarriers
		if sum > 100 {
			t.Errorf("%s allocates %d%% of industry, over 100", p, sum)
		}
		if sum == 100 {
			t.Errorf("%s leaves nothing for industrial gold", p)
		}
	}
}

// A realm that a rival can beat shifts to defense; skill decides how early it
// notices. A dull baron waits until the rival is several times stronger.
func TestAIThreatResponseBySkill(t *testing.T) {
	mk := func(skill string) (*World, *Empire, *Empire) {
		w := NewWorldSeed(DefaultConfig(), 1)
		me := w.AddHuman("me", "Mine")
		me.AISkill, me.Troopers, me.Turrets, me.Tanks = skill, 0, 0, 0
		me.Regions = RegionMix{Coastal: 10}
		me.syncLand()
		bully := w.AddHuman("b", "Bully")
		bully.Troopers = 1
		return w, me, bully
	}
	// A rival just strong enough to win: the sharp baron sees it, the dull one not.
	w, sharp, bully := mk(AISkillSharp)
	bully.Troopers = int(w.effectiveDefense(sharp) + 1)
	if !w.aiUnderThreat(sharp) {
		t.Error("a sharp baron should react as soon as a rival can beat it")
	}
	w2, dull, bully2 := mk(AISkillDull)
	bully2.Troopers = int(w2.effectiveDefense(dull) + 1)
	if w2.aiUnderThreat(dull) {
		t.Error("a dull baron should not yet react to a rival only just ahead")
	}
	bully2.Troopers = int(w2.effectiveDefense(dull)*AIDullThreatFactor + 1)
	if !w2.aiUnderThreat(dull) {
		t.Error("a dull baron should react once badly outgunned")
	}

	// An ally is never a threat, or defense pacts would be pointless.
	w3, e, ally := mk(AISkillSharp)
	ally.Troopers = int(w3.effectiveDefense(e) * 100)
	w3.ProposeTreaty(e, ally, "Full Defense Alliance")
	w3.AcceptTreaty(ally, e.Name, "Full Defense Alliance")
	if w3.aiUnderThreat(e) {
		t.Error("a defense-pact partner should not count as a threat")
	}
}

// Jets lost in battle strand their carriers, which keep drawing maintenance and
// lift nothing. The AI sells the surplus back.
func TestAISellsIdleCarriers(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	e := w.AddHuman("me", "Mine")
	e.Jets, e.Carriers, e.Gold = 0, 50, 0

	w.aiSellIdleCarriers(e)

	if e.Carriers != 0 {
		t.Errorf("carriers with no jets are useless; want 0 kept, got %d", e.Carriers)
	}
	if e.Gold <= 0 {
		t.Error("selling the surplus should return gold")
	}
	// It must keep the lift the jets it still has need.
	e.Jets, e.Carriers = 150, 10
	w.aiSellIdleCarriers(e)
	if want := (150 + JetsPerCarrier - 1) / JetsPerCarrier; e.Carriers != want {
		t.Errorf("should keep %d carriers for 150 jets, kept %d", want, e.Carriers)
	}
}

// Exercises the real call path: a threatened realm going through aiBuildForces
// must come out turret-heavy. The unit tests above call aiUnderThreat directly,
// so they kept passing when the call site in aiBuildForces was accidentally
// reverted and the behavior became unreachable from actual play.
func TestThreatResponseReachesBuildForces(t *testing.T) {
	build := func(threatened bool) *Empire {
		w := NewWorldSeed(DefaultConfig(), 1)
		e := w.AddHuman("me", "Mine")
		e.AIProfile, e.AISkill = AIProfileAggressor, AISkillSharp
		e.Regions = RegionMix{Coastal: 50}
		e.syncLand()
		e.Troopers, e.Turrets, e.Tanks, e.Jets = 0, 0, 0, 0
		e.Gold = 50_000_000
		bully := w.AddHuman("b", "Bully")
		if threatened {
			bully.Troopers = int(w.effectiveDefense(e) * 10)
		} else {
			bully.Troopers = 0
		}
		w.aiBuildForces(e)
		return e
	}
	calm, scared := build(false), build(true)
	if scared.Turrets <= calm.Turrets {
		t.Errorf("a threatened aggressor should buy more turrets: calm %d, threatened %d", calm.Turrets, scared.Turrets)
	}
	if scared.Tanks >= calm.Tanks {
		t.Errorf("a threatened aggressor should buy fewer tanks: calm %d, threatened %d", calm.Tanks, scared.Tanks)
	}
}

// A winning AI allocates the land it captures into the type it is short of,
// the way a human does at the capture prompt, rather than inheriting whatever
// mix the loser happened to hold.
func TestAIAllocatesCapturedLand(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	a := w.AddHuman("a", "Attacker")
	a.AIProfile, a.AISkill = AIProfileAggressor, AISkillSharp
	a.Protection, a.Gold = 0, 10_000_000
	a.Regions = RegionMix{Coastal: 400} // nothing but Coastal: short of industry
	a.syncLand()
	a.Troopers, a.Tanks = 500_000, 200_000

	d := w.AddHuman("d", "Defender")
	d.Protection = 0
	d.Regions = RegionMix{Desert: 300} // the loser holds only Desert
	d.syncLand()
	d.Troopers, d.Turrets, d.Tanks = 1, 0, 0

	beforeIndustrial, beforeDesert := a.Regions.Industrial, a.Regions.Desert
	w.aiWageWar(a)

	if a.Regions.Industrial <= beforeIndustrial {
		t.Errorf("captured land should go where the realm is short (Industrial), got %d -> %d",
			beforeIndustrial, a.Regions.Industrial)
	}
	if a.Regions.Desert != beforeDesert {
		t.Errorf("the attacker should not simply inherit the loser's Desert: %d -> %d",
			beforeDesert, a.Regions.Desert)
	}
}

// --- AI economic levers (#69): market, loans, region rebalancing ---

// TestAIBuysBelowShopPrice: the AI ignored the general market entirely, so a
// human's listings never sold and it paid shop price for stock it could get
// cheaper. It should take a clearly-undercut listing.
func TestAIBuysBelowShopPrice(t *testing.T) {
	cfg := DefaultConfig()
	w := NewWorldSeed(cfg, 1)
	seller := w.AddHuman("seller", "Sellville")
	seller.Protection, seller.Troopers = 0, 5000
	ai := w.AddAIEmpires(1)
	_ = ai
	bot := w.Empires[len(w.Empires)-1]
	bot.Protection, bot.Gold = 0, 10_000_000
	before := bot.Troopers

	cheap := w.UnitPrice(bot, Trooper) / 2 // well under the discount threshold
	if err := w.SetMarketListing(seller, "Trooper", 1000, cheap); err != nil {
		t.Fatalf("list: %v", err)
	}
	w.aiShopMarket(bot)

	if bot.Troopers <= before {
		t.Errorf("the AI should buy troopers listed at half the shop price (had %d, now %d)", before, bot.Troopers)
	}
	if w.MarketForSale(seller.Name, "Trooper") == 1000 {
		t.Error("the seller's listing should have been drawn down")
	}
}

// It must NOT buy a listing priced at or above the shop — that is strictly worse
// than the shop, and buying it would make the market a trap for the AI.
func TestAIIgnoresOverpricedListings(t *testing.T) {
	cfg := DefaultConfig()
	w := NewWorldSeed(cfg, 1)
	seller := w.AddHuman("seller", "Sellville")
	seller.Troopers = 5000
	w.AddAIEmpires(1)
	bot := w.Empires[len(w.Empires)-1]
	bot.Protection, bot.Gold = 0, 10_000_000
	before := bot.Troopers

	w.SetMarketListing(seller, "Trooper", 1000, w.UnitPrice(bot, Trooper)*2)
	w.aiShopMarket(bot)

	if bot.Troopers != before {
		t.Errorf("the AI must not pay above shop price on the market (had %d, now %d)", before, bot.Troopers)
	}
}

// TestAIBorrowsToCoverShortfall: rather than eat desertion and revolts, the AI
// takes a short loan when it cannot meet the turn's maintenance.
func TestAIBorrowsToCoverShortfall(t *testing.T) {
	cfg := DefaultConfig()
	w := NewWorldSeed(cfg, 1)
	w.AddAIEmpires(1)
	bot := w.Empires[0]
	bot.Regions = RegionMix{Coastal: 500}
	bot.syncLand()
	bot.Gold = 0 // cannot pay a thing

	w.aiManageDebt(bot)

	if len(bot.Loans) == 0 {
		t.Fatal("a broke AI facing maintenance should borrow")
	}
	if bot.Gold <= 0 {
		t.Errorf("the loan should have credited gold, got %d", bot.Gold)
	}
	// It borrows what the ceiling allowed, which may not cover the whole bill:
	// LoanCeiling is 10 x net worth discounted by the term's compound factor, and
	// a region's net worth (12.5) is tiny beside its 913 upkeep, so a land-heavy
	// realm cannot borrow its way out entirely.
	// Partial cover still buys down the desertion/revolt penalty. (The ceiling
	// reads 0 afterward because the loan it just took is now outstanding.)
	if got, want := bot.Loans[0].Principal, bot.Gold; got != want {
		t.Errorf("gold %d should equal the %d borrowed", want, got)
	}
	if bot.Loans[0].Principal <= 0 {
		t.Error("borrowed nothing")
	}
}

// A solvent AI must not borrow — debt it does not need still compounds.
func TestAISolventDoesNotBorrow(t *testing.T) {
	cfg := DefaultConfig()
	w := NewWorldSeed(cfg, 1)
	w.AddAIEmpires(1)
	bot := w.Empires[0]
	bot.Gold = 100_000_000

	w.aiManageDebt(bot)

	if len(bot.Loans) != 0 {
		t.Error("a solvent AI should not take a loan")
	}
}

// TestAISellsRegionsWhenStarving: an AI whose population outgrew its farmland
// and which cannot afford more should convert surplus land into gold rather
// than starve holding it.
func TestAISellsRegionsWhenStarving(t *testing.T) {
	cfg := DefaultConfig()
	w := NewWorldSeed(cfg, 1)
	w.AddAIEmpires(1)
	bot := w.Empires[0]
	bot.Regions = RegionMix{Coastal: 400, Agricultural: 1}
	bot.syncLand()
	bot.People = 5_000_000
	bot.Gold = 0
	bot.LandAvailable = 100
	coastalBefore := bot.Regions.Coastal

	if w.FoodGrown(bot) >= bot.FoodUpkeep() {
		t.Fatal("test setup: the realm is not actually food-short")
	}
	w.aiRebalanceRegions(bot)

	if bot.Regions.Coastal >= coastalBefore {
		t.Errorf("a starving, broke AI should sell surplus regions (coastal %d -> %d)", coastalBefore, bot.Regions.Coastal)
	}
	if bot.Gold <= 0 {
		t.Errorf("selling regions should raise gold, got %d", bot.Gold)
	}
}

// A well-fed AI must not sell land — that would dismantle a healthy realm.
func TestAIWellFedKeepsItsRegions(t *testing.T) {
	cfg := DefaultConfig()
	w := NewWorldSeed(cfg, 1)
	w.AddAIEmpires(1)
	bot := w.Empires[0]
	bot.Regions = RegionMix{Coastal: 100, Agricultural: 200}
	bot.syncLand()
	bot.People = 1000
	before := bot.Regions.Coastal

	w.aiRebalanceRegions(bot)

	if bot.Regions.Coastal != before {
		t.Errorf("a well-fed AI must keep its regions (%d -> %d)", before, bot.Regions.Coastal)
	}
}

// TestGroundDownRealmsGetFinished guards the #87 balance fix: a realm beaten
// down must actually die, rather than rebuy land faster than attackers can take
// it and linger as a permanently-farmed "zombie".
//
// When #87 was filed, a bot-only probe ran 60 days with ~12 battles a day and
// eliminated NOBODY. What changed is not the capture rule (10% + a 15-region
// floor is BRE-verified and ratio-independent, so it is not a knob) but the
// cost of holding land: at 913 gold per region per turn, a stripped realm can
// no longer afford to rebuild, so the death spiral completes.
//
// SEVERAL seeds, deliberately. An earlier version of this test ran one seed and
// also asserted that no realm ground below 200 regions ever survived the 60
// days. That second claim is simply false — measured across 24 seeds it happens
// about 0.9 times per run, at both 15 and 20 turns of protection. The old test
// passed because seed 23 happens not to hit it, which came to light only when a
// protection-default change reshuffled the trajectory. A guard that holds on one
// seed is not measuring the property it names.
//
// So this asserts what is actually true and is what #87 was about: wars
// conclude. If it fails, the economy has drifted back to making conquest
// impossible.
func TestGroundDownRealmsGetFinished(t *testing.T) {
	const seeds = 8
	total := 0
	for seed := int64(1); seed <= seeds; seed++ {
		w := NewWorldSeed(DefaultConfig(), seed)
		w.AddAIEmpires(8)
		total += len(w.Empires)
		for d := 1; d <= 60; d++ {
			w.DailyMaintenance(fmt.Sprintf("2026-%02d-%02d", 8+d/28, 1+d%28))
		}
		for _, e := range w.Empires {
			if e.Alive {
				total--
			}
		}
	}
	// Measured 0.92 eliminations per run across 24 seeds, five of them at zero
	// (2026-12-18, once the barons took the Queen's refund). So one run at zero
	// is ordinary, and only all of them at zero is the #87 failure.
	if total == 0 {
		t.Errorf("%d 60-day runs eliminated nobody — wars cannot conclude again (#87)", seeds)
	}
}

// With Buy Military at No the AI buys no fighting units, as a player cannot.
// Agents are not one, so it still recruits them: that is the marker that the
// purchase step ran at all.
func TestAIBuysNoMilitaryWhenTheShopIsClosed(t *testing.T) {
	cfg := DefaultConfig()
	cfg.BuyMilitary = BuyNo
	w := NewWorldSeed(cfg, 1)
	e := w.AddHuman("me", "Mine")
	e.Protection, e.Gold, e.Agents = 0, 100_000_000, 0
	e.Jets, e.Carriers = 450, 0
	before := *e

	w.aiBuildForces(e)

	if e.Agents == 0 {
		t.Fatal("no agents recruited: the purchase step did not run")
	}
	for _, g := range MilitaryGoods {
		if got, was := *g.Count(e), *g.Count(&before); got != was {
			t.Errorf("%s: %d -> %d with Buy Military at No", g.Plural, was, got)
		}
	}
}

// The AI's food comes out of the planet's daily supply, so it can empty the
// shop for everyone and cannot buy past it.
func TestAIFoodBuyDrawsTheDailySupply(t *testing.T) {
	cfg := DefaultConfig()
	cfg.FoodUnlimited = false
	w := NewWorldSeed(cfg, 1)
	e := w.AddHuman("me", "Mine")
	e.Food, e.Gold = 0, 100_000_000
	w.FoodMarketSupply = 10

	w.aiBuyFood(e)

	if e.Food != 10 || w.FoodMarketSupply != 0 {
		t.Errorf("food %d, supply left %d; want 10 bought and 0 left", e.Food, w.FoodMarketSupply)
	}
}

// With the shop closed the AI cannot buy lift, so it builds it: an aggressor's
// 25% jet share needs ceil(25 x 1750 / (100 x 140)) = 4% on carriers.
func TestAIProductionBuildsCarriersWhenTheShopIsClosed(t *testing.T) {
	cfg := DefaultConfig()
	cfg.BuyMilitary = BuyNo
	w := NewWorldSeed(cfg, 1)
	e := w.AddHuman("me", "Mine")
	e.AIProfile = AIProfileAggressor

	w.aiSetProduction(e)

	if e.ProdJets != 25 || e.ProdCarriers != 4 {
		t.Errorf("jets %d%%, carriers %d%%; want 25%% and 4%%", e.ProdJets, e.ProdCarriers)
	}
}

// The AI pays the crown tax with its maintenance, as a player's Auto-Pay does.
// It skipped it entirely while its turn kept a copy of the player's sequence.
func TestAIPaysTheCrownTax(t *testing.T) {
	cfg := DefaultConfig()
	cfg.PlanetaryTaxRate = 5
	w := NewWorldSeed(cfg, 1)
	if w.AddAIEmpires(1) != 1 {
		t.Fatal("no AI baron seeded")
	}
	e := w.AIEmpires()[0]
	e.TurnsLeft = 1
	played := e.TurnsPlayed

	w.aiPlay("2026-12-18")

	if e.TurnsPlayed != played+1 {
		t.Fatalf("turns played %d -> %d: the AI's turn did not run", played, e.TurnsPlayed)
	}
	if w.RefundPool <= 0 {
		t.Errorf("refund pool %d after an AI turn; the crown tax was not paid", w.RefundPool)
	}
}

// A per-turn chance varies across one day's turns. The draw was keyed by the
// day alone, so a roll came out the same on every turn of the day.
func TestAIDrawVariesByTurn(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	e := w.AddHuman("me", "Mine")
	seen := map[int]bool{}
	for turn := range 15 {
		e.TurnsPlayed = turn
		seen[w.aiDraw(e, 91, 100)] = true
	}
	if len(seen) < 2 {
		t.Error("the draw came out the same on all 15 turns of a day")
	}
}

// Over enough turns an aggressor runs every covert operation a player can,
// spies included, so a test run with barons covers the whole covert menu.
func TestAIRunsEveryCovertOp(t *testing.T) {
	var buf bytes.Buffer
	AITrace = &buf
	defer func() { AITrace = nil }()
	w := NewWorldSeed(DefaultConfig(), 1)
	a := w.AddHuman("a", "Aggressor")
	a.AIProfile, a.Protection = AIProfileAggressor, 0
	a.Troopers, a.Tanks = 100_000, 50_000 // strong enough to demoralize
	v := w.AddHuman("v", "Victim")
	v.Protection = 0
	p := w.AddHuman("p", "Partner")
	w.setRelation(v.Name, p.Name, fullDefenseAlliance) // something for Set Up to void

	for turn := range 400 {
		a.TurnsPlayed, w.GameDay = turn, turn/15
		a.Agents, a.Gold, a.CovertOpsToday = 1000, 1_000_000_000, nil
		w.aiCovertOps(a)
	}
	for _, op := range []string{"Send Spy", "Spy on Relations", "Stir Revolts", "Support Dissensions",
		"Set Up", "Bomb Enemy Targets", "Demoralize Forces"} {
		if !strings.Contains(buf.String(), op+" against") {
			t.Errorf("%s never ran in 400 turns", op)
		}
	}
}

// The AI's first sitting of the day collects the Queen's refund and spends the
// lottery offer, as a player's does.
func TestAIOpensTheDay(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Lottery = true
	w := NewWorldSeed(cfg, 1)
	e := w.AddHuman("me", "Mine")
	e.Gold = 1_000_000
	w.RefundPool = 1_000_000
	aiTurnWhere(t, w, e, 101, AILotteryPct)
	gold := e.Gold

	w.aiOpenDay(e)

	if !e.RefundTaken || !e.LotteryTaken {
		t.Errorf("refund taken %v, lottery taken %v; want both", e.RefundTaken, e.LotteryTaken)
	}
	if w.RefundPool >= 1_000_000 {
		t.Error("no refund was paid from the pool")
	}
	if e.Gold == gold {
		t.Error("gold unchanged: neither the refund nor the ticket reached the treasury")
	}
}

// The AI specializes once, in its profile's unit, as soon as it has industry.
func TestAISpecializesOnceItHasIndustry(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	e := w.AddHuman("me", "Mine")
	e.AIProfile = AIProfileAggressor
	e.Regions.Industrial = 0
	w.aiSpecialize(e)
	if e.Specialized != "" {
		t.Fatalf("specialized in %s with no industry", e.Specialized)
	}
	e.Regions.Industrial = 10
	w.aiSpecialize(e)
	if e.Specialized != "Tanks" {
		t.Errorf("specialized in %q, want Tanks", e.Specialized)
	}
}

// A realm left holding far more agents than its land warrants sells the excess.
func TestAISellsSurplusAgents(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	e := w.AddHuman("me", "Mine")
	e.Agents = e.Land*AIAgentsPerRegion*2 + 1
	w.aiSellAgents(e)
	if want := e.Land * AIAgentsPerRegion; e.Agents != want {
		t.Errorf("agents %d after selling, want %d", e.Agents, want)
	}
}

// A diplomat funds SDI now and then.
func TestAIDiplomatFundsSDI(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	e := w.AddHuman("me", "Mine")
	e.AIProfile, e.Gold = AIProfileDiplomat, 100_000_000
	aiTurnWhere(t, w, e, 102, AISDIPct)
	w.aiFundSDI(e)
	if e.SDIFunding <= 0 {
		t.Error("no gold went into SDI")
	}
}

// The AI recruits agents only up to its stockpile. Buying past it would hand
// aiSellAgents a surplus to sell back at a fraction of the price.
func TestAIRecruitsAgentsOnlyToItsStockpile(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	e := w.AddHuman("me", "Mine")
	e.AIProfile, e.Gold = AIProfileAggressor, 1_000_000_000
	want := e.Land * AIAgentsPerRegion
	e.Agents = want - 1
	w.aiBuildForces(e)
	if e.Agents != want {
		t.Errorf("agents %d after recruiting, want %d", e.Agents, want)
	}
}
