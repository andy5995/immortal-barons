package leaguetest

import (
	"slices"
	"strings"
	"testing"

	"github.com/andy5995/immortal-barons/internal/game"
)

const (
	attacker = "alice"
	victim   = "Victim"
)

var sentForce = game.AttackForce{Troopers: 500_000, Tanks: 5000}

// strikeLeague builds an n-board league with alice (a rich, unprotected
// attacker) on Board A and a weak realm named Victim on Board B, then launches
// an individual strike from A against it. It returns the launch day.
func strikeLeague(t *testing.T, n int, opts ...Option) (*League, int) {
	t.Helper()
	l := New(t, n, opts...)
	a, b := l.Board(0), l.Board(1)
	a.AddHuman(attacker, "Alethia", func(e *game.Empire) {
		e.Troopers, e.Tanks = 1_000_000, 10_000
		e.Gold = 10_000_000
	})
	b.AddHuman("victim", victim, func(e *game.Empire) {
		e.Troopers, e.Turrets, e.Tanks, e.Jets = 1000, 1000, 1000, 1000
	})
	var day int
	a.With(func(w *game.World) {
		e := w.FindByOwner(attacker)
		if _, err := w.CreateIndividualAttack(e, b.Name, victim, game.NormalAttack, sentForce); err != nil {
			t.Fatalf("CreateIndividualAttack: %v", err)
		}
		day = w.GameDay
		if len(w.InFlight) != 1 {
			t.Fatalf("in flight = %d, want 1", len(w.InFlight))
		}
	})
	return l, day
}

// alice reads the attacker's state from Board A.
func alice(l *League) (inFlight int, e game.Empire, lastEvent string) {
	l.Board(0).Read(func(w *game.World) {
		inFlight = len(w.InFlight)
		em := w.FindByOwner(attacker)
		e = *em
		if n := len(em.Events); n > 0 {
			lastEvent = em.Events[n-1].Text
		}
	})
	return
}

func attackPacket(m Mail) bool { return len(m.Packet.Attacks) > 0 }
func resultPacket(m Mail) bool { return len(m.Packet.Results) > 0 }

// The whole round trip over real directories: the strike leaves A on the first
// day, B resolves it on the second and sends the result, and A applies it on
// the third, which clears the in-flight item and gives alice her report.
func TestStrikeRoundTripAcrossAMesh(t *testing.T) {
	l, _ := strikeLeague(t, 3)

	l.Day()
	if got := l.Find(Delivered, And(FromBoard("Board A"), ToBoard("Board B"), attackPacket)); len(got) != 1 {
		t.Fatalf("attack packets delivered to B after day 1: %d, want 1", len(got))
	}
	if got := l.Find(Delivered, attackPacket); len(got) != 1 {
		t.Errorf("the attack reached %d inbound directories, want only B's", len(got))
	}
	if n, _, _ := alice(l); n != 1 {
		t.Fatalf("after day 1 the strike should still be in flight, got %d", n)
	}

	l.Day()
	res := l.Find(Delivered, And(FromBoard("Board B"), ToBoard("Board A"), resultPacket))
	if len(res) != 1 {
		t.Fatalf("result packets B sent home after day 2: %d, want 1", len(res))
	}
	l.Board(1).Read(func(w *game.World) {
		v := w.FindByOwner("victim")
		if v.Troopers+v.Turrets+v.Tanks+v.Jets >= 4000 {
			t.Error("the defender took no casualties from a strike that landed")
		}
	})

	l.Day()
	n, e, last := alice(l)
	if n != 0 {
		t.Errorf("%d strikes still in flight after the result came home", n)
	}
	// Reached the right screen: this is the report, not the lost-forces notice.
	for _, want := range []string{"Normal Attack", victim, "Board B", "returned."} {
		if !strings.Contains(last, want) {
			t.Errorf("alice's report is missing %q:\n%s", want, last)
		}
	}
	if strings.Contains(last, "No word came back") {
		t.Errorf("the force came home by the lost-forces timer, not the result:\n%s", last)
	}
	if end := lastStrikeEnd(l); end.Timer || !slices.Contains(end.Owners, "alice") {
		t.Errorf("StrikeEnds says %+v, want alice's strike ended by its result", end)
	}
	if e.Troopers < 500_000+400_000 {
		t.Errorf("alice holds %d troopers; most of the 500000 she sent should be back", e.Troopers)
	}
}

// A lost attack packet is not noticed until the lost-forces timer runs out,
// and the timer waits while the packet is still being sent again (#393): the
// far board must never act on a strike whose force is already home. The mailer
// loses every copy, so the resends never get through, the sender gives up on
// the packet, and the timer then brings the force home.
func TestLostAttackPacketReturnsForcesByTheTimer(t *testing.T) {
	// The wait is set here, not taken from the default, so the days below
	// follow from this line.
	l, launched := strikeLeague(t, 3, Configure(func(c *game.Config) { c.LostForcesDays = 2 }))
	l.Lose(attackPacket)

	home, gaveUp := 0, false
	for day := 1; day <= 8 && home == 0; day++ {
		l.Day()
		for _, n := range l.Board(0).LastRun.Notices {
			gaveUp = gaveUp || strings.Contains(n, "even sent 2 more times")
		}
		n, e, _ := alice(l)
		var gameDay int
		l.Board(0).Read(func(w *game.World) { gameDay = w.GameDay })
		if gameDay != launched+day {
			t.Fatalf("day %d: board A is on game day %d, want %d", day, gameDay, launched+day)
		}
		if n == 0 {
			home = day
			continue
		}
		if e.Troopers != 500_000 {
			t.Fatalf("game day launch+%d: alice holds %d troopers with the strike still out, want 500000", day, e.Troopers)
		}
	}
	// Each resend here takes two game days to judge, one each way, so the
	// sender gives up on day 7 and the timer, long overdue, ends it that run.
	if home != 7 {
		t.Fatalf("the force came home on game day launch+%d, want 7: when the two resends were given up", home)
	}
	if !gaveUp {
		t.Error("board A's sysop was not told the attack packet never arrived")
	}
	_, e, last := alice(l)
	if !strings.Contains(last, "No word came back from Board B") {
		t.Errorf("alice's report should be the lost-forces notice:\n%s", last)
	}
	if end := lastStrikeEnd(l); !end.Timer || end.TargetBoard != "Board B" {
		t.Errorf("StrikeEnds says %+v, want the strike on Board B ended by the timer", end)
	}
	if e.Troopers != 1_000_000 || e.Tanks != 10_000 {
		t.Errorf("alice holds %d troopers and %d tanks, want all 1000000 and 10000 back", e.Troopers, e.Tanks)
	}
	// The mailer loses every copy, so the resends of #393 never get through
	// and the timer is still what ends the strike.
	drops := l.Find(Dropped, attackPacket)
	for _, e := range drops {
		if e.Mail.Packet.Seq != drops[0].Mail.Packet.Seq {
			t.Errorf("the mailer dropped attack packets #%d and #%d, want only copies of one", drops[0].Mail.Packet.Seq, e.Mail.Packet.Seq)
		}
	}
	if len(drops) == 0 {
		t.Error("the mailer dropped no attack packet")
	}
	if got := l.Find(Delivered, attackPacket); len(got) != 0 {
		t.Errorf("an attack packet got through: %d", len(got))
	}
	l.Board(1).Read(func(w *game.World) {
		v := w.FindByOwner("victim")
		if v.Troopers+v.Turrets+v.Tanks+v.Jets != 4000 {
			t.Error("the victim lost units to a strike that never arrived")
		}
	})
}

// The same round trip in a star league, where the strike goes A to node 1 to B
// and the result takes the same way back. Board A is the hub here, so the
// attacker lives on Board B and strikes Board C through it.
func TestStrikeRoundTripAcrossAStar(t *testing.T) {
	l := New(t, 3, Routed())
	hub, a, c := l.Board(0), l.Board(1), l.Board(2)
	a.AddHuman(attacker, "Alethia", func(e *game.Empire) {
		e.Troopers, e.Tanks = 1_000_000, 10_000
		e.Gold = 10_000_000
	})
	c.AddHuman("victim", victim, func(e *game.Empire) {
		e.Troopers, e.Turrets, e.Tanks, e.Jets = 1000, 1000, 1000, 1000
	})
	a.With(func(w *game.World) {
		if _, err := w.CreateIndividualAttack(w.FindByOwner(attacker), c.Name, victim, game.NormalAttack, sentForce); err != nil {
			t.Fatal(err)
		}
	})

	mine := func(l *League, board *Board) (int, string) {
		var n int
		var last string
		board.Read(func(w *game.World) {
			n = len(w.InFlight)
			if es := w.FindByOwner(attacker).Events; len(es) > 0 {
				last = es[len(es)-1].Text
			}
		})
		return n, last
	}

	// A board runs its planetary step every few minutes, not once a day, so a
	// relay costs a run and not a day. Only the first step advances the date:
	// with the default LostForcesDays of 2, a four-hop trip spread over four
	// game days would hit the lost-forces timer before the result got home.
	//
	// Run 1: A writes the packet addressed to C, and the mailer hands it to the
	// hub, not to C.
	l.Day()
	if got := l.Find(Delivered, And(FromBoard(a.Name), ToBoard(c.Name), attackPacket)); len(got) != 1 || got[0].To != hub.Name {
		t.Fatalf("run 1: the strike should be handed to the hub, got %+v", got)
	}
	// Run 2: the hub relays it.
	l.Run()
	if got := l.Find(Delivered, And(FromBoard(hub.Name), ToBoard(c.Name), attackPacket)); len(got) != 1 || got[0].To != c.Name || got[0].Mail.Packet.Hops != 1 {
		t.Fatalf("run 2: the hub should pass the strike on to C with one hop, got %+v", got)
	}
	if len(hub.LastRun.Notices) != 0 || hub.LastRun.Forwarded < 1 {
		t.Errorf("run 2: the hub forwarded %d packets (notices %q), want the strike among them", hub.LastRun.Forwarded, hub.LastRun.Notices)
	}
	// Run 3: C resolves it and sends the result back through the hub.
	l.Run()
	if got := l.Find(Delivered, And(FromBoard(c.Name), ToBoard(a.Name), resultPacket)); len(got) != 1 || got[0].To != hub.Name {
		t.Fatalf("run 3: C's result should go to the hub, got %+v", got)
	}
	if n, _ := mine(l, a); n != 1 {
		t.Fatalf("run 3: the strike should still be in flight, got %d", n)
	}
	// Run 4: the hub relays the result. Run 5: A applies it.
	l.Run()
	if n, _ := mine(l, a); n != 1 {
		t.Fatalf("run 4: the result has not reached A yet, but %d strikes are in flight", n)
	}
	l.Run()
	n, last := mine(l, a)
	if n != 0 {
		t.Errorf("%d strikes still in flight after the result came home", n)
	}
	if !strings.Contains(last, "Normal Attack") || !strings.Contains(last, "returned.") || strings.Contains(last, "No word came back") {
		t.Errorf("alice should have the strike's own report, got:\n%s", last)
	}
}

// lastStrikeEnd is board A's most recent StrikeEnd, or the zero value.
func lastStrikeEnd(l *League) (end game.StrikeEnd) {
	l.Board(0).Read(func(w *game.World) {
		if n := len(w.StrikeEnds); n > 0 {
			end = w.StrikeEnds[n-1]
		}
	})
	return end
}
