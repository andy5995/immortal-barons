package leaguetest

import (
	"strings"
	"testing"

	"github.com/andy5995/immortal-barons/internal/game"
)

// A packet lost once is shown lost by the receiver's receipts, sent again, and
// arrives (#393).
func TestALostPacketIsSentAgain(t *testing.T) {
	l := mailLeague(t, 3)
	l.Lose(Once(func(m Mail) bool { return hasText(m, "lost") }))
	send(l, 0, "Board B", "lost")
	l.Run()
	send(l, 0, "Board B", "later")
	for range 6 {
		l.Run()
	}
	got := mailOf(l, 1)
	if len(got) != 2 {
		t.Fatalf("B's mail = %q, want the lost message delivered by the resend", got)
	}
	for _, n := range l.Board(0).LastRun.Notices {
		if strings.Contains(n, "never arrived") {
			t.Errorf("A warned its sysop about a packet the resend delivered: %q", n)
		}
	}
}

// A packet lost every time is sent again MaxResends times, then given up on
// with one notice to the sender's sysop (#393).
func TestAPacketLostEveryTimeIsGivenUp(t *testing.T) {
	l := mailLeague(t, 3)
	l.Lose(func(m Mail) bool { return hasText(m, "gone") })
	send(l, 0, "Board B", "gone")
	var warned []int
	for d := 1; d <= 10; d++ {
		l.Day()
		for _, n := range l.Board(0).LastRun.Notices {
			if strings.Contains(n, "to Board B never arrived, even sent") {
				warned = append(warned, d)
			}
		}
	}
	if drops := l.Find(Dropped, Any); len(drops) != 1+game.MaxResends {
		t.Errorf("the packet was dropped %d times, want the first send and %d resends", len(drops), game.MaxResends)
	}
	if len(warned) != 1 {
		t.Errorf("A warned its sysop on days %v, want exactly once", warned)
	}
}
