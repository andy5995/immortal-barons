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
