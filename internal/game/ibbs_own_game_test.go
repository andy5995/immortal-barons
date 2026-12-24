package game

import (
	"testing"
	"time"
)

// Stamps are whole seconds, so a packet sent in the second a new game began
// may be from the old one, and is taken as such.
func TestPacketFromTheSecondANewGameBeganIsOld(t *testing.T) {
	began := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	w := &World{OwnGameBegan: Recorded(began)}
	for _, c := range []struct {
		after time.Duration
		old   bool
	}{{-time.Second, true}, {0, true}, {time.Second, false}} {
		if got := w.fromBeforeOwnGame(Packet{Sent: Recorded(began.Add(c.after))}); got != c.old {
			t.Errorf("sent %v after the game began: old = %v, want %v", c.after, got, c.old)
		}
	}
}
