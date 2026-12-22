package game

// The balance_*.go family — the game's tunable economy balance data, kept apart
// from the formulas that read it.
//
// This is a "config that isn't changed at runtime": compiled-in, type-safe
// constants that the economy formulas in turn.go, economy.go, specials.go and
// game.go reference by name. Keeping every balance number out of the formula
// code is what makes the economy legible and tunable.
//
// The set outgrew one file. It is split by subject — balance_regions.go,
// _crown, _start, _ai, _prices, _hq, _costs, _combat, _networth — and this file
// holds the header below plus what did not belong to any of them. A new number
// goes in the file for its mechanic; the rule is the separation from the
// formulas, not any one filename.
//
// Provenance is marked per group:
//   - "BRE-verified" values were read directly as immediate operands from a
//     disassembly of the original binary (BRE.OVR turn-economy routine, file
//     offsets 0x342C0–0x34A4E; HIGH confidence, cross-checked against bre.doc).
//     Do not "tune" these away from the recovered numbers without a new
//     disassembly — they are the fidelity contract.
//   - "reconstructed / tunable" values are IB's own, anchored to the BRE scale.
//     These are the playtest knobs.

// --- Investment rate drift (BINARY-VERIFIED: run_daily_maintenance, BRE.OVR
// 0x9008-0x92ab, read 2026-09-24) ---
//
// Each day the returns due today are averaged over the living realms, each
// realm's figure first cut to whole millions, and the average picks the step.
// Bounds are inclusive. Light investing raises the rate and heavy investing
// lowers it; 126 to 200 million a realm holds it.
var InvestRateSteps = []struct {
	UpToMillions int64
	Tenths       int
}{
	{25, 3},
	{65, 2},
	{125, 1},
	{200, 0},
	{1200, -1},
	{1600, -2},
	{2000, -3},
}

// InvestRateRailTenths is the half-point step that overrides the one above when
// the rate strays below half the Standard Investment Rate (up) or above one and
// a half times it (down).
const InvestRateRailTenths = 5

// --- Other economy tunables ---
const (
	// UnplayedRealmGraceDays is how old the GAME must be before a realm that was
	// created and never played is collected (BRE.OVR 0x007ed2: "created and never
	// played and the game is more than three days old"). It is the game's age, not
	// the realm's, so a young game keeps every early signup.
	UnplayedRealmGraceDays = 3

	// --- Technology (BRE-verified: BRE.OVR 0x33E85-0x34029 and 056d:1a07) ---
	//
	// Research is fifteen independent counters, of which only six do anything —
	// the other nine are pure dilution, so 9 of every 15 points are wasted. Per
	// turn an empire earns
	//
	//	TechResearchMul * round( (techRegions^2 / totalRegions)^0.75 )
	//
	// points, each landing in a slot chosen uniformly at random, plus a smaller
	// unmultiplied contribution per Technology Agreement partner. The level NEVER
	// decays: selling the regions stops research and freezes what you have. The
	// benefit divides by total regions, so expanding dilutes it.
	//
	// See docs/mechanics-reference.md, "Technology (binary-verified)".
	TechSlotCount   = 15 // research slots; only the six named below have effects
	TechResearchMul = 4  // own-research multiplier (ally contributions are unmultiplied)
	// TechExpClamp bounds level/(regions+1) before exp(), as the original does.
	TechExpClamp = 50

	// The six slots that do anything. Slot 0 drives three separate effects, each
	// with its own ceiling; slots 6-14 exist only to dilute research.
	TechSlotGold     = 0 // gold income, food production and unit production
	TechSlotSDI      = 1
	TechSlotTax      = 2 // population tax income
	TechSlotMaint    = 3
	TechSlotDecay    = 4 // food spoilage
	TechSlotMilitary = 5

	// Effect ceilings, in hundredths (150 = x1.50). A factor approaches its
	// ceiling but never reaches it. Food decay has by far the most headroom,
	// which is why it moves first and furthest — at low levels Technology is
	// effectively a spoilage technology.
	TechCapGold     = 150
	TechCapTax      = 150
	TechCapFood     = 200
	TechCapUnits    = 135
	TechCapMaint    = 140
	TechCapDecay    = 500
	TechCapSDI      = 200
	TechCapMilitary = 140

	// TechFactorUnit is the fixed-point scale the factor helpers return:
	// 10000 == x1.0. Kept off floating point so money stays integral.
	TechFactorUnit = 10000

	// Technology Agreement treaty (#11), BINARY-VERIFIED end to end (BRE.OVR
	// process_economic_production, unit ovr_033b64; the partner loop is +0x3c2 to
	// +0x4cb). Each partner adds
	//
	//	round( (min(myTechRegions, partnerTechRegions)^2 / myTotalRegions)^0.75 )
	//
	// — the same expression as your own research, over the SAME denominator, and
	// without the TechResearchMul. It carries no constants of its own, which is
	// why none appear here: the bound is the smaller of the two Technology REGION
	// counts (record field +0xb2 on both), so a pact accelerates a realm that is
	// already researching and does nothing for one holding no Technology.
	//
	// The loop's two guards on a partner are both existence tests, not diplomacy
	// conditions: it must hold Technology, and its record field +0x5d must be
	// positive. +0x5d is the slot's in-use marker — every unoccupied slot in a
	// live save reads -1 while the occupied one reads a positive serial, and the
	// binary reads or tests it at 83 sites and writes it at none. IB's alliesOf
	// filter on Alive is that same gate.
)

// Money ceilings. The money fields are int64 (Empire.Gold and friends), so what
// a realm may hold is a game rule rather than a machine-word limit: a 32-bit
// door build holds the same range as a 64-bit one. The ceiling used to be a
// hard-coded 2 billion because plain int is 32 bits on a 32-bit build, and every
// gold credit past it was silently discarded.
//
// The 2 billion is CONFIRMED BY PLAY of the original and BINARY-VERIFIED — it
// holds gold in hand, savings, and the investment returns maturing on any one
// date, all three at that figure. BRE.OVR loads it as two 16-bit halves
// (0x9400, 0x7735), which is why a search for the contiguous dword misses it.
const (
	// What a realm may HOLD, on hand or in the bank, is the 2 billion above,
	// BRE's own figure, read through World.MoneyCap. It is no longer a setting
	// (#205) and no longer varies: World.MoneyCapBillions returns this whatever
	// Config.MoneyCapBillions says. A saved raised value was honored until
	// 2026-09-01, on the reasoning that clamping one down would take gold a
	// league had been playing with; andy5995 knows of no board running one, so
	// the variation cost more than it bought.
	//
	// GoldPerBillion names the unit the cap is set in, so the multiplier is not
	// respelled at each site that converts between the two.
	GoldPerBillion = 1_000_000_000

	MoneyCapMinBillions = 2

	// MoneyCapMax is an ARITHMETIC ceiling, not a holding one: pure helpers that
	// project a future figure (ExpectedReturn, LoanTotalOwed) clamp to it so the
	// projection cannot overflow. It sits far above what a realm may hold,
	// because a projection legitimately runs past the hold cap before the gold
	// lands and is clamped to it.
	moneyCapMaxBillions       = 999
	MoneyCapMax         int64 = moneyCapMaxBillions * GoldPerBillion

	// MaxReturnsPerDate is the most investment returns that may mature on any
	// one date (BINARY-VERIFIED: one of the four 0x77359400 loads in run_bank).
	// The invest prompt offers the principal that fills what is left below it
	// for the chosen date (World.MaxInvestPrincipal). Deposits and withdrawals
	// are unbounded up to the money cap.
	MaxReturnsPerDate int64 = 2_000_000_000

	// InvestHoldDates is how many dates after today the investment hold is
	// poured into (BINARY-VERIFIED: the loop at BRE.OVR 0x8c62-0x8e09 runs over
	// day slots 0-10).
	InvestHoldDates = 10

	// FullBankDates is how many dates, today first, Full Bank Start fills with
	// returns. IB's own setting, so IB's own number.
	FullBankDates = 10

	// MaxCountField is the largest value a figure held in COUNT width (a plain
	// int, 32 bits on a 32-bit door) may take: a per-unit market price, a
	// trade-basket amount. Money is int64 and bounded by MoneyCap instead.
	MaxCountField = 2_000_000_000
)

// Trade-deal sending: a deal takes the carriers its cargo needs
// (TradeDealCarriers), returned only if it is accepted, and costs its
// cargo-weighted TradeOfferCost per day for a chosen span of
// TradeDealMinDays..TradeDealMaxDays days; the offered goods are escrowed until
// the recipient answers, and lost if it rejects or never answers.
const (
	// TradeDealGoldBase and TradeDealCostDivisor are the two halves of the
	// original's cost formula: the nine goods are summed against the per-good
	// ShipWeight figures in units.go, divided by five, and this base is added
	// (BRE.OVR 0x0513e7, constants decoded at unit offsets 0x0746 and 0x0753).
	// BINARY-VERIFIED.
	TradeDealGoldBase    = 100_000
	TradeDealCostDivisor = 5
	// carrierScale is the fixed-point unit the carrier requirement is summed in
	// — hundred-thousandths of a carrier. Every per-carrier capacity below
	// divides it exactly, which is what keeps the arithmetic in integers.
	carrierScale = 100_000
	// GoldPerCarrier is gold's own carrier capacity, kept here rather than on
	// the Good row because gold is not one: it is the basket good held in money
	// width and handled beside the loop. BINARY-VERIFIED (BRE.OVR
	// ovr_050dfb_entry_0436, unit offset 0x0489).
	GoldPerCarrier = 100_000
	// GoldShipWeight is gold's weight in the cost formula, in shipWeightScale
	// units — the original's 0.01 (unit offset 0x0682). Same reasoning as
	// GoldPerCarrier for why it is not on the row.
	GoldShipWeight = 1
	// shipWeightScale is what a Good's ShipWeight is expressed in hundredths of.
	// The original's weights include 0.05 and 0.01, which have no exact binary
	// form, so IB holds them as exact integers and can differ from the original
	// by a gold or two on an enormous basket.
	shipWeightScale = 100
	// The sysop's Trade Deal Costs ladder, applied by Level.TradeCostScaled.
	// BINARY-VERIFIED (BRE.OVR 0x5158F): Low divides by six and High multiplies
	// by three, which is its own spread — not the generic preset ladder and not
	// the attack pair's divide-by-five.
	TradeCostLowDivisor   = 6
	TradeCostHighMultiple = 3
	// The Maintenance Costs ladder, applied by Level.MaintCostScaled.
	// BINARY-VERIFIED (BRE.OVR 0x2E836 and 0x2E948): a quarter at Low, four
	// times at High — a sixteenfold spread, where IB applied half and double.
	MaintCostLowDivisor   = 4
	MaintCostHighMultiple = 4
	// The span a deal is sent for is also its LIFETIME: BRE stores now + days as
	// the deal's expiry and drops it unanswered past that (create_trade_offer
	// 0x2256 adds the day count to the clock global; process_trade_offer 0x24E5
	// compares the stored stamp against it). BINARY-VERIFIED: the days prompt is
	// bounded to 2..10 (BRE.OVR 0x268de sets the ceiling to 10, 0x26a39 lowers it
	// to the days the sender's gold in hand can pay for, and 0x26ac2 passes both
	// bounds to the hint and the input), and fewer than 2 affordable days refuses
	// the deal outright.
	TradeDealMinDays = 2  // shortest a deal may be sent for
	TradeDealMaxDays = 10 // longest, before the sender's purse lowers it

	// ProtectiveTradeCostDivisor is what a Protective Trade agreement takes off
	// the transit cost — the manual's "making trade deals cheaper to send and
	// maintain". BINARY-VERIFIED (BRE.OVR 0x0268bc, create_trade_offer): the
	// recipient's relation is compared against 2 (Protective Trade) and, when it
	// matches, the PER-DAY cost is divided by three before the span is chosen and
	// before days x cost is deducted. There is no separate upkeep charge in the
	// binary — the one up-front payment is the whole cost, so "maintain" is
	// covered by the same discount.
	ProtectiveTradeCostDivisor = 3
)

// The Gooie Kablooie. It is not a purchase
// but a public works: one planet funds one weapon, in millions of gold, over as
// many days as it takes to raise the money, and the target planet can see it
// coming and shoot at it.
//
// The funding cost is BINARY-VERIFIED from the construction routine in BRE.OVR's
// overlay unit at 0x27441 (0x277A0-0x27950):
//
//	cost := round(targetPlanetLand * AnnihilatorCostPerLand) + AnnihilatorCostBase
//	cost = min(cost, AnnihilatorCostCap)
//	switch ratio := targetPlanetLand / ourPlanetLand; {
//	case ratio > 4: cost *= 2
//	case ratio > 2: cost *= 1.5   // AnnihilatorSurchargeBigPct
//	case ratio > 1: cost *= 1.2   // AnnihilatorSurchargeAheadPct
//	}
//
// where targetPlanetLand is the sum of every living realm's regions on the target
// planet, floored at AnnihilatorMinTargetLand. So the weapon is priced against how
// much bigger than you the planet you are aiming at is: attacking upward is
// affordable, and a giant planet flattening a small one pays the most.
//
// The siege and interception figures below are BINARY-VERIFIED too, from the
// daily resolver at BRE.OVR 0x47c52 and the jet-attack routine at 0x2827b.
const (
	AnnihilatorCostPerLand       = 44743   // per region of the target planet, in millionths of a million
	AnnihilatorCostPerLandDenom  = 1000000 // ... so the rate is 0.0044743
	AnnihilatorCostBase          = 100     // million gold, added after the per-land part
	AnnihilatorCostCap           = 5000    // million gold, before the size surcharge
	AnnihilatorMinTargetLand     = 1000    // a tiny planet still costs as if it were this big
	AnnihilatorSurchargeAheadPct = 120     // target is larger than us
	AnnihilatorSurchargeBigPct   = 150     // more than twice our size
	AnnihilatorSurchargeHugePct  = 200     // more than four times our size
	AnnihilatorMillion           = 1_000_000

	// When construction starts, the Queen Royale puts in the lesser of a fifth of
	// the cost and one million for every two million in the planet's refund pool,
	// which she pays out of that pool. BINARY-VERIFIED (fund_gooie_kablooie,
	// BRE.OVR 0x027bc5-0x027c93: cost div 5, pool div 2,000,000, the min, then
	// both decremented). Two captures in a Lazarus game show her putting in 5 and
	// then 0 million.
	AnnihilatorQueenCostDivisor = 5
	AnnihilatorQueenPoolPerMil  = 2_000_000

	// Construction runs for AnnihilatorBuildDays after the last gold is in, and
	// then the weapon launches itself: the funding routine sets its launch date
	// to now + 3.0 days (BRE.OVR 0x27e47-0x27ac9, a Real48 3.0) and announces the
	// remaining hours. Nothing asks a baron whether to launch (#114).
	AnnihilatorBuildDays = 3
	// The weapon is visible to its target for the whole flight, which is what
	// makes the warning worth having. BRE's flight is the league's real packet
	// transit; IB fixes it, which is a divergence of convenience.
	AnnihilatorFlightDays = 2

	// The weapon is a siege, not an explosion (#112). It sits on the planet for
	// AnnihilatorSiegeDays, taking AnnihilatorFirstDayPct of every realm's
	// regions the day it lands and AnnihilatorLaterDayPct every day after, then
	// self-destructs. The resolver divides each realm's region total by 10 and
	// then by 20 (BRE.OVR 0x4783a, 0x47b0c); it reads neither the weapon's
	// remaining strength nor the defender's SDI, so a battered weapon bites just
	// as deep as a fresh one (#111). A realm under new-realm protection is
	// skipped outright (is_under_protection, 056d:19b5).
	AnnihilatorSiegeDays   = 5
	AnnihilatorFirstDayPct = 10
	AnnihilatorLaterDayPct = 5

	// Interception. Only jets can reach it — the original is explicit that
	// nothing else can — and the number needed scales with the whole planet's
	// land, which is what makes killing one a planet-wide effort:
	//
	//	required = min(2e9, land x (land/750 + 15))
	//	knocked  = min(75, jets x 100 / required)
	//
	// (BRE.OVR 0x28897-0x28961). The 75% ceiling means no single sortie can
	// finish the weapon, however many jets it carries. The jets sent are spent
	// either way, at 33% give or take five points: the routine adds one
	// Random(5) and subtracts another (0x2879d-0x287d3).
	AnnihilatorJetsLandDivisor = 750
	AnnihilatorJetsLandBase    = 15
	AnnihilatorJetsRequiredCap = 2_000_000_000
	AnnihilatorMaxSortiePct    = 75
	AnnihilatorJetLossPct      = 33
	AnnihilatorJetLossSpread   = 5
)

// Travel Times — how the average packet round trip to another board is kept.
// BINARY-VERIFIED from BRE.OVR's TIME_CHECK handler (0x44745-0x44772): each
// completed round trip folds in as avg = (avg + 2*elapsed) / 3, and the display
// routine (0x23D70) reads in hours below two days and in days at or above it.
const (
	TravelAvgNewWeight = 2 // weight on the newest sample
	TravelAvgDenom     = 3 // ... over (old + weight*new) / denom
	TravelHoursCutoff  = 2 // days; under this the screen reads in hours
	// Below an hour BRE's hours figure rounds to 0.00, which reads as "never
	// measured" rather than "fast". A modern always-on link is routinely under a
	// minute, so IB adds two tiers BRE has no need of. A readability divergence,
	// not a mechanic — the stored figure is unchanged.
	TravelMinutesCutoff = 1.0 / 24        // days; under this the screen reads in minutes
	TravelSecondsCutoff = 1.0 / (24 * 60) // days; under this the screen reads in seconds
	// TravelStaleDays is how old the newest completed round trip may be before
	// the screen says so. A probe goes out on every planetary run (#287), so a
	// delivering link refreshes at least as often as the board runs the step, and
	// two days means round trips have stopped completing. IB's own: the original shows the average with no age at all, and
	// a frozen figure reads exactly like a fast one.
	TravelStaleDays = 2
	// RoundTripAlarmDays is how long round trips to a board may stop completing,
	// while its own packets still arrive, before the SYSOP is told. One day
	// longer than the screen's note, as the sysop channel should only speak when
	// something is broken. IB's own.
	RoundTripAlarmDays = 3
)

// MaxCatchUpDays bounds how many missed game days one DailyMaintenance call
// simulates before it snaps the clock to today. **0 is no cap**, which is the
// setting: a day the game skips is a day the board's league played without it,
// so the days are worth more than the wait. IB's own knob either way — BRE has
// no equivalent, because a DOS board ran maintenance from the BBS's nightly
// event and never fell days behind.
const MaxCatchUpDays = 0

// Online indicator — how long after a baron's last menu action the roster
// screens still mark them online. IB's own; BRE has no such display.
//
// Short on purpose. A clean logoff (and a caught disconnect) zeroes the stamp
// outright, so this window only covers a session that died without unwinding —
// a hard crash or a reset board. Of the two ways the indicator can be wrong,
// showing an absent baron as online is the misleading one: it invites a player
// to wait for a reply that is not coming, or to hold off a strike. Showing a
// present baron as absent costs nothing.
const OnlineWindowSecs = 300

// Mailbox cap — an inbox holds at most this many messages, sent copies included;
// a full one gives up its oldest sent copy first, then its oldest message
// received (Empire.deliver). IB's own: BRE's fixed-size record bounds
// mail by construction, IB's JSON list does not, and a mail-bomb would otherwise
// grow the world file without limit.
const MailboxMax = 50

// MoraleDesertBands are the per-turn desertion rate draws, worst band first:
// the rate is Base + Random(Up) − Random(Down), and the index is
// morale/MoraleDesertBandWidth. BINARY-VERIFIED (BRE.OVR 0xC20C, 0xC245, 0xC27D
// and 0xC2B5, one band each). The two draws are wide enough that the milder
// bands often come out zero or negative, which costs nothing — a realm at 35
// morale usually loses nobody, one at 5 always loses somebody.
//
// A var rather than a const only because Go has no constant arrays; treat it as
// data, and do not tune it without new evidence.
var MoraleDesertBands = [MoraleDesertBandTop / MoraleDesertBandWidth]struct{ Base, Up, Down int }{
	{22, 7, 17}, // morale 0-9
	{17, 5, 12}, // morale 10-19
	{10, 3, 8},  // morale 20-29
	{5, 2, 5},   // morale 30-39
}

// CivilWarReportBands are the severity ceilings the end-of-turn report words a
// civil war by: <=10, <=25, <=40, <=60, and everything above. BINARY-VERIFIED
// (resolve_civil_unrest — five `cmp al,imm8` pairs at BRE.OVR 0xC899, 0xC8F0,
// 0xC947, 0xC99E and 0xC9F4), which prints one of five messages and never names
// what caused the collapse. Neither may IB: the severity accumulator is fed by
// both a food shortfall and unpaid region maintenance.
//
// A var rather than a const only because Go has no constant arrays.
var CivilWarReportBands = [4]int{10, 25, 40, 60}

// SupportMoodBands are the popular-support ceilings the End of Turn Statistics
// mood line is chosen by: 0-10, 11-17, 18-23, 24-30, 31-38, 39-47, 48-65,
// 66-80, 81-88, 89-96, and 97-100 above the last. ELEVEN bands, unevenly
// spaced. BINARY-VERIFIED (process_end_of_turn, the `cmp ax,imm16` pairs from
// BRE.OVR 0xD5D8), tested on the support the end-of-turn update leaves. The
// lines themselves are IB's own.
var SupportMoodBands = [10]int{10, 17, 23, 30, 38, 47, 65, 80, 88, 96}

// Interplanetary Special Operations prices (#49).
//
// The four bombing ops carry the figures the original prints in that menu's own
// price column, read off a live capture (docs/dev/bre-screens.md). They are
// fidelity constants, not playtest knobs.
//
// The three missiles print no price in that column because the original does not
// put it there: it quotes "Cost: N Gold" after the target is chosen, and prices
// off the TARGET's last-known territory, at a rate of its own per missile.
//
// BINARY-VERIFIED (prepare_bombing_attack, BRE.OVR ovr_029088 +0x4e4: three
// branches on the menu key, each multiplying one per-target longint by its own
// constant) AND CONFIRMED against a live capture, which is what settled which
// field the longint holds. cap/eots-ibbs-02.cap quotes three costs against
// `Pirates Ahoy!`, whose IPScores row reads 8,112 Territory:
//
//	20,758,608 / 8,112 = 2,559   Nuclear Assault
//	21,853,728 / 8,112 = 2,694   Chemical Bombing
//	36,122,736 / 8,112 = 4,453   S3-Sabre
//
// and a fourth quote of 15,340,585 is 4,453 x 3,445, a Sabre at another target.
//
// These are NOT the local rates — a local nuke is 3,543 a region against 2,559
// here — so the two paths being priced differently is the original's design.
// There is also no StrikeCostCap on this path: the 50,000,000 literal appears in
// all three local routines and in none of these three branches. The path has a
// clamp of its own instead, IPMissileCostMin/Max below.
//
// IB priced these off the LAUNCHER until 2026-09-18, on the reasoning that a
// board cannot know how big a realm on another planet is. It can: the scores it
// imports carry Land per remote realm (RemoteScore), which is the same Territory
// column the capture above reads.
const (
	IPBombFoodCost   int64 = 10_000_000
	IPBombMarketCost int64 = 25_000_000
	IPBombRoutesCost int64 = 25_000_000
	IPUndermineCost  int64 = 75_000_000

	IPNukeGoldPerRegion  int64 = 2_559
	IPChemGoldPerRegion  int64 = 2_694
	IPSabreGoldPerRegion int64 = 4_453
)

// BombingBombersRequired is the Bombers an empire must hold to run an
// interplanetary Special Operation (BRE.OVR: "All missiles and bombs require
// 500 Bombers to deliver their payloads"). The gate — and the 500 Bombers each
// launch consumes — belong to `run_bombing_operations_menu` (BRE.OVR 0x02AEBE
// onward), which only the InterPlanetary menu reaches. The LOCAL covert op has
// no bomber requirement at all.
const BombingBombersRequired = 500

// BombingRunsPerSendMax caps one "Send how many?" answer on the four bombing
// ops. IB's own: the original sends one bomb per pass through the menu
// ("Send a bomb to <planet>?"). The sysop's daily cap binds first when it is
// set; this bounds a send under an unlimited cap, and matches the highest cap
// the config editor offers.
const BombingRunsPerSendMax = 100

// IPMissileCostMin and IPMissileCostMax bound a missile's price once it is
// multiplied out. BINARY-VERIFIED: prepare_bombing_attack (BRE.OVR ovr_029088
// +0x58b) passes the product through max_i32 against 1,000,000 and then min_i32
// against 1,000,000,000, for all three missiles alike. So a strike at a realm
// of a few hundred regions still costs a million, and none costs more than a
// billion however large the target.
//
// The four bombing ops never reach it: their handler (+0x10b) charges the flat
// table above directly.
const (
	IPMissileCostMin int64 = 1_000_000
	IPMissileCostMax int64 = 1_000_000_000
)

// TerrorPctLoss is the band one landed terror agent takes off the field its
// operation aims at: Base + Random(Spread) percent, truncated.
type TerrorPctLoss struct {
	Base   int
	Spread int
}

// TerrorOpLosses is what each percentage-based interplanetary terrorist
// operation destroys. BINARY-VERIFIED from the received-op resolver
// (`resolve_received_covert_operation`, BRE.OVR 0x04a96b), which dispatches on
// the operation byte the packet carries and, for these five, computes
// `Random(n)/100 + base` as a Real48 and multiplies the target's field by it:
//
//	Bomb Intelligence  agents    (+0x26F)  0x56A  Random(3)/100 + 0.02
//	Cause Dissensions  troopers  (+0x76)   0x63C  Random(3)/100 + 0.02
//	Bomb Air Bases     jets      (+0x7E)   0x6BB  Random(5)/100 + 0.03
//	Stir Emigrations   population(+0x62)   0x73A  Random(7)/100 + 0.04
//	Bomb Food Storages food      (+0x6E)   0x80C  Random(30)/100
//
// Turbo Pascal's Random(n) returns 0..n-1, so Bomb Intelligence takes 2, 3 or 4
// percent and Bomb Food Storages takes anything from nothing to 29 percent.
var TerrorOpLosses = map[TerrorOpType]TerrorPctLoss{
	TerrorOpBombIntel:    {Base: 2, Spread: 3},
	TerrorOpDissensions:  {Base: 2, Spread: 3},
	TerrorOpBombAirBases: {Base: 3, Spread: 5},
	TerrorOpEmigrations:  {Base: 4, Spread: 7},
	TerrorOpBombFood:     {Base: 0, Spread: 30},
}

// RandomEventChancePct is how often a realm's end-of-turn random event fires.
// BINARY-VERIFIED: resolve_random_game_event (BRE.OVR ovr_00dde0 +0x05f2) rolls
// Random(100) and proceeds only on 91..99 — nine values out of a hundred — then
// returns without doing anything at all on the other ninety-one. It is tested
// once per TURN, from process_end_of_turn, not once per maintenance day.
//
// IB rolled 25% once a day until 2026-09-08, which is both the wrong rate and
// the wrong clock: a realm playing its full allowance saw the event far less
// often than the original's, and never more than once however many turns it
// took. The per-resource shares are eventMagnitudePct in events_random.go.
const RandomEventChancePct = 9

// The Free Trade Agreement's morale/support contagion — the pact's downside,
// which the shipped instructions state outright: the income is large, "but due
// to the contact of peasants between empires, bad morale and support will spread
// throughout other realms if not controlled quickly".
//
// BINARY-VERIFIED (BRE.OVR 0x98dc, gated on relation == 3 at 0x99b4). For every
// ordered pair holding a Free Trade Agreement, the HEALTHIER realm loses the
// number of whole clock hours elapsed since the routine last ran, floored at the
// partner's figure — morale on one 1-in-3 roll (0x9a03), popular support on a
// second, independent one (0x9aff). Nothing in the routine ever RAISES a stat,
// so the worse partner is never pulled up; the pact drags one way only. It is
// also silent — the routine references no strings, so BRE files no news line and
// no recap entry, and IB files none either.
//
// UNITS: BRE runs this beside a session on an hourly clock, so its expected loss
// is a third of a point per elapsed hour whatever the board's traffic — 8 points
// a stat a day either way, since the hours in a day are the same however they
// are divided into passes. IB has no session clock; it applies the pass once in
// daily maintenance with a full day's 24 hours, which is exactly BRE's own
// once-a-day-session case and carries the same 8-point expectation.
const (
	FreeTradeContagionOdds  = 3  // binary: fires on Random(3) == 0
	FreeTradeContagionDrain = 24 // binary: hours elapsed, one whole game day of them
)

// LostForcesHeldBackstop bounds how long a held link may pause the lost-forces
// timer (#190): an in-flight item aimed at a board whose packets are held is
// given up anyway once this many times Config.LostForcesDays have passed since
// launch, so a board that never comes back cannot strand forces for good. IB's
// own; BRE has no packet hold for it to know about.
const LostForcesHeldBackstop = 5

// LateResultDays is how many game days a strike, operation or trade deal the
// lost-forces timer gave up is remembered, so that a result arriving after all
// is still applied (#392), and MaxGivenUp the most kept at once, the newest
// first to stay. IB's own.
const (
	LateResultDays = 30
	MaxGivenUp     = 500
)

// IPTradeWaitDays is the fewest full game days an interplanetary trade deal or
// bid waits for its answer before its goods or gold come home. A league's
// Config.LostForcesDays lengthens it for a slow link but cannot shorten it, and
// its 0 ("never") does not apply: an answer cannot make the round trip in one
// day, and a trade left out for good strands its goods. A floor in the code
// keeps it off the wire. IB's own.
const IPTradeWaitDays = 3

// SpyReportsPerRealm is how many Spy Database entries are kept on any one
// realm; the oldest goes when another arrives. Two are enough for a before and
// after around a strike, and the cap is what stops the list growing for a whole
// game. IB's own.
const SpyReportsPerRealm = 5

// SpyReportMaxAgeDays is how long a Spy Database entry is kept, in real days
// from when it was filed. The newest report on each realm is kept however old
// it is, so a realm last spied on long ago still shows what was learned. IB's
// own.
const SpyReportMaxAgeDays = 7

// UnwatchedThreatMaxAgeDays is how long an Incoming Attacks report that names
// no hour stays on the list, in real days from when it was filed, once no
// SpyGuy of ours is posted on its planet. Nothing else retires such a report,
// and removing it at the launch instead would tell the target that the weapon
// had gone up. A report with no filing date (saved before dates were kept) is
// treated as older than this. IB's own.
const UnwatchedThreatMaxAgeDays = 5

// NewsDayMaxLines bounds one day's planetary news. IB's own resource bound, not
// a fidelity figure: the original keeps every line (see postNews). News also
// arrives in other boards' packets, and without a bound a faulty or hostile
// board could grow the saved world without limit until the day rolls over.
// Past it, new lines are dropped: a flood cannot push out earlier events, but
// it silences later ones until the day rolls over.
const NewsDayMaxLines = 1000
