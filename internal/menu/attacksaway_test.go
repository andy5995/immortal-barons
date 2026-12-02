package menu

import (
	"strings"
	"testing"
	"time"

	"github.com/andy5995/immortal-barons/internal/game"
)

// A departed group party and an individual strike both stay listed until their
// results come home, with how long each has been gone; terror ops in flight are
// not attacks and are left out (#379).
func TestAttacksAwayListsStrikesInFlight(t *testing.T) {
	w := newWorld()
	now := time.Now()
	var creator string
	w.With(func() {
		p := w.Player()
		creator = p.Letter()
		w.World.InFlight = []game.InFlightStrike{
			{ID: 4130, Kind: "attack", TargetBoard: "Nova Hub",
				TargetEmpire: "Land of Dreams", Launched: now.Add(-90 * time.Minute),
				Contributors: []game.Contribution{{Owner: p.Owner,
					AttackForce: game.AttackForce{Tanks: 777}}}},
			{ID: 4127, Slot: 3, Kind: "attack", Group: true, Whole: true,
				TargetBoard: "The Eclipse", Launched: now.Add(-6 * time.Hour),
				Contributors: []game.Contribution{{Owner: p.Owner,
					AttackForce: game.AttackForce{Troopers: 118_000, Jets: 4_500}}}},
			{ID: 4131, Kind: "terror", TargetBoard: "Wildside", Owner: p.Owner, Agents: 5},
		}
	})
	if n := awayCount(w); n != 2 {
		t.Errorf("awayCount = %d, want 2", n)
	}
	f := &fakeSession{keys: []rune("\r")}
	showAttacksAway(f, w)

	out := stripANSI(f.out.String())
	for _, want := range []string{
		"Gone",
		" 3│" + creator, "The Eclipse", "ALL", "118k", "4500", "6h",
		" -│" + creator, "Nova Hub", "Land of Dreams", "777", "90m",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	// Oldest first, whatever order InFlight holds them in.
	if strings.Index(out, "The Eclipse") > strings.Index(out, "Nova Hub") {
		t.Errorf("strikes are not oldest first:\n%s", out)
	}
	if strings.Contains(out, "Wildside") {
		t.Errorf("a terror op is listed as an attack:\n%s", out)
	}
}

func TestAttacksAwayEmptySaysSo(t *testing.T) {
	w := newWorld()
	f := &fakeSession{keys: []rune("\r")}
	showAttacksAway(f, w)
	if out := stripANSI(f.out.String()); !strings.Contains(out, "No attacks are away") {
		t.Fatalf("no empty-list line:\n%s", out)
	}
}

// Elapsed time rounds down and steps to hours only at two, so the figure never
// falls as time passes ("100m" followed by "1h" did).
func TestShortElapsedNeverFalls(t *testing.T) {
	for _, c := range []struct {
		d    time.Duration
		want string
	}{
		{0, "0s"},
		{59 * time.Second, "59s"},
		{time.Minute, "1m"},
		{100*time.Minute + 30*time.Second, "100m"},
		{119*time.Minute + 59*time.Second, "119m"},
		{2 * time.Hour, "2h"},
		{6*time.Hour + 59*time.Minute, "6h"},
	} {
		if got := shortElapsed(c.d); got != c.want {
			t.Errorf("shortElapsed(%v) = %q, want %q", c.d, got, c.want)
		}
	}
}
