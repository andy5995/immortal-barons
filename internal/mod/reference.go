package mod

import (
	"fmt"
	"slices"
	"strings"

	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/numfmt"
)

// This file writes docs/mod-reference.md: every key a mod may set and every
// value a script is given. The key tables are the ones the reader uses
// (unitFields, game.HQFields, game.RegionFields), so a key added there appears
// in the page, and TestModReferenceIsCurrent fails until the page is rewritten.
// The tables below it (manifestKeys, optionKeys, the script fields) are the
// parts of the format that live in struct tags and Starlark builders instead;
// reference_test.go checks each against the code that reads or builds it.

// docKey is one row of a keys table.
type docKey struct{ key, desc, limits string }

// manifestKeys are the keys of mod.toml, in the order the page lists them.
var manifestKeys = []docKey{
	{"name", "The mod's name. It must match the folder's name, which may use lowercase letters, digits, `-` and `_`, and must start with a letter or digit. `config.json` lists a mod by it.", "required"},
	{"version", "The mod's own version, for its author to change as they like.", "required"},
	{"mod_api", fmt.Sprintf("The version of the mod format the mod was written for. It is a string, `\"major.minor\"`, and this game reads `mod_api = \"%s\"`. See [Mod format versions](mods.md#mod-format-versions).", ModAPI), "required"},
	{"license", "How others may use and share the mod, as an [SPDX identifier](https://spdx.org/licenses/). `-check-mod` prints it.", "required"},
	{"label", "The name the Game Setup screen shows. Blank shows `name`.", "optional"},
	{"description", fmt.Sprintf("A line saying what the mod does, shown under its name on the Game Setup screen. At most %d characters.", MaxModDescription), "optional"},
	{"options", "The [`[options.<id>]`](#options) tables the sysop may set at a reset.", "optional"},
	{"prefs", fmt.Sprintf("The [`[prefs.<id>]`](#player-preferences) tables, yes/no choices each player makes for their own realm and the mod's scripts read. At most %d per mod and %d across the mods in a game.", MaxPrefs, MaxWorldPrefs), "optional"},
}

// prefKeys are the fields of a [prefs.<id>] table.
var prefKeys = []docKey{
	{"label", fmt.Sprintf("The name on the player's Preferences menu, at most %d characters. It is shown as written, not translated.", MaxPrefLabel), "required"},
	{"description", fmt.Sprintf("A line saying what the preference changes, shown under the Preferences menu. At most %d characters.", MaxPrefDescription), "optional"},
	{"default", "What a player who has made no choice gets: `true` or `false`.", "required"},
}

// optionKeys are the fields of an [options.<id>] table.
var optionKeys = []docKey{
	{"type", "`number` or `bool`.", "required"},
	{"label", "The short name shown in the settings editors, `-check-mod` and Game Setup.", "required"},
	{"description", fmt.Sprintf("A line saying what the option changes. At most %d characters.", MaxOptionDescription), "optional"},
	{"default", "The value used when the sysop makes no choice. A number is a whole number. A bool is `true` or `false`; `0` and `1` are refused.", "required"},
	{"min", "Lowest value a number option may take.", "required for a number, refused for a bool"},
	{"max", "Highest value a number option may take.", "required for a number, refused for a bool"},
}

// valuesSections are the top-level tables of values.toml.
var valuesSections = []docKey{
	{"units", "One `[units.<id>]` table per unit. List only what changes.", ""},
	{"hq", "The one `[hq]` table.", ""},
	{"combat", "The one `[combat]` table.", ""},
	{"missiles", "The one `[missiles]` table.", ""},
	{"sdi", "The one `[sdi]` table.", ""},
	{"pirates", "The one `[pirates]` table.", ""},
	{"regions", "One `[regions.<id>]` table per region type.", ""},
	{"attacks", "One `[attacks.<kind>.target]` and one `[attacks.<kind>.attacker]` table per kind of attack.", ""},
	{"when", "`[when.<option>.units.<id>]`, `[when.<option>.hq]`, `[when.<option>.combat]`, `[when.<option>.missiles]`, `[when.<option>.sdi]`, `[when.<option>.pirates]`, `[when.<option>.regions.<id>]` and `[when.<option>.attacks.<kind>.<side>]`: the same tables, applied only when the bool option `<option>` is true. Read after the plain values, so they override them.", ""},
}

func kindNames() []string {
	var out []string
	for _, k := range game.EffectKinds() {
		out = append(out, string(k))
	}
	return out
}

func codeList(items []string) string {
	q := make([]string, len(items))
	for i, s := range items {
		q[i] = "`" + s + "`"
	}
	return strings.Join(q, ", ")
}

func writeKeyTable(b *strings.Builder, keyHead, limitHead string, rows []docKey) {
	if limitHead == "" {
		fmt.Fprintf(b, "| %s | Meaning |\n| --- | --- |\n", keyHead)
		for _, r := range rows {
			fmt.Fprintf(b, "| `%s` | %s |\n", r.key, r.desc)
		}
		b.WriteString("\n")
		return
	}
	fmt.Fprintf(b, "| %s | Meaning | %s |\n| --- | --- | --- |\n", keyHead, limitHead)
	for _, r := range rows {
		fmt.Fprintf(b, "| `%s` | %s | %s |\n", r.key, r.desc, r.limits)
	}
	b.WriteString("\n")
}

func hqLimits(f game.HQField) string {
	switch f.Key {
	case "price_cap":
		return "`price_base` to " + numfmt.Comma(int(f.Max))
	case "price_cap_jitter":
		return "0 to one less than `price_cap`"
	}
	return numfmt.Comma(int(f.Min)) + " to " + numfmt.Comma(int(f.Max))
}

// sinceNote is one release's change to a part of the mod API.
type sinceNote struct {
	version string
	// note says what changed on a part that was already there, as the end of
	// a sentence starting "Since vX.Y.Z, ". Empty marks the part as added.
	note string
	// wording marks a rewording that changes nothing a mod may do. It prints
	// nothing and is removed at the next release.
	wording bool
}

// since records the release that added or widened each part of the mod API, so
// an author whose league has boards on an older release can see what those
// boards will refuse. A key is "<heading>|<first cell>" for one table row, or
// "<heading>" for a whole section; a heading's second and later tables are
// "<heading>#2|<first cell>" and so on, since their first cells can repeat the
// first table's. TestReferenceMarksWhatIsNew fails when a row
// that is new or reworded since the last release
// (testdata/mod-reference-last-release.md) has no entry for the release in
// development, and TestModAPIMinorFollowsSince fails when such a release has
// not raised ModAPI's minor. A change that could make a mod which worked
// before fail to load or run raises its major instead.
var since = map[string][]sinceNote{
	"values.toml|`missiles`":    {{version: "0.3.1"}},
	"values.toml|`when`":        {{version: "0.3.1", note: "it may hold `[when.<option>.missiles]`."}, {version: "0.3.2", note: "it may hold `[when.<option>.sdi]`."}},
	"Missiles":                  {{version: "0.3.1"}},
	"values.toml|`sdi`":         {{version: "0.3.2"}},
	"SDI":                       {{version: "0.3.2"}},
	"Regions|`spread`":          {{version: "0.3.2"}},
	"Attacks|`capture_regions`": {{version: "0.3.2", note: "the `target` table of the `ip.nuclear`, `ip.chemical` and `sabre.*` kinds may set it."}},
	"values.toml|`attacks`":     {{version: "0.3.2", note: "the `ip.nuclear`, `ip.chemical` and `sabre.*` kinds may have an `attacker` table."}},
	"mod.toml|`description`":    {{version: "0.3.2", note: "it has a length limit."}},
	"Options|`description`":     {{version: "0.3.2", note: "it has a length limit."}},
	"Region script#2|`spread`":  {{version: "0.3.2"}},
	"mod.toml|`mod_api`":        {{version: "0.3.1", note: "it has a minor version, written `mod_api = \"1.1\"`; a whole number is the major alone."}, {version: "0.3.2", wording: true}},
}

// Reference is the text of docs/mod-reference.md.
func Reference() string { return markSince(referenceBody()) }

// pageHeading is the text of a Markdown heading line.
func pageHeading(line string) (string, bool) {
	if !strings.HasPrefix(line, "#") {
		return "", false
	}
	return strings.TrimSpace(strings.TrimLeft(line, "#")), true
}

// isTableHead reports whether line i is a table's header row: the one above
// its "| ---" line.
func isTableHead(lines []string, i int) bool {
	return strings.HasPrefix(lines[i], "| ") && i+1 < len(lines) && strings.HasPrefix(lines[i+1], "| ---")
}

// tableCells splits a table row into its trimmed cells.
func tableCells(line string) []string {
	parts := strings.Split(strings.TrimSpace(line), "|")
	cells := parts[1 : len(parts)-1]
	for i := range cells {
		cells[i] = strings.TrimSpace(cells[i])
	}
	return cells
}

// rowKey is the first cell of a table body row.
func rowKey(lines []string, i int) (string, bool) {
	l := lines[i]
	if !strings.HasPrefix(l, "| ") || strings.HasPrefix(l, "| ---") || isTableHead(lines, i) {
		return "", false
	}
	return tableCells(l)[0], true
}

// walkPage calls fn for each heading and each table row of a reference page,
// with the id a since entry names it by and whether it is a row. A table's
// header row comes first, with id "".
func walkPage(lines []string, fn func(i int, id string, row bool)) {
	heading, table := "", 0
	for i, l := range lines {
		if h, ok := pageHeading(l); ok {
			heading, table = h, 0
			fn(i, h, false)
			continue
		}
		if isTableHead(lines, i) {
			table++
			fn(i, "", false)
			continue
		}
		if k, ok := rowKey(lines, i); ok {
			id := heading
			if table > 1 {
				id += fmt.Sprintf("#%d", table)
			}
			fn(i, id+"|"+k, true)
		}
	}
}

// markSince writes each since entry into the page: an addition after a row's
// key or under a heading, a change at the end of a row's Meaning cell or under
// a heading.
func markSince(page string) string {
	lines := strings.Split(page, "\n")
	extra := map[int][]string{}
	meaning := 1
	walkPage(lines, func(i int, id string, row bool) {
		if id == "" {
			meaning = max(slices.Index(tableCells(lines[i]), "Meaning"), 1)
			return
		}
		var cells []string
		if row {
			cells = tableCells(lines[i])
		}
		for _, n := range since[id] {
			switch {
			case n.wording:
			case !row && n.note == "":
				extra[i] = append(extra[i], "", "*Since v"+n.version+".*")
			case !row:
				extra[i] = append(extra[i], "", "*Since v"+n.version+", "+n.note+"*")
			case n.note == "":
				cells[0] += " *(since v" + n.version + ")*"
			default:
				cells[meaning] += " *Since v" + n.version + ", " + n.note + "*"
			}
		}
		if row && len(since[id]) > 0 {
			lines[i] = "| " + strings.Join(cells, " | ") + " |"
		}
	})
	out := make([]string, 0, len(lines))
	for i, l := range lines {
		out = append(out, l)
		out = append(out, extra[i]...)
	}
	return strings.Join(out, "\n")
}

func referenceBody() string {
	var b strings.Builder
	b.WriteString(`# Mod Reference

This page is written by the game's code: every key, limit and script value
below is read from the tables the game itself uses. It is for the sysop or
author who writes a mod. [Mods](mods.md) explains how a mod works; this page
lists what it may say.

`)

	b.WriteString("## mod.toml\n\n")
	writeKeyTable(&b, "Key", "Needed", manifestKeys)

	b.WriteString("### Options\n\nEach `[options.<id>]` table takes these fields. See [Options](mods.md#options).\n\n")
	writeKeyTable(&b, "Field", "Needed", optionKeys)

	b.WriteString("### Player preferences\n\nEach `[prefs.<id>]` table takes these fields. See [Player preferences](mods.md#player-preferences).\n\n")
	writeKeyTable(&b, "Field", "Needed", prefKeys)

	b.WriteString("## values.toml\n\nThese are the tables a `values.toml` may hold. Any other table or key is an error.\n\n")
	writeKeyTable(&b, "Table", "", valuesSections)

	var ids []string
	for _, g := range game.MilitaryGoods {
		ids = append(ids, g.ID)
	}
	b.WriteString("### Units\n\nThe units are " + codeList(ids) + ". Each `[units.<id>]` table takes these keys.\n\n")
	var rows []docKey
	for _, f := range unitFields {
		rows = append(rows, docKey{f.key, f.desc, f.limits})
	}
	writeKeyTable(&b, "Key", "Limits", rows)

	b.WriteString("### HeadQuarters\n\nThe `[hq]` table takes these keys.\n\n")
	rows = nil
	for _, f := range game.HQFields {
		rows = append(rows, docKey{f.Key, f.Desc, hqLimits(f)})
	}
	writeKeyTable(&b, "Key", "Limits", rows)

	b.WriteString("### Combat\n\nThe `[combat]` table redefines what the sysop's Attack Rewards and Attack Damage levels mean, and what a winning same-planet attack pays. The sysop still chooses the level. Every key is a whole number. `capture_*` and `ip_capture_*` are percents of the defender's regions by Attack Rewards level, for a same-planet and an interplanetary attack. An interplanetary share is then scaled by the attack's type and, for an individual strike, doubled. `retreat_*` are percents of a side's own force it loses before it breaks off a same-planet battle, by Attack Damage level; an interplanetary battle's loss stays the attack type's own rate rescaled by the level.\n\n")
	rows = nil
	for _, f := range game.CombatFields {
		rows = append(rows, docKey{f.Key, f.Desc, numfmt.Comma(int(f.Min)) + " to " + numfmt.Comma(int(f.Max))})
	}
	writeKeyTable(&b, "Key", "Limits", rows)

	fmt.Fprintf(&b, "### Missiles\n\nThe `[missiles]` table sets what each missile costs and how often it misfires: the nuclear, chemical and biological missiles fired on the same planet, and the nuclear (`ip_nuclear_*`) and chemical (`ip_chemical_*`) missiles sent to another planet. What a missile does when it lands is set in [`[attacks]`](#attacks). Every key is a whole number. A price is in gold, and a missile priced by more than one count costs the sum. A misfire is `*_misfire_chance` faces of a `*_misfire_out_of`-sided die: the gold is spent, the target is untouched, both realms are told and the news of the planet that fired it reports the failure. The same-planet missiles never misfire in the base game. An arriving missile misfires %d time in %d on the receiving board; the S3-Sabre keeps that roll and its price whatever is set here.\n\n", game.MissileMisfireChance, game.MissileMisfireOdds)
	rows = nil
	for _, f := range game.MissileFields {
		limits := numfmt.Comma(int(f.Min)) + " to " + numfmt.Comma(int(f.Max))
		if f.Paired {
			limits = "0 to `" + strings.TrimSuffix(f.Key, "chance") + "out_of`"
		}
		rows = append(rows, docKey{f.Key, f.Desc, limits})
	}
	writeKeyTable(&b, "Key", "Limits", rows)

	b.WriteString("### SDI\n\nThe `[sdi]` table sets the SDI program: what it costs to keep, how much gold it takes in a turn, the strength that gold buys, and what the strength does to an attack or a missile arriving from another planet. Every key is a whole number. The strength is worked out from the funding whenever the game needs it, so a change here applies at once to programs already funded. The target's SDI does not affect a Group Attack or anything fired on the same planet.\n\n")
	rows = nil
	for _, f := range game.SDIFields {
		limits := numfmt.Comma(f.Min) + " to " + numfmt.Comma(f.Max)
		switch f.Key {
		case "allowance_min":
			limits = "`funding_step` to " + numfmt.Comma(f.Max)
		case "allowance_max":
			limits = "`allowance_min` to " + numfmt.Comma(f.Max)
		}
		rows = append(rows, docKey{f.Key, f.Desc, limits})
	}
	writeKeyTable(&b, "Key", "Limits", rows)

	b.WriteString("### Pirates\n\nThe `[pirates]` table changes what a pirate raid does, what a faction holds and starts with, and what a player's attack on a faction costs and wins. Every key but `names` is a whole number. These figures are in force on the board that resolves the raid or the attack, and a league plays one mod set. Which raids happen is the [pirate script](#pirate-script)'s business; with no script, `raid_chance_*` decide it.\n\n")
	rows = nil
	for _, f := range game.PirateFields {
		rows = append(rows, docKey{f.Key, f.Desc, numfmt.Comma(f.Min) + " to " + numfmt.Comma(f.Max)})
	}
	rows = append(rows, docKey{"names", fmt.Sprintf("The nine faction names, in slot order, as a list of text. They are only shown on screens: colors and rules go by slot. Each is 1 to %d characters a CP437 door can show, with no control or format characters, no space at either end, and none repeated.", game.ModPirateNameMax), "exactly 9 names"})
	writeKeyTable(&b, "Key", "Limits", rows)

	b.WriteString("### Regions\n\nThe region types are " + codeList(regionIDs()) + ". Each `[regions.<id>]` table takes these keys, all whole numbers. Every type takes every key. Waste is ruined land: it may change only the keys marked in the last column, and every other key must stay 0. `spread` is the other way round: only waste may set it.\n\n")
	b.WriteString("| Key | Meaning | Limits | Waste |\n| --- | --- | --- | --- |\n")
	for _, f := range game.RegionFields {
		waste := "must be 0"
		switch f.Waste {
		case game.WasteMay:
			waste = "may change"
		case game.WasteOnly:
			waste = "may change; every other type must leave it 0"
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s to %s | %s |\n", f.Key, f.Desc, numfmt.Comma(f.Min), numfmt.Comma(f.Max), waste)
	}
	b.WriteString("\n")

	b.WriteString("### Attacks\n\nThe kinds of attack are " + codeList(kindNames()) + ". Each kind has two tables. `[attacks.<kind>.target]` is what the attack does to the realm it hits. `[attacks.<kind>.attacker]` is what it does back to the realm that launched it, and is empty in the base game. The target's effects are applied first. Each table takes these keys, in the order they are applied; list only what changes. The two `conventional` kinds do not replace the same-planet attack's battle, its capture or its losses, whose figures are set in `[combat]`: they add to it, `conventional.won` when the attacker wins and `conventional.lost` when it is repelled, and are empty in the base game. The `ip.attack.won` and `ip.attack.lost` kinds add to an interplanetary attack of any type, Group Attack included, that fought a battle; the resolver's battle, capture and losses are not set here; `[combat]` changes the capture share. The `target` table runs on the defending board after the battle, and a `capture_regions` there is carried home with the battle's own. The `attacker` table runs on the attacker's board when the result comes home, on each realm of that board that contributed, as if it had attacked alone; it cannot `capture_regions`. The one part of an `ip.attack` `attacker` table that runs on the defending board is its unit capture, since that is where the arriving force is. The `ip.nuclear`, `ip.chemical` and `sabre.*` kinds are missiles that arrive from another board. The `target` table runs on the board the missile lands on, and the regions its `capture_regions` takes are carried home to the realm that fired. The `attacker` table runs on that realm's board when the result comes home, and only for a missile that landed; it cannot `capture_regions`.\n\n")
	b.WriteString("A key marked as a percent takes a whole number, a flat percent, or `[pct, up, down]`: the percent drawn as `pct + Random(up) - Random(down)` and held to 0 to 100. A draw is made only when `up` or `down` is above 0. The `waste`, `destroy` and `capture_regions` percents are all of the regions the realm held before the attack. Every `pct`, `up` and `down` is 0 to " + fmt.Sprint(game.ModAttackPctMax) + ". `morale` and `support` take `[num, den]`, with `den` 1 to " + numfmt.Comma(game.ModAttackDenMax) + " and `num` 0 to `den`. In the attacker's table, `capture_regions` gives the target that share of the attacker's regions. The `capture_<unit>` and `capture_random` keys give the other side that share of the military units still alive after the battle's kills, and only the four battle kinds (`conventional.won`, `conventional.lost`, `ip.attack.won`, `ip.attack.lost`) may set them or `capture_from_stock`. An attack sends no turrets, and only an interplanetary one sends carriers, so an `attacker` table cannot capture turrets, or carriers on `conventional.won` or `conventional.lost`. On an interplanetary win the captured units travel home with the result and are shared among the contributors like the regions.\n\n")
	rows = nil
	for _, f := range game.AttackFields {
		limits := "percent"
		switch {
		case f.Fraction != nil:
			limits = "`[num, den]`"
		case f.Whole != nil:
			limits = "0 or 1"
		case f.Points:
			limits = "points"
		}
		rows = append(rows, docKey{f.Key, f.Desc, limits})
	}
	writeKeyTable(&b, "Key", "Form", rows)

	writeScripts(&b)
	return b.String()
}
