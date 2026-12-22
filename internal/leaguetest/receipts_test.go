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

// A result lost every time is sent again MaxResends times, then given up on
// with one notice to the target board's sysop, even between boards that
// exchange once a day. The attacker's force comes home once the target can no
// longer be resending: ReceiptAge after the strike was confirmed arrived, a
// span of real time, so the clock moves a day a day here (#393).
func TestAResultLostEveryTimeIsGivenUp(t *testing.T) {
	t.Cleanup(func() { game.SetClockOffset(0) })
	l, _ := strikeLeague(t, 3)
	l.Lose(resultPacket)
	var warned []int
	home := 0
	for d := 1; d <= 12 && home == 0; d++ {
		game.SetClockOffset(time.Duration(d) * 24 * time.Hour)
		l.Day()
		for _, n := range l.Board(1).LastRun.Notices {
			if strings.Contains(n, "Board A") && (strings.Contains(n, "never arrived") || strings.Contains(n, "never confirmed")) {
				warned = append(warned, d)
			}
		}
		if n, _, _ := alice(l); n == 0 {
			home = d
		}
	}
	t.Logf("result given up on day %v, force home on day %d", warned, home)
	if drops := l.Find(Dropped, resultPacket); len(drops) != 1+game.MaxResends {
		t.Errorf("the result was dropped %d times, want the first send and %d resends", len(drops), game.MaxResends)
	}
	if len(warned) != 1 {
		t.Errorf("B warned its sysop on days %v, want exactly once", warned)
	}
	if home == 0 {
		t.Error("the strike was still in flight after 12 days")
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

// A result that reaches the attacker only after the timer gave the strike up
// still delivers the land, across a save and a reload. The force came home in
// full and stays that way (#392).
func TestALateResultStillDeliversTheLand(t *testing.T) {
	l, _ := strikeLeague(t, 3, Configure(func(c *game.Config) { c.LostForcesDays = 2 }))
	// Everything B sends is late, receipts included, so nothing tells A that
	// its strike arrived.
	l.Delay(5, FromBoard("Board B"))
	var taken int
	for range 9 {
		l.Day()
	}
	for _, r := range l.Find(Delivered, resultPacket) {
		taken = r.Mail.Packet.Results[0].LandTaken
	}
	if taken == 0 {
		t.Fatal("no result with captured land was delivered")
	}
	if end := lastStrikeEnd(l); !end.Timer {
		t.Fatalf("StrikeEnds says %+v, want the timer to have ended the strike first", end)
	}
	_, e, _ := alice(l)
	if e.PendingRegions != taken {
		t.Errorf("alice has %d regions to place, want the %d B lost", e.PendingRegions, taken)
	}
	if e.Troopers != 1_000_000 || e.Tanks != 10_000 {
		t.Errorf("alice holds %d troopers and %d tanks, want the 1000000 and 10000 she began with", e.Troopers, e.Tanks)
	}
	reports := 0
	for _, ev := range e.Events {
		if strings.Contains(ev.Text, "This result came late.") {
			reports++
		}
	}
	if reports != 1 {
		t.Errorf("alice read %d late reports, want 1: %+v", reports, e.Events)
	}
}
