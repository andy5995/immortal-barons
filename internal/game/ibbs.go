package game

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// ibbs.go — the inter-BBS packet itself: what a packet carries, how one is
// addressed to a board's outbox, and how an arriving one is applied.
//
// The mechanics that ride in a packet live beside it in the other ibbs_*.go
// files.

var (
	ErrNoAttack = errors.New("no such group attack")
	ErrDeparted = errors.New("that attack force has already left")
	// Jets need carriers to reach another planet, as they do at home.
	ErrJetsNeedCarriers = errors.New("You do not have enough carriers to send that many jets.")
	// The per-day interplanetary allowances (Config.MaxGroupAttacks and
	// MaxTerrorOps), the counterparts of the individual-attack cap.
	ErrGroupAttacksExhausted = errors.New("You have already launched all of your group attacks for today.")
	ErrTerrorOpsExhausted    = errors.New("You have already launched all of your terrorist operations for today.")
	ErrAttacksExhausted      = errors.New("You have already launched all of your attacks for today.")
	ErrNoTarget              = errors.New("An individual attack must name a baron to strike.")
	// The interplanetary Special Operations menu's refusals (#49). Bombing Ops
	// and Missile Ops are the sysop's two switches over that menu, and the
	// bomber floor is the original's delivery requirement.
	ErrBombingOpsExhausted = errors.New("You have already launched all of your bombing operations for today.")
	ErrMissileSpentToday   = errors.New("You have already launched that missile today.")
	ErrBombingOpsDisabled  = errors.New("Bombing operations are not part of this game.")
	ErrMissileOpsDisabled  = errors.New("Missile operations are not part of this game.")
	ErrSabreDisabled       = errors.New("The S3-Sabre is not part of this game.")
	ErrWeaponDisabled      = errors.New("That weapon is not part of this game.")
	ErrNeedBombers         = msgErr(say("You need at least {bombers} Bombers to deliver a payload.", "bombers", BombingBombersRequired))
	// The bombers quoted to make up that floor cost something else by the time
	// the purchase is made: the market moved, or another node bought some.
	ErrBomberQuoteMoved = errors.New("The price of the Bombers changed before the purchase. Try again.")
	// The sysop's Buy Military switch, refused where the purchase is made so a
	// change made mid-session holds.
	ErrMilitaryNotForSale = errors.New("Buying military units is disabled in this league.")
	// A missile is priced off the target's last-known size, so a realm this
	// board holds no scores for cannot be quoted — and must not be free.
	ErrNoTargetSize = errors.New("No scores have reached us from that realm, so the arms dealer cannot price a missile for it.")
)

// Packet carries inter-BBS actions from one board to another (or, with an empty
// ToBoard, broadcast to the whole league).
type Packet struct {
	FromBoard string
	ToBoard   string
	Date      string
	Scores    []RemoteScore // score share (feeds RemoteBoards / IP scores)
	// NoRealms says the sender holds no living human realm, which an empty
	// Scores cannot: a packet carries no scores for most of what it is sent
	// for. Without it a board whose last baron went sent nothing at all, and
	// every other board kept that baron on its rosters for good (#314).
	NoRealms bool           `json:",omitempty"`
	Attacks  []RemoteAttack // strikes landing on ToBoard
	Terrors  []RemoteTerror // terror ops landing on ToBoard
	// SpecialOps are the InterPlanetary Special Operations menu's strikes (#49),
	// carried apart from Terrors: a different menu, a different per-day
	// allowance, and no committed agents.
	SpecialOps   []RemoteSpecialOp  `json:",omitempty"`
	Results      []AttackResult     // outcomes returning to the origin
	LeagueConfig *LeagueConfig      // LC-authored league settings (nil if absent)
	LeagueNodes  []LeagueNode       // LC-authored league roster (nil if absent, #64)
	Recon        []ReconRequest     // scouting asked of ToBoard (#61)
	ReconReports []SpyReport        // answers coming back to the origin (#61)
	Annihilator  *AnnihilatorStatus // a doomsday weapon aimed at ToBoard (#63)
	TimeChecks   []TimeCheck        // round-trip probes, out and echoed back (Travel Times)
	IPMessages   []IPMessage        // interplanetary mail for ToBoard's barons
	// SpyGuys are watchers posted TO ToBoard, and News the lines they send home:
	// a SpyGuy's report is planet news on the planet that paid for him, which is
	// what BRE's NEWS_DATA record makes it. Both omitempty for the reason the
	// trading fields below give — an older board must still verify a packet that
	// carries neither.
	SpyGuys []SpyGuyDispatch `json:",omitempty"`
	News    []string         `json:",omitempty"`
	// Threats are those same reports as records rather than sentences, so the
	// reader's Incoming view can count them down (#268). They ride beside the
	// News lines, never instead of them: the line is the original's own report
	// and stays exactly as it is written. omitempty for the reason every field
	// around it is.
	Threats []Threat `json:",omitempty"`
	// ThreatsFull marks Threats as the COMPLETE list of what FromBoard has aimed
	// at ToBoard, an empty one included: the reader replaces every record it
	// holds from that board instead of merging. A watcher otherwise hears only of
	// what changes while he is there, so a weapon launched, landed or scrapped in
	// his absence left a row that nothing ever corrected (#405). Sent on every run
	// while a watcher is posted. omitempty for the reason every field around it is.
	ThreatsFull bool `json:",omitempty"`
	// Interplanetary trading (IB's own). All three are omitempty ON PURPOSE: the
	// origin signature is taken over the marshalled packet, so a board too old to
	// know these fields would drop them on unmarshal and then fail to verify a
	// packet that carried them. Omitting them when empty keeps every packet that
	// does NOT trade byte-identical across versions, which is every packet an old
	// board can act on anyway.
	TradeBids  []IPTradeBid    `json:",omitempty"` // buy orders landing on ToBoard's market
	TradeFills []IPTradeFill   `json:",omitempty"` // their answers coming home
	Market     []RemoteListing `json:",omitempty"` // FromBoard's market, riding its scores
	// TradeDeals are one-way shipments of goods to a named realm on ToBoard
	// (#195) — a different mechanic from the bids above, which buy against a
	// market. The recipient has no say, but each shipment is answered with a
	// TradeReceipt so the sender learns whether it landed (see IPTradeReceipt).
	// omitempty for the same reason as every field around it.
	TradeDeals    []IPTradeDeal    `json:",omitempty"`
	TradeReceipts []IPTradeReceipt `json:",omitempty"`
	// Notice is a plain-text bounce: this board refused a packet and is telling
	// the sender why. It carries NO payload, deliberately — see bounceVersion.
	Notice string `json:",omitempty"`
	// Version is the game version the sender is running, for the BBSINFO report.
	// omitempty on the same grounds as the fields above: the origin signature is
	// taken over the marshalled packet, so a board that does not know this field
	// must still see byte-identical bytes for every packet that omits it.
	Version string `json:",omitempty"`
	// Ruleset fingerprints the league rules the sender is playing by, and a
	// packet whose rules are not the league's is HELD (#264).
	//
	// It is excluded from the origin signature, like Protocol and for the same
	// reason: it rides EVERY packet, so signing it would refuse everything from
	// a board that does not know the field and re-marshals without it — a
	// coordinated league-wide upgrade, bought for nothing. For nothing because
	// the signature would prove only that the sender wrote the field, never that
	// it is true: a board asserts its OWN rules, so one determined to play its
	// own game writes the Coordinator's fingerprint and signs that just as
	// happily. The gate stops a board that is misconfigured — the case #264 was
	// filed for — and nothing here pretends it stops one that is lying.
	Ruleset string `json:",omitempty"`
	// Settings fingerprints the league settings the sender plays by without its
	// mods, which Ruleset combines. A board that holds a packet reads from it
	// whether the settings or the mods differ (World.ModsDiffer).
	Settings string `json:",omitempty"`
	// Seq numbers this board's outbound packets so the far side can spot one it
	// has already applied, and Signature authenticates the parts only the
	// Coordinator may author (#53).
	Seq       uint64
	Signature []byte
	// Game is the league game the packet was written in: the number of the
	// Coordinator's last reset order (World.LeagueGame), 0 before its first.
	// A board applies only packets from the game it is playing (#396).
	Game uint64 `json:",omitempty"`
	// BoardSig is the sending board's own signature over this whole packet, so
	// FromBoard is proven rather than claimed (#118). Verified against the
	// public key the signed roster carries for that board.
	BoardSig []byte
	// Bulletins is the Coordinator's complete league bulletin set (see
	// bulletin.go). A pointer with omitempty for the reason the trading fields
	// give: a board too old to know the field must still see byte-identical
	// bytes for every packet that does not carry one.
	Bulletins *BulletinSet `json:",omitempty"`
	Reset     *LeagueReset // Coordinator's order to reset every board (#65)
	// Freeze is the Coordinator's order to freeze or thaw the league, and Quiet
	// a frozen board's report back to it (ibbs_freeze.go).
	Freeze *LeagueFreeze `json:",omitempty"`
	Quiet  *QuietReport  `json:",omitempty"`
	// Protect is the Coordinator's order about one realm on ToBoard, and
	// ProtectAnswer that board's answer to one (ibbs_protect.go).
	Protect       *ProtectOrder  `json:",omitempty"`
	ProtectAnswer *ProtectAnswer `json:",omitempty"`
	// League is the Coordinator's league number, so a board playing in two
	// leagues that share one inbound directory can tell the traffic apart.
	League int
	// Hops counts the boards that have forwarded this packet. Outside the
	// signed payload, because every hub changes it.
	Hops int
	// Protocol is the packet format this board speaks, and the ONLY thing a
	// board must match to exchange packets. It moves when the wire format moves,
	// not when the game version does, so a board can take a menu fix or a
	// balance change without the league having to move in lockstep.
	//
	// omitempty AND excluded from the origin signature (boardSigningBytes), both
	// deliberately: a board that predates the field omits it, and one that has it
	// signs as though it did not, so the two verify each other's packets. Without
	// that, introducing this field would break every board pair across the
	// change — the exact fault it exists to prevent.
	//
	// It is deliberately NOT signed. Tampering with it can only make the far side
	// hold a packet it would otherwise apply, which is a denial of service a
	// dropped file achieves anyway; signing it would buy nothing and cost the
	// cross-version compatibility above.
	Protocol int `json:",omitempty"`
	// FromNode and ToNode are the roster's node numbers for the packet's two
	// ends, preferred over FromBoard/ToBoard for addressing and the Coordinator
	// check because a number cannot collide the way two boards sharing a name
	// can, and survives either end renaming (#105). The origin check is
	// stricter: when the name or the node belongs to a keyed board, both must
	// name that board, so a rename holds the board's packets until the
	// receiver has the new roster. 0 means unaddressed (ToNode) or unknown
	// (FromNode — no roster loaded yet, or a packet that predates the field);
	// FromBoard/ToBoard are always what's checked in that case.
	FromNode int
	ToNode   int
	// Battles is this board's recent attack log, for the world report (#233).
	// LAST in the struct and omitempty, so a packet that carries none is byte
	// for byte what an older board produces -- inserting it anywhere else would
	// have moved every field after it, and json emits in declaration order.
	//
	// Covered by the origin signature since Protocol 8. It was left out at
	// first so older boards could verify packets carrying it, but once entries
	// were numbered (BattleLogEntry.Seq), a hop that added one entry numbered
	// far ahead could keep the sender's real battles out of every report.
	Battles []BattleLogEntry `json:",omitempty"`
	// Waiting and Received are the receipts (#393), keyed by the board each
	// part is for; an unaddressed broadcast carries every board's. Waiting asks
	// about the packets this board still waits on from that board. Received
	// answers that board's last question: which of the packets it asked about,
	// and the packet that asked, arrived here. It is how a sender learns a
	// packet was lost: one left out while a later one is listed never arrived.
	// Signed with the rest of the packet, so no other board can make the far
	// end think a packet was lost.
	Received map[string][]uint64 `json:",omitempty"`
	Waiting  map[string][]uint64 `json:",omitempty"`
	// Holding lists, for each board, its packets this board holds because they
	// were written under rules that are not the league's (#397) or in a league
	// game this board has not begun (#396). They are not
	// in Received: a held packet may still be applied, so its sender keeps the
	// in-flight items it carries out rather than letting the lost-forces timer
	// bring them home while the far board might yet act on them.
	Holding map[string][]uint64 `json:",omitempty"`
	// Sent is when the packet was numbered (Recorded), signed with the rest. A
	// board put back from a backup numbers its next packets again from where
	// the backup left off; a receiver tells one of those from a copy of the
	// packet it already applied under that number because it was sent later
	// than any packet applied from that board (IsPacketSeen). A copy, resent or
	// relayed, carries the original's bytes and so its Sent.
	Sent string `json:",omitempty"`
}

// PacketType returns a short human-readable label for the packet's primary
// content, for verbose logging (-detailed).
func (p Packet) PacketType() string {
	switch {
	case p.LeagueConfig != nil:
		return "league config"
	case len(p.LeagueNodes) > 0:
		return "roster"
	case p.Reset != nil && p.Reset.ModsSerial != 0:
		return "league mods"
	case p.Reset != nil:
		return "reset"
	case p.Bulletins != nil:
		return "bulletins"
	case p.Protect != nil:
		return "protection order"
	case len(p.Attacks) > 0 && len(p.Results) > 0:
		return "attacks, results"
	case len(p.Attacks) > 0:
		return "attacks"
	case len(p.Terrors) > 0:
		return "terror ops"
	case len(p.SpecialOps) > 0:
		return "special ops"
	case len(p.Results) > 0:
		return "results"
	case len(p.Scores) > 0:
		return "scores"
	case len(p.Recon) > 0:
		return "recon"
	case len(p.ReconReports) > 0:
		return "recon reports"
	case p.Annihilator != nil:
		return "annihilator"
	case len(p.TimeChecks) > 0:
		return "time checks"
	case len(p.IPMessages) > 0:
		return "ip messages"
	case len(p.SpyGuys) > 0:
		return "spyguys"
	case len(p.News) > 0:
		return "news"
	case len(p.Threats) > 0 || p.ThreatsFull:
		return "threats"
	case len(p.TradeBids) > 0 || len(p.TradeFills) > 0:
		return "trade"
	case len(p.TradeDeals) > 0 || len(p.TradeReceipts) > 0:
		return "trade deals"
	case len(p.Market) > 0:
		return "market"
	case p.ProtectAnswer != nil:
		return "protection answer"
	case p.Notice != "":
		return "notice"
	default:
		return "empty"
	}
}

// Contents lists everything a packet carries, for the packet log. PacketType
// names only the first kind it finds, and a trade deal riding beside a strike
// is exactly what a sysop tracing a lost deal needs to see. A payload field
// added to Packet belongs here as well as in PacketType and HasPayload.
func (p Packet) Contents() string {
	var parts []string
	add := func(n int, what string) {
		if n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, what))
		}
	}
	add(len(p.Attacks), "attacks")
	add(len(p.Terrors), "terror ops")
	add(len(p.SpecialOps), "special ops")
	add(len(p.Results), "results")
	add(len(p.TradeDeals), "trade deals")
	add(len(p.TradeReceipts), "trade receipts")
	add(len(p.TradeBids), "trade bids")
	add(len(p.TradeFills), "trade fills")
	add(len(p.IPMessages), "messages")
	add(len(p.Recon), "recon requests")
	add(len(p.ReconReports), "recon reports")
	add(len(p.SpyGuys), "spyguys")
	add(len(p.Threats), "threats")
	add(len(p.News), "news")
	add(len(p.TimeChecks), "time checks")
	add(len(p.Market), "market listings")
	add(len(p.Battles), "battles")
	for _, f := range []struct {
		on   bool
		what string
	}{
		{len(p.Scores) > 0 || p.NoRealms, "scores"},
		{p.Annihilator != nil, "annihilator"},
		{p.LeagueConfig != nil, "league config"},
		{len(p.LeagueNodes) > 0, "roster"},
		{p.Bulletins != nil, "bulletins"},
		{p.Reset != nil && p.Reset.ModsSerial == 0, "reset"},
		{p.Reset != nil && p.Reset.ModsSerial != 0, "league mods"},
		{p.Freeze != nil, "freeze"},
		{p.Quiet != nil, "quiet report"},
		{p.Protect != nil, "protection order"},
		{p.ProtectAnswer != nil, "protection answer"},
		{p.Notice != "", "notice"},
	} {
		if f.on {
			parts = append(parts, f.what)
		}
	}
	if len(parts) == 0 {
		return "empty"
	}
	return strings.Join(parts, ", ")
}

// HasPayload reports whether p carries anything worth sending. The transport
// asks before queueing a reply packet, so an answer that is only recon reports
// or only an echoed probe still goes out.
func (p Packet) HasPayload() bool {
	return len(p.Scores) > 0 || len(p.Attacks) > 0 || len(p.Terrors) > 0 ||
		len(p.SpecialOps) > 0 ||
		len(p.Results) > 0 || len(p.Recon) > 0 || len(p.ReconReports) > 0 ||
		len(p.TimeChecks) > 0 || len(p.IPMessages) > 0 ||
		len(p.SpyGuys) > 0 || len(p.News) > 0 || len(p.Threats) > 0 || p.ThreatsFull ||
		len(p.TradeBids) > 0 || len(p.TradeFills) > 0 || len(p.TradeDeals) > 0 || len(p.TradeReceipts) > 0 || p.Notice != "" ||
		len(p.LeagueNodes) > 0 || p.LeagueConfig != nil || p.Annihilator != nil || p.Reset != nil ||
		p.Freeze != nil || p.Quiet != nil || p.Protect != nil || p.ProtectAnswer != nil
}

// LeagueReset is the Coordinator's order for every board to wipe and start a
// new game together. BRE lets the Coordinator reset the whole league in one
// step; without it a new game means every sysop being told out of band and
// doing it by hand on the same evening.
//
// It is one of the payloads the Coordinator has to sign, because a forged one
// would destroy every world in the league. A replayed or duplicated order is
// dropped by the packet ledger like any other packet seen before; the ledger
// survives the reset it carries out.
//
// It names the league game and the mods that game plays. -league-mods changes
// the mods without a new game by sending the same order again with a higher
// ModsSerial: a board already in Game installs the mods, and one that missed
// the reset carries it out with them, so no board needs two orders in turn.
type LeagueReset struct {
	OnDate    string // ISO date the new game begins
	Announced string // the Coordinator's message to the league
	// Mods are the mods the new game plays, every file of each (#202). The
	// Coordinator chooses them and members install nothing: each board takes
	// them from here, checked as a reset on a stand-alone board checks its
	// own. omitempty, so an order with none signs as it did before mods. Each
	// mod's Files are left unscrubbed (see ModRef).
	Mods []ModRef `json:",omitempty"`
	// Game numbers the new game: the Seq of the packet that first carried the
	// order. A copy sent again in a later packet keeps it, and a board takes an
	// order only for a game newer than the one it is playing (#396, #398).
	Game uint64 `json:",omitempty"`
	// ModsSerial numbers the mods within the game: 0 for the ones the reset
	// began with, and higher for each -league-mods since, so an order that
	// arrives late never puts back mods a newer one replaced.
	ModsSerial uint64 `json:",omitempty"`
}

// AnnihilatorStatus tells a planet about a Gooie Kablooie aimed at it — while it is
// still being built, and again while it is in the air. BRE broadcasts the same
// thing ("Updating Outgoing Gooie Kablooie Status"), and it is the whole reason a
// target can scramble jets: a weapon nobody can see is one nobody can shoot at
// (#63).
type AnnihilatorStatus struct {
	FromBoard string
	Funded    bool
	Launched  bool
	// ArrivesAt is WHEN the weapon lands, as an instant. It is not a day number
	// because GameDay is each board's own count from its own first maintenance,
	// so two boards' day numbers have no relation — and this record crosses
	// between boards. Sending a day number meant the target measured the
	// sender's calendar against its own: a target whose counter had run ahead
	// dropped a live weapon silently (no record, no news, nothing destroyed),
	// and one whose counter was behind was told the thing was 1,392 hours away.
	// Same fix, and the same reason, as GroupAttack.DepartAt and
	// Annihilator.LaunchAt.
	// A STRING (RFC3339 via Recorded), not a time.Time: `omitempty` does not omit
	// a zero struct, so a time.Time field would ride on every packet in the
	// league and change the bytes every board signs — the failure the frozen
	// wire-shape test exists to catch. TimeCheck.Sent is a string for the same
	// reason.
	ArrivesAt string `json:",omitempty"`
	// ArrivesDay is the pre-instant field. Kept only so a packet from a board
	// that has not been upgraded still lands something rather than nothing; it
	// is read only when ArrivesAt is absent, and it carries the old hazard.
	//
	// NO `omitempty`, deliberately. Adding one drops the field from every status
	// whose day is zero — every dismantle notice — and a board on the older
	// struct then re-marshals it WITH `"ArrivesDay":0`, so the signature fails
	// and the whole packet is refused, mail and scores with it. omitempty is
	// safe on a NEW field and unsafe on an existing one, which is the opposite
	// of the intuition.
	ArrivesDay int
	Intact     int
	Dismantled bool // the builders scrapped it; stop watching for it
}

// ReconRequest asks another board what it knows about one of its own barons.
// BRE exchanges these as "Global Recon Requests" out and "Local Recon Info"
// back; the answer is real figures read on the target's board, which is what
// separates it from reading a shared score table (#61).
type ReconRequest struct {
	ID           int
	FromBoard    string
	FromOwner    string // the baron who paid the agent, so the answer can reach them
	TargetEmpire string
}

// outboxFor returns the queued packet bound for board, creating it if this is
// the first payload addressed there this run. The pointer is only good until
// the next call — appending to the Outbox can move the packets — so fill it in
// before asking for another.
func (w *World) outboxFor(board string) *Packet {
	// The backstop for every way a destination can be named. A board the roster
	// cannot place is unroutable by construction (see Routable): the packet would
	// be handed from board to board unchanged until the hop cap destroyed it. It
	// is refused here rather than at each call site so that a call site added
	// later cannot put one on the wire. The caller still gets somewhere to write,
	// and what it writes is thrown away.
	if !w.Routable(board) {
		if !w.unroutableNoted[board] {
			if w.unroutableNoted == nil {
				w.unroutableNoted = map[string]bool{}
			}
			w.unroutableNoted[board] = true
			w.noteSysop("Nothing can be sent to %s: no board of that name is on the league roster, so no route to it exists. Anything addressed there is being discarded here rather than circling the league.", board)
		}
		w.unroutableSink = Packet{FromBoard: w.Config.BoardID, ToBoard: board, Date: w.LastMaintDate}
		return &w.unroutableSink
	}
	for i := range w.Outbox {
		// Never a bounce: the far board reads its notice and applies nothing
		// else in it, so a strike or probe added there was discarded unread.
		// Nor a protection order, which is read ahead of other packets.
		if w.Outbox[i].ToBoard == board && w.Outbox[i].Notice == "" && w.Outbox[i].Protect == nil {
			return &w.Outbox[i]
		}
	}
	w.Outbox = append(w.Outbox, Packet{
		FromBoard: w.Config.BoardID,
		ToBoard:   board,
		Date:      w.LastMaintDate,
	})
	return &w.Outbox[len(w.Outbox)-1]
}

// enqueue appends atk to the outbound packet for toBoard, creating it if needed.
func (w *World) enqueue(toBoard string, atk RemoteAttack) {
	p := w.outboxFor(toBoard)
	p.Attacks = append(p.Attacks, atk)
}

// enqueueTradeBid queues a buy order for another planet's market.
func (w *World) enqueueTradeBid(toBoard string, b IPTradeBid) {
	p := w.outboxFor(toBoard)
	p.TradeBids = append(p.TradeBids, b)
}

// fileReconReports files a packet's intel in the Spy Database and posts a news
// line for each, except the intel a Send Spy brought home: that is told to its
// sender on their recap and to nobody else (#285). spies is spyIntelIndex(p),
// taken before the results were applied.
func (w *World) fileReconReports(p Packet, spies []int) {
	bySpy := map[int]bool{}
	for _, i := range spies {
		bySpy[i] = true
	}
	for i, r := range p.ReconReports {
		w.fileSpyReport(r)
		if !bySpy[i] {
			w.postNews(fmt.Sprintf("Our agents reported back on %s of %s.", r.Empire, r.Board))
		}
	}
}

// fileSpyReport adds r to the Spy Database, stamped with its arrival, and
// prunes the database (pruneSpyDatabase).
func (w *World) fileSpyReport(r SpyReport) {
	now := timeNow()
	w.SpyDatabase = append(w.SpyDatabase, SpyEntry{SpyReport: r, Filed: now})
	w.pruneSpyDatabase(now)
}

// pruneSpyDatabase keeps at most SpyReportsPerRealm entries on each realm and
// drops any older than SpyReportMaxAgeDays, except the newest on each realm,
// which stays whatever its age. Local reports count per buyer, so one
// baron's spies cannot push another's private reports out. Entries are filed in order, so the last one on
// a realm is its newest. One saved before entries were stamped has no Filed
// time and counts as old.
func (w *World) pruneSpyDatabase(now time.Time) {
	type realm struct{ board, empire, by string }
	maxAge := time.Duration(SpyReportMaxAgeDays) * 24 * time.Hour
	seen := map[realm]int{}
	keep := make([]bool, len(w.SpyDatabase))
	for i := len(w.SpyDatabase) - 1; i >= 0; i-- {
		e := w.SpyDatabase[i]
		k := realm{e.Board, e.Empire, e.By}
		seen[k]++
		fresh := !e.Filed.IsZero() && now.Sub(e.Filed) <= maxAge
		keep[i] = seen[k] == 1 || (seen[k] <= SpyReportsPerRealm && fresh)
	}
	kept := w.SpyDatabase[:0]
	for i, e := range w.SpyDatabase {
		if keep[i] {
			kept = append(kept, e)
		}
	}
	w.SpyDatabase = kept
}

// sendsIntel is whether a terror op that ended this way brings intel home: a
// Send Spy that got in, and nothing else. The target board decides it when it
// answers and the origin when it pairs the answer, so both read it here.
func sendsIntel(op TerrorOpType, won bool) bool { return op == TerrorOpSpy && won }

// spyIntelIndex pairs each result in p with the index in p.ReconReports of the
// intel that came home with it, or -1 when it brought none. Only a Send Spy
// that got in brings any, and the result does not say which op it was, so the
// op is read from the item it answers: this must run BEFORE the results are applied,
// which removes their entries. The target answers such a spy with its result
// and then the intel, after any sweep answers, so a realm's spy intel is the
// LAST on it, in the order of its results.
func (w *World) spyIntelIndex(p Packet) []int {
	type key struct{ board, empire string }
	carries := func(res AttackResult) bool {
		sent, waiting := w.awaited(p.answerer(), res.ID, res.answerKind())
		return waiting && sent.Kind == SentTerror && sendsIntel(sent.TerrorOp, res.Won)
	}
	reports := map[key][]int{}
	for i, r := range p.ReconReports {
		k := key{r.Board, r.Empire}
		reports[k] = append(reports[k], i)
	}
	spies := map[key]int{}
	for _, res := range p.Results {
		if carries(res) {
			spies[key{res.TargetBoard, res.TargetEmpire}]++
		}
	}
	out := make([]int, len(p.Results))
	seen := map[key]int{}
	for i, res := range p.Results {
		out[i] = -1
		if !carries(res) {
			continue
		}
		k := key{res.TargetBoard, res.TargetEmpire}
		idx := reports[k]
		at := len(idx) - spies[k] + seen[k]
		seen[k]++
		if at >= 0 && at < len(idx) {
			out[i] = idx[at]
		}
	}
	return out
}

// withoutStaleState is a packet that arrived after a later one from the same
// board, with what the later one has already replaced taken out: the sender's
// scores and market, the state of a weapon it aims here, its complete threat
// list, and every Coordinator order. Applied, an older roster or ruleset would
// undo the newer one. The ruleset, roster and bulletins come again on the
// Coordinator's next run; a reset or freeze does not, and ApplyPacket puts one
// back when its own number says it is newer than the last applied (#398). A
// protection order stays: applyProtectOrder judges it against the last one for
// the same realm.
// What is left — strikes, results, trades, mail, recon, threat records —
// happened once, and is lost if refused.
func withoutStaleState(p Packet) Packet {
	p.Scores, p.NoRealms, p.Market, p.Annihilator = nil, false, nil, nil
	if p.ThreatsFull {
		// A snapshot is state: an older one would put back what a newer one
		// removed, and the newer list already reflects what it called off.
		p.Threats, p.ThreatsFull = nil, false
	}
	p.LeagueConfig, p.LeagueNodes, p.Reset, p.Freeze, p.Bulletins = nil, nil, nil, nil, nil
	return p
}

// ApplyOutcome is what ApplyPacket decided about a packet beyond the reply it
// returns, for the packet log to report rather than guess at.
type ApplyOutcome struct {
	// OrdersRefused means the packet claimed League Coordinator orders and they
	// failed their check. The reason is in the sysop notices.
	OrdersRefused bool
	// EarlierGame means the packet was written in a league game before this
	// board's and nothing in it was applied (#396).
	EarlierGame bool
}

// ApplyPacket applies an inbound packet to this board and returns a result
// packet (attack outcomes) addressed back to the origin.
func (w *World) ApplyPacket(p Packet) Packet {
	reply, _ := w.ApplyPacketOutcome(p)
	return reply
}

// ApplyPacketOutcome is ApplyPacket, also reporting what it decided.
func (w *World) ApplyPacketOutcome(p Packet) (Packet, ApplyOutcome) {
	var outcome ApplyOutcome
	reply := w.applyPacket(p, &outcome)
	return reply, outcome
}

// receivedPacket is a packet this board has accepted, with what the origin
// checks established about it.
type receivedPacket struct {
	Packet
	knew         bool // the board already knew its league game when the packet came
	claimsOrders bool // it carries something only the Coordinator may send
	orders       bool // and the Coordinator's signature on it holds
}

// applyPacket takes one packet in three steps: accept or refuse it, carry out
// the Coordinator's orders in it, then apply what the game sent.
func (w *World) applyPacket(p Packet, outcome *ApplyOutcome) Packet {
	in, bounce, ok := w.acceptPacket(p, outcome)
	if !ok {
		return bounce
	}
	w.offerModsAgain(in.Packet)
	w.applyCoordinatorOrders(in, outcome)
	return w.applyGameContents(in)
}

// acceptPacket decides whether p is applied here at all, and records its
// arrival. A refused packet comes back with ok false, and with the answer to
// send to a board whose version the league does not accept. An accepted one
// comes back without whatever in it is out of date.
func (w *World) acceptPacket(p Packet, outcome *ApplyOutcome) (in receivedPacket, bounce Packet, ok bool) {
	// Origin BEFORE anything is recorded about the packet, including replay
	// bookkeeping (#118). SeenPacket raises HighSeq[FromBoard], so checking it
	// first would let a forged packet with a large sequence number poison the
	// counter and silently drop every genuine packet from the board it
	// impersonates — a cheaper attack than the forgery this exists to stop.
	//
	// A packet from a board the roster names a key for has to prove it is that
	// board, or none of it is applied. Everything below — scores, strikes,
	// results, mail — was previously believed on the strength of the FromBoard
	// string alone, so one file dropped in the inbound directory could grant a
	// realm an army or take its regions.
	//
	// A board the roster names NO key for is still applied, because that is
	// every league until its Coordinator publishes one, and refusing would break
	// a working league on upgrade rather than securing it. That transition state
	// is the remaining gap, and it closes as rosters gain keys.
	if p.UnsafeIdentity() {
		w.noteSysop("A packet naming a board with a control character in it was refused.")
		return in, Packet{}, false
	}
	if ok, checked := w.VerifyBoardOrigin(p); checked && !ok {
		if roster, ok := w.OriginNameMismatch(p); ok {
			w.noteSysop("A packet from node %d named its board %q, but the roster calls node %d %q, so it was refused. The two must match exactly.", p.FromNode, p.FromBoard, p.FromNode, roster)
			return in, Packet{}, false
		}
		w.noteSysop("A packet claiming to be from %s did not match that board's key and was refused.", p.FromBoard)
		return in, Packet{}, false
	}
	if w.RefusedUnnumbered(p) {
		return in, Packet{}, false
	}
	// Applying the same packet twice would pay out a strike's results, a
	// broadcast or a reset all over again, so a packet already seen here is
	// dropped whole (#53).
	late := w.ArrivedLate(p)
	knew := w.knowsLeagueGame()
	if w.SeenPacket(p) {
		return in, Packet{}, false
	}
	w.noteReceipts(p, late)
	// Checked before anything is taken out of the packet: the signature covers
	// every order it carries, and a refusal is reported for what it claimed.
	claimsOrders := CarriesCoordinatorOrders(p)
	orders := w.fromCoordinator(p) && w.VerifyCoordinatorOrders(p)
	scrubPacket(&p)
	p.stampItemBoards()
	w.adoptLeagueGame(p, knew, orders)
	// A packet that arrived behind a later one from the same board still
	// carries its strikes, trades and mail, but its state is older than what is
	// already here, so withoutStaleState strips it. A reset or freeze order is
	// judged by its own number instead, since the Coordinator does not send one
	// again (#398), and a reset order sent again for its mods by what this board
	// plays (#402).
	if late {
		reset, freeze := p.Reset, p.Freeze
		p = withoutStaleState(p)
		if orders && reset != nil && (reset.Game > w.LeagueGame || w.takeLeagueMods(reset)) {
			p.Reset = reset
		}
		if orders && freeze != nil && w.newerFreeze(freeze) {
			p.Freeze = freeze
		}
	}
	// The Coordinator may require a version of the whole league. A board below it
	// has its packets refused here — the only lever a Coordinator has once the
	// packet format has moved on, since an old board cannot even verify the
	// signature on a packet carrying fields it does not know.
	//
	// IB refuses only the OFFENDING board. The original is said to stop the
	// Coordinator processing outbound traffic at all until the laggard upgrades;
	// that is a recollection, not something read out of the binary, and holding a
	// whole league hostage to one stale board is too destructive to copy on a
	// maybe. Recorded in docs/mechanics-reference.md as unverified.
	if p.FromBoard != "" && p.FromBoard != w.Config.BoardID && !w.BoardMeetsMinVersion(p.Version) {
		return in, w.bounceVersion(p), false
	}
	// Past every guard, so this records packets actually ACCEPTED — a forged or
	// replayed one must not make a silent board look like it is still talking,
	// which is the whole question LastPacketReport answers. A bounce counts: two
	// boards that held each other's first packets may send each other nothing
	// else, and ignoring those left each with the other's stale fingerprint,
	// bouncing it every run (#319).
	if p.FromBoard != "" && p.FromBoard != w.Config.BoardID {
		if w.LastPacketFrom == nil {
			w.LastPacketFrom = map[string]string{}
		}
		// A wall-clock stamp, not the game date: the original's own BBSINFO.LST
		// shows MM/DD/YYYY HH:MM:SS, and the question ("has this board gone
		// quiet?") is about real elapsed time, which a game date cannot answer on
		// a league whose clock has stalled.
		w.LastPacketFrom[p.FromBoard] = Recorded(time.Now())
		if p.Version != "" && !late {
			if w.BoardVersion == nil {
				w.BoardVersion = map[string]string{}
			}
			w.BoardVersion[p.FromBoard] = p.Version
		}
		if !late {
			w.NoteBoardRuleset(p.FromBoard, p.Ruleset)
			if w.senderIsCoordinator(p) {
				if p.Settings != "" {
					w.LeagueSettings = p.Settings
				}
				// Now rather than on the next run: packets in this same batch
				// were written under the rules this one may have replaced.
				w.NoteLeagueRuleset()
			}
		}
	}
	// A bounce carries no payload, so there is nothing to apply and nothing to
	// answer. Delivering the notice and stopping is what keeps two boards that
	// both refuse each other from bouncing the same packet back and forth.
	if p.Notice != "" {
		w.noteSysop("%s refused our packet: %s", p.FromBoard, p.Notice)
		return in, Packet{}, false
	}
	// Written in a league game before this board's, so nothing in it belongs
	// to the game here (#396). A packet from a later game never gets here: the
	// store holds it (FromLaterGame).
	if p.Game < w.LeagueGame {
		outcome.EarlierGame = true
		w.setAsideEarlierGame(p)
		return in, Packet{}, false
	}
	return receivedPacket{Packet: p, knew: knew, claimsOrders: claimsOrders, orders: orders}, Packet{}, true
}

// applyCoordinatorOrders carries out what the League Coordinator dictates to
// every board, and keeps the records of a freeze. An order for one realm
// (Protect) waits for applyGameContents, which answers it.
//
// Anything that dictates to this board has to be signed by the Coordinator.
// Positional trust — believing whoever names themselves node 1 — is what this
// replaces, because the board name in a packet is just a string a file can
// claim (#53).
// The Coordinator rebroadcasts on every run, so the news only carries what
// actually changed here — otherwise a quiet league fills the planet's paper
// with the same line once per exchange.
func (w *World) applyCoordinatorOrders(p receivedPacket, outcome *ApplyOutcome) {
	if p.LeagueConfig != nil && p.orders {
		// Compared as adopted, not as sent: applying raises an out-of-range value,
		// and the raw broadcast would then differ on every run.
		before := *w.Config.leagueRuleset()
		w.Config.applyLeagueRuleset(p.LeagueConfig)
		if *w.Config.leagueRuleset() != before {
			w.postNews("The League Coordinator updated the league settings.")
		}
	}
	// The roster travels the same way and under the same guard (#64). It arrives
	// as a struct rather than through the roster PARSER, so the node-number
	// range is applied here as well (#180) — otherwise a number the file format
	// rejects could still reach this board over the wire and last until the next
	// restart, when re-reading the written file would silently drop it.
	if len(p.LeagueNodes) > 0 && p.orders {
		if nodes := usableNodes(p.LeagueNodes); !SameRoster(w.LeagueNodes, nodes) {
			// A key change is adopted like any other, but players cannot see a
			// key, so it is not news.
			if !SameRoster(withoutKeys(w.LeagueNodes), withoutKeys(nodes)) {
				w.postNews("The League Coordinator updated the league roster.")
			}
			w.LeagueNodes = nodes
		}
	}
	if p.Reset != nil && p.orders {
		if w.takeLeagueReset(p.Packet, p.knew) {
			w.applyLeagueReset(p.Reset)
		} else if w.takeLeagueMods(p.Reset) {
			w.installLeagueMods(p.Reset)
		}
	}
	if p.Freeze != nil && p.orders && w.newerFreeze(p.Freeze) {
		w.applyLeagueFreeze(p.Freeze)
	}
	if p.Quiet != nil && w.IsLeagueCoordinator() {
		w.fileQuietReport(p.FromBoard, *p.Quiet)
	}
	w.noteFrozenTraffic(p.Packet)
	// The league's bulletins travel with the ruleset and the roster, under the
	// same guard: the Coordinator sends the whole set every run, and this board
	// files news only for what actually changed here (see bulletin.go).
	if p.Bulletins != nil && p.orders {
		w.applyBulletins(*p.Bulletins)
	}
	if p.claimsOrders && !p.orders {
		outcome.OrdersRefused = true
		w.noteSysop("A packet from %s claimed to carry League Coordinator orders and was refused: %s.",
			p.FromBoard, w.CoordRefusalReason(p.Packet))
	}
}

// applyGameContents applies what the game on the sending board wrote: its scores,
// the answers to what this board sent, then what is aimed at this one. It returns
// the packet that answers the last.
func (w *World) applyGameContents(p receivedPacket) Packet {
	if len(p.Scores) > 0 || p.NoRealms {
		w.ImportBoard(RemoteBoard{BoardID: p.FromBoard, Date: p.Date, Scores: p.Scores, Market: p.Market})
		w.applyDupeCheck(p.FromBoard, p.Scores)
	}
	// Outcomes of our own strikes, returning from the target board.
	spies := w.spyIntelIndex(p.Packet)
	for i, res := range p.Results {
		var spy *SpyReport
		if spies[i] >= 0 {
			spy = &p.ReconReports[spies[i]]
		}
		w.applyAttackResult(p.answerer(), res, spy)
	}
	if p.Annihilator != nil && p.FromBoard != "" {
		w.applyAnnihilatorStatus(p.Annihilator)
	}
	// Scouting answers coming home. They land in the planet-wide Spy Database,
	// so the whole board benefits from one baron's agent (#61).
	//
	// Intel a Send Spy brought home is filed without the news line: a terror op
	// is told to its sender on their recap and to nobody else (#285), and the
	// original's handler for this intelligence (update_spy_intelligence,
	// BRE.OVR) files an event, not news. The packet does not mark which
	// intel came from a spy, so spyIntelIndex works it out from the results;
	// anything past that (a sweep landing in the same packet) keeps its line.
	w.fileReconReports(p.Packet, spies)
	for _, m := range p.IPMessages {
		w.deliverIPMessage(m)
	}
	// Answers to our own bids: goods or gold, straight to the baron who bid (#47).
	for _, f := range p.TradeFills {
		w.applyTradeFill(p.answerer(), f)
	}
	for _, r := range p.TradeReceipts {
		w.applyTradeReceipt(p.answerer(), r)
	}
	if p.ProtectAnswer != nil {
		w.noteProtectAnswer(p.FromBoard, *p.ProtectAnswer)
	}
	// Addressed by node as well as name, for when this board's roster does not
	// know the sender's name (StampOutbox).
	result := Packet{FromBoard: w.Config.BoardID, ToBoard: p.FromBoard, ToNode: p.FromNode, Date: w.LastMaintDate}
	// Before anything in this packet lands on the realm it names.
	if p.Protect != nil && p.orders && p.Protect.Node == w.NodeNumber(w.Config.BoardID) {
		a := w.applyProtectOrder(p.Packet)
		result.ProtectAnswer = &a
	}
	// One-way shipments land straight on the realm they name (#195). The
	// recipient gets no say; the sender gets a receipt.
	for _, d := range p.TradeDeals {
		result.TradeReceipts = append(result.TradeReceipts, w.deliverIPTradeDeal(d))
	}
	// Bids landing HERE are filled or refused against this board's market now,
	// and the answer rides the reply home.
	for _, b := range p.TradeBids {
		result.TradeFills = append(result.TradeFills, w.resolveRemoteTradeBid(b))
	}
	// A probe naming us goes straight back; one of ours coming home is measured.
	result.TimeChecks = w.applyTimeChecks(p.TimeChecks)
	// A watcher posted here settles in and answers at once with whatever this
	// planet already has aimed at his; his own reports go out later, as the
	// strikes are prepared. News coming the other way IS his report — it is
	// planet news here, which is what the original's NEWS_DATA record makes it.
	for _, d := range p.SpyGuys {
		w.receiveSpyGuy(d)
	}
	for _, line := range p.News {
		w.postNews(line)
	}
	// The same reports as records, for the Incoming view. Applied after the news
	// so a called-off threat cannot be re-filed by a line in the same packet.
	// A complete list replaces what we hold only from a board we have a SpyGuy
	// on: without one, a late or replayed list has nothing to correct, and its
	// records are filed as events, leaving the last-known rows in place.
	if p.ThreatsFull && w.WatchDays(p.FromBoard) > 0 {
		w.dropThreatsFrom(p.FromBoard)
	}
	for _, t := range p.Threats {
		w.noteThreat(t)
	}
	// Another planet's wars, for the world report. Kept apart from the news:
	// these are records, not sentences, and the report renders them itself.
	w.mergeBattles(p.FromBoard, p.Battles)
	// Scouting asked of us: answer with what is true here and now.
	for _, req := range p.Recon {
		// An empty TargetEmpire is a GLOBAL request — the Coordinator's sweep of
		// the whole league (#48) — and is answered with every living realm here
		// rather than one. A request naming a realm is answered with that one.
		if req.TargetEmpire == "" {
			for _, e := range w.Empires {
				if !e.Alive || e.Owner == "" {
					continue
				}
				result.ReconReports = append(result.ReconReports, w.spyReport(e))
			}
			continue
		}
		if e := w.remoteTarget(req.TargetEmpire); e != nil {
			result.ReconReports = append(result.ReconReports, w.spyReport(e))
			e.addEvent(say("Foreign agents were seen taking an interest in your realm."))
		}
	}
	for _, atk := range p.Attacks {
		result.Results = append(result.Results, w.resolveRemoteAttack(atk))
	}
	// A Send Spy that got in carries home the state it found its target in, and
	// that is what fills the sender's Spy Database. BINARY-VERIFIED: the
	// original's resolve_received_covert_operation (BRE.OVR 0x04a96b) calls
	// write_spy_report only in its Send Spy branch, which runs after an agent
	// wins the odds roll, and never reaches it for a protected target. No other
	// operation, and no caught spy, brings back intel.
	for _, t := range p.Terrors {
		res := w.resolveRemoteTerror(t)
		result.Results = append(result.Results, res)
		if sendsIntel(t.Op, res.Won) {
			if e := w.remoteTarget(t.TargetEmpire); e != nil {
				result.ReconReports = append(result.ReconReports, w.spyReport(e))
			}
		}
	}
	for _, op := range p.SpecialOps {
		result.Results = append(result.Results, w.resolveRemoteSpecialOp(op))
	}
	return result
}

// bounceVersion refuses a packet from a board below the league's required
// version and tells the sender so, rather than dropping it in silence — a board
// whose packets vanish has no way to learn that it is the one at fault.
//
// The reply carries a NOTICE and nothing else. It is tempting to return the
// packet itself, which is how "send it back" is usually described, but that
// packet holds attacks, bids and mail aimed at THIS board: handing it back would
// have the origin apply its own strikes against its own realms. What the sender
// needs is the reason, and the reason is one line.
//
// The sender's own in-flight forces and escrowed gold are not stranded by this:
// nothing was applied here, so its lost-packet timer returns them on schedule
// (ReturnLostForces).
func (w *World) bounceVersion(p Packet) Packet {
	ver := "an unstated version"
	if p.Version != "" {
		ver = "v" + p.Version
	}
	w.noteSysop("A packet from %s was refused: it runs %s, and this league requires v%s.",
		p.FromBoard, ver, w.Config.MinBoardVersion)
	return Packet{
		FromBoard: w.Config.BoardID, ToBoard: p.FromBoard, ToNode: p.FromNode, Date: w.LastMaintDate,
		Notice: fmt.Sprintf("this league requires v%s and your board runs %s; upgrade and the packet will be accepted",
			w.Config.MinBoardVersion, ver),
	}
}

// BounceRuleset tells a board that its packets are being held because the rules
// it is playing by are not the league's (#187, #264). Without it the fault is
// visible only on the board doing the holding, and the board at fault — the one
// that can actually fix it — sees its traffic vanish with no reason given.
//
// Notice-only, for the reason bounceVersion gives: the packet it refers to is
// aimed at THIS board, and handing it back would have the sender apply its own
// strikes against its own realms.
//
// The receiving sysop reads it as an ordinary refusal notice, so no new channel
// is invented, and it goes out once per board per run — a divergent board sends
// a whole run's traffic, and one bounce per file would bury the line that
// matters.
//
// It names the side of the rules that differs: the ruleset broadcast carries
// settings and no mods, so it cannot help a board that plays the wrong mods.
func (w *World) BounceRuleset(p Packet) Packet {
	notice := "your packets are being held here: the league rules your board is playing by are not the ones the League Coordinator sent. Take the Coordinator's ruleset, which goes out on every planetary run, and anything you send afterward is applied"
	if w.ModsDiffer(p) {
		notice = "your packets are being held here: your board has the league's settings, but the mods it is playing are not the league's. The League Coordinator sends the league's mods to a board whose packets it holds. If your board refused them, its planetary.log says why; mods with scripts need AcceptLeagueScripts Yes in its bbs.cfg. Anything you send once your board plays the league's mods is applied"
	}
	return Packet{
		FromBoard: w.Config.BoardID, ToBoard: p.FromBoard, ToNode: p.FromNode, Date: w.LastMaintDate,
		Notice: notice,
	}
}

// noteSysop records a transport fault for whoever runs the game. See
// World.SysopNotices for why these do not go to the planet's news.
func (w *World) noteSysop(format string, a ...any) {
	line := fmt.Sprintf(format, a...)
	// One fault, one line. A run can meet the same fault on several packets —
	// a board whose traffic is held sends a batch, and every file in it bounces
	// the same notice back — and repeating it once per file buries whatever else
	// the run has to say. Seen on the test rig: three identical held-ruleset
	// notices in one run.
	for _, have := range w.SysopNotices {
		if have == line {
			return
		}
	}
	w.SysopNotices = append(w.SysopNotices, line)
}

// BeginRun clears the once-per-run bookkeeping the hold notices keep. On a door
// the world is loaded fresh for every planetary run, so this was implicit and
// invisible — until two runs shared one World in a test and the second reported
// nothing, which is also what a caller doing two runs in one process would get.
// Per-run state that depends on being reloaded is per-process state.
func (w *World) BeginRun() {
	w.heldNoted = nil
	// Held packets are read again on every run, so the run rebuilds this.
	w.Holding = nil
}

// NoteRulesetHold records that a board's packets are being set aside because
// the rules it says it is playing by are not the league's (#264). Once per
// board per run, for the reason NoteProtocolHold gives.
//
// The notice says which side has to move, because the two cases recover
// differently. A board sending packets that state rules the league never agreed
// has THOSE files expire at Config.HeldMaxAge; what unblocks its traffic is that board
// taking the Coordinator's ruleset, which goes out on every planetary run. The
// reverse case — this board being the one behind after a ruleset change, so
// boards that adopted first look divergent — clears itself, because held packets
// are re-checked on every run.
//
// p is the held packet. When only its mods differ, the notice points at them
// instead of the ruleset (ModsDiffer).
// Returns whether this is the first hold from that board this run, which is
// what decides whether a bounce goes back to it (see World.BounceRuleset).
func (w *World) NoteRulesetHold(p Packet) bool {
	board := p.FromBoard
	// Keyed by REASON as well as board: heldNoted is shared with
	// NoteProtocolHold, and a bare board key would have whichever hold fired
	// first silence the other for the rest of the run.
	key := "ruleset:" + board
	if w.heldNoted == nil {
		w.heldNoted = map[string]bool{}
	}
	if w.heldNoted[key] {
		return false
	}
	w.heldNoted[key] = true
	if w.ModsDiffer(p) {
		w.noteSysop("Packets from %s are being held: it has the league's settings, but the mods it is playing are not the league's. The League Coordinator sends the league's mods to a board whose packets it holds. If that board refused them, its own planetary.log says why; mods with scripts need AcceptLeagueScripts Yes in its bbs.cfg. The packets already held expire on the ordinary held-packet timer.", board)
		return true
	}
	w.noteSysop("Packets from %s are being held: the rules it is playing by are not the league's. Its traffic flows again once it takes the Coordinator's ruleset, which goes out on every planetary run; the packets already held expire on the ordinary held-packet timer.", board)
	return true
}

// NoteProtocolHold records that a board's packets are being set aside because
// this build cannot read their format, once per board per run rather than once
// per packet — a mismatch affects every packet that board sends, and repeating
// it per file buries the one line that matters.
func (w *World) NoteProtocolHold(board string, protocol int) {
	// Stamped on every hold, before the notice is deduplicated: this is what
	// ProtocolHeldBoards measures a hold's currency by.
	if w.ProtocolHeldAt == nil {
		w.ProtocolHeldAt = map[string]string{}
	}
	w.ProtocolHeldAt[board] = Recorded(time.Now()) // the clock LastPacketFrom is on
	key := "protocol:" + board                     // see NoteRulesetHold: one keyspace, several reasons
	if w.heldNoted == nil {
		w.heldNoted = map[string]bool{}
	}
	if w.heldNoted[key] {
		return
	}
	w.heldNoted[key] = true
	// Which way the mismatch runs decides whether waiting fixes it, and the
	// sysop's next move differs completely: upgrading this board releases a
	// newer board's packets, while an older board's are held by a format this
	// build has already moved past and no upgrade of theirs brings back. Saying
	// "when both boards run the same release" for both was true only of the
	// first (#228 review).
	if protocol > Protocol {
		w.noteSysop("Packets from %s are being held: they speak protocol %d and this board speaks %d. Upgrading this board applies them.",
			board, protocol, Protocol)
		return
	}
	w.noteSysop("Packets from %s are being held: they speak protocol %d, which this board (protocol %d) has moved past. They will NOT be applied on their own, even once that board upgrades — ask them to resend anything that mattered.",
		board, protocol, Protocol)
}

// ProtocolHoldCurrent reports whether a board with packets in the held
// directory is still stalled: its latest packet was held rather than accepted.
// A held file outlives the fault that held it — one from a board that has since
// moved past our protocol, or come level with it, waits out Config.HeldMaxAge beside
// that board's newer traffic, which applies normally — so the file alone does
// not say the link is stalled. The same-second case counts as held, since a run
// that holds one packet and applies another cannot order them by the stamp.
//
// arrived is when the held file reached this board (its modification time). It
// stands in for the hold's stamp when there is none: a hold kept by a build that
// did not record one, or a stamp written before stamps carried a zone. Without
// it such a hold counted as current until the file expired, so a board that had
// upgraded and was sending normally still paused the lost-forces timer for the
// strikes sent to it, for up to Config.HeldMaxAge. A zero arrived, with no stamp either,
// still counts as held.
//
// The modification time is only an approximation of arrival: FTN delivery can
// keep the SENDER's time, so a file can read as older than it is and a hold be
// judged over too soon. Only holds left by builds before v0.2.0 lack a stamp,
// and the lost-forces backstop still bounds what that costs.
func (w *World) ProtocolHoldCurrent(board string, arrived time.Time) bool {
	heldAt, ok := ParseStamp(w.ProtocolHeldAt[board])
	if !ok {
		if arrived.IsZero() {
			return true
		}
		heldAt = arrived
	}
	applied, ok := ParseStamp(w.LastPacketFrom[board])
	return !ok || !heldAt.Before(applied)
}

// FitColumn cuts text to width runes so an over-long name cannot push a table's
// later columns off the row. A `%-*s` verb pads but never trims, so without this
// one long board name shifts every column after it and wraps the line.
//
// Presentational only — the stored name is untouched. Packets are routed by
// board NAME when they carry no node number, so a shortened name could match the
// wrong board; the only cap applied to the stored value is MaxNodeNameLen, which
// sits far above any real one.
func FitColumn(text string, width int) string { return FitColumnMark(text, width, "…") }

// FitColumnMark is FitColumn with the truncation marker named by the caller.
// The marker's own width is part of the arithmetic, which is what makes this
// worth a parameter: the CP437 and plain-ASCII writers rewrite "…" as three
// dots BELOW every layer that counts columns, so a caller on either of those
// has to fit the cell with the marker it will really get (#196).
func FitColumnMark(text string, width int, mark string) string {
	r := []rune(text)
	if len(r) <= width {
		return text
	}
	m := []rune(mark)
	if width <= len(m) {
		return string(r[:max(0, width)])
	}
	return string(r[:width-len(m)]) + mark
}
