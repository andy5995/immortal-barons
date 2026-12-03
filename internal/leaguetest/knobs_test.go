package leaguetest

import (
	"os"
	"strings"
	"testing"

	"github.com/andy5995/immortal-barons/internal/game"
)

// mailLeague is an n-board league with one realm on every board, for the
// knob tests below, which move a plain message so they depend on nothing but
// the mailer.
func mailLeague(t *testing.T, n int, opts ...Option) *League {
	t.Helper()
	l := New(t, n, opts...)
	for i, b := range l.Boards() {
		b.AddHuman("baron"+string(rune('a'+i)), "Realm"+string(rune('A'+i)), nil)
	}
	return l
}

func send(l *League, from int, to, text string) {
	l.t.Helper()
	l.Board(from).With(func(w *game.World) {
		w.SendIPMessage(w.FindByOwner("baron"+string(rune('a'+from))), []string{to}, false, text)
	})
}

// mailOf lists the texts in the first realm's mailbox on board i.
func mailOf(l *League, i int) []string {
	var out []string
	l.Board(i).Read(func(w *game.World) {
		for _, m := range w.FindByOwner("baron" + string(rune('a'+i))).Mail {
			out = append(out, m.Body)
		}
	})
	return out
}

func hasText(m Mail, s string) bool {
	for _, im := range m.Packet.IPMessages {
		if strings.Contains(im.Body, s) {
			return true
		}
	}
	return false
}

func TestMailerDeliversAMessage(t *testing.T) {
	l := mailLeague(t, 3)
	send(l, 0, "Board B", "plain")
	l.Run()
	if got := mailOf(l, 1); len(got) != 0 {
		t.Fatalf("B has mail %q before it has run again", got)
	}
	l.Run()
	if got := mailOf(l, 1); len(got) != 1 || !strings.Contains(got[0], "plain") {
		t.Fatalf("B's mail = %q, want the message", got)
	}
	if got := mailOf(l, 2); len(got) != 0 {
		t.Errorf("C received mail addressed to B: %q", got)
	}
}

func TestDelayHoldsAPacketForKRuns(t *testing.T) {
	l := mailLeague(t, 3)
	// Once: B's receipts show the packet missing while it is held, and the copy
	// A sends again must not be held as well.
	l.Delay(2, Once(func(m Mail) bool { return hasText(m, "late") }))
	send(l, 0, "Board B", "late")
	l.Run()
	l.Run()
	l.Run()
	if got := mailOf(l, 1); len(got) != 0 {
		t.Fatalf("a packet delayed 2 runs arrived early: %q", got)
	}
	if got := l.Find(Held, func(m Mail) bool { return hasText(m, "late") }); len(got) != 1 {
		t.Fatalf("held events = %d, want 1", len(got))
	}
	l.Run() // delivered at the end of run 3, read on run 4
	if got := mailOf(l, 1); len(got) != 1 {
		t.Fatalf("B's mail = %q after the delay ran out, want the message", got)
	}
}

func TestLoseDropsAPacketForGood(t *testing.T) {
	l := mailLeague(t, 3)
	l.Lose(func(m Mail) bool { return hasText(m, "gone") })
	send(l, 0, "Board B", "gone")
	l.Days(4)
	if got := mailOf(l, 1); len(got) != 0 {
		t.Fatalf("a lost packet arrived: %q", got)
	}
	// The sender sends again a packet a receipt shows was lost (#393), and the
	// knob drops every copy: all the drops are that one packet.
	got := l.Find(Dropped, Any)
	if len(got) == 0 {
		t.Fatal("nothing was dropped")
	}
	for _, e := range got {
		if e.Mail.From != "Board A" || e.Mail.Packet.Seq != got[0].Mail.Packet.Seq {
			t.Errorf("dropped %s #%d, want only Board A's #%d", e.Mail.From, e.Mail.Packet.Seq, got[0].Mail.Packet.Seq)
		}
	}
}

// In a mesh a board has no business holding another board's packet, so a
// misrouted one is skipped on arrival. It reaches its addressee only because
// B's receipts show it missing and A sends it again (#393).
func TestMisrouteInAMeshIsSkipped(t *testing.T) {
	l := mailLeague(t, 3)
	l.Misroute("Board C", Once(func(m Mail) bool { return hasText(m, "stray") }))
	send(l, 0, "Board B", "stray")
	l.Run() // the mailer hands it to C
	if got := l.Find(Misrouted, Any); len(got) != 1 || got[0].To != "Board C" {
		t.Fatalf("misrouted events = %+v, want one to Board C", got)
	}
	l.Run() // C reads it
	if n := l.Board(2).LastRun.MeshCopy; n != 1 {
		t.Fatalf("C skipped %d mesh copies, want the stray packet", n)
	}
	if got := mailOf(l, 1); len(got) != 0 {
		t.Errorf("B's mail = %q, want nothing yet: the packet went to C and C is a mesh member", got)
	}
	l.Days(2)
	if got := mailOf(l, 1); len(got) != 1 {
		t.Errorf("B's mail = %q, want the message, sent again", got)
	}
}

// In a routed league the wrong board passes the packet on toward its address,
// so a misroute costs hops and not the packet.
func TestMisrouteInAStarIsRelayed(t *testing.T) {
	l := mailLeague(t, 4, Routed())
	l.Misroute("Board D", Once(func(m Mail) bool { return hasText(m, "stray") }))
	send(l, 1, "Board C", "stray") // B to C goes through the hub; the mailer hands it to D instead
	l.Run()
	if got := l.Find(Misrouted, Any); len(got) != 1 || got[0].To != "Board D" {
		t.Fatalf("misrouted events = %+v, want one to Board D", got)
	}
	for i := 0; i < 4; i++ {
		l.Run() // D passes it to the hub, the hub to C
	}
	if got := mailOf(l, 2); len(got) != 1 || !strings.Contains(got[0], "stray") {
		t.Errorf("C's mail = %q, want the message relayed by D and the hub", got)
	}
	if got := l.Find(Delivered, And(FromBoard("Board D"), ToBoard("Board C"))); len(got) == 0 {
		t.Error("D never passed the stray packet on")
	}
}

// A packet overtaken by a later one from the same writer arrives second, and
// only that later packet releases it: every other packet Board A writes is
// lost, so nothing else can overtake.
func TestReorderDeliversAnOvertakenPacketLast(t *testing.T) {
	for _, loseSecond := range []bool{false, true} {
		l := mailLeague(t, 3)
		first := func(m Mail) bool { return hasText(m, "first") }
		second := func(m Mail) bool { return hasText(m, "second") }
		l.Reorder(first)
		l.Lose(func(m Mail) bool { return m.Writer == "Board A" && (loseSecond || !second(m)) })
		send(l, 0, "Board B", "first")
		l.Run()
		send(l, 0, "Board B", "second")
		for range 4 {
			l.Run()
		}
		got1, got2 := l.Find(Delivered, first), l.Find(Delivered, second)
		if loseSecond {
			if len(got1) != 0 {
				t.Errorf("with nothing to overtake it, the held packet was delivered: %+v", got1)
			}
			continue
		}
		if len(got1) != 1 || len(got2) != 1 {
			t.Fatalf("delivered first %d times and second %d times, want once each", len(got1), len(got2))
		}
		if got1[0].Run != got2[0].Run+1 {
			t.Errorf("first delivered on run %d, want the run after second's (%d)", got1[0].Run, got2[0].Run)
		}
	}
}

// A board that sends to a neighbor through its own outbound directory
// (OutboundDirs) still has its packets carried.
func TestMailerReadsPerNeighborOutbound(t *testing.T) {
	l := mailLeague(t, 3, Configure(func(c *game.Config) {
		if c.BoardID == "Board A" {
			c.OutboundDirs = map[int]string{2: "to-b"}
		}
	}))
	send(l, 0, "Board B", "linked")
	l.Run()
	link, _ := l.Board(0).Cfg.OutboundLink(2)
	if _, err := os.Stat(link); err != nil {
		t.Fatalf("A never wrote through its link to B: %v", err)
	}
	l.Run()
	if got := mailOf(l, 1); len(got) != 1 || !strings.Contains(got[0], "linked") {
		t.Fatalf("B's mail = %q, want the message sent through A's link to B", got)
	}
}

// A packet whose ToBoard no roster knows goes by its ToNode, and one the
// mailer cannot place at all is recorded as dropped rather than ending the
// test.
func TestMailerAddressesByNodeNumber(t *testing.T) {
	l := mailLeague(t, 3)
	l.Board(0).With(func(w *game.World) {
		w.Outbox = append(w.Outbox,
			game.Packet{FromBoard: w.Config.BoardID, ToBoard: "Old Name", ToNode: 2},
			game.Packet{FromBoard: w.Config.BoardID, ToBoard: "Gone BBS", ToNode: 9})
	})
	l.Run()
	byNode := l.Find(Delivered, func(m Mail) bool { return m.Packet.ToBoard == "Old Name" })
	if len(byNode) != 1 || byNode[0].To != "Board B" {
		t.Errorf("packet for node 2 under a stale name: %+v, want delivered to Board B", byNode)
	}
	if got := l.Find(Dropped, func(m Mail) bool { return m.Packet.ToBoard == "Gone BBS" }); len(got) != 1 {
		t.Errorf("packet for an unknown board: %d dropped events, want 1", len(got))
	}
}
