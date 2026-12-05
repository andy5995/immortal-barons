package leaguetest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/store"
)

// A board restored from a backup, world and ledger together, numbers its next
// packets from where the backup left off, below numbers the other boards have
// already applied from it. Those packets must still be applied: a strike on the
// restored board, launched after the restore, has to end by its result, or the
// target is hit while the attacker's force comes home in full.
//
// The cases differ in what the restored board reads before it first writes.
// Restored with the other board's latest packets in its inbound, it reads
// receipts about its own pre-restore packets first. Restored with an empty
// inbound, as when the whole data directory comes back from the backup, it
// writes packets with old numbers before it has heard anything; with a quiet
// day before the strike, those reused numbers reach the attacker first.
func TestARestoredBoardsPacketsAreApplied(t *testing.T) {
	for _, tc := range []struct {
		name         string
		emptyInbound bool
		quietDays    int // days B runs after the restore before the strike is launched
	}{
		{"reads before it writes", false, 0},
		{"writes before it reads", true, 0},
		{"its reused numbers reach the attacker first", true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// A strike stranded by the bug outlasts the default idle removal.
			l := New(t, 2, Configure(func(c *game.Config) { c.IdleDaysRemove = 0 }))
			a, b := l.Board(0), l.Board(1)
			a.AddHuman(attacker, "Alethia", func(e *game.Empire) {
				e.Troopers, e.Tanks = 1_000_000, 10_000
				e.Gold = 10_000_000
			})
			b.AddHuman("victim", victim, nil)
			l.Days(2)

			files := []string{"world.json", store.LedgerFile}
			snap := t.TempDir()
			for _, f := range files {
				copyFile(t, filepath.Join(b.Cfg.DataDir, f), filepath.Join(snap, f))
			}
			l.Days(3) // B sends packets numbered past the copy
			for _, f := range files {
				copyFile(t, filepath.Join(snap, f), filepath.Join(b.Cfg.DataDir, f))
			}
			// The restored world catches up the days it missed, as its next
			// -maint would; that writes no packets.
			b.With(func(w *game.World) { w.DailyMaintenance(l.Date()) })
			if tc.emptyInbound {
				ents, err := os.ReadDir(b.Inbound())
				if err != nil {
					t.Fatal(err)
				}
				for _, e := range ents {
					if err := os.Remove(filepath.Join(b.Inbound(), e.Name())); err != nil {
						t.Fatal(err)
					}
				}
			}

			l.Days(tc.quietDays)
			a.With(func(w *game.World) {
				if _, err := w.CreateIndividualAttack(w.FindByOwner(attacker), b.Name, victim, game.NormalAttack, sentForce); err != nil {
					t.Fatalf("CreateIndividualAttack: %v", err)
				}
			})
			for range 12 {
				l.Day()
				if n, _, _ := alice(l); n == 0 {
					break
				}
			}
			if n, _, _ := alice(l); n != 0 {
				t.Fatalf("the strike is still in flight after 12 days")
			}
			if end := lastStrikeEnd(l); end.Timer {
				t.Errorf("the strike on the restored board ended by the lost-forces timer: %+v", end)
			}
			log, _ := os.ReadFile(filepath.Join(b.Cfg.DataDir, "planetary.log"))
			if !strings.Contains(string(log), "put back from a backup") {
				t.Errorf("the restored board never told its sysop; planetary.log:\n%s", log)
			}
		})
	}
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	data, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// The gap the receipts cannot cover: the attacker's strike left before it had
// read the restored board's last packet, so the strike's receipts name nothing
// past the backup. The restored board applies it first and answers under a
// number the attacker has already applied from it.
func TestARestoredBoardAnswersAStrikeThatCrossedItsLastPacket(t *testing.T) {
	l := New(t, 2, Configure(func(c *game.Config) { c.IdleDaysRemove = 0 }))
	a, b := l.Board(0), l.Board(1)
	a.AddHuman(attacker, "Alethia", func(e *game.Empire) {
		e.Troopers, e.Tanks = 1_000_000, 10_000
		e.Gold = 10_000_000
	})
	b.AddHuman("victim", victim, nil)
	l.Days(2)

	files := []string{"world.json", store.LedgerFile}
	snap := t.TempDir()
	for _, f := range files {
		copyFile(t, filepath.Join(b.Cfg.DataDir, f), filepath.Join(snap, f))
	}
	a.With(func(w *game.World) {
		if _, err := w.CreateIndividualAttack(w.FindByOwner(attacker), b.Name, victim, game.NormalAttack, sentForce); err != nil {
			t.Fatalf("CreateIndividualAttack: %v", err)
		}
	})
	// A runs before B, so the strike leaves before A reads B's next packet,
	// which B writes past the copy; the strike reaches B's inbound.
	l.Day()
	for _, f := range files {
		copyFile(t, filepath.Join(snap, f), filepath.Join(b.Cfg.DataDir, f))
	}
	// A restore takes the sysop a while, and a packet's send time is kept to
	// the second; the whole league otherwise runs inside one.
	was := game.ClockOffset()
	game.SetClockOffset(was + time.Hour)
	t.Cleanup(func() { game.SetClockOffset(was) })
	b.With(func(w *game.World) { w.DailyMaintenance(l.Date()) })

	for range 12 {
		l.Day()
		if n, _, _ := alice(l); n == 0 {
			break
		}
	}
	if n, _, _ := alice(l); n != 0 {
		t.Fatalf("the strike is still in flight after 12 days")
	}
	if end := lastStrikeEnd(l); end.Timer {
		t.Errorf("the strike on the restored board ended by the lost-forces timer: %+v", end)
	}
}
