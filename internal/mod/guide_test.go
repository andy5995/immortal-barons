package mod

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/andy5995/immortal-barons/internal/game"
)

// docs/mods.md is written by hand, so these tests hold what it says about the
// mod format to the code (#438): the names it uses, its examples, and its
// "Since" marks.

const guidePath = "../../docs/mods.md"

// guideWords are the code spans of the guide that look like part of the mod
// format and are not: TOML and Starlark words, an attack table's two sides, the
// names a script's arguments go by, and settings kept elsewhere.
var guideWords = []string{
	"true", "false", "yes", "no", "on", "off", "for", "if", "while", "load",
	"target", "attacker", "raid", "region", "realm", "row", "factions", "mods",
}

var (
	fenceRE   = regexp.MustCompile("(?s)```(\\w*)\n(.*?)```")
	spanRE    = regexp.MustCompile("`([^`]+)`")
	nameRE    = regexp.MustCompile(`^[a-z*<][a-z0-9_.*<>]*$`)
	fileRE    = regexp.MustCompile(`\.(toml|star|cfg|json|log)$`)
	blankRE   = regexp.MustCompile(`<\w+>|\*`)
	sinceRE   = regexp.MustCompile(`[Ss]ince v(\d+\.\d+\.\d+)`)
	attrRE    = regexp.MustCompile(`\b(?:realm|row)\.(\w+)`)
	heading2p = regexp.MustCompile(`(?m)^##+ (.+)$`)
)

func readGuide(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(guidePath)
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(b), "\r\n", "\n")
}

// formatNames is every name the reference's tables give a part of the mod
// format, with the IDs of the units, the region types and the attack kinds.
func formatNames() []string {
	out := append(regionIDs(), kindNames()...)
	for _, k := range kindNames() {
		family, _, _ := strings.Cut(k, ".") // the guide writes of "the sabre kinds"
		out = append(out, family)
	}
	for _, g := range game.MilitaryGoods {
		out = append(out, g.ID)
	}
	lines := strings.Split(referenceBody(), "\n")
	walkPage(lines, func(i int, _ string, row bool) {
		if !row {
			return
		}
		for _, m := range spanRE.FindAllStringSubmatch(tableCells(lines[i])[0], -1) {
			name, _, _ := strings.Cut(m[1], "(")
			out = append(out, name)
		}
	})
	return out
}

// spanName is the part of the mod format a code span names, or "" when it
// names none: `[sdi]` and `[attacks.<kind>.target]` name their table,
// `capture_from_stock = 1` its key and `realm.pref("<id>")` its field.
func spanName(span string) string {
	span = strings.Join(strings.Fields(span), " ")
	table := strings.HasPrefix(span, "[") && strings.HasSuffix(span, "]")
	if table {
		span = strings.Trim(span, "[]")
	}
	span, _, _ = strings.Cut(span, " = ")
	span, _, _ = strings.Cut(span, "(")
	for _, arg := range []string{"realm.", "row."} {
		span = strings.TrimPrefix(span, arg)
	}
	if !nameRE.MatchString(span) || fileRE.MatchString(span) || blankRE.ReplaceAllString(span, "") == "" {
		return ""
	}
	if table {
		span, _, _ = strings.Cut(span, ".")
	}
	return span
}

func TestGuideNamesOnlyWhatTheFormatHas(t *testing.T) {
	names := formatNames()
	known := func(name string) bool {
		if slices.Contains(names, name) {
			return true
		}
		if !blankRE.MatchString(name) {
			return false
		}
		// `capture_*` and `kill_<unit>` stand for several keys.
		var parts []string
		for _, p := range blankRE.Split(name, -1) {
			parts = append(parts, regexp.QuoteMeta(p))
		}
		return slices.ContainsFunc(names, regexp.MustCompile("^"+strings.Join(parts, ".+")+"$").MatchString)
	}
	guide := readGuide(t)
	checked := 0
	for _, m := range spanRE.FindAllStringSubmatch(fenceRE.ReplaceAllString(guide, ""), -1) {
		name := spanName(m[1])
		if name == "" || slices.Contains(guideWords, name) {
			continue
		}
		checked++
		if !known(name) {
			t.Errorf("docs/mods.md names `%s`, which is not in the mod format (a word that is not part of it goes in guideWords)", m[1])
		}
	}
	for _, f := range fenceRE.FindAllStringSubmatch(guide, -1) {
		if f[1] != "python" {
			continue
		}
		for _, m := range attrRE.FindAllStringSubmatch(f[2], -1) {
			checked++
			if !known(m[1]) {
				t.Errorf("a script in docs/mods.md reads .%s, which scripts are not given", m[1])
			}
		}
	}
	if checked < 100 {
		t.Errorf("only %d names were checked; the guide's code spans are not being read", checked)
	}
}

// Every example in the guide must be one the game accepts.
func TestGuideExamplesLoad(t *testing.T) {
	var whole, declared, figures, scripts []string
	for _, f := range fenceRE.FindAllStringSubmatch(readGuide(t), -1) {
		switch body := f[2]; {
		case f[1] == "python":
			scripts = append(scripts, body)
		case f[1] != "toml":
		case strings.HasPrefix(body, "name = "):
			whole = append(whole, body)
		case strings.HasPrefix(body, "[options.") || strings.HasPrefix(body, "[prefs."):
			declared = append(declared, body)
		default:
			figures = append(figures, body)
		}
	}
	if len(whole) == 0 || len(declared) == 0 || len(figures) == 0 || len(scripts) == 0 {
		t.Fatalf("found %d mod.toml, %d option, %d values.toml and %d script examples, want some of each",
			len(whole), len(declared), len(figures), len(scripts))
	}
	check := func(name, body string, files map[string]string) {
		t.Helper()
		data := t.TempDir()
		writeMod(t, data, name, files)
		if _, _, err := Check(filepath.Join(data, "mods", name)); err != nil {
			t.Errorf("an example in docs/mods.md is refused: %v\n%s", err, body)
		}
	}
	for _, body := range whole {
		name := regexp.MustCompile(`name = "([^"]+)"`).FindStringSubmatch(body)[1]
		check(name, body, map[string]string{ManifestFile: body, ValuesFile: ""})
	}
	manifest := optionManifest("guide", strings.Join(declared, "\n"))
	for _, body := range figures {
		check("guide", body, map[string]string{ManifestFile: manifest, ValuesFile: body})
	}
	for _, body := range scripts {
		file := PiratesFile
		if strings.HasPrefix(body, "def region") {
			file = "regions/desert.star"
		}
		check("guide", body, map[string]string{ManifestFile: manifest, ValuesFile: "", file: body})
	}
}

// What the reference marks as added in a release, the guide marks too where it
// describes it: in the same paragraph, or under the heading of its section.
func TestGuideMarksWhatIsNew(t *testing.T) {
	type section struct{ heading, text, since string }
	guide := fenceRE.ReplaceAllString(readGuide(t), "")
	var sections []section
	at := heading2p.FindAllStringSubmatchIndex(guide, -1)
	for i, h := range at {
		end := len(guide)
		if i+1 < len(at) {
			end = at[i+1][0]
		}
		s := section{heading: guide[h[2]:h[3]], text: strings.TrimSpace(guide[h[1]:end])}
		if first, _, _ := strings.Cut(s.text, "\n"); strings.HasPrefix(first, "*Since ") {
			if m := sinceRE.FindStringSubmatch(first); m != nil {
				s.since = m[1]
			}
		}
		sections = append(sections, s)
	}
	names := func(text, key string) bool {
		return slices.ContainsFunc(spanRE.FindAllStringSubmatch(text, -1),
			func(m []string) bool { return spanName(m[1]) == key })
	}
	marked := func(s section, key, version string) bool {
		return s.since == version || slices.ContainsFunc(strings.Split(s.text, "\n\n"), func(p string) bool {
			return names(p, key) && strings.Contains(strings.ToLower(p), "since v"+version)
		})
	}
	for id, notes := range since {
		heading, cell, isRow := strings.Cut(id, "|")
		for _, n := range notes {
			if n.note != "" || n.wording {
				continue
			}
			if !isRow {
				for _, s := range sections {
					if s.heading == heading && s.since != n.version {
						t.Errorf("docs/mods.md, %q: the reference says since v%s; put *Since v%s.* under the heading", heading, n.version, n.version)
					}
				}
				continue
			}
			key := strings.Trim(cell, "`")
			var in []section
			for _, s := range sections {
				if names(s.text, key) {
					in = append(in, s)
				}
			}
			if len(in) > 0 && !slices.ContainsFunc(in, func(s section) bool { return marked(s, key, n.version) }) {
				t.Errorf("docs/mods.md names `%s` and does not say it is new since v%s", key, n.version)
			}
		}
	}
	for _, s := range sections {
		notes, ok := since[s.heading]
		if s.since != "" && ok && !slices.ContainsFunc(notes, func(n sinceNote) bool { return n.version == s.since }) {
			t.Errorf("docs/mods.md, %q is marked since v%s; the reference says otherwise", s.heading, s.since)
		}
	}
}
