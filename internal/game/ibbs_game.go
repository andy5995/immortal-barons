package game

// The league game number (#396). Every packet says which league game it was
// written in (Packet.Game), and each board knows the one it is playing
// (World.LeagueGame): the Game of the Coordinator's last reset order, which is
// that order's own packet number, so it rises with each reset. A board applies
// a packet only from its own game. One from an earlier game, in transit across
// the reset, is set aside; one from a later game, sent by a board that has
// reset when this one has not yet, is held until this one does. A board's own
// end-of-game reset (GameLength) does not change the number: only the
// Coordinator's order begins a league game.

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
		w.LeagueGame = p.Game
	}
}

// takeLeagueReset reports whether a verified reset order is to be carried out
// here: only one for a game newer than this board's, and not one already
// refused for its mods (that waits for RetryPendingLeagueReset). An order sent
// again (in a packet other than its first) to a board that has just joined
// gives it the number without resetting it, since the board is new and its
// barons have just begun. knew is knowsLeagueGame as it stood before the
// packet was recorded.
func (w *World) takeLeagueReset(p Packet, knew bool) bool {
	r := p.Reset
	if r.Game <= w.LeagueGame || (w.PendingLeagueReset != nil && w.PendingLeagueReset.Game == r.Game) {
		return false
	}
	if !knew && p.Seq != r.Game {
		w.LeagueGame = r.Game
		return false
	}
	return true
}

// newerFreeze reports whether a freeze or thaw order is newer than the last
// this board applied and than the league game it is playing. A reset erases
// FreezeSerial, and an order from before the reset is older than its game.
func (w *World) newerFreeze(f *LeagueFreeze) bool {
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

// OfferLeagueMods is the Coordinator sending the order that began the current
// game to a board whose packets it holds for their rules, when that game plays
// mods (#402). The order is the only thing that carries a league's mods, so a
// board that joined after the reset, or lost its data since, has no other way
// to get them; a member that receives it installs them (installLeagueMods).
// A league without mods has nothing to send: its settings go out on every
// planetary run already (ExportLeagueConfig).
func (w *World) OfferLeagueMods(board string) {
	if w.LeagueResetOrder == nil || len(w.LeagueResetOrder.Mods) == 0 {
		return
	}
	w.resendLeagueOrder(board)
}

// CanOfferLeagueMods reports whether the order this Coordinator would send
// (OfferLeagueMods) carries the mods its own game plays.
func (w *World) CanOfferLeagueMods() bool {
	return w.LeagueResetOrder != nil &&
		modsFingerprint(w.Config.RulesetFingerprint(), w.LeagueResetOrder.Mods) == w.RulesetFingerprint()
}

// resendLeagueOrder queues the order that began the current game for board,
// once per run. Only the Coordinator sends one.
func (w *World) resendLeagueOrder(board string) {
	if !w.IsLeagueCoordinator() || w.LeagueResetOrder == nil {
		return
	}
	for _, q := range w.Outbox {
		if q.Reset != nil && q.ToBoard == board {
			return
		}
	}
	r := *w.LeagueResetOrder
	w.Outbox = append(w.Outbox, Packet{FromBoard: w.Config.BoardID, ToBoard: board, Date: w.LastMaintDate, Reset: &r})
}

// lacksLeagueMods reports whether r is the order for the game this board is
// already playing and carries mods this board is not playing: it joined after
// the reset, or lost its data since (#402). The Coordinator never asks, since
// its mods are the league's.
func (w *World) lacksLeagueMods(r *LeagueReset) bool {
	return r.Game == w.LeagueGame && len(r.Mods) > 0 && !w.IsLeagueCoordinator() &&
		modsFingerprint(w.Config.RulesetFingerprint(), r.Mods) != w.RulesetFingerprint()
}

// installLeagueMods puts the league's mods into play on a board that is already
// playing the order's game, without resetting it: its realms keep what they
// have, a mod's founding values reach only realms founded from now on, and the
// market prices set when the game began stay as they are. The
// mods are checked as a reset checks them. A refusal changes nothing and says
// why; the Coordinator sends the order again on its next run while it holds
// this board's packets, so the install is tried again then.
func (w *World) installLeagueMods(r *LeagueReset) {
	rules, err := loadOrderMods(r, w.Config.AcceptLeagueScripts)
	if err != nil {
		w.noteSysop("The League Coordinator sent the league's mods, and this board cannot play them: %v. Other boards hold this board's packets until it can.", err)
		return
	}
	w.Rules, w.Mods = rules, r.Mods
	w.SyncPirateNames()
	w.postNews("The League Coordinator's mods now apply on this board.")
}
