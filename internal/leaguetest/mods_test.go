package leaguetest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/mod"
)

// tankMod is a mod that sets what a tank costs to build, read through the real
// reader as a Coordinator's own folder is.
func tankMod(t *testing.T, name, cost string) (*game.Rules, []game.ModRef) {
	t.Helper()
	dir := t.TempDir()
	folder := filepath.Join(dir, mod.Dir, name)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	for file, body := range map[string]string{
		mod.ManifestFile: "name = \"" + name + "\"\nversion = \"1.0\"\nmod_api = 1\nlicense = \"CC0-1.0\"\n",
		mod.ValuesFile:   "[units.tank]\nbuild_cost = " + cost + "\n",
	} {
		if err := os.WriteFile(filepath.Join(folder, file), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rules, refs, err := mod.Resolve(dir, []string{name}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return rules, refs
}

// A board held over its mods is told so, and so is the sysop of the board that
// holds it, whether that is the Coordinator or another member. Pointing either
// at the ruleset broadcast, which carries no mods, left the board held.
func TestAHoldNamesWhatDiffers(t *testing.T) {
	for _, tc := range []struct {
		name      string
		configure func(*game.Config)
		modded    bool
		want, not string
	}{
		{"mods", func(*game.Config) {}, true, "AcceptLeagueScripts", "Coordinator's ruleset"},
		{"settings", func(c *game.Config) {
			if c.BoardID == "Board B" {
				c.TurnsPerDay += 2
			}
		}, false, "Coordinator's ruleset", "AcceptLeagueScripts"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := New(t, 3, Configure(tc.configure))
			if tc.modded {
				rules, refs := tankMod(t, "cheap-tanks", "250")
				for _, i := range []int{0, 2} {
					l.Board(i).With(func(w *game.World) { w.Rules, w.Mods = rules, refs })
				}
			}
			l.Run()
			l.Run() // A and C hold what B wrote
			for _, i := range []int{0, 2} {
				got := strings.Join(l.Board(i).LastRun.Notices, "\n")
				if !strings.Contains(got, "Packets from Board B are being held") ||
					!strings.Contains(got, tc.want) || strings.Contains(got, tc.not) {
					t.Errorf("%s logged %q; want the hold, naming %q and not %q", l.Board(i).Name, got, tc.want, tc.not)
				}
			}
			l.Run() // B reads the bounces
			got := strings.Join(l.Board(1).LastRun.Notices, "\n")
			if !strings.Contains(got, "your packets are being held here") ||
				!strings.Contains(got, tc.want) || strings.Contains(got, tc.not) {
				t.Errorf("Board B was told %q; want the hold, naming %q and not %q", got, tc.want, tc.not)
			}
		})
	}
}

// setMods has the Coordinator change the mods of the league's game in progress.
func setMods(t *testing.T, l *League, rules *game.Rules, refs []game.ModRef) {
	t.Helper()
	l.Board(0).With(func(w *game.World) {
		if err := w.DeclareLeagueMods(rules, refs); err != nil {
			t.Fatal(err)
		}
	})
}

// wantTankCost asserts what a tank costs to build on every board, 0 for a board
// playing no mods.
func wantTankCost(t *testing.T, l *League, want int) {
	t.Helper()
	for _, b := range l.Boards() {
		b.Read(func(w *game.World) {
			got := 0
			if len(w.Mods) > 0 {
				got = w.Rules.Units[game.Tank].Cost
			}
			if got != want {
				t.Errorf("%s: a tank costs %d, want %d", b.Name, got, want)
			}
		})
	}
}

// A Coordinator adds, corrects and removes the league's mods without a reset.
// Every board follows with its realms intact, and a message written under any
// of the mods it replaced on the way is still applied, not held.
func TestLeagueModsChangeMidGame(t *testing.T) {
	l := mailLeague(t, 3)
	l.Run()
	l.Run()
	cheap, cheapRefs := tankMod(t, "cheap-tanks", "250")
	fixed, fixedRefs := tankMod(t, "cheap-tanks", "300")
	noHolds := func() {
		t.Helper()
		for _, b := range l.Boards() {
			if b.LastRun.HeldRules != 0 {
				t.Errorf("%s held %d packets over the change", b.Name, b.LastRun.HeldRules)
			}
		}
	}

	send(l, 1, "Board C", "before the mods")
	setMods(t, l, cheap, cheapRefs)
	l.Run()
	l.Run()
	noHolds()
	wantTankCost(t, l, 250)

	// Two changes in one day: what was written under the first set of mods
	// arrives after both.
	l.Delay(1, And(FromBoard("Board B"), ToBoard("Board C")))
	send(l, 1, "Board C", "under the first mods")
	setMods(t, l, fixed, fixedRefs)
	l.Run()
	setMods(t, l, nil, nil)
	l.Run()
	noHolds()
	l.ClearKnobs()
	l.Run()
	noHolds()
	l.Run()
	noHolds()
	wantTankCost(t, l, 0)

	got := strings.Join(mailOf(l, 2), "\n")
	for _, want := range []string{"before the mods", "under the first mods"} {
		if !strings.Contains(got, want) {
			t.Errorf("Board C never got the message written %s: %q", want, got)
		}
	}
	for _, b := range l.Boards() {
		b.Read(func(w *game.World) {
			if len(w.Empires) != 1 {
				t.Errorf("%s has %d realms, want the 1 it had", b.Name, len(w.Empires))
			}
		})
	}
}

// A board that never got the change is sent it again after a day, though its
// packets are still in their grace and nothing holds them. The rules it plays
// are ones the league has just left, so no hold would tell the Coordinator.
func TestABoardThatMissedAModChangeIsSentItAgain(t *testing.T) {
	l := New(t, 2)
	l.Run()
	l.Run()
	rules, refs := tankMod(t, "cheap-tanks", "250")
	setMods(t, l, rules, refs)
	l.Lose(func(m Mail) bool { return m.Packet.Reset != nil })
	l.Run()
	l.Run()
	l.ClearKnobs()
	l.Run()
	l.Run()
	l.Board(1).Read(func(w *game.World) {
		if len(w.Mods) != 0 {
			t.Fatal("the lost order was sent again on the day of the change")
		}
	})
	l.Board(0).With(func(w *game.World) {
		for fp, at := range w.PastRulesets {
			when, _ := game.ParseStamp(at)
			w.PastRulesets[fp] = game.Recorded(when.AddDate(0, 0, -2))
		}
	})
	l.Run()
	l.Run()
	l.Run()
	wantTankCost(t, l, 250)
}
