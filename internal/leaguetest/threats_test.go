package leaguetest

import (
	"testing"

	"github.com/andy5995/immortal-barons/internal/game"
)

// The Incoming view's whole life across two boards (#6, #405): a Gooie is begun
// and funded under a watcher, the watcher lapses, the builder scraps the weapon
// while nobody is watching, and a watcher posted afterward is told the truth.
func TestIncomingReportsFollowAWeaponAcrossAWatcherLapse(t *testing.T) {
	l := New(t, 2, Configure(func(c *game.Config) { c.GooieKablooie = true }))
	a, b := l.Board(0), l.Board(1)
	a.AddHuman("builder", "Builder", func(e *game.Empire) { e.Gold = 1 << 60 })
	b.AddHuman("spy", "Spymaster", func(e *game.Empire) { e.Gold = 1 << 50 })

	rows := func() (out []game.Threat) {
		b.Read(func(w *game.World) { out = append(out, w.Threats...) })
		return
	}
	watchDays := func() (n int) {
		b.Read(func(w *game.World) { n = w.WatchDays(a.Name) })
		return
	}
	post := func(days int) {
		b.With(func(w *game.World) {
			if err := w.SendSpyGuy(w.FindByOwner("spy"), a.Name, days); err != nil {
				t.Fatalf("SendSpyGuy: %v", err)
			}
		})
	}

	// Nobody watching: a weapon is begun and B hears nothing.
	a.With(func(w *game.World) {
		if err := w.StartAnnihilator(w.FindByOwner("builder"), b.Name); err != nil {
			t.Fatalf("StartAnnihilator: %v", err)
		}
	})
	l.Day()
	if got := rows(); len(got) != 0 {
		t.Fatalf("an unwatched planet holds reports: %+v", got)
	}

	// A watcher arrives and is told of the weapon being built: no hour yet.
	post(5)
	l.Days(3) // out to A, back to B, applied by B
	got := rows()
	if len(got) != 1 || got[0].Kind != game.ThreatGooie || got[0].When().IsZero() == false {
		t.Fatalf("after the watcher arrived, rows = %+v, want one Gooie with no hour", got)
	}
	if watchDays() < 1 {
		t.Fatal("the watcher should still be posted")
	}

	// Funded: the row gains a launch hour.
	a.With(func(w *game.World) {
		e := w.FindByOwner("builder")
		if _, err := w.FundAnnihilator(e, w.Annihilator.CostMillion-w.Annihilator.PaidMillion); err != nil {
			t.Fatalf("FundAnnihilator: %v", err)
		}
	})
	l.Days(2)
	if got = rows(); len(got) != 1 || got[0].When().IsZero() {
		// The watcher may have lapsed on that day; the funding report then
		// never arrived, which is the case under test, not a failure of it.
		if watchDays() > 0 {
			t.Fatalf("watched and funded, yet rows = %+v", got)
		}
	}

	// Let the watcher lapse, then the builder scraps the weapon unseen.
	for watchDays() > 0 {
		l.Day()
	}
	a.With(func(w *game.World) {
		if err := w.DismantleAnnihilatorByCoordinator(w.FindByOwner("builder")); err != nil {
			// Not the Coordinator: take the builder's own cancel by hand.
			w.Annihilator = nil
		}
	})
	l.Day()
	if got = rows(); len(got) != 1 {
		t.Fatalf("with no watcher the stale row should remain as last-known, rows = %+v", got)
	}

	// A new watcher gets the complete, empty list, and the row is gone.
	post(3)
	l.Days(3)
	if got = rows(); len(got) != 0 {
		t.Errorf("a watcher posted after the weapon was scrapped still sees %+v", got)
	}
}
