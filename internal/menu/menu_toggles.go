package menu

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/andy5995/immortal-barons/internal/i18n"
	"github.com/andy5995/immortal-barons/internal/session"
)

// menu_toggles.go — menu rows that show a setting and change it in place.

// toggle flips a bool preference and redraws (its label shows the state). The
// flip runs inside a transaction: the preferences live on the World, so a door
// node must read-modify-write them against fresh state and persist the change —
// an unlocked flip would be lost on the next reload. (The pointer stays valid
// across reloads because the World is reloaded in place; only *Empire pointers
// rebind.)
func toggle(get func(*ctx) *bool) Action {
	return func(_ session.Session, g *ctx) Result {
		g.With(func() {
			p := get(g)
			*p = !*p
		})
		return Stay
	}
}

// itemLabelWidth is the label field inside a two-column cell: the cell is
// cellWidth and the "  (K) " prefix takes 6, leaving 28, of which the last is
// the gap before the next cell. BRE lays its own out the same way, one column
// narrower on each side because it does not indent (docs/dev/bre-screens.md).
const itemLabelWidth = 27

// withPrice renders an item that carries its own price, the way BRE draws
// Terrorist Ops on the InterPlanetary menu — `(2) Terrorist Ops       570,304`
// — with the name at the left of the cell and the figure hard against its right
// edge. A label and figure too wide to fit keep one space between them and push
// the cell wider rather than being clipped.
func withPrice(name string, price func(*ctx) int64) func(*ctx) string {
	return func(g *ctx) string {
		lang := playerLang(g)
		label, fig := i18n.T(lang, name), formatGold(price(g), lang)
		pad := itemLabelWidth - utf8.RuneCountInString(label) - utf8.RuneCountInString(fig)
		if pad < 1 {
			pad = 1
		}
		return label + strings.Repeat(" ", pad) + fig
	}
}

// toggleRow is one Yes/No line of a group that shares a single value column.
// The group is rendered together (toggleItems) rather than row by row, because
// where that column falls depends on the WIDEST label in the caller's language,
// which no row can know on its own.
type toggleRow struct {
	Key  rune
	Name string
	Get  func(*ctx) *bool
	// Invert shows Yes when the stored flag is false.
	Invert bool
	// Value and Step replace Get on a row with more than two settings: what it
	// shows, and what choosing it changes.
	Value func(*ctx) string
	Step  func(*ctx)
}

// toggleItems turns a group of Yes/No rows into menu items whose values line up
// with each other. The accessor is written once per row and used for both the
// label and the toggle.
func toggleItems(rows []toggleRow, extra ...func(*ctx) []string) []Item {
	group := make([]string, len(rows))
	for i, r := range rows {
		group[i] = r.Name
	}
	items := make([]Item, 0, len(rows))
	for _, r := range rows {
		if r.Value != nil {
			items = append(items, Item{Key: r.Key, LabelFn: valueRow(group, joinLabels(extra), r.Name, true, r.Value),
				Do: func(_ session.Session, g *ctx) Result {
					g.With(func() { r.Step(g) })
					return Stay
				}})
			continue
		}
		shown := r.Get
		if r.Invert {
			shown = func(g *ctx) *bool { v := !*r.Get(g); return &v }
		}
		items = append(items, Item{Key: r.Key, LabelFn: onOffRow(group, joinLabels(extra), r.Name, true, shown), Do: toggle(r.Get)})
	}
	return items
}

// toggleLabelMin is the label field BRE leaves before a Yes/No column, measured
// from a live Preferences capture. It is a FLOOR, not the width: English fits
// inside it (27 columns at the longest) but a translation need not, and a fixed
// 28 pushed the value a column right on the two Dutch labels that run to 29 and
// four columns right on the German one at 32 — so the column came out ragged in
// every language except the one it was measured in.
const toggleLabelMin = 28

// toggleLabelWidth is the label field a group of Yes/No rows shares: BRE's own
// width, widened to fit the longest label once translated.
func toggleLabelWidth(lang string, group []string) int {
	w := toggleLabelMin
	for _, n := range group {
		if c := utf8.RuneCountInString(i18n.T(lang, n)); c > w {
			w = c
		}
	}
	return w
}

// toggleValueWidth is the Yes/No column itself, which is not 3 in every
// language: German answers "Nein" and Dutch "Nee". Taken from the pair rather
// than from either word, so the two align with each other whichever is showing.
func toggleValueWidth(lang string) int {
	w := 0
	for _, s := range []string{toggleYes, toggleNo} {
		if c := utf8.RuneCountInString(i18n.T(lang, s)); c > w {
			w = c
		}
	}
	return w
}

// The two answers, as msgids. Named so the renderer and the width agree on
// exactly which strings are being measured.
const (
	toggleYes = "Yes"
	toggleNo  = "No"
)

// joinLabels is the labels of every func in fs, or nil when there are none.
func joinLabels(fs []func(*ctx) []string) func(*ctx) []string {
	if len(fs) == 0 {
		return nil
	}
	return func(g *ctx) []string {
		var out []string
		for _, f := range fs {
			out = append(out, f(g)...)
		}
		return out
	}
}

// onOffRow renders one Yes/No row. extra names labels that are not in group
// but share its value column (a mod's preferences), and are measured as
// written. translate is false for a label that is a mod's own text.
func onOffRow(group []string, extra func(*ctx) []string, name string, translate bool, get func(*ctx) *bool) func(*ctx) string {
	// BRE shows a bare, right-aligned Yes/No (no brackets), verified against a
	// live Preferences capture. The words are translated -- they are prose the
	// player reads, not a key they type; the row is chosen by its number.
	return valueRow(group, extra, name, translate, func(g *ctx) string {
		state := toggleNo
		if *get(g) {
			state = toggleYes
		}
		return i18n.T(playerLang(g), state)
	})
}

// autoDeconValue is the limit the Auto-Pay Decon row shows, or Off (#395).
func autoDeconValue(g *ctx) string {
	if pct := g.prefs().AutoDeconPct; pct > 0 {
		return fmt.Sprintf("%d%%", pct)
	}
	return i18n.T(playerLang(g), "Off")
}

// valueRow renders one row of a Yes/No group whose value is whatever get says,
// in the group's own columns.
func valueRow(group []string, extra func(*ctx) []string, name string, translate bool, get func(*ctx) string) func(*ctx) string {
	return func(g *ctx) string {
		lang := playerLang(g)
		label, value := name, get(g)
		if translate {
			label = i18n.T(lang, name)
		}
		width := toggleLabelWidth(lang, group)
		if extra != nil {
			for _, n := range extra(g) {
				width = max(width, utf8.RuneCountInString(n))
			}
		}
		pad := width - utf8.RuneCountInString(label) + 1
		if pad < 1 {
			pad = 1
		}
		vpad := toggleValueWidth(lang) - utf8.RuneCountInString(value)
		if vpad < 0 {
			vpad = 0
		}
		return label + strings.Repeat(" ", pad+vpad) + value
	}
}
