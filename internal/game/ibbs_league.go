package game

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"
)

// ibbs_league.go — the league: its ruleset, its roster of boards, who
// coordinates it, and the league reset.

// LeagueConfig is the set of game rules the League Coordinator sets for the
// whole league. The coordinator (board #1) broadcasts it; member boards adopt
// it so everyone plays by the same turns/protection/length — replacing the
// hand-coordinated config that BRE distributed at reset.
type LeagueConfig struct {
	GameStartDate        string
	JoinDate             string
	TurnsPerDay          int
	ProtectionTurns      int
	GameLength           int
	IdleDaysRemove       int
	InitialMarketLand    int
	LandPerDay           int
	MoneyCapBillions     int
	InterestRate         int
	StdInvestRate        int
	SteadyInvest         bool
	FoodUnlimited        bool
	MaxTaxRate           int
	PlanetaryTaxRate     int
	MaxRegions           int
	MaxIndividualAttacks int
	// MaxLocalAttacks is omitted at its default of 0, so a league that leaves it
	// unset sends the same bytes, and has the same fingerprint, as before it
	// existed.
	MaxLocalAttacks    int `json:",omitempty"`
	MaxGroupAttacks    int
	MaxTerrorOps       int
	MaxBombingOps      int
	LostForcesDays     int
	BombingOps         bool
	MissileOps         bool
	GooieKablooie      bool `json:"ClingyAnnihilator"`
	LocalAttacks       bool
	LocalAttackScoring bool
	DupeChecking       bool
	MinBoardVersion    string
	IPTrading          bool
	Pirates            bool
	MaxPlayers         int
	BuyMilitary        BuyMode
	MaintCosts         Level
	TradeCosts         Level
	RegionCosts        Level
	AttackCosts        Level
	TerrorCosts        Level
	AttackDamage       Level
	AttackRewards      Level
	SabreHandling      SabreMode  `json:"SlappenheimerHandling"`
	SabreConstantDial  int        `json:",omitempty"`
	FullBankStart      bool       `json:",omitempty"` // omitted while off, so such a league's packets are unchanged
	StartingRegions    int        `json:",omitempty"` // 0 = StartRegions, so a league at the default sends what it sent before
	WorldReportDelay   int        // game days; 0 = none (Protocol 9)
	WeaponsOff         WeaponsOff `json:",omitzero"`  // omitted while every weapon is on (Protocol 9)
	MinTravelMinutes   int        `json:",omitempty"` // omitted while there is no minimum (Protocol 10)
}

// leagueRuleset extracts the league-wide rules from this board's config, for the
// coordinator to broadcast. It is a WIDER set than the fields the Configuration
// Editor stars: the star means "an inter-BBS option", which a rule like the tax
// cap or the pirates is not, though both still have to be the same on every
// board for the game to be fair.
func (c Config) leagueRuleset() *LeagueConfig {
	return &LeagueConfig{
		GameStartDate:        c.GameStartDate,
		JoinDate:             c.JoinDate,
		TurnsPerDay:          c.TurnsPerDay,
		ProtectionTurns:      c.ProtectionTurns,
		GameLength:           c.GameLength,
		IdleDaysRemove:       c.IdleDaysRemove,
		InitialMarketLand:    c.InitialMarketLand,
		LandPerDay:           c.LandPerDay,
		MoneyCapBillions:     c.MoneyCapBillions,
		InterestRate:         c.InterestRate,
		StdInvestRate:        c.StdInvestRate,
		SteadyInvest:         c.SteadyInvest,
		FoodUnlimited:        c.FoodUnlimited,
		FullBankStart:        c.FullBankStart,
		MaxTaxRate:           c.MaxTaxRate,
		PlanetaryTaxRate:     c.PlanetaryTaxRate,
		MaxRegions:           c.MaxRegions,
		MaxIndividualAttacks: c.MaxIndividualAttacks,
		MaxLocalAttacks:      c.MaxLocalAttacks,
		MaxGroupAttacks:      c.MaxGroupAttacks,
		MaxTerrorOps:         c.MaxTerrorOps,
		MaxBombingOps:        c.MaxBombingOps,
		LostForcesDays:       LostForcesDaysInForce(c.LostForcesDays),
		BombingOps:           c.BombingOps,
		MissileOps:           c.MissileOps,
		GooieKablooie:        c.GooieKablooie,
		LocalAttacks:         c.LocalAttacks,
		LocalAttackScoring:   c.LocalAttackScoring,
		DupeChecking:         c.DupeChecking,
		MinBoardVersion:      c.MinBoardVersion,
		IPTrading:            c.IPTrading,
		Pirates:              c.Pirates,
		MaxPlayers:           c.MaxPlayers,
		BuyMilitary:          c.BuyMilitary,
		MaintCosts:           c.MaintCosts,
		TradeCosts:           c.TradeCosts,
		RegionCosts:          c.RegionCosts,
		AttackCosts:          c.AttackCosts,
		TerrorCosts:          c.TerrorCosts,
		AttackDamage:         c.AttackDamage,
		AttackRewards:        c.AttackRewards,
		SabreHandling:        c.SabreHandling,
		SabreConstantDial:    c.SabreConstantDial,
		StartingRegions:      leagueStartingRegions(ClampStartingRegions(c.StartingRegions)),
		WorldReportDelay:     ClampWorldReportDelay(c.WorldReportDelay),
		WeaponsOff:           c.WeaponsOff,
		MinTravelMinutes:     ClampMinTravel(c.MinTravelMinutes),
	}
}

// leagueStartingRegions is the Starting Regions value a ruleset carries: 0 for
// the default, so the default league's packets and fingerprint are unchanged.
func leagueStartingRegions(n int) int {
	if n == StartRegions {
		return 0
	}
	return n
}

// applyLeagueRuleset copies broadcast league rules into this board's config,
// leaving per-board fields untouched. What counts as which is decided by one
// rule: anything that changes how the local game plays has to be the same on
// every planet, or the game is not a fair one. Only identity, file paths and
// session policy stay local — see perBoardConfigFields, which pins the list.
func (c *Config) applyLeagueRuleset(lc *LeagueConfig) {
	c.GameStartDate = lc.GameStartDate
	c.JoinDate = lc.JoinDate
	c.TurnsPerDay = lc.TurnsPerDay
	c.ProtectionTurns = lc.ProtectionTurns
	c.GameLength = lc.GameLength
	c.IdleDaysRemove = lc.IdleDaysRemove
	c.InitialMarketLand = lc.InitialMarketLand
	c.LandPerDay = lc.LandPerDay
	c.MoneyCapBillions = lc.MoneyCapBillions
	c.InterestRate = lc.InterestRate
	c.StdInvestRate = lc.StdInvestRate
	c.SteadyInvest = lc.SteadyInvest
	c.FoodUnlimited = lc.FoodUnlimited
	c.FullBankStart = lc.FullBankStart
	c.MaxTaxRate = lc.MaxTaxRate
	c.PlanetaryTaxRate = lc.PlanetaryTaxRate
	c.MaxRegions = lc.MaxRegions
	c.MaxIndividualAttacks = lc.MaxIndividualAttacks
	c.MaxLocalAttacks = lc.MaxLocalAttacks
	c.MaxGroupAttacks = lc.MaxGroupAttacks
	c.MaxTerrorOps = lc.MaxTerrorOps
	c.MaxBombingOps = lc.MaxBombingOps
	c.LostForcesDays = LostForcesDaysInForce(lc.LostForcesDays)
	c.BombingOps = lc.BombingOps
	c.MissileOps = lc.MissileOps
	c.GooieKablooie = lc.GooieKablooie
	c.LocalAttacks = lc.LocalAttacks
	c.LocalAttackScoring = lc.LocalAttackScoring
	c.DupeChecking = lc.DupeChecking
	c.MinBoardVersion = lc.MinBoardVersion
	c.IPTrading = lc.IPTrading
	c.Pirates = lc.Pirates
	c.MaxPlayers = lc.MaxPlayers
	c.BuyMilitary = lc.BuyMilitary
	c.MaintCosts = lc.MaintCosts
	c.TradeCosts = lc.TradeCosts
	c.RegionCosts = lc.RegionCosts
	c.AttackCosts = lc.AttackCosts
	c.TerrorCosts = lc.TerrorCosts
	c.AttackDamage = lc.AttackDamage
	c.AttackRewards = lc.AttackRewards
	c.SabreHandling = lc.SabreHandling
	c.SabreConstantDial = lc.SabreConstantDial
	c.StartingRegions = ClampStartingRegions(lc.StartingRegions)
	c.WorldReportDelay = ClampWorldReportDelay(lc.WorldReportDelay)
	c.WeaponsOff = lc.WeaponsOff
	c.MinTravelMinutes = ClampMinTravel(lc.MinTravelMinutes)
}

// CoordinatorBoardID is the name of node #1 in the roster — the League
// Coordinator's board. Empty if no roster is loaded.
func (w *World) CoordinatorBoardID() string { return w.NodeName(1) }

// IsLeagueCoordinator reports whether this board is node #1 (the LC).
func (w *World) IsLeagueCoordinator() bool {
	return w.Config.BoardID != "" && w.Config.BoardID == w.CoordinatorBoardID()
}

// RulesetFingerprint identifies the league rules this board is actually playing
// by. It is taken over the broadcast ruleset alone, never the whole config:
// perBoardConfigFields are MEANT to differ from board to board, so hashing them
// would report every board in a healthy league as divergent (#264).
//
// Short by design — it is compared, never inverted, and it is printed on a
// report a sysop reads.
func (c Config) RulesetFingerprint() string {
	b, err := json.Marshal(c.leagueRuleset())
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:4])
}

// RulesetFingerprint is the fingerprint this board's packets carry: the
// league settings (Config.RulesetFingerprint) and, when the game plays mods,
// each mod's name and hash, so a board playing other mods, or an edited copy
// of the league's, is held like one playing other settings (#202). The modded
// form hashes the settings' fingerprint rather than marshaling the ruleset
// again. With no mods it is exactly the settings' fingerprint, so a league
// without mods sees no change.
func (w *World) RulesetFingerprint() string {
	return modsFingerprint(w.Config.RulesetFingerprint(), w.Mods)
}

// modsFingerprint is the fingerprint of the settings fingerprint base played
// with mods.
func modsFingerprint(base string, mods []ModRef) string {
	if len(mods) == 0 {
		return base
	}
	h := sha256.New()
	h.Write([]byte(base))
	for _, m := range mods {
		fmt.Fprintf(h, "\x00%s\x00%s", m.Name, m.Hash)
		for _, id := range slices.Sorted(maps.Keys(m.Options)) {
			fmt.Fprintf(h, "\x00%s=%d", id, m.Options[id])
		}
	}
	return hex.EncodeToString(h.Sum(nil)[:4])
}

// ExportLeagueConfig queues a broadcast packet carrying this board's league
// rules. Only the Coordinator sends it; member boards accept it only when it
// comes from node #1 (see ApplyPacket). It goes out on every planetary run,
// like the roster, so a board that was down for one broadcast — or joined the
// league after it — heals on the next run instead of playing its own numbers
// for the rest of the game (#264). The original does the same on its
// planetary step.
//
// Prepended, not appended — see ExportNodeList's doc comment for why: the
// same Seq-ordering reasoning applies to every packet type
// CarriesCoordinatorOrders recognizes, this one included.
func (w *World) ExportLeagueConfig() {
	if !w.IsLeagueCoordinator() {
		return
	}
	w.Outbox = append([]Packet{{
		FromBoard:    w.Config.BoardID,
		Date:         w.LastMaintDate,
		LeagueConfig: w.Config.leagueRuleset(),
	}}, w.Outbox...)
}

// RulesetDivergent reports whether a packet comes from a board playing by rules
// that are not the league's, which is grounds to HOLD it: a board running its
// own turns-per-day or attack limits feeds scores, strikes and trades into
// everyone else's game (#264).
//
// Four cases are deliberately NOT divergent, and each of them would do harm if
// they were:
//
//   - a packet from the COORDINATOR, whose ruleset is the league's by
//     definition. It is also the packet that carries a change, so holding it
//     would throw away the only thing that heals a board that has fallen behind;
//   - a packet from a board that states no fingerprint at all, which is a board
//     older than the field;
//   - anything at all until this board knows what the league's rules are — on a
//     member that is the Coordinator's last-reported fingerprint, so a board
//     that has not heard from the Coordinator yet holds nobody;
//   - a bounce, which carries no game to keep out. Holding one hides the
//     notice from the sysop who has to act on it.
func (w *World) RulesetDivergent(p Packet) bool {
	if p.Ruleset == "" || p.Notice != "" || w.senderIsCoordinator(p) {
		return false
	}
	league := w.leagueRulesetFingerprint()
	if league == "" || p.Ruleset == league {
		return false
	}
	return !w.withinRulesetGrace(p.Ruleset)
}

// ModsDiffer reports whether a packet held for its rules states the league's
// settings, which leaves the mods as what differs. False when either side's
// settings are unknown.
func (w *World) ModsDiffer(p Packet) bool {
	league := w.LeagueSettings
	if w.IsLeagueCoordinator() {
		league = w.Config.RulesetFingerprint()
	}
	return league != "" && p.Settings == league && p.Ruleset != w.leagueRulesetFingerprint()
}

// RulesetGraceDays is how long a packet stating a league ruleset is still
// applied after a change replaced it. Without it a rules change destroys the
// traffic already in flight when it lands: those packets state the rules they were
// written under, that fingerprint never becomes current again, and they would be
// re-held on every run until they expired. Round trips between boards are
// measured in days (Travel Times), and boards adopt a change on their own next
// planetary run, so a league always has such packets in flight at a change.
//
// A week is long enough for a slow link and a board that runs its planetary step
// once a day, and short enough that it cannot cover a board simply playing its
// own game.
const RulesetGraceDays = 7

// withinRulesetGrace reports whether a fingerprint is a ruleset the league
// played until recently. An unparseable date is a corrupt clock and one without
// a zone cannot be placed on a clock (ParseStamp); either closes the grace
// rather than widening it.
func (w *World) withinRulesetGrace(fp string) bool {
	changed, ok := ParseStamp(w.PastRulesets[fp])
	return ok && time.Since(changed) <= RulesetGraceDays*24*time.Hour
}

// NoteLeagueRuleset records the rules this board now takes to be the league's,
// keeping each one before it for RulesetGraceDays so packets written under it
// are still applied. Several are kept because a Coordinator who corrects a
// change soon after making it replaces two rulesets inside one grace. Called at
// the top of a planetary run and when a packet from the Coordinator is applied.
func (w *World) NoteLeagueRuleset() {
	fp := w.leagueRulesetFingerprint()
	if fp == "" || fp == w.LeagueRuleset {
		return
	}
	for old := range w.PastRulesets {
		if old == fp || !w.withinRulesetGrace(old) {
			delete(w.PastRulesets, old)
		}
	}
	if w.LeagueRuleset != "" {
		if w.PastRulesets == nil {
			w.PastRulesets = map[string]string{}
		}
		w.PastRulesets[w.LeagueRuleset] = Recorded(timeNow())
	}
	w.LeagueRuleset = fp
}

// NoteBoardRuleset records what a board says it is playing by. Called on a
// packet that is ACCEPTED, a bounce included, and on one that is HELD for
// divergence: a board that has never played the league's rules has no applied
// packet to learn it from, and leaving it unrecorded is what kept BBSINFO
// reporting the very board this was built for as "unknown" rather than
// divergent.
func (w *World) NoteBoardRuleset(board, fingerprint string) {
	if board == "" || fingerprint == "" || board == w.Config.BoardID {
		return
	}
	if w.BoardRuleset == nil {
		w.BoardRuleset = map[string]string{}
	}
	w.BoardRuleset[board] = fingerprint
}

// senderIsCoordinator reports whether a packet was written by node #1. It is
// deliberately NOT fromCoordinator, which answers a different question — that
// one is false on the Coordinator's own board, because nobody dictates to it.
func (w *World) senderIsCoordinator(p Packet) bool {
	if p.FromNode != 0 {
		return p.FromNode == 1
	}
	return p.FromBoard != "" && p.FromBoard == w.CoordinatorBoardID()
}

// ExportNodeList queues a broadcast of the league roster. Only the Coordinator
// sends it, and only members adopt it, so the roster stays in one sysop's hands
// instead of every board editing its own copy as boards join or move (#64). A
// no-op when this board has no roster loaded.
//
// Prepended, not appended: StampOutbox assigns Seq in Outbox slice order, and
// a Coordinator's own player actions (a trade bid, a land claim) are already
// queued in Outbox from earlier in the day by the time a scheduled planetary
// run gets here and calls this. Appending would give the roster the HIGHEST
// Seq of the batch every time, not the lowest — and a receiving board's
// inbound staging applies a Coordinator group's verified-orders packets
// first only up through the last one in Seq order, so the roster needs the
// LOWEST Seq for that to mean anything: giving it the highest makes every
// other packet in the group ride along as part of the same applied-first
// prefix instead of only the roster itself.
func (w *World) ExportNodeList() {
	if !w.IsLeagueCoordinator() || len(w.LeagueNodes) == 0 {
		return
	}
	w.Outbox = append([]Packet{{
		FromBoard:   w.Config.BoardID,
		Date:        w.LastMaintDate,
		LeagueNodes: append([]LeagueNode(nil), w.LeagueNodes...),
	}}, w.Outbox...)
}

// LeagueNode is one board in the inter-BBS league, as listed in the
// coordinator's node list (BRE's BRNODES.DAT). Node 1 is the League
// Coordinator's board.
type LeagueNode struct {
	Number  int
	Name    string // planet / BBS name
	Address string // FidoNet net/node address
	City    string
	State   string
	Country string
	// PublicKey is this board's ed25519 packet-signing key, hex-encoded, and is
	// what makes FromBoard checkable (#118). The Coordinator records it and the
	// signed roster carries it, so a member never has to trust a key it was
	// handed by the board the key belongs to. Empty on a roster written before
	// this existed.
	PublicKey string
	// Hosts are the node numbers this board forwards packets for — BRE's HOST
	// routing, written on the roster's first line as "2 HOST 3 4 8". The
	// Coordinator maintains it for the whole league, so a member board
	// configures one link to its uplink instead of one to every other board.
	Hosts []int
	// Relay marks a board that only carries the league's packets and has no
	// players, such as a nova-hub's own copy of the game (#358): "RELAY" on the
	// roster's first line. Players are not shown it, except in Travel Times,
	// and the board itself refuses new realms.
	Relay bool `json:",omitempty"`
}

// LeaguePlanets lists the league's planets in the order the screens show them:
// the coordinator's roster first, which is what carries the numbers and
// locations a sysop configured, and then any board that has only ever been
// heard from over a packet, numbered on after the roster. THIS board is in the
// list once the roster names it, as it is in BRE's own "List of Planets";
// before that it is missing, and AllPlanets is the view that adds it.
// KnownBoards is the view that leaves it out.
func (w *World) LeaguePlanets() []LeagueNode {
	planets, _ := w.leaguePlanets()
	return planets
}

// leaguePlanets is LeaguePlanets plus the highest number it gave out, so
// AllPlanets numbers this board on from the same count.
func (w *World) leaguePlanets() ([]LeagueNode, int) {
	var planets []LeagueNode
	seen := map[string]bool{}
	next := 0
	for _, n := range w.LeagueNodes {
		if n.Name == "" || seen[n.Name] {
			continue
		}
		seen[n.Name] = true
		planets = append(planets, n)
		if n.Number > next {
			next = n.Number
		}
	}
	for _, b := range w.RemoteBoards {
		if b.BoardID == "" || seen[b.BoardID] {
			continue
		}
		seen[b.BoardID] = true
		next++
		planets = append(planets, LeagueNode{Number: next, Name: b.BoardID})
	}
	return planets, next
}

// AllPlanets is LeaguePlanets with this board guaranteed on it. A roster that
// has not arrived yet, or does not name this board yet, leaves it off
// LeaguePlanets; here it is added after the rest with the next free number.
func (w *World) AllPlanets() []LeagueNode {
	planets, next := w.leaguePlanets()
	for _, p := range planets {
		if p.Name == w.Config.BoardID {
			return planets
		}
	}
	return append(planets, LeagueNode{Number: next + 1, Name: w.Config.BoardID})
}

// IsRelay reports whether the roster marks board as a relay (LeagueNode.Relay).
func (w *World) IsRelay(board string) bool {
	for _, n := range w.LeagueNodes {
		if n.Name == board {
			return n.Relay
		}
	}
	return false
}

// PlayerPlanets is LeaguePlanets without the relay boards, for the screens that
// show players the league. LeaguePlanets keeps them, because routing and the
// sysop's views need every board.
func (w *World) PlayerPlanets() []LeagueNode {
	var planets []LeagueNode
	for _, p := range w.LeaguePlanets() {
		if !p.Relay {
			planets = append(planets, p)
		}
	}
	return planets
}

// PlayerBoards is KnownBoards without the relay boards.
func (w *World) PlayerBoards() []string {
	var boards []string
	for _, b := range w.KnownBoards() {
		if !w.IsRelay(b) {
			boards = append(boards, b)
		}
	}
	return boards
}

// KnownBoards names every planet BUT this one — who a packet can be addressed
// to, and who Travel Times measures.
func (w *World) KnownBoards() []string {
	var boards []string
	for _, p := range w.LeaguePlanets() {
		if p.Name != w.Config.BoardID {
			boards = append(boards, p.Name)
		}
	}
	return boards
}

// ScoredBoards names every planet this board holds SCORES for — the realms on
// it are known by name, so it can be attacked, terrorised, traded with or
// messaged by baron.
//
// This is a SMALLER set than KnownBoards and the difference matters. A planet
// reaches the roster the moment the Coordinator lists it, and can be addressed
// from then on; its scores arrive only when it next exchanges packets. So a
// freshly listed planet is known and unscored, and an action that needs a baron
// there has nobody to offer. Three screens derived this set by hand, which said
// nothing about why it differed from the other one.
func (w *World) ScoredBoards() []string {
	boards := make([]string, 0, len(w.RemoteBoards))
	for _, b := range w.RemoteBoards {
		// A planet that reported it has no realms has nobody to act against, and
		// a relay's realms are on a planet players are not shown.
		if len(b.Scores) > 0 && !w.IsRelay(b.BoardID) {
			boards = append(boards, b.BoardID)
		}
	}
	return boards
}

// VoteCoordinator records voter's vote for the empire owned by forOwner to be
// the BBS Coordinator.
func (w *World) VoteCoordinator(voter *Empire, forOwner string) {
	voter.CoordinatorVote = forOwner
}

// BBSCoordinator returns the empire elected this board's Coordinator: the
// living human empire with the most votes (ties break by net worth). It
// returns nil until at least one vote is cast.
func (w *World) BBSCoordinator() *Empire {
	votes := map[string]int{}
	for _, e := range w.Empires {
		if e.Alive && e.CoordinatorVote != "" {
			votes[e.CoordinatorVote]++
		}
	}
	var best *Empire
	bestVotes := 0
	for _, e := range w.Empires {
		if !e.Alive || e.Owner == "" {
			continue
		}
		v := votes[e.Owner]
		if v == 0 {
			continue
		}
		if v > bestVotes || (v == bestVotes && best != nil && w.NetWorth(e) > w.NetWorth(best)) {
			best, bestVotes = e, v
		}
	}
	return best
}

// sentPriorNames is the newest SentPriorNames of names, for a score packet.
func sentPriorNames(names []string) []string {
	if len(names) > SentPriorNames {
		return names[len(names)-SentPriorNames:]
	}
	return names
}

// ExportScores queues a broadcast packet of this board's living human empires'
// scores for the league — it feeds the other boards' interplanetary score
// screens and gives group attacks targets to choose from. The packet goes out
// when the snapshot has changed, and otherwise once a day.
func (w *World) ExportScores() {
	var scores []RemoteScore
	for _, e := range w.Empires {
		if e.Alive && e.Owner != "" {
			s := RemoteScore{
				Empire: e.Name, NetWorth: w.NetWorth(e), Land: e.Land, Score: e.Score,
				Protected: e.Protected(), FormerName: e.FormerName, PriorNames: sentPriorNames(e.PriorNames),
			}
			if l := e.Letter(); l != "?" {
				s.Letter = l
			}
			if w.dupeCheckingOn() {
				s.OwnerHash, s.Founded = dupeHash(e.Owner), e.Founded
			}
			scores = append(scores, s)
		}
	}
	// A board with no living human realm still says so, or the other boards
	// would go on listing the realms it last reported (#314).
	p := Packet{
		FromBoard: w.Config.BoardID, Date: w.LastMaintDate, Scores: scores, NoRealms: len(scores) == 0,
		Market:  w.ExportMarket(), // so allied planets can bid on it (#47)
		Battles: w.ownBattles(),   // the wars, for every board's world report (#233)
	}
	// An unchanged snapshot is not resent within the day. It still goes out
	// once a day, because each one replaces the last: that is what repairs a
	// lost packet. The day is the clock's, not the game's, so a board whose
	// maintenance has stalled still resends. The hash covers the whole packet
	// but its Date, so a field added later counts as a change, and the roster,
	// so a board that joins gets the snapshot on the next run.
	q := p
	q.Date = ""
	today := timeNow().Format("2006-01-02")
	if data, err := json.Marshal([]any{q, w.LeagueNodes}); err == nil {
		sum := sha256.Sum256(data)
		hash := hex.EncodeToString(sum[:])
		if hash == w.ScoresSentHash && w.ScoresSentDate == today {
			return
		}
		w.ScoresSentHash, w.ScoresSentDate = hash, today
	}
	w.Outbox = append(w.Outbox, p)
}

// usableNodes drops roster entries this board cannot use: a node number outside
// 1 to MaxNodeNumber, and a HOST number outside it. The roster file's parser
// refuses the same numbers, so a
// roster adopted from a packet and one read off disk describe the same league
// (#180). Dropping the entry rather than the whole roster keeps one bad line
// from cutting a board off from every other board in the league.
func usableNodes(nodes []LeagueNode) []LeagueNode {
	out := make([]LeagueNode, 0, len(nodes))
	for _, n := range nodes {
		if n.Number < 1 || n.Number > MaxNodeNumber {
			continue
		}
		var hosts []int
		for _, h := range n.Hosts {
			if h >= 1 && h <= MaxNodeNumber {
				hosts = append(hosts, h)
			}
		}
		n.Hosts = hosts
		out = append(out, n)
	}
	return out
}

// SameRoster reports whether two league rosters hold the same boards in the
// same order. Lives here beside LeagueNode so both the packet reader and the
// store's node-list writer ask one question one way.
func SameRoster(a, b []LeagueNode) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !sameNode(a[i], b[i]) {
			return false
		}
	}
	return true
}

// withoutKeys is a copy of nodes with every board's key cleared, to compare
// two rosters on what players can see.
func withoutKeys(nodes []LeagueNode) []LeagueNode {
	out := make([]LeagueNode, len(nodes))
	for i, n := range nodes {
		n.PublicKey = ""
		out[i] = n
	}
	return out
}

func sameNode(a, b LeagueNode) bool {
	if a.Number != b.Number || a.Name != b.Name || a.Address != b.Address ||
		a.City != b.City || a.State != b.State || a.Country != b.Country ||
		a.PublicKey != b.PublicKey || a.Relay != b.Relay || len(a.Hosts) != len(b.Hosts) {
		return false
	}
	for i := range a.Hosts {
		if a.Hosts[i] != b.Hosts[i] {
			return false
		}
	}
	return true
}

// fromCoordinator reports whether p claims to come from the Coordinator's
// board (node #1, #105), and that this board is not the Coordinator hearing
// its own echo. It is only half the check — the signature is the half that
// cannot be faked.
func (w *World) fromCoordinator(p Packet) bool {
	if w.IsLeagueCoordinator() {
		return false
	}
	if p.FromNode != 0 {
		return p.FromNode == 1
	}
	return p.FromBoard != "" && p.FromBoard == w.CoordinatorBoardID()
}

// LoadLeagueMods rebuilds the rules a league's mods play by, from the files a
// reset order carries, refusing one with scripts unless scripts is set.
// internal/mod supplies it (internal/store installs it), since this package
// cannot import the mod reader; with none installed a modded reset is refused.
var LoadLeagueMods func(refs []ModRef, scripts bool) (*Rules, error)

// loadOrderMods is the rules a reset order's mods play by, nil for an order
// with none.
func loadOrderMods(r *LeagueReset, scripts bool) (*Rules, error) {
	if len(r.Mods) == 0 {
		return nil, nil
	}
	if LoadLeagueMods == nil {
		return nil, errors.New("this build cannot read mods")
	}
	return LoadLeagueMods(r.Mods, scripts)
}

// applyLeagueReset carries out the Coordinator's order to reset every board
// (#65). ApplyPacket calls it only for an order newer than the game this board
// is playing (takeLeagueReset).
//
// A board that cannot play the order's mods does not reset at all, and says
// why: an old game is held apart from the league by the ruleset check until
// its sysop acts, where a reset under other rules would feed a different game
// into everyone else's. The order is kept on the world so the next planetary
// run can try it again.
func (w *World) applyLeagueReset(r *LeagueReset) {
	// An order sent before a freeze can arrive after it (#398). Carried out
	// now, it would thaw this board alone, so it waits for the thaw as a
	// refused one does (RetryPendingLeagueReset).
	if w.Frozen {
		w.keepPendingLeagueReset(r)
		w.noteSysop("The League Coordinator's reset order arrived while the league is frozen, so this board resets on the first planetary run after the thaw.")
		return
	}
	rules, err := loadOrderMods(r, w.Config.AcceptLeagueScripts)
	if err != nil {
		w.keepPendingLeagueReset(r)
		w.noteSysop("The League Coordinator reset the league with mods this board cannot play, so this board did not reset: %v. It resets on the first planetary run after it can play them.", err)
		return
	}
	w.clearPendingLeagueReset()
	w.Rules, w.Mods = rules, r.Mods
	w.ResetForLeague(r.OnDate)
	w.LeagueGame, w.LeagueModsSerial = r.Game, r.ModsSerial
	if r.Announced != "" {
		w.LeagueDiplomacy = r.Announced
	}
	w.postNews("The League Coordinator has reset the league. Every realm starts again.")
}

// RetryPendingLeagueReset carries out an order this board refused earlier, if
// it can play the mods now: a reset, or new mods for the game it is playing.
// Called at the start of each planetary run: the packet ledger will not deliver
// the order again, and a sysop who changed AcceptLeagueScripts must not be left
// playing the old game. The same rules, mods and OnDate are used; a refusal
// keeps the order and reports it again.
//
// A reset is not carried out while the league is frozen: it clears every saved
// field, Frozen with it, so a retry would thaw this board alone while the rest
// of the league stays frozen. The order waits for the thaw.
//
// A board that has moved to another league since (a different league number
// or Coordinator key) discards the order: it would reset this board onto a
// game its new league is not playing.
func (w *World) RetryPendingLeagueReset() {
	r := w.PendingLeagueReset
	if r == nil || w.Frozen && r.Game != w.LeagueGame {
		return
	}
	if w.PendingLeagueNumber != w.Config.LeagueNumber || w.PendingLeagueKey != hex.EncodeToString(w.CoordPub) {
		w.clearPendingLeagueReset()
		w.noteSysop("A league order this board refused came from a league it is no longer in, so that order was discarded.")
		return
	}
	if r.Game == w.LeagueGame {
		w.installLeagueMods(r)
		return
	}
	w.applyLeagueReset(r)
}

func (w *World) keepPendingLeagueReset(r *LeagueReset) {
	w.PendingLeagueReset = r
	w.PendingLeagueNumber, w.PendingLeagueKey = w.Config.LeagueNumber, hex.EncodeToString(w.CoordPub)
}

func (w *World) clearPendingLeagueReset() {
	w.PendingLeagueReset, w.PendingLeagueNumber, w.PendingLeagueKey = nil, 0, ""
}

// DeclareLeagueReset is the Coordinator ordering every board to reset. It resets
// this board too and queues the order for every other, signed so no other board
// can issue one (#65). The order is queued AFTER this board's own reset, which
// would otherwise erase it along with the rest of the world.
//
// rules and mods are the mods the new game plays, read from this board's mods
// folder (nil for none); the order carries them to every other board.
func (w *World) DeclareLeagueReset(onDate, announcement string, rules *Rules, mods []ModRef) error {
	if !w.IsLeagueCoordinator() {
		return ErrNotCoordinator
	}
	if len(w.CoordKey) == 0 {
		return ErrNoCoordKey
	}
	if w.Frozen {
		return ErrLeagueFrozen
	}
	seq := w.nextOrderSeq()
	r := &LeagueReset{OnDate: onDate, Announced: announcement, Mods: mods, Game: seq}
	p := Packet{FromBoard: w.Config.BoardID, Date: w.LastMaintDate, Seq: seq, Game: seq, Reset: r}
	if err := w.SignAsCoordinator(&p); err != nil {
		return err
	}
	w.Rules, w.Mods = rules, mods
	w.ResetForLeague(onDate)
	w.LeagueGame, w.LeagueModsSerial, w.LeagueResetOrder = seq, 0, r
	w.Outbox = append(w.Outbox, p)
	if announcement != "" {
		w.LeagueDiplomacy = announcement
	}
	w.postNews("The league has been reset. Every realm starts again.")
	return nil
}

// ownBattles is the log this board fought, stamped with its own name so a
// reader can tell whose war it was. Only this board's own entries go out: one
// that arrived from elsewhere is already on its way to everyone from the board
// that fought it, and forwarding it would multiply every battle by the size of
// the league. At most the newest MaxBattleLog go, so the longer log a delay
// keeps (battleLogCap) does not make every packet longer.
func (w *World) ownBattles() []BattleLogEntry {
	var out []BattleLogEntry
	for _, b := range w.Battles {
		if b.Planet != "" {
			continue
		}
		b.Planet = w.Config.BoardID
		out = append(out, b)
	}
	return out[max(0, len(out)-MaxBattleLog):]
}
