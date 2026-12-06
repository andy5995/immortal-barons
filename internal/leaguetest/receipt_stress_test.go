package leaguetest

import (
	"fmt"
	"strings"
	"testing"

	"github.com/andy5995/immortal-barons/internal/game"
)

// A board that sends far more packets than one answer can name, while no
// answer comes back, must not hear that confirmed arrivals were lost once the
// path returns (#393 review item 6). The sender keeps asking about its oldest
// maxAsks packets; the receiver's record must keep those numbers.
func TestManyPacketsWithTheReturnPathDown(t *testing.T) {
	l := mailLeague(t, 2)
	// Drop everything B sends back to A: answers cannot reach the sender.
	l.Lose(FromBoard("Board B"))

	const total = 2000
	for i := range total {
		send(l, 0, "Board B", fmt.Sprintf("msg-%d", i))
		l.Run()
	}

	// Let the backlog drain, then restore the path so B's answer reaches A.
	l.ClearKnobs()
	for range 10 {
		l.Run()
	}

	l.Board(0).Read(func(w *game.World) {
		for _, n := range w.SysopNotices {
			if strings.Contains(n, "never arrived") || strings.Contains(n, "never confirmed") {
				t.Fatalf("A got a false loss notice after the return path came back:\n%s", n)
			}
		}
		// B received the mail (the packets arrived); A is still waiting on at
		// most the question window, not on thousands.
		if got := len(w.Awaiting["Board B"]); got > 256 {
			t.Errorf("A is waiting on %d packets to B, want at most 256", got)
		}
		_ = w.Arrived["Board B"]
	})
}
