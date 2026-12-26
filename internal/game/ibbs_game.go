package game

import "time"

// The league game number (#396). Every packet says which league game it was
// written in (Packet.Game), and each board knows the one it is playing
// (World.LeagueGame): the Game of the Coordinator's last reset order, which is
// that order's own packet number, so it rises with each reset. A board applies
// a packet only from its own game. One from an earlier game, in transit across
// the reset, is set aside; one from a later game, sent by a board that has
// reset when this one has not yet, is held until this one does. A board's own
// end-of-game reset (GameLength) does not change the number: only the
// Coordinator's order begins a league game. Packets from before such a reset
// are told by when they were sent (fromBeforeOwnGame).

// knowsLeagueGame reports whether this board has a league game to compare a
// packet with: it has taken a reset order, or applied a packet from the
// Coordinator. A board that has done neither has just joined, and takes the
// number from the first Coordinator packet it applies (adoptLeagueGame) rather
// than hold everything the league sends it, which is how #140 lost a new
// board's packets.
func (w *World) knowsLeagueGame() bool {
	return w.LeagueGame != 0 || w.HighSeq[w.CoordinatorBoardID()] > 0
}

// FromLaterGame reports whether p was written in a league game this board has
// not begun, so the store holds it until this board resets. The packet that
// carries the Coordinator's reset order is never held: applying it is what
// moves this board on. The Coordinator holds nothing, since only it begins a
// game.
func (w *World) FromLaterGame(p Packet) bool {
	if p.Game <= w.LeagueGame || w.IsLeagueCoordinator() || !w.knowsLeagueGame() {
		return false
	}
	return p.Reset == nil || !w.fromCoordinator(p) || !w.VerifyCoordinatorOrders(p)
}

// adoptLeagueGame gives a board that has just joined the number of the game
// the league is playing, from the first packet it applies that carries the
// Coordinator's verified orders: their signature covers Game, so no other
// board can set this board's number. knew is knowsLeagueGame as it stood
// before the packet was recorded, and orders whether the packet's
// Coordinator orders verified. A packet carrying a reset order is left to
// takeLeagueReset.
func (w *World) adoptLeagueGame(p Packet, knew, orders bool) {
	if !knew && orders && CarriesCoordinatorOrders(p) && p.Reset == nil && p.Game > w.LeagueGame {
		w.LeagueGame, w.LeagueModsSerial = p.Game, 0
	}
}

// nextOrderSeq is the packet number for a Coordinator's reset, freeze or mods
// order, which also numbers the order itself. Packet numbers are each board's
// own, so a board that has taken over as Coordinator may be far below the
// orders of the one before it, and every board would ignore its orders as old.
// Its count is raised past every order it knows of first.
func (w *World) nextOrderSeq() uint64 {
	last := max(w.LeagueGame, w.LeagueModsSerial, w.FreezeSerial)
	if q := w.PendingLeagueReset; q != nil {
		last = max(last, q.Game, q.ModsSerial)
	}
	w.OutSeq = max(w.OutSeq, last)
	return w.NextSeq()
}

// newerThan reports whether order r replaces one for the given game and mods.
func (r *LeagueReset) newerThan(game, serial uint64) bool {
	return r.Game > game || r.Game == game && r.ModsSerial > serial
}

// newerThanPending reports whether r replaces the order this board refused and
// keeps (PendingLeagueReset), if there is one. The kept order is tried again by
// RetryPendingLeagueReset, so a copy of it, or an older order, is not taken.
func (w *World) newerThanPending(r *LeagueReset) bool {
	p := w.PendingLeagueReset
	return p == nil || r.newerThan(p.Game, p.ModsSerial)
}

// takeLeagueReset reports whether a verified reset order is to be carried out
// here: only one for a game newer than this board's, and newer than one already
// refused for its mods. An order sent
// again (in a packet other than its first) to a board that has just joined
// gives it the number without resetting it, since the board is new and its
// barons have just begun. knew is knowsLeagueGame as it stood before the
// packet was recorded.
func (w *World) takeLeagueReset(p Packet, knew bool) bool {
	r := p.Reset
	if r.Game <= w.LeagueGame || !w.newerThanPending(r) {
		return false
	}
	if !knew && p.Seq != r.Game {
		w.LeagueGame, w.LeagueModsSerial = r.Game, 0
		return false
	}
	return true
}

// NewerFreeze reports whether a freeze or thaw order is newer than the last
// this board applied and than the league game it is playing. A reset erases
// FreezeSerial, and an order from before the reset is older than its game.
func (w *World) NewerFreeze(f *LeagueFreeze) bool {
	return f.Serial > max(w.FreezeSerial, w.LeagueGame)
}

// setAsideEarlierGame drops a packet written in a league game before this
// board's. The packet log says so (ApplyOutcome.EarlierGame); it is not a
// fault, since every reset leaves packets in transit. On the Coordinator it
// also sends the sender the order that began the current game, once per run,
// since a board still writing in an earlier game has missed it.
func (w *World) setAsideEarlierGame(p Packet) {
	w.resendLeagueOrder(p.FromBoard)
}

// beginOwnGame marks a game this board began by itself, so that what other
// boards sent it in the old one is not applied to the new.
func (w *World) beginOwnGame() {
	w.OwnGameBegan = Recorded(timeNow())
	w.forgetOldGamePackets()
}

// fromBeforeOwnGame reports whether p was sent before the game this board began
// by itself, by the sender's clock. The league game number cannot say, since
// such a reset does not change it. Stamps are whole seconds, so one from the
// same second counts as before.
func (w *World) fromBeforeOwnGame(p Packet) bool {
	began, ok := ParseStamp(w.OwnGameBegan)
	sent, known := ParseStamp(p.Sent)
	return ok && known && !sent.After(began)
}

// leaguePartsOf is p with only what outlives a board's own game: the
// Coordinator's orders, the answer to one, a freeze report and time checks. The
// league's game goes on, and a reset or freeze order is not sent again (#398). It names what it
// keeps, so a payload added to Packet later is discarded with the old game.
func leaguePartsOf(p Packet) Packet {
	return Packet{
		FromBoard: p.FromBoard, FromNode: p.FromNode, ToBoard: p.ToBoard, ToNode: p.ToNode,
		Date: p.Date, Sent: p.Sent, Seq: p.Seq, Game: p.Game, League: p.League,
		Version: p.Version, Ruleset: p.Ruleset, Settings: p.Settings,
		Signature: p.Signature, LeagueConfig: p.LeagueConfig, LeagueNodes: p.LeagueNodes,
		Bulletins: p.Bulletins, Reset: p.Reset, Freeze: p.Freeze,
		Protect: p.Protect, ProtectAnswer: p.ProtectAnswer,
		Quiet: p.Quiet, TimeChecks: p.TimeChecks,
	}
}

// OfferLeagueMods is the Coordinator sending the order that began the current
// game to a board whose packets it holds for their rules, when that game plays
// mods (#402). The order is the only thing that carries a league's mods, so a
// board that joined after the reset, or lost its data since, has no other way
// to get them; a member that receives it installs them (installLeagueMods).
// The order carries the league's mods as they are now (DeclareLeagueMods), and
// says so when the Coordinator has turned them all off. A league that has never
// had mods has nothing to send: its settings go out on every planetary run
// already (ExportLeagueConfig).
func (w *World) OfferLeagueMods(board string) {
	if r := w.LeagueResetOrder; r == nil || len(r.Mods) == 0 && r.ModsSerial == 0 {
		return
	}
	w.resendLeagueOrder(board)
}

// leagueModsWait is how long after the league's mods change a board may go on
// writing under the old ones before the Coordinator sends it the order again.
const leagueModsWait = 24 * time.Hour

// offerModsAgain is the Coordinator sending the league's mods to a board that
// still plays the ones a DeclareLeagueMods replaced. Its packets are applied
// for RulesetGraceDays, so nothing holds them and reaches OfferLeagueMods, and
// a board that never got the order would play the old mods for all that time.
// Packets written soon after the change were only in transit across it.
func (w *World) offerModsAgain(p Packet) {
	if !w.IsLeagueCoordinator() || !w.ModsDiffer(p) {
		return
	}
	changed, known := ParseStamp(w.PastRulesets[p.Ruleset])
	sent, ok := ParseStamp(p.Sent)
	if known && ok && sent.Sub(changed) > leagueModsWait {
		w.OfferLeagueMods(p.FromBoard)
	}
}

// CanOfferLeagueMods reports whether the order this Coordinator would send
// (OfferLeagueMods) carries the mods its own game plays.
func (w *World) CanOfferLeagueMods() bool {
	return w.LeagueResetOrder != nil && w.playsMods(w.LeagueResetOrder.Mods)
}

// resendLeagueOrder queues the order that began the current game for board,
// once per run, unless an order for the whole league is queued already. Only
// the Coordinator sends one.
func (w *World) resendLeagueOrder(board string) {
	if !w.IsLeagueCoordinator() || w.LeagueResetOrder == nil {
		return
	}
	for _, q := range w.Outbox {
		if q.Reset != nil && (q.ToBoard == board || q.ToBoard == "") {
			return
		}
	}
	r := *w.LeagueResetOrder
	w.Outbox = append(w.Outbox, Packet{FromBoard: w.Config.BoardID, ToBoard: board, Date: w.LastMaintDate, Reset: &r})
}

// takeLeagueMods reports whether r, an order for the game this board is already
// playing, brings mods to install: newer ones than it plays (-league-mods), or
// the same ones to a board that joined after the reset or lost its data since
// (#402). The Coordinator never takes any, since its mods are the league's.
func (w *World) takeLeagueMods(r *LeagueReset) bool {
	if r.Game != w.LeagueGame || w.IsLeagueCoordinator() || !w.newerThanPending(r) {
		return false
	}
	return r.ModsSerial > w.LeagueModsSerial || r.ModsSerial == w.LeagueModsSerial && !w.playsMods(r.Mods)
}

// playsMods reports whether mods are the ones this board's game plays, with the
// same files and options.
func (w *World) playsMods(mods []ModRef) bool {
	return modsFingerprint("", mods) == modsFingerprint("", w.Mods)
}

// installLeagueMods puts the league's mods into play on a board that is already
// playing the order's game, without resetting it: its realms keep what they
// have, a mod's founding values reach only realms founded from now on, and the
// market prices set when the game began stay as they are. The mods are checked
// as a reset checks them. A refusal changes nothing, says why, and keeps the
// order for RetryPendingLeagueReset.
func (w *World) installLeagueMods(r *LeagueReset) {
	rules, err := loadOrderMods(r, w.Config.AcceptLeagueScripts)
	if err != nil {
		w.keepPendingLeagueReset(r)
		w.noteSysop("The League Coordinator sent the league's mods, and this board cannot play them: %v. It keeps the mods it has, and tries these again on every planetary run. Other boards hold the packets of a board that does not play the league's mods.", err)
		return
	}
	w.clearPendingLeagueReset()
	w.playLeagueMods(rules, r)
}

// playLeagueMods puts the mods of order r, which play by rules, into the game
// in progress. The serial is recorded even when the mods are the ones already
// in play, so an older order still in transit cannot replace them.
func (w *World) playLeagueMods(rules *Rules, r *LeagueReset) {
	changed := !w.playsMods(r.Mods)
	w.Rules, w.Mods, w.LeagueModsSerial = rules, r.Mods, r.ModsSerial
	w.SyncPirateNames()
	switch {
	case !changed:
	case len(r.Mods) == 0:
		w.postNews("The League Coordinator turned off the league's mods.")
	default:
		w.postNews("The League Coordinator's mods now apply on this board.")
	}
}

// DeclareLeagueMods is the Coordinator changing the mods of the league's game
// in progress: mods, which play by rules, replace the ones it plays, and none
// turns them all off. This board plays them at once, and the signed order goes
// to every other (installLeagueMods). It becomes the order sent again to a
// board that has missed one, so a board that joins later gets these mods.
//
// Refused while the league is frozen: the week that packets written under the
// old mods are still applied (RulesetGraceDays) would run out while the boards
// that must install the new ones are down for an update.
func (w *World) DeclareLeagueMods(rules *Rules, mods []ModRef) error {
	if !w.IsLeagueCoordinator() {
		return ErrNotCoordinator
	}
	if len(w.CoordKey) == 0 {
		return ErrNoCoordKey
	}
	if w.Frozen {
		return ErrLeagueFrozen
	}
	// A Coordinator that took over from another board, or whose own board was
	// reset, holds no order to build on.
	r := LeagueReset{OnDate: w.StartedDate}
	if w.LeagueResetOrder != nil {
		r = *w.LeagueResetOrder
	}
	p := Packet{FromBoard: w.Config.BoardID, Date: w.LastMaintDate, Seq: w.nextOrderSeq(), Game: w.LeagueGame}
	r.Game, r.Mods, r.ModsSerial = w.LeagueGame, mods, p.Seq
	p.Reset = &r
	if err := w.SignAsCoordinator(&p); err != nil {
		return err
	}
	w.clearPendingLeagueReset()
	w.playLeagueMods(rules, &r)
	w.LeagueResetOrder = &r
	w.Outbox = append(w.Outbox, p)
	return nil
}
