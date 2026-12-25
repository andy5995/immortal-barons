package game

import "math"

// empire.go — a realm: everything one holds, and the figures read straight off
// it. The rules that CHANGE a realm live with their mechanic; what is here is
// the record and the repairs a loaded save needs.

type Empire struct {
	Name string
	// Prefs are this player's own menu settings; see prefs.go. Held per realm
	// rather than per board.
	Prefs Prefs
	// ModPrefs are this player's answers to the preferences the mods in play
	// declare, keyed "<mod>/<id>" (modprefs.go). Only an explicit choice is
	// kept; a missing key means the mod's default. Never sent in a packet.
	ModPrefs map[string]bool `json:",omitempty"`
	// FormerName is the name this realm carried before its one permitted rename
	// (see RenameEmpire), and "" for a realm that has never been renamed — which
	// is also what makes the rename once-only. It stays readable for the realm's
	// whole life because packets already in the air are addressed to it; see
	// FindByNameOrFormer.
	FormerName string `json:",omitempty"`
	// PriorNames holds the names a SYSOP rename moved this realm off (#161).
	// They serve the same delivery job FormerName does — packets in the air are
	// addressed to them, and nobody else may claim them — but they are kept
	// apart because FormerName also spends the player's one rename, and a name
	// changed for a player must not cost them theirs.
	PriorNames []string `json:",omitempty"`
	Owner      string   // normalized BBS handle; "" for AI
	// UserKey is the stable per-user key the host supplied in the drop file
	// (DOORDROP.INI USER_KEY), or "" when the format had none. Owner remains
	// the handle that inter-BBS packets and the roster address, so dupe
	// detection keeps working across boards; this is the local lookup identity
	// that follows an account through an alias change. A realm founded before
	// IB read keys has it empty until its owner's next keyed login adopts one.
	UserKey string `json:",omitempty"`
	// Slot is the realm's permanent place in the planet's fixed roster, 1..25,
	// and the public identity every screen addresses it by: the Id column and
	// every picker letter is 'A' + Slot - 1, so slot 1 is A and slot 25 is Y.
	// It is assigned once at creation and never moves, so a realm keeps its
	// letter for its whole life however many neighbors die or join.
	//
	// BRE stores its empires in a 25-entry array and uses the letter as the
	// index straight into it — the diplomatic relation row is 25 words, "one
	// per empire letter A..Y" (docs/dev/bre-save-format.md), and its rosters
	// print gaps where a slot is empty rather than closing them up.
	//
	// 0 marks a realm saved before slots existed, or one a legacy over-full
	// world left no room for; EnsureSlots settles both on load.
	Slot int
	// DupeLockedBy names the league board that last reported this owner playing
	// there too, or "" when no duplicate is known. See dupe.go; only consulted
	// while Config.DupeChecking is on, so turning the switch off releases
	// everyone without a sweep.
	DupeLockedBy string `json:",omitempty"`
	// AIProfile is the personality of an AI empire (#36): it shapes which treaty
	// offers the AI accepts and its military posture. Empty on human empires and
	// on AI empires saved before profiles existed (aiProfile() derives a stable
	// fallback from the name in that case).
	AIProfile string
	// AISkill is how well an AI empire plays its economy — sharp barons expand at
	// full tilt, dull ones hold back and grow slower, so a game has a mix of strong
	// and weak rivals. Empty on humans and pre-skill saves (aiSkill() derives a
	// stable fallback from the name then).
	AISkill string
	// LeagueAI marks a league test baron: the computer plays it, and it has an
	// Owner so that its strikes and trades come home (ai_league.go). Set by
	// AddLeagueAIEmpires alone.
	LeagueAI bool `json:",omitempty"`
	Alive    bool
	// DiedDay is the GameDay on which this empire was eliminated (People or
	// Land hit 0, or the owner abdicated). 0 means it never died. The husk is
	// kept until a LATER day so the owner cannot immediately re-onboard: BRE
	// deletes a destroyed/abdicated realm and lets the player rebuild the next
	// day. Daily maintenance and the login path remove husks once GameDay > DiedDay.
	DiedDay int

	// Money is int64 so a 32-bit door build holds the same range as a 64-bit one:
	// plain int is 32 bits there, which is what capped the treasury at 2 billion
	// and silently discarded anything above it. See MoneyCap.
	Gold    int64
	Bank    int64
	Debt    int64
	Food    int
	Land    int
	Regions RegionMix

	People   int
	Troopers int
	Jets     int
	Turrets  int
	Tanks    int
	Carriers int
	Bombers  int
	Agents   int

	Tax int
	// SDIFunding is the gold in the SDI program to date, which is what the
	// original stores and what its upkeep and spending allowance are both figured
	// from. The shield's strength comes from it and from the land it has to cover:
	// see World.SDIStrength.
	SDIFunding int64
	// LegacySDI is the strength a save kept before it kept the funding. Loading
	// turns it into SDIFunding (EnsureSDIFunding), and nothing else reads it.
	LegacySDI int `json:"SDI,omitempty"`
	HQ        int // 0 = none/not started; 1-100 = percent complete
	// TurnsPlayed is the empire's lifetime turn count. BRE keeps the same counter
	// (record +0x281) and prices the HeadQuarters off it — see World.HQPrice.
	TurnsPlayed int
	Support     int    // 0-100, popular support; erodes with high tax, slashes Coastal income when low
	Morale      int    // 0-100, military morale; low morale weakens combat and causes desertion
	Language    string // help/UI language ("" = English; "de", "ru")
	// TimeZone is the IANA zone this player reads times in ("" = UTC). Stamps are
	// stored in UTC and rendered here, so a league's boards can be on different
	// clocks without a time meaning two things (#267).
	TimeZone string `json:",omitempty"`

	// LandAvailable is how much unclaimed land this realm may still buy — BRE's
	// "Daily Land Creation" allowance. BINARY-VERIFIED as a PER-EMPIRE field
	// (BRE.OVR 0x12D30 bounds a purchase against it; 0x12EF9 subtracts the number
	// bought), not a shared planet pool: each realm gets its own allowance topped
	// up every day, so nobody races anyone else for land.
	//
	// Config.LandPerDay and InitialMarketLand were editable, shown on the Game
	// Setup screen and broadcast over inter-BBS, but nothing consumed them, so
	// land was infinite. A beaten realm then rebuilt faster than any war could
	// take land from it — a 60-day bot game reached 267,000 regions with not one
	// realm ever conquered.
	LandAvailable int

	TurnsLeft int
	// RegionsBoughtThisTurn counts regions bought since the turn began,
	// enforcing Config.MaxRegions cumulatively across every Buy Regions visit
	// in the turn rather than per purchase. Reset to 0 at the start of each
	// turn (see runTurn in internal/menu/gameflow.go).
	RegionsBoughtThisTurn int
	// AttacksToday counts Individual Attack Forces sent to other boards since the
	// day began, enforcing Config.MaxIndividualAttacks across every turn in the
	// day. Local attacks are not counted and not capped — see CanAttack.
	// Persisted so it survives the per-action reload/save cycle of door play; reset
	// to 0 at daily maintenance (see DailyMaintenance).
	AttacksToday int
	// LocalAttacksToday counts attacks made on this board since the day began,
	// against Config.MaxLocalAttacks. Reset at daily maintenance.
	LocalAttacksToday int `json:",omitempty"`
	// The interplanetary allowances, counted and reset the same way as
	// AttacksToday, against Config.MaxGroupAttacks / MaxTerrorOps / MaxBombingOps.
	// GroupAttacksToday counts the group attacks created; joining one does not count.
	GroupAttacksToday int
	TerrorOpsToday    int
	BombingOpsToday   int
	// MissileUsedToday is the once-a-day gate on each of the three Special
	// Operations missiles, keyed by op. BRE keeps them as three separate flag
	// BYTES on the empire record — Nuclear Assault at +0x27e, Chemical Bombing at
	// +0x27f and the S3-Sabre at +0x280 — set when the strike launches (BRE.OVR
	// 0x2a1c4, 0x2a2b1, 0x2a64a), tested when the menu is drawn so a spent
	// missile's item is not listed at all (0x29f9c, 0x29fd0, 0x2a004), and cleared
	// together at daily maintenance (0x08669). They are booleans, NOT a counted
	// allowance: MaxBombingOps governs the four bombing ops and nothing else.
	MissileUsedToday map[SpecialOp]bool `json:",omitempty"`
	// CovertOpsToday counts the EFFECT covert operations this realm has run
	// today, keyed by operation, against a per-operation allowance of
	// Config.TurnsPerDay. Reset with the counters above.
	//
	// DELIBERATE DIVERGENCE. BRE gates the same operations per TURN — one try of
	// each, a per-digit byte at record +0xFD (BRE.OVR 0x017AE0/0x017C4F) — which
	// with no banked turns comes to the same TurnsPerDay ceiling a day, spread one
	// per turn. Counting the day instead leaves that ceiling untouched and lets a
	// baron spend the allowance whenever they like, rather than returning to the
	// covert menu each turn to send the same agent again.
	CovertOpsToday map[CovertOp]int `json:",omitempty"`
	// RefundTaken records that this realm has already drawn the Queen's tax
	// refund today (#93), and is cleared with the counters above.
	//
	// BRE spells the same gate as two tests in its recap: no turn part-way
	// through (its turn-stage counter is 0) and none taken today. IB has no
	// equivalent counter to test — TurnProgress is a set of named flags, not
	// BRE's 0-20 stage number — so it records the day's draw directly.
	RefundTaken bool
	// LotteryTaken records that this realm has already been offered the Queen's
	// lottery today, and is cleared with RefundTaken. Set when the offer is made,
	// not when it is accepted: BRE runs the two as one first-play-of-the-day
	// block, so declining a ticket does not bring a second offer that day.
	LotteryTaken bool
	// TurnProgress records which stages of the current turn have already completed,
	// so a turn REPLAYED after an idle-boot skips what was done — no double income
	// or double charge, and no re-showing a menu the player already exited (GH #10).
	// Serialized (NOT json:"-"): surviving a cross-boot process restart is the whole
	// point. Cleared at turn-commit (PlayTurn) and on daily rollover (DailyMaintenance).
	TurnProgress TurnProgress
	// Protection is the turns of New Realm Protection left, LeagueProtection the
	// game days the League Coordinator's protection has left, and
	// ProtectOrderFrom and ProtectOrderSeq the board and packet number of the
	// Coordinator's last order about this realm (ibbs_protect.go).
	Protection       int
	LeagueProtection int    `json:",omitempty"`
	ProtectOrderFrom string `json:",omitempty"`
	ProtectOrderSeq  uint64 `json:",omitempty"`
	// Score is BRE's cumulative score (shown on the scores board, distinct from
	// Net Worth): += ScorePerTurn once per turn played, plus combat/covert score.
	// Seeded 0, and nothing in the economy takes it away — riots and spoilage do
	// not touch it. Matches BRE live data (a standard realm scored a flat
	// +213/turn, 8 turns = 1704).
	Score int
	// TechSlots holds the empire's research, one counter per slot. Only the six
	// slots named in balance.go do anything; the rest are dilution, exactly as in
	// the original. Research NEVER decays — selling Technology regions stops it
	// accumulating and freezes what is banked (see advanceTech).
	TechSlots [TechSlotCount]int
	// CreatedDay is the GameDay this realm was founded. It is what keeps the
	// never-played sweep from erasing a realm the same day it was created — its
	// owner is entitled to the day they joined, and on a multi-node board another
	// caller's login can roll the day over while they are still at the menu.
	CreatedDay int
	// Founded is when this realm was founded, as a Recorded stamp. Unlike
	// CreatedDay it means the same on every board, which is what lets Dupe
	// Checking tell which of a baron's two realms is the newer. Empty on a realm
	// founded before the field existed.
	Founded string `json:",omitempty"`
	// RealmID tells this realm from every other the planet has held, including
	// an earlier one under the same handle or name (realm_identity.go).
	RealmID    int `json:",omitempty"`
	LastPlayed string
	// LastActive is the unix time of this baron's most recent menu action, and
	// feeds only the online indicator on the roster screens. Zeroed on a clean
	// session end; see presence.go.
	LastActive int64 `json:"lastActive,omitempty"`
	Events     []Event
	// TerrorReports are the interplanetary terror ops this realm was not part
	// of, on its planet's side or against it, kept until the realm reads them
	// from the System menu (#384). At most MaxTerrorReports, the oldest dropped.
	TerrorReports []Event `json:",omitempty"`
	Mail          []Message
	// MailLost counts what a full inbox has deleted since the recap last showed
	// it. A tally rather than one recap event per message, so a flood of mail at
	// an absent player costs these few fields and not an event list without end.
	MailLost   *MailLoss   `json:",omitempty"`
	PirateHits []PirateHit // raids at the start of this turn; shown in the income report
	// RaidersThisTurn is the pirate-faction slots (PirateHit.Slot) that raided
	// this turn. Set alongside PirateHits at the same recap that drains
	// it, but left standing afterward so the Attack Pirates menu can flag the
	// raider for the rest of the turn; the next recap overwrites it, empty if
	// no new raid landed.
	RaidersThisTurn []int
	// Bribed lists the realms this empire holds a bribed agent inside. It is an
	// OFFENSIVE holding: it doubles this empire's own side of a covert roll
	// against that realm, and it is the list Expose Enemy Ops chooses from. The
	// JSON key is the one it carried when IB read the flag the other way round,
	// as a shield against the bribed realm's ops; the stored content is the same
	// list of realms either way, so old saves load unchanged.
	Bribed []string `json:"ImmuneFrom"`
	// ExposedFrom maps a rival realm's name to the GameDay through which Expose
	// Enemy Ops turns its operations against this empire away. The shield is per
	// realm, never blanket, and it is bought against one realm at a time.
	ExposedFrom map[string]int `json:"exposedFrom,omitempty"`

	// PendingRegions is untyped land waiting for its owner to say what to hold it
	// as: won in an attack or raid, cleaned of waste, or captured on ANOTHER
	// planet, where the strike resolves days later on a board its owner is not
	// logged in to (#107). The picker runs at once when the owner is present, and
	// at the start of their next turn for whatever is left. It is real land the
	// realm owns; it just has no type yet, which is why it is counted nowhere
	// until it is allocated, just as the original's region total leaves its pool
	// (+0xBA) out. The fallen-realm checks do count it (landless).
	PendingRegions int `json:"pendingRegions,omitempty"`

	// LateFills are bids on allied markets that filled after the lost-forces
	// timer had returned their gold. The goods wait here until the owner says, at
	// the start of their next turn, whether to pay for them (SettleLateFill).
	LateFills []LateFill `json:",omitempty"`

	// CoordinatorVote is the owner handle this baron votes for as the BBS
	// Coordinator (the elected player who gets the Coordinator menu). Changeable
	// any time from the System menu.
	CoordinatorVote string

	AllianceOffers []string      // legacy (pre-typed-treaties); migrated by EnsureTreaties
	TreatyOffers   []TreatyOffer // pending treaty proposals received
	TradeDeals     []TradeDeal   // pending barter offers received (respond in the Trading menu)

	Investments []Investment
	// The day's matured investments, paid out a share per turn
	// (matureInvestments): InvestDue is what is still to pay today, InvestShare
	// what one turn pays, and InvestHeld what earlier days left unpaid, kept in
	// whole thousands and added to the next day's payout. All zero in a save
	// that predates them, which paid each day's returns in one sum.
	InvestDue   int64  `json:"investDue,omitempty"`
	InvestShare int64  `json:"investShare,omitempty"`
	InvestHeld  int64  `json:"investHeld,omitempty"`
	Loans       []Loan // active Cash Relief loans (#40), each due on its DueDay

	// Debt is what the bank is collecting now: every loan past its due day, plus
	// what went unpaid on earlier days, grown daily (matureLoans).
	// LoanInstallment is the most one turn's collection takes, set at daily
	// maintenance. Zero in a save that predates it, which only delays collection
	// until the next maintenance sets it.
	LoanInstallment int64 `json:"loanInstallment,omitempty"`

	// Prices is this empire's own current unit buy prices — a persistent per-turn
	// random walk (#30; BRE gives every empire its own drifting prices). Only the
	// seven unit fields are used: regions price by holdings and food by the market,
	// so Land/Food here stay unused. A zero field means unseeded (a fresh empire's
	// first turn, or a pre-feature save) — callers fall back to the world base
	// (World.*Price) until the first walk step (World.stepPrices, once per turn in
	// PlayTurn) seeds it.
	Prices Prices

	// Macros maps a single uppercase letter (invoked in-game as Ctrl-<letter>)
	// to a saved keystroke sequence that is replayed when the player presses
	// that combo. BRE's "Write Macros" / Macro Editor feature.
	Macros map[string]string

	// Production percentages (should sum to ~100) for what Industrial
	// regions build. See Manufacture() in turn.go.
	ProdTroopers int
	ProdJets     int
	ProdTurrets  int
	ProdBombers  int
	ProdTanks    int
	ProdCarriers int
	// ProdGold is capacity the player has explicitly set aside for gold rather
	// than units. Capacity left unallocated pays out as gold too, so this is a
	// way of reserving it deliberately instead of by subtraction. 0 by default,
	// which leaves an existing empire producing exactly what it did before.
	ProdGold int
	// ProdInitialized distinguishes an empire whose production has been set up
	// (at creation, or by the player) from a pre-feature save whose Prod* are
	// all zero because the fields didn't exist. Without it, a player who sets
	// every percentage to 0 (all output → gold) has it reset to the default on
	// the next reload. See EnsureProduction.
	ProdInitialized bool
	Specialized     string // "" = none, else a unit type name; specialization concentrates output

	// Per-turn stats for the income report and End of Turn Statistics. They are
	// PERSISTED, and the reason is the door's transaction model rather than the
	// game clock: the stage that computes one of these and the screen that prints
	// it are separate transactions, and a FileStore transaction is
	// flock → reload → fn → save, with reload unmarshalling into a fresh world.
	// So a `json:"-"` field is zero by the time the screen asks for it, on a door
	// and on -local alike, while MemStore keeps the same object and every test
	// passes. That is how the "Your Industrial Zones built:" line came to be
	// missing from every real board (found 2026-09-14). Each is rewritten
	// unconditionally by the turn stage that owns it, so a persisted value cannot
	// go stale.
	LastSpoiled   int `json:"lastSpoiled,omitempty"`
	LastPopGrowth int `json:"lastPopGrowth,omitempty"`
	// LastRandomEvent is the line this turn's random event printed, or nil when
	// none fired. It is a report line rather than an Event because the original
	// PRINTS it in the End of Turn Statistics block and files nothing: three
	// instances across cap/kd3-01.cap and cap/eots-ibbs-01.cap all sit as the
	// last line of that block, after the food-spoilage line.
	//
	// The JSON key is not "lastRandomEvent": saves made before v0.3.2 hold
	// finished English text under that one, which would not load as a Msg.
	LastRandomEvent *Msg `json:"lastRandomEventMsg,omitempty"`
	// LastWasteSpread is how many regions this turn's spreading waste ruined
	// (spreadWaste), for the End of Turn Statistics.
	LastWasteSpread int `json:"lastWasteSpread,omitempty"`
	// LastInterest is the savings interest credited at the end of the previous
	// turn and InvestPaid this turn's share of the day's matured investments.
	// Both are reported at the START of a turn, so unlike the transients above
	// they have to survive the save: the turn that earns interest and the turn
	// that shows it are separate door runs.
	LastInterest int64 `json:"lastInterest,omitempty"`
	InvestPaid   int64 `json:"investPaid,omitempty"`
	// TurnStartGoldLost is what the money cap cut off this turn's income and
	// matured investments as they were paid in at the start of the turn. The
	// turn-start block zeroes it and each credit adds to it. It is shown under
	// the Spending menu, so it survives the save for a turn replayed after an
	// idle-boot.
	TurnStartGoldLost int64 `json:"turnStartGoldLost,omitempty"`
	// LoanPaid is what this turn's loan installment took from gold in hand, for
	// the turn's income report (collectLoanInstallment).
	LoanPaid int64 `json:"loanPaid,omitempty"`
	// PendingSupportPenalty and PendingMoralePenalty are stat points owed but not
	// yet applied. BRE accumulates the maintenance and food shortfall penalties in
	// two signed bytes on the empire record (+0x2ba support, +0x2b9 morale), less
	// whatever the baron paid to boost each, and clears both at the start of every
	// turn (BRE.EXE 0x397E, 0x398C). The morale byte lands in the civil-unrest
	// step, before that turn's menus (ResolveCivilUnrest); the support byte lands
	// at the end of the turn, in one update with the tax drift (endOfTurnSupport).
	// A boost can leave either negative, which raises the stat when it lands.
	// Persisted so they survive a mid-turn save.
	PendingSupportPenalty int `json:"pendingSupportPenalty,omitempty"`
	PendingMoralePenalty  int `json:"pendingMoralePenalty,omitempty"`
	// CivilWarSeverity is the percentage a pending civil war will destroy, filed
	// by a severe food or region-upkeep shortfall (BRE empire record +0x2bb) and
	// spent in the civil-unrest step (ResolveCivilUnrest).
	CivilWarSeverity    int  `json:"civilWarSeverity,omitempty"`
	LastCivilWar        int  `json:"lastCivilWar,omitempty"` // severity of the civil war that fired this turn, 0 if none
	LastRiot            bool `json:"lastRiot,omitempty"`
	LastMoraleDesertion int  `json:"lastMoraleDesertion,omitempty"`
	MadeTroopers        int  `json:"madeTroopers,omitempty"`
	MadeJets            int  `json:"madeJets,omitempty"`
	MadeTurrets         int  `json:"madeTurrets,omitempty"`
	MadeBombers         int  `json:"madeBombers,omitempty"`
	MadeTanks           int  `json:"madeTanks,omitempty"`
	MadeCarriers        int  `json:"madeCarriers,omitempty"`
}

// TurnProgress marks the stages of the current turn that have already completed,
// so replaying a turn interrupted by an idle-boot skips what was already done
// (GH #10). Correctness flags (IncomeCollected, MaintPaid, Fed) prevent
// re-applying a resource effect; the rest prevent re-showing a menu the player
// already exited. All are cleared at turn-commit (PlayTurn) and daily rollover.
type TurnProgress struct {
	IncomeCollected    bool  // turn-start Manufacture + CollectIncome + regions-cap reset done
	MaintPaid          bool  // paymentStage done (set with the forces/regions charge)
	SDIFunded          int64 // gold put into the SDI program this turn, against its allowance
	Decontaminated     int   // waste regions cleaned this turn, against the decontamination allowance
	Fed                bool  // feedStage done
	UnrestResolved     bool  // ResolveCivilUnrest done: morale penalty, desertion, civil war
	CovertDone         bool
	BankDone           bool
	SpendingDone       bool
	AttackDone         bool
	GooieDefenseDone   bool
	TradingDone        bool
	InterPlanetaryDone bool
	MessageDone        bool
}

// landless reports whether the realm owns no land at all, untyped land waiting
// in PendingRegions included: a realm whose only land is in the picker's pool
// still owns it, and must not fall for want of having typed it yet.
func (e *Empire) landless() bool {
	return e.Land+e.PendingRegions <= 0
}

// syncLand resyncs the authoritative Land total from Regions. Every place
// that changes an empire's regions must call this afterward.
func (e *Empire) syncLand() {
	e.Land = e.Regions.Total()
}

// EnsureRegions repairs the Land/Regions invariant after loading a save that
// predates region types (Regions zero) or is otherwise inconsistent. If the
// breakdown already sums to Land, it is a no-op.
func (e *Empire) EnsureRegions() {
	if e.Regions.Total() == e.Land {
		return
	}
	e.Regions = defaultRegionMix(e.Land)
	e.syncLand() // Land now equals the rebuilt total (defaultRegionMix sums to Land, so Land is unchanged)
}

// moraleFactor maps military morale (0-100) to a same-planet
// combat-effectiveness percent: morale x 0.6 + 50, so empty morale still fights
// at 50% and full morale at 110%. Binary-verified (see MoraleCombatSlope).
func moraleFactor(morale int) int {
	return MoraleCombatFloor + MoraleCombatSlope*morale/100
}

// remoteMoraleFactor is the same idea for an interplanetary battle, and the slope
// is not the same. The original applies it to the defender only; IB applies it
// to each attacking contributor as well (#404). BINARY-VERIFIED: the local builder multiplies morale
// by Real48 0.6 and adds 50 (BRE.OVR +0x0b72), the invasion builder divides it by
// Real48 175 and adds 0.5 (+0x1040). So a defender at full morale holds at 110%
// against a neighbor and 107% against an invasion.
func remoteMoraleFactor(morale int) int {
	return MoraleCombatFloor + RemoteMoraleSlopeNum*morale/RemoteMoraleSlopeDen
}

// remoteDefense is what a realm brings to an ARRIVING interplanetary strike:
// the same units as World.Defense, valued by the invasion resolver's own tank
// constant, and then scaled by morale — which World.Defense does not do because its
// callers apply moraleFactor themselves.
func (e *Empire) remoteDefense() int {
	sum := int64(e.Troopers) + int64(e.Turrets)*2 + int64(remoteTankStrength(e.Tanks, e.HQ))
	wide := techRaise(sum, e.TechMilitaryFactor()) * int64(remoteMoraleFactor(e.Morale)) / 100
	return int(min(wide, math.MaxInt32))
}

// EnsureProduction repairs the production percentages after loading a save that
// predates industrial production (all Prod* fields zero). It runs on every load,
// so it must NOT touch an empire that has already been initialized — otherwise a
// player who deliberately sets every percentage to 0 gets reset to the default.
func (e *Empire) EnsureProduction() {
	if e.ProdInitialized {
		return
	}
	e.ProdInitialized = true
	if e.ProdTroopers+e.ProdJets+e.ProdTurrets+e.ProdBombers+e.ProdTanks+e.ProdCarriers == 0 {
		e.ProdTroopers, e.ProdJets, e.ProdTurrets = DefaultProdTroopersPct, DefaultProdJetsPct, DefaultProdTurretsPct
		e.ProdBombers, e.ProdTanks, e.ProdCarriers = DefaultProdBombersPct, DefaultProdTanksPct, DefaultProdCarriersPct
		e.ProdGold = DefaultProdGoldPct
	}
}

// Offense is e's full attack strength — every usable unit committed (see
// FullForce/groundOffense). A regular attack may commit less (force select).
func (w *World) Offense(e *Empire) int {
	return w.groundOffense(FullForce(e), e)
}

// Defense is what e's units hold off a same-planet attack with, each valued by
// its Defense under w's rules and scaled by Technology. Callers apply morale.
func (w *World) Defense(e *Empire) int {
	var sum int64
	for _, g := range MilitaryGoods {
		sum += w.unitStrength(g, *g.Count(e), w.unit(g).Defense, e.HQ)
	}
	return techStrength(sum, e)
}

// techStrength is a unit-strength sum scaled by e's Technology. The sum is held
// at the 32-bit ceiling before the multiplier and the result after it, so
// neither wraps on a 32-bit build.
func techStrength(sum int64, e *Empire) int {
	return int(min(techRaise(min(sum, math.MaxInt32), e.TechMilitaryFactor()), math.MaxInt32))
}
