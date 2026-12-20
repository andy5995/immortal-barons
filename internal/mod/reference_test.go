package mod

import (
	"flag"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/andy5995/immortal-barons/internal/game"
)

var updateReference = flag.Bool("update", false, "rewrite docs/mod-reference.md from the code")

const referencePath = "../../docs/mod-reference.md"

func TestModReferenceIsCurrent(t *testing.T) {
	want := Reference()
	if *updateReference {
		if err := os.WriteFile(referencePath, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	got, err := os.ReadFile(referencePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatal("docs/mod-reference.md is out of date; rewrite it with: go test ./internal/mod -run TestModReferenceIsCurrent -update")
	}
}

// Every key a mod may set must say what it means: the reference prints it.
func TestEveryModKeyHasADescription(t *testing.T) {
	for _, f := range unitFields {
		if f.desc == "" || f.limits == "" {
			t.Errorf("units.%s: description or limits empty", f.key)
		}
	}
	for _, f := range game.HQFields {
		if f.Desc == "" {
			t.Errorf("hq.%s: description empty", f.Key)
		}
	}
	for _, f := range game.CombatFields {
		if f.Desc == "" {
			t.Errorf("combat.%s: description empty", f.Key)
		}
	}
	for _, f := range game.RegionFields {
		if f.Desc == "" {
			t.Errorf("regions.<id>.%s: description empty", f.Key)
		}
	}
	for _, f := range game.AttackFields {
		if f.Desc == "" {
			t.Errorf("attacks.<kind>.<side>.%s: description empty", f.Key)
		}
	}
	for _, r := range slices.Concat(manifestKeys, optionKeys, prefKeys, valuesSections) {
		if r.key == "" || r.desc == "" {
			t.Errorf("reference row %q: description empty", r.key)
		}
	}
}

// tomlKeys are the toml tag names of struct type t, in field order.
func tomlKeys(t reflect.Type) []string {
	var out []string
	for i := range t.NumField() {
		if k := t.Field(i).Tag.Get("toml"); k != "" {
			out = append(out, k)
		}
	}
	return out
}

func docKeyNames(rows []docKey) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.key)
	}
	return out
}

func TestReferenceKeysMatchTheStructsTheReaderDecodes(t *testing.T) {
	for _, c := range []struct {
		name string
		typ  reflect.Type
		rows []docKey
	}{
		{"mod.toml", reflect.TypeFor[Manifest](), manifestKeys},
		{"options", reflect.TypeFor[Option](), optionKeys},
		{"prefs", reflect.TypeFor[Pref](), prefKeys},
		{"values.toml", reflect.TypeFor[values](), valuesSections},
	} {
		got, want := docKeyNames(c.rows), tomlKeys(c.typ)
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s: reference lists %v, the reader decodes %v", c.name, got, want)
		}
	}
}

var updateReleased = flag.Bool("update-released", false, "at a release, freeze the reference page as the last released one")

const releasedPath = "testdata/mod-reference-last-release.md"

// pageRows maps every heading of a reference page to "" and every table row,
// by its since id, to the row's text. Two rows with one id would hide each
// other from the check, so that is an error.
func pageRows(t *testing.T, page string) map[string]string {
	out := map[string]string{}
	lines := strings.Split(page, "\n")
	walkPage(lines, func(i int, id string, row bool) {
		switch {
		case id == "":
		case !row:
			out[id] = ""
		default:
			if _, dup := out[id]; dup {
				t.Errorf("two rows share the since id %q", id)
			}
			out[id] = lines[i]
		}
	})
	return out
}

// A key, or a limit, that the last release did not have is refused there, so
// the page must say which release added it.
func TestReferenceMarksWhatIsNew(t *testing.T) {
	body := referenceBody()
	if *updateReleased {
		if err := os.WriteFile(releasedPath, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	released, err := os.ReadFile(releasedPath)
	if err != nil {
		t.Fatal(err)
	}
	dev := strings.TrimSuffix(game.Version, "-dev")
	has := func(id string, ok func(sinceNote) bool) bool {
		return slices.ContainsFunc(since[id], func(n sinceNote) bool { return n.version == dev && ok(n) })
	}
	added := func(n sinceNote) bool { return n.note == "" && !n.wording }
	any := func(sinceNote) bool { return true }
	old, cur := pageRows(t, string(released)), pageRows(t, body)
	for id, line := range cur {
		heading, _, isRow := strings.Cut(id, "|")
		was, existed := old[id]
		switch {
		case !isRow && !existed && !has(id, added):
			t.Errorf("section %q is new since the last release: give it a since entry for %s in reference.go", id, dev)
		case !isRow || has(heading, added):
		case !existed && !has(id, added):
			t.Errorf("%s is new since the last release: give it a since entry for %s in reference.go", id, dev)
		case existed && was != line && !has(id, any):
			t.Errorf("%s has changed since the last release: give it a since entry for %s in reference.go, with a note or as wording", id, dev)
		}
	}
	for id, notes := range since {
		if _, ok := cur[id]; !ok {
			t.Errorf("since entry %q matches nothing on the page", id)
		}
		for _, n := range notes {
			if n.wording && !strings.Contains(id, "|") {
				t.Errorf("since entry %q: a wording entry on a heading does nothing; section prose is not checked", id)
			} else if n.wording && (n.version != dev || old[id] == cur[id]) {
				t.Errorf("since entry %q: the wording entry for %s is spent; remove it", id, n.version)
			}
		}
	}
}

// The minor version of the mod format counts releases that added to it: one
// with a since entry beyond rewording must read a later minor than the last
// release did, so an older game refuses a mod that may use the addition.
func TestModAPIMinorFollowsSince(t *testing.T) {
	released, err := os.ReadFile(releasedPath)
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile("(?i)this game reads `mod_api = \"?([0-9.]+)\"?`").FindSubmatch(released)
	if m == nil {
		t.Fatal("the last released reference does not say which mod_api it read")
	}
	was, err := parseModAPI(string(m[1]))
	if err != nil {
		t.Fatal(err)
	}
	// On the release commit the frozen page is this release's own, so its
	// since entries are spent and the page must read what the game reads.
	if !strings.HasSuffix(game.Version, "-dev") {
		if was != ModAPI {
			t.Errorf("the frozen reference reads mod_api %s; this game reads %s", was, ModAPI)
		}
		return
	}
	dev := strings.TrimSuffix(game.Version, "-dev")
	var adds []string
	for id, notes := range since {
		for _, n := range notes {
			if n.version == dev && !n.wording && id != "mod.toml|`mod_api`" {
				adds = append(adds, id)
			}
		}
	}
	slices.Sort(adds)
	switch {
	case was.Major != ModAPI.Major:
	case len(adds) > 0 && ModAPI.Minor != was.Minor+1:
		t.Errorf("%s adds to the mod format (%s); ModAPI should be %d.%d, not %s", dev, strings.Join(adds, ", "), was.Major, was.Minor+1, ModAPI)
	case len(adds) == 0 && ModAPI.Minor != was.Minor:
		t.Errorf("%s adds nothing to the mod format; ModAPI should stay %s, not %s", dev, was, ModAPI)
	}
}
