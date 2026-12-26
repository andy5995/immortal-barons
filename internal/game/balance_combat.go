package game

// balance_combat.go — combat: the interplanetary attack variants and the cost levels.
// Split out of balance.go; the provenance rules in that file's header
// apply here too, and each section below carries its own.

// --- Individual interplanetary attack variants (BRE-verified) ---
//
// BRE lets an individual strike be sent three ways, each trading attacking
// strength against how much land it takes and how far both armies press before
// retreating. Every figure below is quoted from the original's own in-game help,
// game/attack.hlp, so these are fidelity contract, not playtest knobs. The wire
// codes come from a disassembly of the IBBS attack unit in BRE.OVR, which stores
// Quick=0, Normal=1, Extended=2 in the outbound attack record.
//
// Capture percentages are relative to a normal attack's take, which is how
// attack.hlp states them ("50% of what you would in a normal attack").
//
// The STRENGTH multipliers are the one place the help and the code disagree, and
// the code wins. BRE's own invasion resolver (BRE.OVR 0x4055a-0x405a8, unit
// ovr_03f4a0 +0x10ef..+0x1184) switches on the arriving attack's type byte and
// scales the incoming force by a Real48 constant: Quick loads 1.2, Extended
// loads 0.85, Normal is left alone. attack.hlp advertises the quick strike at
// "110%" — the binary applies 120%.
//
// What settles WHICH case is which — and so that the 1.2 really is the quick
// strike's — is that the same switch loads a SECOND Real48 per case, the
// survival fraction the battle breaks off at: 0.92, 0.85 and 0.80. Those are
// losses of 8%, 15% and 20%, which is exactly what attack.hlp publishes for
// quick, normal and extended. The help file is therefore right about three of
// the four figures in that paragraph and wrong about the fourth, rather than
// the case mapping being misread. Re-derived independently after the first
// reading flagged itself as uncertain; do not "correct" 120 back to 110.
//
// Corroborated from live play 2026-09-08: an Extended Battle launched on a real
// board reported 5,632k jets returned of 7,096k sent, a loss of 20.6% against
// the 0.80 fraction read here. That is the retreat constant observed from
// outside the binary, on the one attack type whose strength multiplier and
// retreat fraction disagree in direction.
const (
	// A quick strike buys surprise: it hits harder but takes far less land, and
	// the disorganized battle breaks off early.
	QuickStrikeStrengthPct = 120 // binary: Real48 1.2 (attack.hlp says 110%)
	QuickStrikeCapturePct  = 50
	QuickStrikeLossPct     = 8

	// The normal attack is the baseline the other two are quoted against.
	NormalAttackStrengthPct = 100
	NormalAttackCapturePct  = 100
	NormalAttackLossPct     = GroupAttackLossPct

	// An extended battle grinds: fatigue costs strength, but it takes the most
	// land and both armies absorb the heaviest losses before retreating.
	ExtendedBattleStrengthPct = 85 // binary: Real48 0.85
	ExtendedBattleCapturePct  = 125
	ExtendedBattleLossPct     = 20

	// GroupAttackHoursMin/Max bound the delay before a group attack leaves.
	// BINARY-VERIFIED: BRE.OVR 0x2c38a/0x2c391 (unit ovr_02b783 +0x0c07/+0x0c0e)
	// push 12 and 120 as the prompt's bounds and +0x0c4b/+0x0c4f re-check the
	// answer against both. The delay is HOURS, not days — +0x0c88 divides it by
	// 24 and +0x0c99 adds the quotient to the clock, so what BRE stores is an
	// instant the force leaves at, not a day number (#124).
	GroupAttackHoursMin = 12
	GroupAttackHoursMax = 120

	// AttackUnitPrice is one unit type's share of an interplanetary strike's
	// price: `totalRegions/Divisor + Add` gold for each unit of that type sent.
	// The rate rises with the LAUNCHER's own size, which is what stops a large
	// realm shipping armies across space for nothing.
	//
	// The 2026-08-11 capture that read this as a flat gold per unit — 100
	// troopers quoted 100 gold — was a realm small enough for `regions/5000` to
	// vanish, so it saw the addend alone.
	//
	// BINARY-VERIFIED in `configure_attack_forces` (BRE.OVR 0x02b83c): four
	// real_divide / real_add / real_multiply groups, one per type, at unit
	// offsets 0x2d7, 0x319, 0x35b and 0x39d. See World.AttackGoldCost for the
	// capture that pins which pair belongs to which type.

	// IndividualAttackReturnsPct is what an individual strike carries off
	// relative to a group attack of the same weight. BRE's own docs state the
	// trade in both places they describe the option: "You get twice as many
	// returns if you send the attack yourself, but you can't attack an entire
	// planet" (game/breins.txt and docs/bre.doc). Going alone is the reward for
	// giving up the whole-planet target and the pooled forces.
	IndividualAttackReturnsPct = 200
)

// AttackUnitPrice prices one unit type of an interplanetary strike, and
// AttackPricePerUnit is the four of them. The set is declared through the
// units.go rows rather than as its own list of names (#134), so a type cannot be
// priced here under a name no other screen uses.
type AttackUnitPrice struct {
	Divisor int64
	Add     int64
	Count   func(AttackForce) int
}

var AttackPricePerUnit = []AttackUnitPrice{
	{Divisor: 5000, Add: 1, Count: func(f AttackForce) int { return f.Troopers }},
	{Divisor: 1500, Add: 2, Count: func(f AttackForce) int { return f.Jets }},
	{Divisor: 5000, Add: 2, Count: func(f AttackForce) int { return f.Tanks }},
	{Divisor: 2500, Add: 1, Count: func(f AttackForce) int { return f.Bombers }},
}

// The local Regular Attack. BINARY-VERIFIED against BRE's driver
// (BRE.OVR 0xEF90) and the resolver it calls (0xE81F).
//
// Attack Rewards and Attack Damage are TWO INDEPENDENT TABLES, not the generic
// Level.Percent multiplier IB used to apply to a Medium baseline. That
// multiplier (0/50/100/200) happens to land on Low and Medium for both knobs
// and is wrong at both ends: BRE's High takes two and a half times the Medium
// capture, costs one and a half times the Medium force, and its None still
// costs a side a token one percent.
const (
	// Share of the defender's regions a winning attack takes, by Attack Rewards.
	// BRE.OVR 0xFFF9 loads 0.10 as the default, then switches on the config byte
	// at +0x183 and loads a Real48 per level: 0.00, 0.05, 0.10, 0.25.
	AttackCaptureNonePct   = 0
	AttackCaptureLowPct    = 5
	AttackCaptureMediumPct = 10
	AttackCaptureHighPct   = 25

	// The INTERPLANETARY resolver keeps its own ladder and only the top rung
	// differs: 0 / 5 / 10 / 15 against the local 0 / 5 / 10 / 25. Binary, from
	// resolve_received_invasion +0x12a4 (Real48 15 at the High branch).
	InterplanetaryCaptureHighPct = 15

	// And its own floor, which is NOT the local resolver's 15. Binary:
	// resolve_received_invasion +0x18a8 pushes 10 into max_i32 against the
	// computed share.
	InterplanetaryCaptureFloor = 10

	// Share of its own force a side will lose before it breaks off, by Attack
	// Damage. Same switch shape at BRE.OVR 0xF84F on the byte at +0x181, except
	// the constants are what SURVIVES — 0.99, 0.90, 0.80, 0.70 — so the losses
	// are their complements. attack.hlp's flat "15%" describes the interplanetary
	// variants, not this table.
	// Corroborated from live play of the original, 2026-09-13, and this is the
	// observation that pins the SHAPE rather than the number: a losing attacker's
	// troopers, jets and tanks each came back short by 20.636%, 20.639% and
	// 20.639% — ONE fraction applied to every committed type, which is what
	// loseCommitted does and what the binary was read as doing. Two things
	// follow. That board was on Medium, since the figure sits just past that
	// floor; and it sits PAST it rather than on it, because the per-round loop
	// stops the first time a side crosses the threshold and overshoots by part of
	// a round, where a flat 20% would land exactly on it.
	//
	// It was a LOCAL regular attack — the original asks for no attack type there,
	// going straight from target to force counts — so it speaks to this table and
	// not to the interplanetary Extended Battle above, whose own live
	// corroboration happens to sit at the same 20%.
	//
	// The force counts are deliberately not written down here: that game is still
	// running and this file is public, so the figures would identify the battle
	// and the players in it. The capture is kept locally, under the gitignored
	// cap/ directory.
	AttackRetreatNonePct   = 1
	AttackRetreatLowPct    = 10
	AttackRetreatMediumPct = 20
	AttackRetreatHighPct   = 30
)

// Per-round attrition inside a battle (BRE.OVR 0xE8F4-0xEA46). Each round, each
// side is hit with a probability equal to its OPPONENT's share of the two
// strengths, or failing that on a flat upset chance; a hit multiplies that side
// by BattleRoundSurvival and takes one more point off the top. The loop runs
// until a side reaches its retreat threshold above, and THAT is what makes the
// winner's casualties an outcome rather than a rate: a lopsided attacker is
// almost never the one hit, so it walks away having lost very little, while an
// evenly matched one pays nearly the full retreat share.
const (
	BattleRoundSurvival = 0.99 // binary: Real48 0.99, both sides
	// The binary subtracts a flat 1 after the multiply — but in ITS units, where
	// a trooper is worth 0.5 and a turret 1. IB values everything at twice that,
	// so the same flat term is 2 here.
	//
	// This is NOT a scaling detail that cancels. The survival factor is a ratio
	// and does cancel; a flat subtraction does not, and halving the scale doubles
	// how much of a side each hit removes. Getting it wrong is invisible in a
	// large battle and decides a small one: a captured 3-jets-against-112-turrets
	// fight cost the defender 2 turrets, which a flat 1 at IB's scale renders as
	// 1 (TestCapturedJetsVersusTurrets).
	BattleRoundFlatLoss = 2
	BattleUpsetPct      = 5 // binary: Real48 0.05, the consolation roll
)

// A lost regular attack costs the ATTACKER morale: Random(5)+5 points, floored
// at zero. BINARY-VERIFIED: resolve_regular_attack +0x1ca5 (BRE.OVR 0x104ae), on
// the "You lost the battle!" path, subtracts Random(5)+5 from the acting
// realm's +0x8e through the clamped sub32 helper 0c03:0fe3. The winning path
// has no morale write, and the defender's morale is not touched either way.
const (
	LostAttackMoraleMin    = 5 // binary
	LostAttackMoraleJitter = 5 // binary: Random(5) added to the minimum
)

// The interplanetary battle runs the same attrition, with two differences read
// from its own resolver (BRE.OVR 0x03f4a0 +0x0647, reached from
// resolve_received_invasion at 0x040012).
//
// It has NO upset roll: each side is hit on its opponent's share of the two
// strengths and on nothing else (the hits at +0x0718 and +0x0802 follow a single
// compare each, where the local resolver tests twice).
//
// And it fights a SECOND battle in the same loop, in the air. The defender's
// jets are ground down on their own roll (+0x0744) against the attacking force's
// bombers weighted by RemoteJetBomberWeight, and the fraction that survives is
// applied to jets ALONE — the caller multiplies the ground fraction into
// troopers, turrets and tanks (+0x76, +0x82, +0x86) and the air fraction into
// jets (+0x7e). So a strike carrying no bombers costs the defender no jets
// however hard it presses, and bombers cost the defender nothing but jets.
const (
	// binary: Real48 5.0, multiplying the bomber count in the air roll's
	// denominator (BRE.OVR +0x074f).
	RemoteJetBomberWeight = 5
)

// --- Attack Costs / Terrorist Costs levels (BINARY-VERIFIED) ---
//
// The sysop's two cost Levels scale what an interplanetary strike and a
// terrorist op charge. They do NOT use the even 0/50/100/200 ladder the other
// Level knobs were once all read through: BRE keeps its own spread for these
// two, and High TRIPLES the price while Low cuts it to a fifth.
//
// Read from BRE.OVR two independent ways, agreeing exactly. The attack site
// (0x2bbc2, config byte 0x182) branches on the level and then divides the price
// by Real48 5.0 or multiplies it by 3.0; the terrorist pricing routine
// (0x2ad9f, config byte 0x184) states the same spread as literal percents —
// 100, 0, 20, 300 — and a sibling site (0x2ad1a) repeats the ÷5 / ×3 form on
// longints. BRE's own encoding of the byte is Medium 0, None 1, Low 2, High 3,
// which is what ties each figure to its level.
//
// Fidelity contract, not playtest knobs.
const (
	CostLevelNonePct   = 0
	CostLevelLowPct    = 20
	CostLevelMediumPct = 100
	CostLevelHighPct   = 300

	// AttackCostCap is the ceiling BRE clamps an interplanetary strike's gold
	// price to before quoting it (BRE.OVR 0x2bc45, a Real48 2e8 compared against
	// the computed price and substituted for it when the price is larger).
	AttackCostCap int64 = 200_000_000

	// TerrorOpGoldPerRegion is what one agent on the day's first terrorist op
	// costs per region at Medium; each op already sent that day adds one more.
	// BINARY-VERIFIED: the charge routine (BRE.OVR 0x2ad8d) adds 63 to the
	// day's count, unclamped — see World.TerrorOpGoldCost for the formula and
	// the four captured sends it reproduces.
	TerrorOpGoldPerRegion int64 = 63

	// TerrorAgentsPerSendMax caps one "Send how many?" answer. BINARY-VERIFIED:
	// launch_terrorist_operation bounds the prompt by min_i32 of 255 and what
	// the allowance, the agents and the gold leave (unit ovr_02aca8 +0x725),
	// the count travelling as one byte of the 18-byte operation record.
	TerrorAgentsPerSendMax = 255
)

// --- Upkeep / maintenance (BRE-verified — live capture, Maintenance Costs
// "Medium") ---
//
// Per-unit maintenance per turn, in TENTHS of a gold (Technology reduces the
// total via TechFactor — see World.ForcesUpkeep). These are literal gold, not a
// ratio to scale: a turret-only empire was charged exactly trunc(0.9 × turrets)
// at five army sizes from 49,691 turrets (44,721 gold) to 219,032 (197,128).
//
// EVERY RATE IS LIVE-VERIFIED, from controlled captures that held one unit type
// at a time with no Technology reduction (Maintenance Costs "Medium", tech
// maintenance factor reading 100%), most at two different army sizes:
//
//	100 troopers → 40 gold      50 troopers → 20     ⇒ 0.40
//	 20 jets     → 24            60 jets     → 72    ⇒ 1.20
//	 20 turrets  → 18            60 turrets  → 54    ⇒ 0.90
//	 20 tanks    → 12            40 tanks    → 24    ⇒ 0.60
//	 20 bombers  → 26                                ⇒ 1.30
//	 20 carriers →  2                                ⇒ 0.10
//
// The guide table turns out to be right on every row EXCEPT troopers, where it
// prints 0.60 against a measured 0.40 (seen in three separate games). Trust the
// figures here, not the table.
const (
	MaintTrooperTenths = 4  // measured, 3 games — the guide's 6 is wrong
	MaintJetTenths     = 12 // measured, two army sizes
	MaintTurretTenths  = 9  // measured, two army sizes, plus five earlier
	MaintBomberTenths  = 13 // measured
	MaintTankTenths    = 6  // measured, two army sizes
	MaintCarrierTenths = 1  // measured

	MaintTenthsPerGold = 10

	// RegionUpkeepPerLand is gold per region of land, per turn — flat, with no
	// dependence on region type or empire size. Live-verified across four empire
	// sizes in two separate games, exact every time: 15 regions → 13,695 gold,
	// 5,917 → 5,402,221, 6,397 → 5,840,461, 6,837 → 6,242,181. Region upkeep is
	// the dominant drain in BRE (that last empire owed 6.2M on land against
	// 197k on a 219,032-turret army); IB's old figure of 2 made expansion
	// effectively free.
	RegionUpkeepPerLand = 913
)

// Moved here from combat.go and covert.go (#211): a tunable belongs in the data
// file for its subject rather than beside the formula that reads it.

const (
	// JetsPerCarrier is how many jets one carrier can transport to a battle; jets
	// beyond that are grounded (not "usable" — BRE's Offense/attack force screen).
	JetsPerCarrier = 100

	// A Normal attack captures max(RegularAttackCaptureFloor, the Attack Rewards
	// share of the loser's regions), capped at what the loser holds. The floor is
	// BINARY-VERIFIED: BRE.OVR 0x1009f pushes 15 into the max, 0x100c3 the
	// defender's own region count into the min. The share itself is a per-level
	// table — see AttackCaptureMediumPct in balance.go.
	RegularAttackCaptureFloor = 15

	// LandDefenseBonus is how much a region adds when the AI sizes up a rival --
	// cheap, lightly-held land looks softer. IB's own, and a playtest knob.
	//
	// It is deliberately NOT in the battle math any more. It was until
	// 2026-08-24, and two independent lines say the original has no per-region
	// defense: its defense builder sums troopers, turrets and tanks and never
	// reads a region count, and a live capture discriminates -- 112 turrets
	// losing exactly 2 to a 3-jet attack matches a land-free defense, where any
	// per-region bonus makes that figure odd for every possible round count.
	LandDefenseBonus = 2
)

// S3-Sabre tuning. What the dial selects, and the two rolls that blur it, are
// binary-verified and live in balance_costs.go beside the mapper's table, as is
// whether a launch arrives at all (MissileMisfireOdds and SDI). What each row
// destroys is binary-verified below; the backfire scale is IB's own playtest
// knob.
//
// Every damage row is one case of the arriving resolver's effect switch
// (resolve_received_sabre_strike, BRE.OVR unit ovr_0450a9, code offsets below;
// file offset = 0x04508C + offset). Each rolls Random(n), builds a Real48 share
// and truncates share x count back into the record. Integer percent
// reproduces the Real48 result exactly for the people, military base and region
// rows at every count to 2^31 - 1, so IB applies those as integer percent; the
// agents, airbase and food rows do not, and IB computes them in Real48
// (sabre.go, real48.go).
const (
	// Intelligence Headquarters (+0x7e3..+0x85c, record +0x26f): agents keep
	// trunc(agents x (0.70 + Random(30)/100)), a loss of 1-30%. IB matches the
	// Real48 (sabreIntelKept), which is one agent under integer math on some
	// exact multiples, where the original's 0.7 sits just under 0.7.
	SabreIntelKeepBasePct = 70 // binary: Real48 0.7
	SabreIntelKeepSpread  = 30 // binary: Random(30)/100

	// Residential zones (+0x863..+0x8dc, record +0x62): people keep
	// trunc(people x (0.6 + Random(40)/100)), a loss of 1-40%.
	SabrePeopleKeepBasePct = 60 // binary: Real48 0.6
	SabrePeopleKeepSpread  = 40 // binary: Random(40)/100

	// Military bases (+0x8e6..+0xac6): troopers, jets, turrets and tanks
	// (+0x76, +0x7e, +0x82, +0x86) each keep trunc(n x (Random(20) + 80) / 100),
	// with a roll of their own, so each loses 1-20%.
	SabreBasesKeepBasePct = 80 // binary: Real48 80
	SabreBasesKeepSpread  = 20 // binary: Random(20)

	// Airbases (+0xacd..+0xb45, record +0x7e): jets alone keep
	// trunc(jets x (Random(40) + 50) / 100), a loss of 11-50%. IB matches the
	// Real48 (sabreAirbaseKept), which is one jet under integer math on some
	// exact multiples.
	SabreAirbaseKeepBasePct = 50 // binary: Real48 50
	SabreAirbaseKeepSpread  = 40 // binary: Random(40)

	// Regions (+0xb4c..+0xbab): trunc((Random(5) + 5) / 100 x total regions) are
	// destroyed through the resident helper at 056d:11f1, which spreads the loss
	// over all nine region types, waste included. It is the same helper the
	// nuclear strike's region-to-waste routine (056d:18f0) calls, but the sabre
	// calls it directly and adds nothing back as waste: the land is gone.
	SabreRegionLossBasePct = 5 // binary: Random(5) + 5
	SabreRegionLossSpread  = 5 // binary: Random(5)

	// Food (+0xbb2..+0xc1d, record +0x6e): the supply keeps
	// trunc(Random(30) x food / 100), so a hit destroys 71-100% of it, all of it
	// one time in thirty. IB matches the Real48 (sabreFoodKept), which is one
	// unit of food under integer math on some exact multiples.
	SabreFoodKeepSpread = 30 // binary: Random(30), with no base

	SabreBackfireScale = 200 // target Troopers / this = backfire chance (percent)

	// What a backfire develops for the TARGET, and these two ARE binary-verified
	// despite sitting beside the knob above: the original computes
	// trunc((Random(10) + 10) / 100 x the target's total regions) and adds it to
	// the untyped-region slot (BRE.OVR, resolve_received_sabre_strike effect 7 at
	// +0x0C23, the only branch calling the region helper at 0xc03:0xf10). Changing
	// either means the game stops matching the original (#266).
	SabreDevelopBasePct = 10 // a backfire develops at least this % of the target's land
	SabreDevelopSpread  = 10 // random % headroom on top of the base (10-19% total)
)

// AdvisorCarrierWarnPct is how much of the jet fleet the carriers must be able to
// lift before the Military advisor stops warning of a carrier shortage: it warns
// while carriers × JetsPerCarrier is under this percentage of the jets.
// BINARY-VERIFIED: show_military_advisor_report compares (carriers×100)/jets
// against the Real48 0.8 (BRE.OVR ovr_031379 +0xd62–0xe10) (#239).
const AdvisorCarrierWarnPct = 80

// AdvisorTechGoals are the marks of technology's potential, in percent, that
// the Technology advisor estimates the turns to: the first one not yet reached.
// IB's own; the original gives no estimate.
var AdvisorTechGoals = []int{50, 90}

// Combat effectiveness is MoraleCombatFloor + morale x MoraleCombatSlope/100
// percent. BINARY-VERIFIED (BRE.OVR 0xF37B): morale x 0.6 + 50, so a fully
// motivated army fights at 110%, not merely at par — IB previously derived the
// slope from the floor (100-floor = 50) and capped effectiveness at 100.
//
// The invasion resolver has its OWN slope: it divides morale by Real48 175 and
// adds 0.5 (BRE.OVR resolve_received_invasion +0x1040), where the local
// resolver multiplies by 0.6 and adds 50 (+0x0b72). Same floor, gentler slope,
// so a defender at full morale holds at 107% against an invasion and 110%
// against a neighbor. Binary-verified; see remoteMoraleFactor.
const (
	MoraleCombatFloor    = 50 // binary: effectiveness % at zero morale
	MoraleCombatSlope    = 60 // binary
	RemoteMoraleSlopeNum = 100
	RemoteMoraleSlopeDen = 175
)

// GroupShareDivisorGuard is added to a group attack's offense before a baron's
// share of it is taken, so an empty force cannot divide by zero. BINARY-VERIFIED
// as 0.01 in the original's units (BRE.OVR ovr_02b783 +0x1c2f, Real48
// 7a713d0ad723); IB's offense counts twice those units, so it doubles.
const GroupShareDivisorGuard = 0.02
