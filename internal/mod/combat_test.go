package mod

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"

	"github.com/andy5995/immortal-barons/internal/game"
)

func TestCombatSectionChangesTheRulesAndDiff(t *testing.T) {
	r, err := hqMod(t, "[combat]\ncapture_high = 40\nip_capture_high = 20\nretreat_low = 5\ncapture_floor = 20\nscore_win = 90\nscore_crush = 200\n")
	if err != nil {
		t.Fatal(err)
	}
	c := r.Combat
	if c.Capture.High != 40 || c.InterplanetaryCapture.High != 20 || c.Retreat.Low != 5 ||
		c.CaptureFloor != 20 || c.ScoreWin != 90 || c.ScoreCrush != 200 {
		t.Errorf("rules combat = %+v", c)
	}
	got := strings.Join(Diff(game.BaseRules(), r), "\n")
	want := "combat.capture_high: 25 -> 40\ncombat.ip_capture_high: 15 -> 20\ncombat.retreat_low: 10 -> 5\n" +
		"combat.capture_floor: 15 -> 20\ncombat.score_win: 82 -> 90\ncombat.score_crush: 192 -> 200"
	// Diff lists in the table's order, which is the order -print-base-mod writes.
	for _, line := range strings.Split(want, "\n") {
		if !strings.Contains(got, line) {
			t.Errorf("diff lacks %q:\n%s", line, got)
		}
	}
	if n := strings.Count(got, "\n") + 1; n != 6 {
		t.Errorf("diff has %d lines, want 6:\n%s", n, got)
	}
}

func TestCombatSectionRefusesWhatItShould(t *testing.T) {
	for body, want := range map[string]string{
		"[combat]\ncapture_low = 101\n":   "capture_low 101 is outside 0 to 100",
		"[combat]\nretreat_none = 0\n":    "retreat_none 0 is outside 1 to 100",
		"[combat]\nscore_win = 100001\n":  "score_win 100001 is outside 0 to 100000",
		"[combat]\nbogus = 1\n":           "combat.bogus: unknown key",
		"[combat]\ncapture_floor = 1.5\n": "combat.capture_floor: want a whole number",
	} {
		if _, err := hqMod(t, body); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err = %v, want it to say %q", body, err, want)
		}
	}
}

func TestBaseValuesPrintTheCombatSection(t *testing.T) {
	text := Values(game.BaseRules(), "h")
	for _, want := range []string{"[combat]\n", "capture_none = 0\n", "capture_high = 25\n",
		"ip_capture_high = 15\n", "retreat_none = 1\n", "retreat_high = 30\n",
		"capture_floor = 15\n", "score_win = 82\n", "score_crush = 192\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("output lacks %q:\n%s", want, text)
		}
	}
}

// An option reference and a when section both reach [combat].
func TestCombatTakesOptionsAndWhenSections(t *testing.T) {
	data := t.TempDir()
	writeMod(t, data, "m", map[string]string{
		ManifestFile: optionManifest("m", `[options.n]
label = "N"
type = "number"
default = 33
min = 1
max = 100
[options.on]
label = "On"
type = "bool"
default = false
`),
		ValuesFile: "[combat]\ncapture_medium = { option = \"n\" }\n[when.on.combat]\nscore_win = 150\n",
	})
	r, _, err := Resolve(data, []string{"m"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r.Combat.Capture.Medium != 33 || r.Combat.ScoreWin != 82 {
		t.Errorf("off: capture_medium %d, score_win %d, want 33 and 82", r.Combat.Capture.Medium, r.Combat.ScoreWin)
	}
	r, _, err = Resolve(data, []string{"m"}, map[string]map[string]int64{"m": {"on": 1}})
	if err != nil {
		t.Fatal(err)
	}
	if r.Combat.ScoreWin != 150 {
		t.Errorf("on: score_win %d, want 150", r.Combat.ScoreWin)
	}
}

func TestMissilesSectionChangesTheRulesAndDiff(t *testing.T) {
	r, err := hqMod(t, "[missiles]\nnuclear_price_per_region = 2800\nbiological_price_per_trooper = 30\nnuclear_misfire_chance = 1\nnuclear_misfire_out_of = 5\nip_chemical_misfire_chance = 0\n")
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(Diff(game.BaseRules(), r), "\n")
	want := "missiles.nuclear_price_per_region: 3543 -> 2800\nmissiles.biological_price_per_trooper: 23 -> 30\n" +
		"missiles.nuclear_misfire_out_of: 100 -> 5\nmissiles.nuclear_misfire_chance: 0 -> 1\nmissiles.ip_chemical_misfire_chance: 1 -> 0"
	if got != want {
		t.Errorf("diff:\n%s\nwant:\n%s", got, want)
	}
	if _, err := hqMod(t, "[missiles]\nnuclear_misfire_chance = 6\nnuclear_misfire_out_of = 5\n"); err == nil ||
		!strings.Contains(err.Error(), "nuclear_misfire_chance 6 is outside 0 to nuclear_misfire_out_of (5)") {
		t.Errorf("a chance past the die: err = %v", err)
	}
}

func TestSDISectionChangesTheRulesAndDiff(t *testing.T) {
	r, err := hqMod(t, "[sdi]\nupkeep_pct = 6\nallowance_max = 5000000000\nmissile_intercept = 75\n")
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(Diff(game.BaseRules(), r), "\n")
	want := "sdi.upkeep_pct: 4 -> 6\nsdi.allowance_max: 250000000 -> 5000000000\nsdi.missile_intercept: 50 -> 75"
	if got != want {
		t.Errorf("diff:\n%s\nwant:\n%s", got, want)
	}
	for body, want := range map[string]string{
		"strength_max = 101":  "strength_max 101 is outside 0 to 100",
		"allowance_min = 500": "allowance_min 500 must be at least funding_step (1000)",
		"allowance_min = 20\nfunding_step = 10\nallowance_max = 15": "allowance_max 15 must be at least allowance_min (20)",
	} {
		if _, err := hqMod(t, "[sdi]\n"+body+"\n"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err = %v, want %q", body, err, want)
		}
	}
}

// Every section that holds its keys directly must be read, from a plain figure,
// an option and a when section alike. The sections come from the struct the file
// is decoded into, so one added there and left out of a later step fails here
// rather than being ignored without a word.
func TestEveryFlatSectionReachesTheRules(t *testing.T) {
	var base map[string]any
	if _, err := toml.Decode(Values(game.BaseRules(), ""), &base); err != nil {
		t.Fatal(err)
	}
	var sections []string
	for f := range reflect.TypeFor[values]().Fields() {
		if name := f.Tag.Get("toml"); f.Type == reflect.TypeFor[map[string]any]() && name != "attacks" {
			sections = append(sections, name)
		}
	}
	if !slices.Equal(slices.Sorted(slices.Values(sections)), slices.Sorted(slices.Values(flatSections))) {
		t.Errorf("flatSections is %v, the file is read into %v", flatSections, sections)
	}
	for _, section := range sections {
		table, _ := base[section].(map[string]any)
		key, value := "", int64(0)
		for _, k := range slices.Sorted(maps.Keys(table)) {
			n, whole := table[k].(int64)
			if !whole {
				continue
			}
			// A figure one higher that the game accepts.
			if _, err := hqMod(t, fmt.Sprintf("[%s]\n%s = %d\n", section, k, n+1)); err == nil {
				key, value = k, n+1
				break
			}
		}
		if key == "" {
			t.Errorf("[%s]: -print-base-mod prints no figure that can be raised", section)
			continue
		}
		options := fmt.Sprintf("[options.n]\nlabel = \"N\"\ntype = \"number\"\ndefault = %d\nmin = 0\nmax = %d\n"+
			"[options.on]\nlabel = \"On\"\ntype = \"bool\"\ndefault = true\n", value, value)
		for form, body := range map[string]string{
			"plain":  fmt.Sprintf("[%s]\n%s = %d\n", section, key, value),
			"option": fmt.Sprintf("[%s]\n%s = { option = \"n\" }\n", section, key),
			"when":   fmt.Sprintf("[when.on.%s]\n%s = %d\n", section, key, value),
		} {
			dir := writeMod(t, t.TempDir(), "m", map[string]string{ManifestFile: optionManifest("m", options), ValuesFile: body})
			_, r, err := Check(dir)
			if err != nil {
				t.Errorf("[%s] %s, %s: %v", section, key, form, err)
				continue
			}
			want := fmt.Sprintf("%s.%s: %d -> %d", section, key, value-1, value)
			if got := Diff(game.BaseRules(), r); !slices.Equal(got, []string{want}) {
				t.Errorf("[%s] %s, %s: diff %q, want %q", section, key, form, got, want)
			}
		}
	}
}
