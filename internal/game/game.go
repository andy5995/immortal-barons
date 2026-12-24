package game

import (
	"encoding/json"
	"math"
	"math/rand"
	"reflect"
	"sync"
	"time"
)

// game.go — the World: the one shared object a board's whole game lives in,
// how a fresh one is built, and the lock every mutation goes through.

type Prices struct {
	// Land is persisted for save-format compatibility but no longer read:
	// region pricing comes from regionCost, which climbs with holdings.
	Land, Trooper, Jet, Turret, Tank, Carrier, Bomber int
}

// Investment is a term deposit: an amount locked until MaturesDay, paying
// out Return (principal + interest at the rate in effect when invested).
type Investment struct {
	Amount     int64 // principal locked
	Return     int64 // total paid out at maturity (principal + interest)
	MaturesDay int   // GameDay at/after which it pays out
}

// Investment tuning (v1, tunable — see docs/mechanics-reference.md).
const (
	// Investment term bounds — live-BRE-verified (screenshot, 2026-07-17): the
	// bank prints "There is now a 2 day minimum on investments." and the prompt
	// reads "How many days would you like to invest for? (2; 10)". So min 2, max
	// 10, and BRE's own suggested value is the minimum (2), not 0.
	MinInvestDays = 2
	MaxInvestDays = 10

	// The daily investment rate is held in TENTHS of a percent, which is the
	// resolution BRE works in: its Standard Investment Rate knob states the
	// return over ten days (35 → 3.5%/day), the Investments screen prints two
	// decimals ("5.00%"), View Bank Rates prints one ("5.0%"), and the bank
	// nudges the floating rate by half a point. A whole-percent rate can express
	// none of that, and its band ran to 25%/day — two and a half times BRE's
	// ceiling, which a ten-day term compounds into a ninefold return.
	//
	// The floating rate has no band: it drifts with how much is invested, and
	// the bank's rails pull it back toward the Standard rate (adjustInvestRate).
	DefaultInvestRate = 35 // 3.5%/day, matching Config.StdInvestRate's default

	// legacyPercentRateMax is the highest rate that loads as a whole-percent
	// figure from a save written before v0.0.4. The rails keep a live rate
	// above 14 (half the lowest Standard rate, less one day's largest fall), so
	// 13 and below can only be the old unit.
	legacyPercentRateMax = 13
)

// RemoteScore is one empire's score as reported by another board's
// exported inter-BBS packet.
type RemoteScore struct {
	Empire   string
	NetWorth int
	Land     int
	Score    int // BRE cumulative score (Empire.Score); 0 in pre-Score packets
	// Protected marks a realm under protection (Empire.Protected), so the boards
	// that read this packet can leave it off their target lists — the same
	// courtesy a local attack list extends. It can go stale in transit (a strike
	// takes days, protection counts down), so the target board still refuses an
	// arriving strike on its own authority; this only stops a baron spending
	// forces on a target that was already known to be untouchable. Absent from a
	// packet written before this field existed, which reads as unprotected.
	Protected bool `json:",omitempty"`
	// OwnerHash identifies the baron behind this realm to the duplicate-user
	// check without putting anyone's BBS handle in a file that crosses the
	// league — see dupe.go. Sent only while the sending board has Dupe Checking
	// on, and absent from packets written before the field existed.
	OwnerHash string `json:",omitempty"`
	// FormerName is the name this realm carried before its one rename, so the
	// rest of the league can say that the two rows are one realm (#235). Without
	// it a rename reads on every other planet as one realm leaving and another
	// arriving, since ImportBoard replaces a board's snapshot whole.
	//
	// Empire.FormerName is kept for the life of the realm — it is the marker
	// that spends the one rename — so this rides in every later export too, and
	// the receiving board is what bounds the announcement: ImportBoard posts the
	// news only while the snapshot it is replacing still held the old name.
	FormerName string `json:",omitempty"`
	// PriorNames are the names a sysop's renames moved this realm off
	// (Empire.PriorNames), sent so other planets follow those renames as they
	// follow FormerName: the realm's spy reports move to its new name, and the
	// news says it was renamed rather than that one realm left and another came
	// (#321).
	PriorNames []string `json:",omitempty"`
	// Founded is the realm's Empire.Founded, sent beside OwnerHash so the board
	// holding the baron's other realm can tell which is the newer and lock only
	// that one (#323). Empty when the realm predates the field.
	Founded string `json:",omitempty"`
	// Letter is the realm's slot letter on its own planet (Empire.Letter), which
	// is what every other planet shows and picks it by (#332). Screens read it
	// through RemoteBoard.LetteredScores, which covers a missing or bad one.
	Letter string `json:",omitempty"`
}

// PriorRealmNames returns every name this score's realm used to answer to — the
// one a player's rename moved it off (FormerName) and any a sysop's did
// (PriorNames) — so a receiver walks either kind of rename through one place.
func (s RemoteScore) PriorRealmNames() []string {
	return priorRealmNames(s.FormerName, s.PriorNames)
}

// SentPriorNames caps how many of a realm's sysop-rename names a score carries,
// newest kept. A receiver only needs the name it last knew the realm by, and
// scores go out whenever they change, so older ones are long since followed;
// Empire.PriorNames itself is never trimmed, since it holds names against re-use.
const SentPriorNames = 4

// RemoteBoard is a snapshot of another board's scores, imported via an
// inter-BBS packet.
type RemoteBoard struct {
	BoardID string
	Date    string
	Scores  []RemoteScore
	// Market is that planet's Trading Market as of this snapshot, for barons here
	// to bid on. It is stale by a packet round trip by definition, which is why a
	// bid is an offer the far board may refuse rather than a purchase.
	Market []RemoteListing `json:",omitempty"`
}

// PlanetTotals is a snapshot of planet-wide aggregates over living empires.
type PlanetTotals struct {
	Population int // Σ Empire.People
	Regions    int // Σ Empire.Land
	NetWorth   int // Σ NetWorth(e)
}

// DailyBulletin is one day's frozen header: the totals at that day's
// maintenance and the change since the prior day.
type DailyBulletin struct {
	Totals PlanetTotals
	Change PlanetTotals // Totals minus the previous day's Totals
}

type World struct {
	Empires []*Empire
	Prices  Prices
	Config  Config `json:"-"` // authoritative copy is config.json; Load sets this
	// Rules are the values this world plays by, resolved from Mods when the
	// world is loaded; nil plays the base rules (rules.go). Mods names the mods
	// the game was reset with, which outlive a timed end of game and change
	// only at the next sysop reset (#202).
	Rules *Rules `json:"-"`
	// Tally counts what the mechanics did, for a simulation; nil in play.
	Tally *Tally   `json:"-"`
	Mods  []ModRef `json:",omitempty"`
	// PendingLeagueReset is the Coordinator's reset order this board refused
	// because it could not play its mods, or its change of the mods in play
	// (LeagueReset.ModsSerial). It stays on the world so a later
	// planetary run can carry out the same order once the sysop makes the mods
	// playable; an applied order replaces or clears it.
	PendingLeagueReset *LeagueReset `json:",omitempty"`
	// LeagueResetOrder is, on the Coordinator, the reset order that began the
	// game it is playing, with the mods the last DeclareLeagueMods gave it,
	// kept to send again to a board still in an earlier game or without the
	// mods (ibbs_game.go).
	LeagueResetOrder *LeagueReset `json:",omitempty"`
	// PendingLeagueNumber and PendingLeagueKey are the league the pending
	// order came from: its number and the hex of its Coordinator's public key.
	// A board that has since moved to another league discards the order.
	PendingLeagueNumber int    `json:",omitempty"`
	PendingLeagueKey    string `json:",omitempty"`
	GameDay             int
	InvestRate          int // tenths of a percent per day, floats each daily maintenance
	// FoodMarketSupply is the shared planet-wide pool of food available to buy
	// today; buying depletes it, selling replenishes it, and it resets to
	// FoodMarketDailySupply each day's maintenance (issue #19).
	FoodMarketSupply int
	// RefundPool is the planet-wide purse the Queen Royale's tax refund is paid
	// out of (#93). Crown tax paid flows in; each realm's first login of a game
	// day draws a share back out. Seeded at QueenRefundPoolSeed; a world saved
	// before the refund existed loads with 0 and fills from the next tax payment.
	RefundPool    int64
	LastMaintDate string
	// StartedDate is the real date the game actually began — the first day
	// maintenance ran with the game underway. Config.GameStartDate is the date a
	// sysop SCHEDULED it for and is usually empty (start immediately), so it
	// cannot answer "when did this game start?" on its own. The opening menu
	// shows this, the way BRE prints its start date above the menu.
	StartedDate string
	// OwnGameBegan is when this board last began a game by itself (Reset or
	// endGame), Recorded, and empty after a league reset. Packets sent before
	// it belong to the old game (fromBeforeOwnGame).
	OwnGameBegan string `json:",omitempty"`
	// LastMaintRun is the REAL date maintenance last actually ran, as distinct
	// from LastMaintDate, which is the game's own clock. It guards against a
	// second run on the same real date. The two no longer diverge for long:
	// since 990bf776 DailyMaintenance simulates every missed day in one call,
	// uncapped (MaxCatchUpDays), so a board left idle for a week catches up in
	// full on its next run rather than staying a week behind.
	LastMaintRun string

	// NewsToday/NewsYesterday split the planetary news feed by day; the JSON
	// key stays "Bulletin" (the field's old name) so old saves load their
	// lines into today's news. BulletinToday/BulletinYesterday are the frozen
	// daily headers of planet-wide totals; see rollNews.
	NewsToday         NewsFeed `json:"Bulletin"`
	NewsYesterday     NewsFeed
	BulletinToday     DailyBulletin
	BulletinYesterday DailyBulletin
	// Threats is what other planets have aimed at this one, as watchers reported
	// it — records beside the frozen news lines, so the Incoming view can count
	// them down live (#268). See threats.go.
	Threats []Threat `json:",omitempty"`
	// ThreatHeard is when each of those was filed here, by threatKey: the age
	// of the intelligence. Local only, never sent.
	ThreatHeard map[string]string `json:",omitempty"`
	// Battles is the league-wide attack log the world report is drawn from. It
	// travels with the scores broadcast, so every board can show the whole
	// league's wars rather than only its own (#233).
	Battles []BattleLogEntry `json:",omitempty"`
	// BattleSeen is the highest Seq taken in from each board, by board ID.
	BattleSeen map[string]int `json:",omitempty"`

	// BattlesTotal/ConquestsTotal count conventional battles and outright
	// conquests for the lifetime of the process. Not persisted: they exist so the
	// -spectate balance probe can report whether AI aggression actually fires,
	// without parsing the news prose.
	BattlesTotal   int `json:"-"`
	ConquestsTotal int `json:"-"`

	// CovertQueue holds the local covert operations that have been paid for and
	// are waiting on daily maintenance to resolve — BRE's type-7 records. Added
	// after v0.0.5, so a world saved before it loads with an empty queue.
	CovertQueue []QueuedCovertOp `json:",omitempty"`

	// AIRetired records that RetireAIBarons has swept this world. Written even
	// when false, because absent has to mean "saved before the sweep existed"
	// rather than inheriting a fresh world's true. TEMPORARY, added in v0.2.0 —
	// it goes when internal/game/retire_ai.go does.
	AIRetired bool

	Alliances     []string // legacy (pre-typed-treaties); migrated by EnsureTreaties
	Treaties      []Treaty
	LastMaster    string // crowned at league end (endGame); shown as "Last Planetary Master"
	CurrentMaster string // daily region-count leader (planetMaster), tracked by postMasterNews
	// Directives is the BBS Coordinator's standing notice to the planet, shown
	// to every player each time they choose Play. IB's own; the original has
	// none. It outlives the office: a new Coordinator replaces or clears it.
	// Planet-local, never sent to another board.
	Directives   *Message `json:",omitempty"`
	RemoteBoards []RemoteBoard
	// SysopNotices are transport faults for the person running the game, not
	// for its players: a packet that could not be delivered, orders that failed
	// their check. They are NOT persisted (json:"-") and are drained by the
	// planetary step into its run report, because a bulletin is the wrong place
	// for them — no player can act on one, and a fault that repeats every
	// exchange would bury the day's real events.
	SysopNotices []string `json:"-"`
	// SysopReports are for the same reader and drained the same way, but report
	// no fault, so they raise no alarm: a board's answer to a Coordinator's
	// protection order.
	SysopReports []string `json:"-"`

	// LastFaultNotices is the previous run's notices, kept so a run can tell a
	// NEW fault from one it has already reported (#187). A fault that persists
	// is reported on every run, as it should be, but only its first run exits
	// non-zero and runs the sysop's hook: an alarm that fires for a week is an
	// alarm nobody reads by the second day.
	LastFaultNotices []string `json:",omitempty"`
	// ScoresSentHash and ScoresSentDate record the last scores snapshot queued
	// for the league and the day it went out on, so ExportScores can skip an
	// unchanged one until the next day. Clearing the hash forces a resend.
	ScoresSentHash string `json:",omitempty"`
	ScoresSentDate string `json:",omitempty"`
	// FaultsSeen counts the transport faults recorded since FaultsSince, for the
	// line Game Setup shows a sysop (#187). The log and the run report are where
	// the faults themselves live; this is only the count that gives an operator
	// a reason to open them, since a scheduled run's output goes nowhere anybody
	// reads. Cleared by -reset with the rest of the world.
	FaultsSeen  int    `json:",omitempty"`
	FaultsSince string `json:",omitempty"` // the day the count started, YYYY-MM-DD
	// heldNoted dedupes the protocol-hold notice to one per board per run. Not
	// persisted: a new run should say so again.
	heldNoted map[string]bool
	Pirates   []PirateFaction

	// LastPacketFrom records when (wall-clock) a packet from each board was last
	// ACCEPTED here, a bounce included, and BoardVersion the game version that
	// board last said it was running. Neither is gameplay: they are what the
	// sysop reports need (LastPacketReport, BBSInfoReport) to answer "who has gone
	// quiet" and "who is too old to read our packets". ProtocolHoldCurrent also
	// reads LastPacketFrom, to tell a stalled link from a held file left behind.
	LastPacketFrom map[string]string `json:",omitempty"`
	BoardVersion   map[string]string `json:",omitempty"`
	// ProtocolHeldAt is when a packet from each board was last set aside for a
	// protocol this build cannot read, on the same wall clock as LastPacketFrom.
	// A hold newer than the board's last applied packet is a link still stalled;
	// an older one is a leftover the board has since talked past (#190).
	ProtocolHeldAt map[string]string `json:",omitempty"`

	// LeagueRuleset is the fingerprint of the rules this board last took to be
	// the league's, and PastRulesets the ones it replaced in the last
	// RulesetGraceDays, each with a WALL-CLOCK stamp of when. They stop a rules
	// change from destroying the traffic already in flight when it happens — see
	// RulesetDivergent (#264).
	//
	// Wall clock, not the game date, for the reason LastPacketFrom gives: a
	// planetary run has no Today (it is a play-session field), and the question
	// is how long a packet has been on the wire, which is real elapsed time.
	LeagueRuleset string            `json:",omitempty"`
	PastRulesets  map[string]string `json:",omitempty"`

	// LeagueSettings is the fingerprint of the league's settings without its
	// mods, as the Coordinator last stated it (Packet.Settings). Empty until a
	// packet from the Coordinator has been applied.
	LeagueSettings string `json:",omitempty"`

	// BoardRuleset records the fingerprint of the league rules each board last
	// said it was PLAYING BY, which is not the same question as which rules the
	// Coordinator last sent: a board that missed a broadcast, or whose sysop
	// edited config.json after adopting one, reports its own (#264). Read only
	// by BBSInfoReport.
	BoardRuleset map[string]string `json:",omitempty"`

	// TravelTimes is the average packet round trip to each other board, in days
	// — see ibbs_travel.go.
	TravelTimes map[string]float64
	// TravelSeen is when each board's last probe came home, RFC3339. The average
	// above carries no age of its own, so a link that stops delivering leaves its
	// last good figure on the screen forever, reading as a healthy transport —
	// which is what happened to a board whose packets had not moved for three
	// days. Absent for a board measured before this was kept, which is why the
	// screen says nothing rather than guessing at an age.
	TravelSeen map[string]string `json:",omitempty"`

	// Market holds every empire's listings on the general Trading Market (#17);
	// listed goods are escrowed out of the seller's inventory. MarketProceeds
	// accrues each seller's unpaid sale gold, deposited at daily maintenance.
	// Both are keyed by realm NAME — see MarketListing.Realm for why the owner
	// handle could not do the job. A save from before that key change carried
	// both under different names; nothing migrates them, since no released
	// version's market had been traded on.
	Market         []MarketListing
	MarketProceeds map[string]int64 `json:"MarketProceedsByRealm"`

	// Inter-BBS (interplanetary) play — see ibbs.go. GroupAttacks assemble
	// locally until they depart; Outbox holds packets queued for other boards;
	// SpyDatabase holds spy reports: other planets' shared across this one, local
	// ones private to the buyer (SpyEntry.By).
	GroupAttacks []GroupAttack
	// NextAttackID is the wire key every interplanetary action takes its id from —
	// group and individual attacks, special ops, trade deals, spy recon and terror
	// ops all draw on it. It is never reused, and a reset leaves it counting: an
	// answer to the old game's strike 1 would otherwise settle the new game's.
	//
	// That makes it a running total of everything the board has sent, which is
	// exactly what a wire key wants and exactly what a player must not be shown
	// (#254). Nothing player-facing carries it: a group attack is displayed and
	// joined by its SLOT (GroupAttack.Slot, a small number reused once the party
	// comes home), and no other action is referred to again once it is sent, so
	// none of them shows a number at all.
	NextAttackID int

	// LastRealmID is the newest Empire.RealmID given out.
	LastRealmID int `json:",omitempty"`

	// StrikeEnds records how the most recent strikes from here ended: by a
	// result or by the lost-forces timer (#393).
	StrikeEnds []StrikeEnd `json:",omitempty"`

	// InFlight holds strikes that have left this board and are waiting for a
	// result packet. A result clears the matching entry; one that waits too long
	// has its forces given back instead (Config.LostForcesDays, #96).
	InFlight []InFlightStrike
	// GivenUp holds what the lost-forces timer took off InFlight, for a result
	// that arrives late (ibbs_late.go). Bounded by LateResultDays and MaxGivenUp.
	GivenUp []InFlightStrike `json:",omitempty"`
	Outbox  []Packet
	// Outgoing holds packets that are numbered and signed and waiting to be
	// written to the outbound directory (SealOutbox). They are saved with the
	// world BEFORE their files are written and are never changed afterward, so
	// a run that stops between the two writes the same packets again under the
	// same numbers, and the far board drops the second copy. Empty except
	// across such a stop.
	Outgoing    []Packet `json:",omitempty"`
	SpyDatabase []SpyEntry
	// Annihilator is this planet's own doomsday weapon, one at a time, from the day a
	// baron starts it until it flies. Incoming is one aimed AT this planet that
	// another board has told us about — visible while it is being built and while
	// it is in the air, which is what gives the jets something to shoot at (#16,
	// #63).
	Annihilator *Annihilator
	// Incoming is every weapon aimed at this planet that a board has told us
	// about — one per builder. It was a single slot until 2026-09-13, which
	// silently folded a second board's weapon into the first's record: the
	// launch news fires only on the transition to flying, so the second planet's
	// warning was never posted, and whether its weapon landed at all came down
	// to whether its next status happened to arrive before its arrival instant.
	// The original tracks several too, which is what its numbered picker is for.
	Incoming []*Annihilator `json:"IncomingGooies,omitempty"`
	// IncomingOne is the pre-list field, migrated by EnsureIncoming. The JSON key
	// stays "Incoming" so a save written before the list loads its weapon.
	IncomingOne *Annihilator `json:"Incoming,omitempty"`
	// AnnihilatorDone is the arrival instant of the last weapon from each board
	// that this planet has finished with — burned out, or shot down. A board
	// re-announces a weapon in flight on every planetary run so a single lost
	// packet cannot keep it from landing (a divergence: the original sends
	// one attack packet at arrival and never repeats), and the price of repeating
	// is that a copy can outlive the weapon and raise the siege a second time.
	// Matching the instant is what tells a late copy of a finished weapon from
	// the first word of a new one, and it has to be identity rather than age: a
	// board that was offline across the arrival looks exactly like one being told
	// twice, and refusing both to catch the second is what lost a weapon.
	//
	// Dismantling records nothing, and cannot: a weapon can only be scrapped
	// before it launches, so it has no arrival instant to record. The removal
	// still runs through forgetIncoming, which is the single exit from Incoming
	// and where the write lives; it is simply a no-op on that path.
	// Keyed by builder board.
	AnnihilatorDone map[string]string `json:",omitempty"`
	// ClockOffset is the test-clock shift in force when this world was last
	// written (see clock.go), as a Go duration. Empty in every real game. It is
	// here, in the shared game data rather than in a per-install file, because
	// what it guards is IN the game data: once a board has written instants from
	// a shifted clock, a later run on a smaller shift reads them as far-future
	// events — a weapon that never lands, a probe that never returns. Loading
	// refuses that rather than letting the game quietly disagree with itself, and
	// a save restored from a backup taken under a shift still refuses.
	ClockOffset string
	// BulletinDigest fingerprints every bulletin this board holds, keyed
	// "<scope>/<name>", so an edited file can be told from an untouched one
	// without keeping a second copy of it. BulletinsKnown marks the scopes
	// already recorded once, so the files a board had before this existed are
	// the baseline rather than a day's worth of news. See bulletin.go.
	BulletinDigest map[string]string `json:",omitempty"`
	BulletinsKnown map[string]bool   `json:",omitempty"`
	// PendingBulletins is a league set that has just arrived and still has to
	// reach the disk. Not persisted: internal/store drains it in the same run
	// that applied the packet.
	PendingBulletins *BulletinSet `json:"-"`
	// LeagueBulletinFaults is what went wrong writing the last league set to
	// disk. Kept until the next set is written, so a fault that persists is
	// reported on the runs between sets too and does not look new at each set.
	LeagueBulletinFaults []string `json:",omitempty"`

	// SpyGuys counts, per foreign planet, the game days a watcher of theirs has
	// left here. It is the WATCHED board that holds this. BRE keeps no record on
	// the planet paying for the man; IB keeps SpyGuysSent for that.
	SpyGuys map[string]int `json:",omitempty"`
	// SpyGuysSent is this planet's own list of the watchers it has posted, per
	// target planet, so every baron here can see them (Send SpyGuy shows it).
	SpyGuysSent map[string]SpyGuyPost `json:",omitempty"`

	// League packet authentication (#53). CoordKey is the ed25519 private key,
	// held only by the Coordinator's board; CoordPub is the matching public key,
	// held by every board. Both load from files rather than saving with the
	// world, so a world file that leaks does not leak the league's key.
	CoordKey []byte `json:"-"`
	CoordPub []byte `json:"-"`
	// BoardKey is this board's own ed25519 private key, which signs every
	// outbound packet so other boards can prove where it came from (#118). Read
	// from board.key at startup like the two above, never serialized.
	BoardKey []byte `json:"-"`
	// The packet ledger: kept in a file of its own beside the world
	// (store.LedgerFile), not in it, because it must outlive a reset.
	//
	// OutSeq numbers this board's outbound packets. Every other board drops a
	// packet numbered no higher than the last it applied from this one, so a
	// board that reset alone and counted from 1 again would have its new game
	// silently discarded across the league.
	//
	// HighSeq holds the highest packet number applied from each board, which is
	// what an inbound packet is checked against so nothing is applied twice.
	// Kept across a reset, it is what stops a late or duplicate copy of an old
	// packet — a league reset order included — being applied to the new game.
	// ReplayFloor and SeenSeqs let a packet that arrives behind a later one
	// still apply: every number at or below the floor counts as seen, and
	// SeenSeqs lists, sorted, those applied above it (IsPacketSeen). SentAt
	// holds, for the same numbers, the Packet.Sent each was applied with, in
	// Unix seconds, which tells a reused number from a copy.
	//
	// BattleSeq is the last number handed to an entry in this board's battle
	// log. In the ledger for OutSeq's reason: the other boards remember the
	// highest number they took from this one (BattleSeen), so restarting from 1
	// after a reset would have them ignore this board's battles.
	//
	// LeagueGame is the league game this board is playing: the Game of the last
	// Coordinator reset it carried out or took (ibbs_game.go). In the ledger
	// because the reset it numbers erases the world. LeagueModsSerial is the
	// ModsSerial of the mods this board took for that game, kept beside it since
	// a board's own end-of-game reset changes neither.
	//
	// LedgerGen counts the saves of the world and ledger as a pair, and belongs
	// to the store (store.Save), which writes it into both files.
	// LedgerRestart is the log line for a restart of the counts, by the store
	// for a ledger lost on load or by noteRestored for one put back from a
	// backup; the save that keeps the restart writes it, so a load nothing
	// saves logs nothing.
	LedgerGen        uint64                      `json:"-"`
	LedgerRestart    string                      `json:"-"`
	OutSeq           uint64                      `json:"-"`
	LeagueGame       uint64                      `json:"-"`
	LeagueModsSerial uint64                      `json:"-"`
	BattleSeq        int                         `json:"-"`
	HighSeq          map[string]uint64           `json:"-"`
	ReplayFloor      map[string]uint64           `json:"-"`
	SeenSeqs         map[string][]uint64         `json:"-"`
	SentAt           map[string]map[uint64]int64 `json:"-"`
	LeagueDiplomacy  string                      // coordinator's league-wide declaration, made with a league reset
	LeagueNodes      []LeagueNode                `json:"-"` // league roster, loaded from ibnodes.dat at startup

	// Awaiting holds, for each board, this board's packets to it that no
	// receipt has confirmed yet (#393, ibbs_receipts.go). Saved with the world,
	// not the ledger, because it names packets in the world's own outbox: a
	// world rolled back past a save must not wait on a packet it never sent.
	Awaiting map[string]map[uint64]Await `json:",omitempty"`
	// Arrived is, for each board, the numbers of its packets that most recently
	// arrived here, oldest first (NoteArrival), which receipts list. Saved with
	// the world rather than the ledger, so a lost ledger does not make every
	// sender resend what was already applied here.
	Arrived map[string][]uint64 `json:",omitempty"`
	// Holding is, for each board, its packets this board held for their
	// ruleset on the last planetary run (NoteHeld), which receipts list apart
	// from Arrived (#397). Saved so a packet sent between runs carries it too.
	Holding map[string][]uint64 `json:",omitempty"`

	// Transit holds packets that arrived here addressed to another board and are
	// waiting to be handed on. Kept apart from the Outbox because they must go
	// out exactly as they came in — see ForwardPacket — so each is the packet's
	// own JSON rather than a Packet, which would drop the fields this build does
	// not know. Saved with the world before the files are written, so a run that
	// dies before writing does not lose someone else's packet. A save that held
	// them as Packets reads back as the
	// same JSON objects.
	Transit []json.RawMessage
	// The league freeze (ibbs_freeze.go). FreezeSerial is the last order applied
	// (the order's packet number), which a quiet report must name to count;
	// FrozenAt is when this board froze, which the thaw moves every deadline on
	// by. QuietSince is when this board last applied real traffic while frozen,
	// and QuietSent the value it last reported, and QuietSentVersion the version
	// it reported it from: a board updated while frozen reports again, so the
	// Coordinator learns which version each board is now running. QuietBoards
	// is the Coordinator's record of every board's report.
	FreezeSerial     uint64            `json:",omitempty"`
	Frozen           bool              `json:",omitempty"`
	FreezeMessage    string            `json:",omitempty"`
	FrozenAt         time.Time         `json:",omitzero"`
	QuietSince       time.Time         `json:",omitzero"`
	QuietSent        time.Time         `json:",omitzero"`
	QuietSentVersion string            `json:",omitempty"`
	QuietBoards      map[string]string `json:",omitempty"` // board -> StoredStamp
	// ThawedAt is when the last freeze ended. Link alarms count a board's
	// silence from no earlier than this, since nothing moved while frozen.
	ThawedAt time.Time `json:",omitzero"`
	// PlanetDiplomacy is this board's own chart of where it stands with each
	// other planet — an annotation the BBS Coordinator keeps for their players,
	// binding nothing and never sent anywhere. See ibbs_diplomacy.go.
	PlanetDiplomacy map[string]PlanetRelation

	// Player preferences, kept here only so an older save can be
	// migrated: EnsurePrefs copies them onto each realm, and nothing reads them
	// afterward. New code wants Empire.Prefs.
	EnterExitsBuy  bool
	DepositEndTurn bool
	AutoPayMaint   bool
	AutoFeed       bool
	VisitCovert    bool
	VisitTrading   bool
	VisitMessage   bool

	Today string `json:"-"` // ISO date for this session

	// unroutableSink absorbs a payload addressed to a board the roster cannot
	// place, and unroutableNoted keeps the sysop notice to one per board per run
	// rather than one per payload. Both are unexported, so neither is saved.
	// See outboxFor.
	unroutableSink  Packet
	unroutableNoted map[string]bool

	mu  sync.Mutex // guards concurrent access when a server shares one World
	rng *rand.Rand
	// nameRng is a SEPARATE stream for cosmetic AI-name generation, so choosing
	// names never perturbs the gameplay rng — seed-reproducible combat/events stay
	// identical no matter how many names are drawn.
	nameRng *rand.Rand
	// setupRng is a THIRD stream, for one-time world setup that is random but not
	// gameplay — currently the pirate factions' starting hoards. It is separate
	// for nameRng's reason: seeding nine factions costs 72 draws, and taking them
	// from the gameplay rng shifts every roll after it, so adding a setup step
	// silently re-runs every fixed-seed test's trajectory. Three unrelated tests
	// failed that way when the hoards were added.
	setupRng *rand.Rand
	store    Store // transaction backend for With: in-memory (web) or file-per-action (door)
	// storeErr holds the first Transact this session could not commit. It is
	// deliberately unexported and unserialized: it describes this process's
	// failure to write the file, not anything about the world's own state.
	storeErr error
	// readErr holds the first Snapshot (Read) that failed. Kept apart from
	// storeErr because nothing was lost: a read writes nothing back.
	readErr error
	// reloadGen counts wholesale reloads of the empire set. The door's FileStore
	// bumps it on every reload (which replaces every *Empire); a per-session
	// cache of the active empire (menu.ctx) re-resolves its handle when the count
	// changes. The web's in-memory store never reloads, so it stays 0 and the
	// cache is resolved once — the same stable pointer the pre-handle code held,
	// so concurrent onboarding (AddHuman) never races a cached read.
	reloadGen uint64
}

func NewWorld(cfg Config) *World { return NewWorldSeed(cfg, time.Now().UnixNano()) }

func NewWorldSeed(cfg Config, seed int64) *World {
	// nameRng is salted off the same seed so names are deterministic per seed yet
	// draw from a stream independent of gameplay rng.
	w := &World{
		Config:   cfg,
		rng:      rand.New(rand.NewSource(seed)),
		nameRng:  rand.New(rand.NewSource(seed ^ 0x4149_6e61_6d65)),
		setupRng: rand.New(rand.NewSource(seed ^ 0x5365_7475_7021)),
	}
	w.store = &MemStore{w}
	w.initFreshGame()
	return w
}

// ResetForLeague wipes this board's world and starts it over on the
// Coordinator's order (#65), as Reset does. One thing outlives it: the packets
// this board is relaying for others (Transit), which belong to other boards'
// games, not to this one.
func (w *World) ResetForLeague(startDate string) {
	transit := w.Transit
	w.initFreshGame()
	w.Transit = transit
	w.StartedDate = startDate
	w.LastMaintDate = startDate
}

// initFreshGame installs a brand-new game onto w. A reset is a reset: every
// field the save holds is erased, and the fresh game's defaults below are
// applied from the config. What is left alone is what the save does NOT hold —
// the fields tagged `json:"-"`, which are the config, the roster and keys read
// from their own files, the packet ledger kept in its own file (OutSeq,
// HighSeq, ReplayFloor, SeenSeqs, SentAt) and this process's counters — and the
// unexported machinery: the mutex, which a reset inside a transaction is
// holding, the random sources and the store. It is the rule store.copySaved
// applies to a reload, for the same reason: a field added later is covered
// without anyone having to list it.
//
// It is the SINGLE definition of what a fresh game contains, called at world
// creation (NewWorldSeed) and by every reset. Add any new creation-time world
// default here, not in NewWorldSeed.
func (w *World) initFreshGame() {
	mods, pending, pendingNum, pendingKey := w.Mods, w.PendingLeagueReset, w.PendingLeagueNumber, w.PendingLeagueKey
	lastID := w.NextAttackID
	v := reflect.ValueOf(w).Elem()
	for i := range v.NumField() {
		if f := v.Type().Field(i); f.IsExported() && f.Tag.Get("json") != "-" {
			v.Field(i).SetZero()
		}
	}
	// A refused league order outlives the game that was running when it came;
	// applyLeagueReset clears it once an order is carried out.
	w.Mods, w.PendingLeagueReset = mods, pending
	w.PendingLeagueNumber, w.PendingLeagueKey = pendingNum, pendingKey
	w.NextAttackID = lastID
	w.Prices = w.defaultPrices()
	w.InvestRate = DefaultInvestRate
	w.FoodMarketSupply = FoodMarketDailySupply
	w.RefundPool = QueenRefundPoolSeed
	// A fresh world has no bulletins, so both scopes start KNOWN and empty: the
	// silent baseline in RecordBulletins exists for a save made before bulletins
	// did, not for a board whose first bulletin is genuine news.
	w.BulletinsKnown = map[string]bool{"league": true, "local": true}
	// The world's own copies are migration input for older saves (see
	// prefs.go). A fresh world has no realm to migrate, so they simply hold the
	// same defaults every new realm is founded on.
	d := DefaultPrefs()
	w.VisitCovert, w.VisitTrading, w.VisitMessage = d.VisitCovert, d.VisitTrading, d.VisitMessage
	w.EnterExitsBuy, w.DepositEndTurn = d.EnterExitsBuy, d.DepositEndTurn
	w.AutoPayMaint, w.AutoFeed = d.AutoPayMaint, d.AutoFeed
	// A fresh game has no barons to sweep, and saying so here keeps the
	// retirement migration off every new world. TEMPORARY (v0.2.0) — goes with
	// internal/game/retire_ai.go.
	w.AIRetired = true
	if w.Config.Pirates {
		// seedPirates, not EnsurePirates: a FRESH game gets the starting hoard.
		// EnsurePirates is the migration path for a save that predates the
		// factions, and deliberately leaves an under-way game's pirates empty.
		w.seedPirates()
	}
}

// EnsureInvestRate repairs InvestRate after loading a save that predates
// investments (InvestRate zero), and converts one written while the rate was a
// whole percent (legacyPercentRateMax). A legacy 14 to 25 cannot be told from
// a live rate and loads as it stands; the rails lift it within days.
func (w *World) EnsureInvestRate() {
	if w.InvestRate == 0 {
		w.InvestRate = DefaultInvestRate
		return
	}
	if w.InvestRate <= legacyPercentRateMax {
		w.InvestRate *= 10
	}
}

// EnsureNews migrates a save that predates the Today/Yesterday news split.
// The old Bulletin field is loaded into NewsToday via the reused JSON key, so
// there is no data to move; this is a no-op kept for symmetry with the other
// Ensure* migrations and as a hook for future news-related repairs.
func (w *World) EnsureNews() {}

// planetTotals sums People, Land, and NetWorth over living empires.
func planetTotals(w *World) PlanetTotals {
	var t PlanetTotals
	for _, e := range w.Empires {
		if !e.Alive {
			continue
		}
		t.Population += e.People
		t.Regions += e.Land
		// Summed wide and held at the 32-bit ceiling, like NetWorth itself:
		// two realms at that ceiling would wrap an int sum on a 32-bit door.
		t.NetWorth = int(min(int64(t.NetWorth)+int64(w.NetWorth(e)), math.MaxInt32))
	}
	return t
}

// TodaysBulletin is the Daily Bulletin to draw for today. BRE builds the whole
// box — Totals AND Change — once, inside daily maintenance, and never
// recomputes it (BRE.OVR 0x00851c, run_daily_maintenance: "Total Population"
// and "Change: " are both referenced from nowhere else). IB matches that
// exactly, with one exception: a board whose maintenance has never run has no
// snapshot to print, so BulletinToday.Totals is still its zero value, and a
// live total is the only honest thing to show (#109) — a board reporting an
// empty planet on day one, while the scoreboard beside it already shows
// populated realms, reads as a broken install. Change stays zero in that case;
// there is no yesterday to have changed from. Both showBulletin and
// writeNewsBulletin call this for TODAY so the screen and the written file can
// never disagree about it — yesterday's bulletin, once rolled, needs no such
// fallback and is read straight from BulletinYesterday.
func (w *World) TodaysBulletin() DailyBulletin {
	b := w.BulletinToday
	if b.Totals == (PlanetTotals{}) {
		b.Totals = planetTotals(w)
	}
	return b
}

// defaultPrices is the world's starting price table, from balance.go. Used at
// world creation and re-applied on -reset, so a reset always installs the
// current prices instead of carrying the old world's stale ones. Each unit starts
// at the center of its walk band, which is where BRE's mean-reverting walk keeps
// pulling it back to anyway.
func (w *World) defaultPrices() Prices {
	p := Prices{Land: RegionPriceBase}
	for _, g := range MilitaryGoods {
		u := w.unit(g)
		*g.Stored(&p) = midPrice(u.PriceLo, u.PriceHi)
	}
	return p
}

// Lock/Unlock guard the shared World when a single process runs concurrent
// sessions. The door and -local front-ends run one session and
// take it uncontended.
func (w *World) Lock() { w.mu.Lock() }

func (w *World) Unlock() { w.mu.Unlock() }

// ReloadGen reports how many times the empire set has been wholesale-reloaded
// from disk. A per-session cache of the active empire compares it to detect a
// FileStore reload (which invalidates every *Empire pointer) and re-resolve.
func (w *World) ReloadGen() uint64 { return w.reloadGen }

// MarkReloaded records that the empire set was just replaced (a FileStore
// reload), so cached empire pointers get re-resolved by handle.
func (w *World) MarkReloaded() { w.reloadGen++ }

// With runs fn while holding the world lock. Use it around a short
// mutate-or-snapshot window — never around player input.
//
// A Transact that fails is recorded rather than returned: the error is the same
// for every call site (the world on disk did not accept this mutation) and
// none of them can do anything useful with it locally. It is session-fatal, not
// action-local — every later action would build on state that was never
// persisted — so Run reports it once and ends the session. Discarding it here
// is what let a failed save look like a completed turn: the door exited 0 and
// the caller's whole session was simply gone (#215 review, 2026-08-25).
func (w *World) With(fn func()) {
	if w.store != nil {
		if err := w.store.Transact(fn); err != nil {
			w.noteStoreErr(err)
		}
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	fn()
}

// Read runs fn over a freshly loaded world and writes NOTHING back. Use it
// wherever the body only gathers — a screen's figures, a picker's list, a
// yes/no's premise — and With only where something changes.
//
// The distinction is not tidiness. On a door With is flock → reload → fn → SAVE
// → release, so a snapshot taken through it rewrites world.json under the lock
// every other node is queued on, once per screen. And because a failed Save is
// session-fatal, a pure read could end a caller's session over a write it never
// asked for. fn must not mutate: nothing here will persist it, and it will be
// silently undone by the next reload.
//
// Same rule as With about player input — never prompt inside one. The lock is
// held for the duration.
//
// A failed Snapshot is recorded apart from a failed With (see ReadErr): fn did
// not run, so what it gathered is stale, but nothing was lost.
func (w *World) Read(fn func()) {
	if w.store != nil {
		if err := w.store.Snapshot(fn); err != nil && w.readErr == nil {
			w.readErr = err
		}
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	fn()
}

// noteStoreErr records the first failed transaction of this session. The first
// is the one worth reporting: once a save has failed, the in-memory world has
// drifted from the file, so later failures are consequences rather than
// independent faults.
func (w *World) noteStoreErr(err error) {
	if w.storeErr == nil {
		w.storeErr = err
	}
}

// StoreErr reports the first transaction that failed during this session, or
// nil if every one committed. A non-nil result means at least one mutation was
// lost and the session cannot be trusted to have been saved.
func (w *World) StoreErr() error { return w.storeErr }

// ReadErr reports the first Read that failed during this session, or nil. Unlike
// StoreErr it means no change was lost, only that a screen was drawn from a
// world that could not be reloaded.
func (w *World) ReadErr() error { return w.readErr }

// ImportBoard records b's scores, replacing any existing entry for the
// same BoardID so re-importing updates rather than duplicates, and brings the
// Spy Database's reports on b's realms in line with them. A packet that
// arrived behind a later one from its board never reaches here with scores:
// ApplyPacket strips them by sequence number, which orders two packets
// the game date cannot, such as two sent on one day.
func (w *World) ImportBoard(b RemoteBoard) {
	for i, existing := range w.RemoteBoards {
		if existing.BoardID == b.BoardID {
			w.announceRemoteRenames(existing, b)
			w.RemoteBoards[i] = b
			w.syncRemoteSpyReports(b)
			return
		}
	}
	w.RemoteBoards = append(w.RemoteBoards, b)
	w.syncRemoteSpyReports(b)
}

// NetWorth is the empire's strategic score at BRE scale: land dominates at
// the reference net-worth weight (~12.5 per region), military counts at the
// table weights, and debt is not deducted. Weights are ×10 to keep the fractional
// per-unit values (trooper 0.25, jet 0.325, …) in integer math, then /10.
// Gold, bank, food, and population are NOT counted at face value — net worth
// is a ranking score, not a cash tally (a cash-rich baron still scores low).
// NetWorth values each asset by BRE's net-worth table (per unit: Trooper 0.250,
// Jet 0.325, Turret 0.425, Tank 1.250, Bomber 3.000, Carrier 1.000, Agent
// 0.500, Region 12.50). Computed in thousandths so the 0.x25 values are exact
// (tenths rounded Trooper/Jet/Turret/Tank down).
//
// Debt is NOT deducted: BRE's own function adds the weighted assets and stops
// there (BRE.EXE 0x8F53, read 2026-08-01).
//
// Units out of the realm's hands still count, at the same weights. Goods listed
// on the Trading Market are escrowed out of inventory, and BRE's function adds
// each type's escrow (record +0x211) to its home count. Goods offered in a
// trade deal are escrowed until it is answered, and BRE adds their value to
// record +0x125 when the offer is made (create_trade_offer). Units committed to an
// interplanetary attack count while they wait with a group party or are in
// flight: BRE keeps their value in record +0x125, added when the strike is sent
// (configure_attack_forces) and read only here. IB counts the detachments
// themselves, so the value leaves with them when they come home or are lost.
func (w *World) NetWorth(e *Empire) int {
	// int64 intermediate: e.Land*12500 (and the unit terms) overflow int32 on a
	// 32-bit build for a large realm. Weights are BRE-exact and unchanged; only
	// the arithmetic is widened. Storage/return stay int.
	thou := int64(e.Land) * NetWorthLand
	for _, g := range AllGoods {
		thou += int64(*g.Count(e)) * w.unit(g).NetWorth
	}
	for _, g := range MarketGoods {
		thou += int64(w.MarketForSale(e.Name, g.Singular)) * w.unit(g).NetWorth
	}
	for _, o := range w.Empires {
		for _, d := range o.TradeDeals {
			if d.From == e.Name {
				for _, g := range MarketGoods {
					thou += int64(*g.Basket(&d.Send)) * w.unit(g).NetWorth
				}
			}
		}
	}
	away := w.ForcesAway(e)
	for _, g := range MilitaryGoods {
		if g.Force != nil {
			thou += int64(*g.Force(&away)) * w.unit(g).NetWorth
		}
	}
	// Held at the 32-bit ceiling rather than wrapped: a mod can weight a unit
	// heavily enough for an ordinary army to pass it on a 32-bit door.
	return int(min(thou/1000, math.MaxInt32))
}
