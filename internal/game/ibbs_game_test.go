package game

import (
	"slices"
	"testing"
)

// hasBoard reports whether w holds scores imported from board.
func hasBoard(w *World, board string) bool {
	return slices.ContainsFunc(w.RemoteBoards, func(b RemoteBoard) bool { return b.BoardID == board })
}

// hello has m apply a packet from the Coordinator lc, so m has heard from it.
func hello(lc, m *World) {
	lc.Outbox = []Packet{{FromBoard: lc.Config.BoardID, ToBoard: m.Config.BoardID}}
	lc.StampOutbox()
	m.receive(lc.Outbox[0])
	lc.Outbox = nil
}

// scoresFrom is a packet of one realm's scores from board, numbered seq and
// written in league game game.
func scoresFrom(board string, seq, game uint64) Packet {
	return Packet{FromBoard: board, Seq: seq, Game: game, Scores: []RemoteScore{{Empire: "Far", NetWorth: 9}}}
}

// After a reset, a packet written in the game before it is set aside, however
// it is numbered, and one from the new game is applied (#396).
func TestAPacketFromBeforeTheResetIsSetAside(t *testing.T) {
	lc, m := freezePair(t)
	hello(lc, m) // known to the Coordinator
	m.receive(leagueResetOrder(t, lc, "BravoBBS", nil, nil))
	game := m.LeagueGame
	if game == 0 || game != lc.LeagueGame {
		t.Fatalf("member game %d, Coordinator %d; want both the order's", game, lc.LeagueGame)
	}
	_, outcome := m.ApplyPacketOutcome(scoresFrom("CharlieBBS", 50, 0))
	if hasBoard(m, "CharlieBBS") || !outcome.EarlierGame {
		t.Errorf("scores written before the reset: imported %v, outcome %+v; want set aside and reported", hasBoard(m, "CharlieBBS"), outcome)
	}
	m.receive(scoresFrom("CharlieBBS", 51, game))
	if !hasBoard(m, "CharlieBBS") {
		t.Error("scores from the new game were not applied")
	}
}

// A board that has not had the reset holds what the boards that have send it,
// but not the order itself; a board that has just joined holds nothing.
func TestAPacketFromALaterGameIsHeld(t *testing.T) {
	lc, m := freezePair(t)
	later := scoresFrom("CharlieBBS", 9, 5)
	if m.FromLaterGame(later) {
		t.Error("a board that has just joined held a packet")
	}
	hello(lc, m)
	if !m.FromLaterGame(later) {
		t.Error("a packet from a game this board has not begun was not held")
	}
	order := leagueResetOrder(t, lc, "BravoBBS", nil, nil)
	if m.FromLaterGame(order) {
		t.Error("the reset order itself was held")
	}
	if lc.FromLaterGame(later) {
		t.Error("the Coordinator held a packet")
	}
}

// The Coordinator sends the order again to a board still writing in the game
// before it, and that board resets on it.
func TestTheCoordinatorResendsTheResetToABoardBehind(t *testing.T) {
	lc, m := freezePair(t)
	hello(lc, m)
	leagueResetOrder(t, lc, "BravoBBS", nil, nil) // never delivered
	lc.Outbox = nil
	m.AddHuman("bob", "Bobland")
	lc.receive(scoresFrom("BravoBBS", 1, 0))
	lc.receive(scoresFrom("BravoBBS", 2, 0)) // a second: one copy queued
	var again []Packet
	for _, p := range lc.Outbox {
		if p.Reset != nil && p.ToBoard == "BravoBBS" {
			again = append(again, p)
		}
	}
	if len(again) != 1 {
		t.Fatalf("%d reset orders queued for the board behind; want 1", len(again))
	}
	lc.StampOutbox()
	m.receive(lc.Outbox[slices.IndexFunc(lc.Outbox, func(p Packet) bool { return p.Reset != nil })])
	if len(m.Empires) != 0 || m.LeagueGame != lc.LeagueGame {
		t.Errorf("after the order sent again: %d realms, game %d; want reset into game %d", len(m.Empires), m.LeagueGame, lc.LeagueGame)
	}
}

// A board that joins after the reset takes the game's number from the
// Coordinator without being reset, even by the order sent to it again.
func TestANewBoardTakesTheGameWithoutAReset(t *testing.T) {
	lc, m := freezePair(t)
	leagueResetOrder(t, lc, "BravoBBS", nil, nil)
	lc.Outbox = nil
	lc.receive(scoresFrom("BravoBBS", 1, 0)) // the new board's first packet
	lc.StampOutbox()
	m.AddHuman("bob", "Bobland")
	m.receive(lc.Outbox[slices.IndexFunc(lc.Outbox, func(p Packet) bool { return p.Reset != nil })])
	if len(m.Empires) != 1 || m.LeagueGame != lc.LeagueGame {
		t.Errorf("a new board given the order again: %d realms, game %d; want 1 realm, game %d", len(m.Empires), m.LeagueGame, lc.LeagueGame)
	}
}

// A reset or freeze that arrives behind a later Coordinator packet is still
// carried out when it is newer than what this board last took (#398).
func TestALateResetOrFreezeIsCarriedOut(t *testing.T) {
	lc, m := freezePair(t)
	hello(lc, m)
	reset := leagueResetOrder(t, lc, "BravoBBS", nil, nil)
	freeze := declare(t, lc, true, "hold", "BravoBBS")
	m.AddHuman("bob", "Bobland")
	later := freeze
	later.Freeze, later.Signature, later.Seq = nil, nil, freeze.Seq+1
	m.receive(later)
	m.receive(reset)
	if len(m.Empires) != 0 || m.LeagueGame != reset.Reset.Game {
		t.Errorf("a late reset: %d realms, game %d; want reset into game %d", len(m.Empires), m.LeagueGame, reset.Reset.Game)
	}
	m.receive(freeze)
	if !m.Frozen {
		t.Errorf("a late freeze newer than the last one applied was set aside: serial %d, game %d, notices %q", freeze.Freeze.Serial, m.LeagueGame, m.SysopNotices)
	}
}

// A board that has just joined takes the game number only from a packet whose
// Coordinator signature verifies, and that signature covers Game, so a number
// changed on the way is not taken.
func TestANewBoardTakesTheGameOnlyFromSignedOrders(t *testing.T) {
	lc, m := freezePair(t)
	leagueResetOrder(t, lc, "BravoBBS", nil, nil)
	roster := func() Packet {
		lc.Outbox = nil
		lc.ExportNodeList()
		lc.StampOutbox()
		return lc.Outbox[0]
	}
	tampered := roster()
	tampered.Game = 1 << 40
	m.receive(tampered)
	if m.LeagueGame != 0 {
		t.Fatalf("a roster whose game number was changed set the game to %d", m.LeagueGame)
	}
	m.HighSeq = nil // the tampered packet is not what this test is about
	m.receive(roster())
	if m.LeagueGame != lc.LeagueGame {
		t.Errorf("after the signed roster: game %d, want %d", m.LeagueGame, lc.LeagueGame)
	}
}
