package leaguetest

import (
	"strings"
	"testing"
	"time"

	"github.com/andy5995/immortal-barons/internal/game"
)

// A result lost once is shown lost by the attacker's receipts and sent again,
// and the strike ends by that result even though the lost-forces timer ran
// out while it was on its way (#393). Otherwise the victim has taken the hit
// and the attacker's force comes home in full.
func TestALostResultIsSentAgain(t *testing.T) {
	l, _ := strikeLeague(t, 3, Configure(func(c *game.Config) { c.LostForcesDays = 2 }))
	l.Lose(Once(resultPacket))
	for range 8 {
		l.Day()
		if n, _, _ := alice(l); n == 0 {
			break
		}
	}
	if n, _, _ := alice(l); n != 0 {
		t.Fatalf("%d strikes still in flight after 8 days", n)
	}
	if got := l.Find(Dropped, resultPacket); len(got) != 1 {
		t.Fatalf("the mailer dropped %d result packets, want 1", len(got))
	}
	if end := lastStrikeEnd(l); end.Timer {
		t.Errorf("StrikeEnds says %+v, want the strike ended by its resent result", end)
	}
	if _, _, last := alice(l); strings.Contains(last, "No word came back") {
		t.Errorf("alice's force came home by the timer:\n%s", last)
	}
}

// A result lost every time is sent again until the target gives up on it,
// with one notice to its sysop. Boards exchanging once a day take two days to
// judge each copy, so ReceiptAge runs out before the last of MaxResends and the
// notice is the one for an unconfirmed packet. The attacker's force comes home
// once the target can no longer be resending: ReceiptAge after the strike was
// confirmed arrived, a span of real time, so the clock moves a day a day here
// (#393).
func TestAResultLostEveryTimeIsGivenUp(t *testing.T) {
	t.Cleanup(func() { game.SetClockOffset(0) })
	l, _ := strikeLeague(t, 3)
	l.Lose(resultPacket)
	var warned []int
	for d := 1; d <= 10; d++ {
		game.SetClockOffset(time.Duration(d) * 24 * time.Hour)
		l.Day()
		for _, n := range l.Board(1).LastRun.Notices {
			if strings.Contains(n, "to Board A never arrived, even sent") || strings.Contains(n, "to Board A were never confirmed") {
				warned = append(warned, d)
			}
		}
	}
	if drops := l.Find(Dropped, resultPacket); len(drops) < 2 || len(drops) > 1+game.MaxResends {
		t.Errorf("the result was dropped %d times, want the first send and 1 to %d resends", len(drops), game.MaxResends)
	}
	if len(warned) != 1 {
		t.Errorf("B warned its sysop on days %v, want exactly once", warned)
	}
	if n, _, _ := alice(l); n != 0 {
		t.Errorf("%d strikes still in flight once the result was given up", n)
	}
	if end := lastStrikeEnd(l); !end.Timer {
		t.Errorf("StrikeEnds says %+v, want the strike ended by the timer", end)
	}
}

// Only answers are sent again: a lost packet of mail stays lost (#393).
func TestALostMessageIsNotSentAgain(t *testing.T) {
	l := mailLeague(t, 3)
	l.Lose(Once(func(m Mail) bool { return hasText(m, "lost") }))
	send(l, 0, "Board B", "lost")
	l.Run()
	send(l, 0, "Board B", "later")
	for range 6 {
		l.Run()
	}
	if got := mailOf(l, 1); len(got) != 1 || got[0] != "later" {
		t.Errorf("B's mail = %q, want only the later message", got)
	}
}
