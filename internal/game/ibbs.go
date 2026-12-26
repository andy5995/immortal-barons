package game

import (
	"errors"
	"fmt"
	"strings"
)

// ibbs.go — the inter-BBS packet itself: what a packet carries, and how one is
// addressed to a board's outbox. An arriving one is applied in ibbs_apply.go.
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
		// Never a batch of echoes QueueReply merged: it was filled up to the
		// packet limit, and growing it past that would have the whole batch
		// discarded before sending, along with what was added.
		if len(w.Outbox[i].TimeChecks) > 1 && echoOnly(w.Outbox[i]) {
			continue
		}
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
