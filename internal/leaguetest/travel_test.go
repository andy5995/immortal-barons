package leaguetest

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/store"
)

// at makes one planetary run on every board with the clock moved on to d after
// the test began.
func (l *League) at(d time.Duration) {
	l.t.Helper()
	game.SetClockOffset(d)
	l.Run()
}

func minTravel(minutes int) Option {
	return Configure(func(c *game.Config) { c.MinTravelMinutes = minutes })
}

func victimHit(l *League, board int) (hit bool) {
	l.Board(board).Read(func(w *game.World) {
		hit = w.FindByOwner("victim").Troopers < 1000
	})
	return
}

// With a minimum travel time of two hours, boards that exchange packets every few
// minutes still take an hour for the strike and another for its result, so the
// force is away for the two (#110). Nothing is taken for lost while it waits.
func TestAStrikeAndItsResultEachTakeHalfTheMinimumTime(t *testing.T) {
	t.Cleanup(func() { game.SetClockOffset(0) })
	l, _ := strikeLeague(t, 3, minTravel(120))
	var landed, home time.Duration
	for d := time.Duration(0); d <= 4*time.Hour && home == 0; d += 10 * time.Minute {
		l.at(d)
		if landed == 0 && victimHit(l, 1) {
			landed = d
		}
		if n, _, _ := alice(l); n == 0 {
			home = d
		}
		for _, b := range l.Boards() {
			if len(b.LastRun.Notices) > 0 {
				t.Errorf("after %s %s told its sysop %q", d, b.Name, b.LastRun.Notices)
			}
		}
	}
	// The strike is written at 0. B's run at an hour applies it and writes the
	// result, which A's run an hour later applies.
	if landed < time.Hour || landed > 70*time.Minute {
		t.Errorf("the strike landed after %s, want an hour", landed)
	}
	if home < landed+time.Hour || home > landed+70*time.Minute {
		t.Errorf("the force came home after %s, want an hour after it landed at %s", home, landed)
	}
	if end := lastStrikeEnd(l); end.Timer {
		t.Errorf("StrikeEnds says %+v, want the strike ended by its result", end)
	}
	if got := l.Find(Delivered, resultPacket); len(got) != 1 {
		t.Errorf("the result was sent %d times, want once", len(got))
	}
}

// Time in the mail counts, so a packet that has already spent its half of the
// minimum there does not wait: the strike lands on the first run that sees it.
func TestTheMinimumTimeCountsTimeInTheMail(t *testing.T) {
	t.Cleanup(func() { game.SetClockOffset(0) })
	l, _ := strikeLeague(t, 2, minTravel(120))
	l.Delay(1, attackPacket)
	l.at(0)
	l.at(2 * time.Hour) // the mailer delivers the strike after this run
	if victimHit(l, 1) {
		t.Fatal("the strike landed before it was delivered")
	}
	l.at(2*time.Hour + time.Minute)
	if !victimHit(l, 1) {
		t.Error("a strike two hours in the mail waited again on arrival")
	}
}

// A hub passes on a packet for another board at once, and the wait covers
// the whole trip: two hops cost no more than one.
func TestARelayedStrikeTakesTheMinimumTimeOnce(t *testing.T) {
	t.Cleanup(func() { game.SetClockOffset(0) })
	l := New(t, 3, Routed(), minTravel(120))
	b, c := l.Board(1), l.Board(2)
	b.AddHuman(attacker, "Alethia", func(e *game.Empire) {
		e.Troopers, e.Tanks, e.Gold = 1_000_000, 10_000, 10_000_000
	})
	c.AddHuman("victim", victim, func(e *game.Empire) { e.Troopers = 1000 })
	b.With(func(w *game.World) {
		if _, err := w.CreateIndividualAttack(w.FindByOwner(attacker), c.Name, victim, game.NormalAttack, sentForce); err != nil {
			t.Fatalf("CreateIndividualAttack: %v", err)
		}
	})
	l.at(0)
	l.at(5 * time.Minute)
	if got := l.Find(Delivered, And(FromBoard("Board A"), ToBoard("Board C"), attackPacket)); len(got) != 1 {
		t.Fatalf("the hub passed on %d strike packets five minutes later, want 1", len(got))
	}
	l.at(50 * time.Minute)
	if victimHit(l, 2) {
		t.Error("the relayed strike landed before the hour was up")
	}
	l.at(61 * time.Minute)
	if !victimHit(l, 2) {
		t.Error("the relayed strike had not landed after an hour")
	}
}

// A result waiting out the minimum time has arrived, so the lost-forces timer
// must not bring the force home before it is applied.
func TestAWaitingResultStopsTheLostForcesTimer(t *testing.T) {
	t.Cleanup(func() { game.SetClockOffset(0) })
	l, _ := strikeLeague(t, 2, minTravel(120),
		Configure(func(c *game.Config) { c.LostForcesDays = game.MinLostForcesDays }))
	l.at(0)
	l.at(61 * time.Minute) // B answers
	l.Days(game.MinLostForcesDays + 2)
	if n, _, _ := alice(l); n != 1 {
		t.Fatalf("%d strikes in flight while the result waits, want 1 (%+v)", n, lastStrikeEnd(l))
	}
	l.at(123 * time.Minute)
	if n, _, _ := alice(l); n != 0 || lastStrikeEnd(l).Timer {
		t.Errorf("%d in flight, ended %+v; want the strike ended by its result", n, lastStrikeEnd(l))
	}
}

// A freeze and a thaw do not wait, or boards would stop and start hours apart.
// While a board is frozen nothing else waits there, so what is in flight arrives.
func TestAFreezeAndItsThawDoNotWait(t *testing.T) {
	t.Cleanup(func() { game.SetClockOffset(0) })
	l := mailLeague(t, 3, minTravel(720))
	declare := func(frozen bool) {
		l.Board(0).With(func(w *game.World) {
			if err := w.DeclareLeagueFreeze(frozen, ""); err != nil {
				t.Fatal(err)
			}
		})
	}
	frozen := func() (f bool) {
		l.Board(1).Read(func(w *game.World) { f = w.Frozen })
		return
	}
	send(l, 0, "Board B", "from the Coordinator")
	send(l, 2, "Board B", "from Board C")
	l.at(0)
	l.at(5 * time.Minute)
	if got := mailOf(l, 1); frozen() || len(got) != 0 {
		t.Fatalf("before the freeze: frozen %v, mail %q; want the mail waiting", frozen(), got)
	}
	declare(true)
	l.at(10 * time.Minute)
	l.at(15 * time.Minute)
	if got := mailOf(l, 1); !frozen() || len(got) != 2 {
		t.Errorf("after the freeze order: frozen %v, mail %q; want both messages", frozen(), got)
	}
	declare(false)
	l.at(20 * time.Minute)
	l.at(25 * time.Minute)
	if frozen() {
		t.Error("the thaw waited")
	}
}

// A frozen board can read a thaw and a newer freeze in one run. The thaw ends the
// first freeze before the second is reached, which must not wait then either.
func TestAFreezeRightAfterAThawDoesNotWait(t *testing.T) {
	t.Cleanup(func() { game.SetClockOffset(0) })
	l := mailLeague(t, 3, minTravel(720))
	declare := func(frozen bool, message string) {
		l.Board(0).With(func(w *game.World) {
			if err := w.DeclareLeagueFreeze(frozen, message); err != nil {
				t.Fatal(err)
			}
		})
	}
	state := func() (frozen bool, message string) {
		l.Board(1).Read(func(w *game.World) { frozen, message = w.Frozen, w.FreezeMessage })
		return
	}
	declare(true, "first")
	l.at(0)
	l.at(5 * time.Minute)
	if frozen, message := state(); !frozen || message != "first" {
		t.Fatalf("frozen %v with %q, want the first freeze", frozen, message)
	}
	declare(false, "")
	declare(true, "second")
	l.at(10 * time.Minute)
	l.at(15 * time.Minute)
	if frozen, message := state(); !frozen || message != "second" {
		t.Errorf("frozen %v with %q, want the second freeze", frozen, message)
	}
}

// A Coordinator's reset or freeze is numbered when it is declared, not when it
// goes out. Without a send time its hours in the mail would not count.
func TestTheCoordinatorsOrdersCarryTheirSendTime(t *testing.T) {
	l := mailLeague(t, 2)
	l.Board(0).With(func(w *game.World) {
		if err := w.DeclareLeagueReset("", "", nil, nil); err != nil {
			t.Fatal(err)
		}
		if err := w.DeclareLeagueFreeze(true, ""); err != nil {
			t.Fatal(err)
		}
	})
	l.Run()
	orders := l.Find(Delivered, func(m Mail) bool { return m.Packet.Reset != nil || m.Packet.Freeze != nil })
	if len(orders) != 2 {
		t.Fatalf("%d orders sent, want the reset and the freeze", len(orders))
	}
	for _, e := range orders {
		if _, ok := game.ParseStamp(e.Mail.Packet.Sent); !ok {
			t.Errorf("packet %d has send time %q", e.Mail.Packet.Seq, e.Mail.Packet.Sent)
		}
	}
}

// A packet refused under the old roster is judged again once the roster in the
// same batch is applied, and must not skip the minimum time that way.
func TestANewKeyInTheBatchDoesNotSkipTheMinimumTime(t *testing.T) {
	t.Cleanup(func() { game.SetClockOffset(0) })
	l := mailLeague(t, 3, minTravel(120))
	b := l.Board(1)
	// The roster is read from ibnodes.dat, so the old key goes there.
	b.Read(func(w *game.World) {
		nodes := slices.Clone(w.LeagueNodes)
		nodes[2].PublicKey = nodes[0].PublicKey
		if err := store.WriteNodeList(filepath.Join(b.Cfg.DataDir, store.NodeListFile), nodes); err != nil {
			t.Fatal(err)
		}
	})
	l.at(0)
	b.Read(func(w *game.World) {
		if w.LeagueNodes[2].PublicKey != w.LeagueNodes[0].PublicKey {
			t.Fatal("the old key is not in use")
		}
	})
	send(l, 2, "Board B", "signed with the new key")
	l.at(59 * time.Minute)
	l.at(61 * time.Minute)
	b.Read(func(w *game.World) {
		if w.LeagueNodes[2].PublicKey == w.LeagueNodes[0].PublicKey {
			t.Fatal("the new roster was not applied")
		}
	})
	if got := mailOf(l, 1); len(got) != 0 {
		t.Errorf("mail %q arrived after two minutes", got)
	}
	l.at(2 * time.Hour)
	if got := mailOf(l, 1); len(got) != 1 {
		t.Errorf("mail %q after an hour, want the message", got)
	}
}
