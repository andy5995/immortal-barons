package mod

import (
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/andy5995/immortal-barons/internal/game"
)

// shippedModsDir holds the mods that ship with the game, outside the example.
const shippedModsDir = "../../mods"

// shippedMods is the folder of every mod under shippedModsDir.
func shippedMods(t *testing.T) []string {
	t.Helper()
	var dirs []string
	err := filepath.WalkDir(shippedModsDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && d.Name() == ManifestFile {
			dirs = append(dirs, filepath.Dir(path))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(dirs) == 0 {
		t.Fatalf("no mods found under %s", shippedModsDir)
	}
	return dirs
}

// A change to the mod keys or their limits must not break a mod the game
// ships; nothing else loads these until a sysop does.
func TestShippedModsLoad(t *testing.T) {
	for _, dir := range shippedMods(t) {
		if _, _, err := Check(dir); err != nil {
			t.Errorf("%s: %v", dir, err)
		}
	}
}

// ungrouped matches a figure of four or more digits printed without grouping.
var ungrouped = regexp.MustCompile(`\b\d{4,}\b`)

// Every figure in a strike or battle report is grouped, under the base rules
// and under each shipped mod, whose extra effects add sentences of their own.
// Both the attacker's report and the target's event are read.
func TestStrikeAndBattleReportsGroupTheirFigures(t *testing.T) {
	rulesets := map[string]*game.Rules{"base": game.BaseRules()}
	for _, dir := range shippedMods(t) {
		_, r, err := Check(dir)
		if err != nil {
			t.Fatalf("%s: %v", dir, err)
		}
		rulesets[filepath.Base(dir)] = r
	}
	type attack struct {
		name   string
		troops int    // the attacker's troopers; the rest of its force scales with them
		marker string // a line only that outcome prints
		run    func(w *game.World, a, d *game.Empire) (string, error)
	}
	battle := func(w *game.World, a, d *game.Empire) (string, error) {
		r, _ := w.Attack(a, d, game.AttackForce{Troopers: a.Troopers, Tanks: a.Tanks, Jets: a.Jets, Bombers: a.Bombers})
		return r, nil
	}
	// english is a missile whose report is read in English, as the battle's is.
	english := func(strike func(*game.World, *game.Empire, *game.Empire) (game.Msg, error)) func(*game.World, *game.Empire, *game.Empire) (string, error) {
		return func(w *game.World, a, d *game.Empire) (string, error) {
			m, err := strike(w, a, d)
			return m.English(), err
		}
	}
	attacks := []attack{
		{"nuclear", 0, "", english((*game.World).NuclearStrike)},
		{"chemical", 0, "", english((*game.World).ChemicalStrike)},
		{"biological", 0, "", english((*game.World).BiologicalStrike)},
		{"battle won", 50_000_000, "Victory!", battle},
		{"battle lost", 20_000, "Defeat!", battle},
	}
	for name, rules := range rulesets {
		for _, at := range attacks {
			for seed := int64(1); seed <= 5; seed++ {
				w := game.NewWorldSeed(game.DefaultConfig(), seed)
				w.Rules = rules
				a := w.AddHuman("att", "Attacker Realm")
				d := w.AddHuman("def", "Defender Realm")
				for _, e := range []*game.Empire{a, d} {
					e.Protection, e.Morale, e.Support = 0, 70, 70
					e.Regions = game.RegionMix{Coastal: 50_000, Agricultural: 50_000}
					e.Land = 100_000
					e.People, e.Food, e.HQ = 50_000_000, 5_000_000, 50
				}
				a.Gold = 1_000_000_000_000
				d.Troopers, d.Turrets, d.Jets, d.Tanks, d.Bombers, d.Carriers = 100_000, 30_000, 20_000, 15_000, 5_000, 300
				a.Troopers = max(at.troops, 1)
				a.Tanks, a.Jets, a.Bombers, a.Carriers = a.Troopers/5, a.Troopers/9, a.Troopers/13, a.Troopers/900
				report, err := at.run(w, a, d)
				if err != nil {
					t.Fatalf("%s %s seed %d: %v", name, at.name, seed, err)
				}
				if !strings.Contains(report, at.marker) {
					t.Fatalf("%s %s seed %d: report lacks %q:\n%s", name, at.name, seed, at.marker, report)
				}
				event := d.Events[len(d.Events)-1].Msg.English()
				for _, text := range []string{report, event} {
					if m := ungrouped.FindString(text); m != "" {
						t.Errorf("%s %s seed %d: %q is not grouped in:\n%s", name, at.name, seed, m, text)
					}
				}
			}
		}
	}
}
