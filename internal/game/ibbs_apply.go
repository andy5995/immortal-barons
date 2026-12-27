package game

import (
	"fmt"
	"time"
)

// ibbs_apply.go — taking one packet that has arrived: whether it is accepted, the
// League Coordinator's orders in it, and what the game on the other board sent.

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
	// BeforeOwnGame means the packet was sent before the game this board began by
	// itself, and only its league parts were applied (leaguePartsOf).
	BeforeOwnGame bool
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
	if w.fromBeforeOwnGame(in.Packet) {
		outcome.BeforeOwnGame = true
		in.Packet = leaguePartsOf(in.Packet)
	}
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
		if orders && freeze != nil && w.NewerFreeze(freeze) {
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
	if p.Freeze != nil && p.orders && w.NewerFreeze(p.Freeze) {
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
