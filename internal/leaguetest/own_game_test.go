package leaguetest

import (
	"testing"
	"time"

	"github.com/andy5995/immortal-barons/internal/game"
)

// ownGameEnds starts a new game on board i, d after the test began, as the end
// of its GameLength does, and founds a realm for the same caller in it.
func ownGameEnds(l *League, i int, d time.Duration, owner, realm string) {
	l.t.Helper()
	game.SetClockOffset(d)
	l.Board(i).With(func(w *game.World) {
		w.Reset()
		w.StartedDate, w.LastMaintDate = l.Date(), l.Date()
	})
	l.Board(i).AddHuman(owner, realm, func(e *game.Empire) {
		e.Troopers, e.Tanks, e.Gold = 1000, 1000, 10_000_000
	})
}

// newStrike sends 100 troopers from the new realm on board A.
func newStrike(l *League) {
	l.t.Helper()
	l.Board(0).With(func(w *game.World) {
		if _, err := w.CreateIndividualAttack(w.FindByOwner(attacker), l.Board(1).Name, victim, game.NormalAttack, game.AttackForce{Troopers: 100}); err != nil {
			l.t.Fatal(err)
		}
	})
}

func wantStrikeStillOut(t *testing.T, l *League) {
	t.Helper()
	if n, e, event := alice(l); n != 1 || e.Troopers != 900 || e.PendingRegions != 0 {
		t.Errorf("in flight %d, %d troopers, %d regions won, last event %q; want the new strike still out", n, e.Troopers, e.PendingRegions, event)
	}
}

// The result of an old game's strike waits in inbound when the game ends.
func TestAnOldGamesResultDoesNotSettleANewStrike(t *testing.T) {
	t.Cleanup(func() { game.SetClockOffset(0) })
	l, _ := strikeLeague(t, 2)
	l.at(0)
	l.at(time.Minute)
	if len(l.Find(Delivered, resultPacket)) != 1 {
		t.Fatal("no result reached board A")
	}
	ownGameEnds(l, 0, 2*time.Minute, attacker, "Newcomer")
	newStrike(l)
	l.at(3 * time.Minute)
	wantStrikeStillOut(t, l)
}

// The strike is still in the mail when the game ends, so its result is sent
// after the new game began.
func TestAResultSentAfterTheGameEndedDoesNotSettleANewStrike(t *testing.T) {
	t.Cleanup(func() { game.SetClockOffset(0) })
	l, _ := strikeLeague(t, 2)
	l.at(0)
	ownGameEnds(l, 0, time.Minute, attacker, "Newcomer")
	l.at(2 * time.Minute)
	if len(l.Find(Delivered, resultPacket)) != 1 {
		t.Fatal("no result reached board A")
	}
	newStrike(l)
	l.at(3 * time.Minute)
	wantStrikeStillOut(t, l)
}

// A strike sent before the target's game ended does not reach a new realm, even
// one with the old name, and the attacker gets the whole force back.
func TestAnOldGamesStrikeIsDiscarded(t *testing.T) {
	t.Cleanup(func() { game.SetClockOffset(0) })
	l, _ := strikeLeague(t, 2)
	l.at(0)
	ownGameEnds(l, 1, time.Minute, "victim", victim)
	l.at(2 * time.Minute)
	l.Board(1).Read(func(w *game.World) {
		if e := w.FindByOwner("victim"); e.Troopers != 1000 || len(e.Events) != 0 {
			t.Errorf("the new realm has %d troopers and events %v, want it untouched", e.Troopers, e.Events)
		}
	})
	if n := len(l.Find(Delivered, resultPacket)); n != 0 {
		t.Errorf("board B answered the old strike %d times", n)
	}
	for d := 1; d <= 20; d++ {
		game.SetClockOffset(time.Duration(d) * 24 * time.Hour)
		l.Day()
		if n, e, _ := alice(l); n == 0 {
			if e.Troopers < 1_000_000 {
				t.Errorf("the force came home as %d troopers in all, want 1000000", e.Troopers)
			}
			return
		}
	}
	t.Error("the force never came home")
}

// The league's game goes on when a board's own ends, and the Coordinator does
// not send a freeze again.
func TestACoordinatorOrderOutlivesABoardsOwnGame(t *testing.T) {
	t.Cleanup(func() { game.SetClockOffset(0) })
	l := mailLeague(t, 2)
	l.Board(0).With(func(w *game.World) {
		if err := w.DeclareLeagueFreeze(true, "wait"); err != nil {
			t.Fatal(err)
		}
	})
	l.at(0)
	ownGameEnds(l, 1, time.Minute, "baronb", "RealmB")
	l.at(2 * time.Minute)
	l.Board(1).Read(func(w *game.World) {
		if !w.Frozen {
			t.Error("the freeze sent before the board's game ended was lost")
		}
	})
}

// An order to protect a realm of the old game is still answered, so the
// Coordinator hears that the realm is gone.
func TestAProtectionOrderIsAnsweredAfterABoardsOwnGame(t *testing.T) {
	t.Cleanup(func() { game.SetClockOffset(0) })
	l := mailLeague(t, 2)
	l.Board(0).With(func(w *game.World) {
		if _, err := w.DeclareProtection(2, "RealmB", 3); err != nil {
			t.Fatal(err)
		}
	})
	l.at(0)
	ownGameEnds(l, 1, time.Minute, "baronb", "Newcomer")
	l.at(2 * time.Minute)
	l.at(3 * time.Minute)
	answers := l.Find(Delivered, func(m Mail) bool { return m.Packet.ProtectAnswer != nil })
	if len(answers) != 1 || answers[0].Mail.Packet.ProtectAnswer.Result != game.ProtectNoRealm {
		t.Errorf("answers = %+v, want one saying there is no such realm", answers)
	}
}
