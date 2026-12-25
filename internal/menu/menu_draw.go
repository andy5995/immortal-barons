package menu

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/andy5995/immortal-barons/internal/ansi"
	"github.com/andy5995/immortal-barons/internal/i18n"
	"github.com/andy5995/immortal-barons/internal/session"
)

// menu_draw.go — drawing a menu's box: its rules, title and columns.

// ruleWidth is the menu's declared decoration-rule width: its Width override, or
// the default full rule width. It is a FLOOR — see fitWidth.
func (m *Menu) ruleWidth() int {
	if m.Width > 0 {
		return m.Width
	}
	return len([]rune(rule))
}

// fitWidth is the width the rules are actually drawn at: the declared width, or
// the widest line of the menu's own body when that is wider.
//
// A declared Width is a floor and never a ceiling, because a menu's content is
// not fixed. Every label goes through the catalogs, and a translation is
// routinely longer than the English it came from — the System menu measured
// exactly 59 in English, which is what its Width was set to, and ran 64 in German
// and Russian, so its box was five columns short of the items inside it. Two
// more menus overran their own rule in English alone. Sizing to the body cannot
// go stale as the catalogs fill, where a measured constant goes stale the day
// someone translates one more label.
//
// The floor is what keeps a box BRE's own size where a capture settled it: the
// original sizes each box to its content too, so the two agree until IB's
// content is the wider of the pair, which is the only case that has to move.
func (m *Menu) fitWidth(body *strings.Builder) int {
	w := m.ruleWidth()
	for _, ln := range strings.Split(body.String(), "\n") {
		if n := visibleLen(ln); n > w {
			w = n
		}
	}
	return w
}

// visibleLen is a rendered line's width in columns, ignoring the ANSI escapes in
// it and any trailing padding a column layout left on it.
func visibleLen(line string) int {
	n, esc := 0, false
	for _, r := range strings.TrimRight(line, " \r") {
		switch {
		case esc:
			// A CSI sequence ends at its final byte; the private/parameter bytes
			// in between are all below '@'.
			if r >= '@' && r != '[' {
				esc = false
			}
		case r == 0x1b:
			esc = true
		default:
			n++
		}
	}
	return n
}

// The rule helpers from here on (rule, insetRule, rule75, InsetRule,
// closingRule, titleRule and fadeSides) are text-mode art: before
// changing their glyphs or colors, read .claude/skills/ansi-artwork.

// 62 columns wide, matching BRE's main menu rules (from a live capture).
const rule = "──────────────────────────────────────────────────────────────"

// insetRule draws BRE's inset section divider (live capture) at a given width: a
// double-line (═) segment set into a single-line rule — 5 single, `double`
// double, then single to `width`. The two runs are not fixed across screens:
// Relations is 75 wide with 15 double, Alliance Strength 51 with 10.
func insetRule(width, double int) string {
	return strings.Repeat("─", 5) + strings.Repeat("═", double) +
		strings.Repeat("─", width-5-double)
}

// rule75 is BRE's 75-column inset rule — 5 `─`, 15 `═`, 55 `─`
// (docs/dev/bre-screens.md) — in the accent color of the screen drawing it.
//
// BRE serves every screen that wants it from one routine, and so does this: the
// scores board, the -*Relations*- roster, the recipient picker, the planet list,
// Travel Times, the turn's income lines and the End of Turn Statistics. Each had
// declared the pair itself, and they had already drifted once — the scores rule
// was a plain 72, BRE's heading width rather than its rule.
//
// It is NOT a house width to reach for. BRE sizes every other box to its own
// content — its captures run 23 to 76 columns — so a new screen takes its width
// from its own capture, not from here.
func rule75(accent string) string {
	return accent + insetRule(rule75Width, rule75Double) + ansi.Reset
}

const (
	rule75Width  = 75
	rule75Double = 15
)

// InsetRule is that divider at the menu rule's width. BRE uses it broadly —
// around the Macro Editor list, and as a full-width divider on the income,
// status, and end-of-turn screens — not just one screen. IB currently uses it to
// frame the Macro Editor.
var InsetRule = insetRule(len([]rune(rule)), 15)

// dimAccent maps each bright menu accent to its normal-intensity twin. BRE draws
// the rule dashes and the item parentheses in the normal color and reserves the
// bright color for the bracketed key characters (live capture). Red and blue
// have no twin here, so their menus draw rules and parentheses bright: on the
// VGA palette `31` red is 2.7:1 on black and `34` blue 1.6:1, under the 3:1 a
// border needs (docs/dev/bre-screens.md, "Per-menu accent color").
var dimAccent = map[string]string{
	ansi.FgBrightGreen:   ansi.FgGreen,
	ansi.FgBrightYellow:  ansi.FgYellow,
	ansi.FgBrightMagenta: ansi.FgMagenta,
	ansi.FgBrightCyan:    ansi.FgCyan,
	ansi.FgBrightWhite:   ansi.FgWhite,
}

// closingRule is the rule that closes a menu box: the accent in its dim form,
// at the box's width, fading like titleRule to a dot in the center. BRE closes
// every menu box with a rule whether or not a status line follows (live
// capture), so a screen that draws its own box calls this rather than printing
// the bare `rule` constant.
func closingRule(accent string, width int) string {
	fill := max(width-1, 0)
	l, r := fadeSides(fill/2, fill-fill/2, " ─ ─ ", " ─ ", " ")
	return dim(accent) + l + "·" + r + ansi.Reset
}

// dim returns the normal-intensity twin of a bright accent, or the color
// unchanged if it has none.
func dim(color string) string {
	if d, ok := dimAccent[color]; ok {
		return d
	}
	return color
}

// keyHi is the color of a key inside its parentheses: the bright accent, when the
// parentheses take its dim twin, and bright white when they cannot — red, blue
// and gray — so the key still stands apart from them. BRE's gray menus draw
// their keys bright white this way (docs/dev/bre-screens.md).
func keyHi(accent string) string {
	if dim(accent) == accent {
		return ansi.FgBrightWhite
	}
	return accent
}

// titleRule renders a box's header: the bracketed title centered on a rule that
// fades toward it from both edges, e.g. "■≡≡≡══──── ─ ─ · [Bank] · ─ ─ ────══≡≡≡■".
// BRE's rule is plain ─ (docs/dev/bre-screens.md); its colors are kept: the rule
// in the normal accent, the brackets in the bright accent, the title bright white.
// A title wider than its own box simply overhangs it, with no fill either side:
// BRE draws Specialization's 16-column [Specialization] over a 14-column box
// that way, brackets and title colored exactly as when the fill is present
// (cap/../bbskd3.cap). So the fill runs collapse to zero rather than the line
// falling back to a bare, uncolored label.
func titleRule(color, title string, width int) string {
	fill := max(width-len([]rune(title))-2, 0)
	l, r := fadeSides(fill/2, fill-fill/2, " ─ ─ · ", " ─ · ", " · ", "")
	return dim(color) + l +
		color + "[" + ansi.FgBrightWhite + title + color + "]" +
		dim(color) + r + ansi.Reset
}

// fadeSides builds the two halves of a fading rule: a square at the outer edge,
// then the stroke thinning from ≡ through ═ and ─, then a tail. tails run from
// the longest to the shortest, and the first that leaves the fade room is used,
// so a narrow box keeps the look. Both halves get the same ≡ and ═ runs and any
// odd column goes to the right half's ─, so the fade stays symmetric. All of it
// is CP437. A half with no room to fade at all is plain ─.
func fadeSides(left, right int, tails ...string) (l, r string) {
	const minFade = 3 // columns of ≡═─ a tail must leave
	tail := tails[len(tails)-1]
	for _, t := range tails {
		if left-1-len([]rune(t)) >= minFade {
			tail = t
			break
		}
	}
	base := left - 1 - len([]rune(tail))
	if base < 1 {
		return strings.Repeat("─", left), strings.Repeat("─", right)
	}
	tri, dbl := max(base*3/8, 1), base*2/8
	half := func(n int) string {
		return "■" + strings.Repeat("≡", tri) + strings.Repeat("═", dbl) +
			strings.Repeat("─", n-1-len([]rune(tail))-tri-dbl) + tail
	}
	return half(left), reverseRunes(half(right))
}

func reverseRunes(s string) string {
	r := []rune(s)
	slices.Reverse(r)
	return string(r)
}

// hasColumns reports whether any visible item carries a Price/Owned column, so
// the menu draws the BRE-style "Price / # Owned" table (Spending, Sell).
func (m *Menu) hasColumns(g *ctx) bool {
	items := m.itemsFor(g)
	for i := range items {
		it := &items[i]
		if it.hidden(g) {
			continue
		}
		if it.Price != nil || it.Owned != nil {
			return true
		}
	}
	return false
}

// labelWidth is the visible width of the Item column in a Price/# Owned menu:
// BRE's 18, widened to fit the longest label on the menu. A label that runs
// past the column pushes its own price one place right of every other row's
// (Covert Operations' "Support Dissensions"), and a translation is longer than
// the English it came from, so the width cannot be a constant.
func (m *Menu) labelWidth(g *ctx, lang string) int {
	w := 18
	items := m.itemsFor(g)
	for i := range items {
		it := &items[i]
		if it.hidden(g) || it.Do == nil {
			continue
		}
		_, cw := it.countSuffix(g)
		if n := utf8.RuneCountInString(it.displayLabel(g, lang)) + cw; n > w {
			w = n
		}
	}
	return w
}

// columnCells renders the Price and # Owned cell of every visible item once,
// and returns the width to draw each column at: BRE's 8 and 9, widened to fit
// the longest value on the menu with a column to spare, so a value that fills
// its column is never set flush against the one beside it (a 9-character tank
// count read as part of the price). The widths cannot be constants for the same
// reason labelWidth's cannot — a value that outgrows its column pushes its own
// row one place right of every other row's, and unit counts and prices both
// reach eight and nine digits in a long game. The cells come back rendered
// because each one calls into shared world state, which is read once here
// rather than again while drawing.
func (m *Menu) columnCells(g *ctx, lang string) (price, owned []string, pw, ow int) {
	items := m.itemsFor(g)
	price, owned = make([]string, len(items)), make([]string, len(items))
	pw, ow = 8, 9
	for i := range items {
		it := &items[i]
		if it.hidden(g) || it.Do == nil {
			continue
		}
		if it.Price != nil {
			price[i] = formatGold(it.Price(g), lang)
			if n := utf8.RuneCountInString(price[i]); n >= pw {
				pw = n + 1
			}
		}
		if it.Owned != nil {
			owned[i] = formatGold(it.Owned(g), lang)
			if n := utf8.RuneCountInString(owned[i]); n >= ow {
				ow = n + 1
			}
		}
	}
	return price, owned, pw, ow
}

// padLabel pads s to w visible columns. fmt's %-*s counts bytes, which
// under-pads any label carrying a non-ASCII rune.
// keyCellWidth is the printable width of a menu row's key cell — "(X)", three
// columns. The column header is padded to at least this, and the rows to the
// header when a translated "Key" is wider.
const keyCellWidth = 3

func padLabel(s string, w int) string {
	if n := utf8.RuneCountInString(s); n < w {
		return s + strings.Repeat(" ", w-n)
	}
	return s
}

// hasOwnedColumn reports whether any visible item carries an Owned count, so a
// price-only menu (BRE's Covert Operations) omits the "# Owned" column entirely
// rather than trailing an empty one.
func (m *Menu) hasOwnedColumn(g *ctx) bool {
	items := m.itemsFor(g)
	for i := range items {
		it := &items[i]
		if !it.hidden(g) && it.Owned != nil {
			return true
		}
	}
	return false
}

func draw(s session.Session, g *ctx, m *Menu) {
	// Render the whole menu into an in-memory buffer while holding the world
	// lock, then flush it to the session unlocked. Every item callback
	// (hidden/label/Price/Owned/Status) reads shared empire and world
	// state; running them all inside one g.Read makes those reads race-free
	// against the daily-maintenance ticker. Building a strings.Builder is not
	// I/O, so the lock is never held across the actual write (the final
	// Fprint below).
	//
	// Read, not With: the body only gathers. On a door With is flock -> reload ->
	// fn -> SAVE, so drawing a menu through it rewrote world.json under the
	// exclusive lock every other node is queued on, once per screen — and a
	// failed save is session-fatal, so a caller could lose their session over a
	// write no screen ever needed. Read keeps the lock and the reload, which is
	// what makes what it gathers current, and drops only the write-back.
	// Predicates called from here must not mutate; MemStore.Snapshot
	// fingerprints the world either side of the body under a test binary and
	// panics if one does.
	var b strings.Builder
	g.Read(func() {
		col := m.Color
		if col == "" {
			col = ansi.FgBrightCyan
		}
		lang := playerLang(g)
		headed := false
		if m.Header != nil {
			if h := m.Header(g); h != "" {
				// Figures in bright-white against white body text, the same accent the
				// footer uses. The blank line above it separates the header from
				// whatever answered the last prompt, which otherwise sits directly
				// against it.
				lead := "\n"
				if g.justPaused {
					lead = "" // the header starts on the row under the Paused line
				}
				fmt.Fprintf(&b, "%s%s%s%s\n", lead, ansi.FgWhite, hiNumsReset(h, ansi.FgBrightWhite, ansi.FgWhite), ansi.Reset)
				headed = true
			}
		}
		if g.justBack && !headed {
			b.WriteString("\n") // a headed menu already opens with its blank
		}
		// The item block is built FIRST and the rules sized from it: a box has to
		// fit what is in it, and what is in it depends on the caller's language.
		// See fitWidth.
		var body strings.Builder
		cols := m.hasColumns(g)
		ownedCol := cols && m.hasOwnedColumn(g)
		lw, pw, ow := 0, 0, 0
		var priceCell, ownedCell []string
		// The key column is "(X)" wide — three columns — unless the caller's word
		// for "Key" is longer, which it is in most languages ("Tecla", "Taste",
		// "Клавиша"). The header and the rows below take their width from the same
		// figure, because a header padded on its own slides off its column. This
		// header was a bare English literal until 2026-09-17, alone among the four
		// while Item, Price and # Owned beside it all translated.
		keyPad := ""
		kw := keyCellWidth
		if cols {
			lw = m.labelWidth(g, lang)
			priceCell, ownedCell, pw, ow = m.columnCells(g, lang)
			if n := utf8.RuneCountInString(i18n.T(lang, "Key")); n > kw {
				kw = n
			}
			keyPad = strings.Repeat(" ", kw-keyCellWidth)
		}
		if cols && ownedCol {
			fmt.Fprintf(&body, "%s  %s %s %*s %*s%s\n",
				ansi.FgWhite, padLabel(i18n.T(lang, "Key"), kw), padLabel(i18n.T(lang, "Item"), lw),
				pw, i18n.T(lang, "Price"), ow, i18n.T(lang, "# Owned"), ansi.Reset)
		} else if cols {
			fmt.Fprintf(&body, "%s  %s %s %*s%s\n",
				ansi.FgWhite, padLabel(i18n.T(lang, "Key"), kw), padLabel(i18n.T(lang, "Item"), lw),
				pw, i18n.T(lang, "Price"), ansi.Reset)
		}
		if m.Columns >= 2 && !cols {
			drawItemsColumns(&body, g, m, col, lang, m.Columns)
		} else {
			items := m.itemsFor(g)
			for i := range items {
				it := &items[i]
				if it.hidden(g) {
					continue
				}
				if it.Do == nil {
					fmt.Fprintf(&body, "  %s\n", it.displayLabel(g, lang))
					continue
				}
				if cols {
					price, owned := priceCell[i], ownedCell[i]
					count, cw := it.countSuffix(g)
					name := it.displayLabel(g, lang)
					label := name + count + strings.Repeat(" ", max(lw-utf8.RuneCountInString(name)-cw, 0))
					// BRE (live capture): normal-accent parens with a bright-accent key,
					// white label, bright-white Price, white Owned.
					if ownedCol {
						fmt.Fprintf(&body, "  %s(%s%c%s)%s%s %s%s%s %s%*s%s %s%*s%s\n",
							it.parenColor(col), it.keyColor(g, col), it.Key, it.parenColor(col), ansi.Reset, keyPad, ansi.FgWhite, label, ansi.Reset,
							ansi.FgBrightWhite, pw, price, ansi.Reset, ansi.FgWhite, ow, owned, ansi.Reset)
					} else {
						fmt.Fprintf(&body, "  %s(%s%c%s)%s%s %s%s%s %s%*s%s\n",
							it.parenColor(col), it.keyColor(g, col), it.Key, it.parenColor(col), ansi.Reset, keyPad, ansi.FgWhite, label, ansi.Reset,
							ansi.FgBrightWhite, pw, price, ansi.Reset)
					}
					continue
				}
				kcol, pcol, lcol := it.keyColor(g, col), it.parenColor(col), ansi.FgWhite
				if it.Color != "" {
					lcol = it.Color
				}
				count, _ := it.countSuffix(g)
				fmt.Fprintf(&body, "  %s(%s%c%s)%s %s%s%s%s\n",
					pcol, kcol, it.Key, pcol, ansi.Reset, lcol, it.displayLabel(g, lang), ansi.Reset, count)
			}
		}
		width := m.fitWidth(&body)
		title := i18n.T(lang, m.Title)
		fmt.Fprintf(&b, "%s\n", titleRule(col, title, width))
		b.WriteString(body.String())
		// BRE closes every menu box with a normal-accent rule, whether or not the
		// menu carries a status line under it (live capture: the Attack Menu has
		// the rule and no status, the InterPlanetary menu has both).
		fmt.Fprintf(&b, "%s\n", closingRule(col, width))
		if m.Chart != nil {
			b.WriteString(m.Chart(g, width))
		}
		if m.Status != nil {
			// The footer is white with its figures in bright-white — not a single
			// accent color.
			footer := hiNumsReset(m.Status(g), ansi.FgBrightWhite, ansi.FgWhite)
			fmt.Fprintf(&b, "%s%s%s\n", ansi.FgWhite, footer, ansi.Reset)
		}
		if m.Notice != nil {
			b.WriteString(m.Notice(g, width))
		}
		// No blank line before the prompt: it sits directly under the closing rule
		// or footer (#5).
	})
	g.justPaused = false
	g.justBack = false
	fmt.Fprint(s, b.String())
}

// drawItemsColumns renders a menu's selectable items in ncol side-by-side
// columns, filling column-major (down the first column, then the next), so the
// on-screen key order descends the left edge as BRE's menus do — NOT row-major
// left-to-right. Every cell but the last in a row is padded to a fixed visible
// width so the columns align; ANSI escapes are excluded from that width
// (utf8.RuneCountInString). Hidden items are skipped; a heading/separator
// (Do == nil) closes the current column block and takes its own full-width
// line. The cell width narrows as ncol grows so a full row stays inside 80
// columns for the door standard (2 cols → 34, 3+ cols → 25: 25+25+~25 ≈ 75).
func drawItemsColumns(b *strings.Builder, g *ctx, m *Menu, col, lang string, ncol int) {
	cellWidth := 34 // visible width of a padded cell (incl. the "  (K) " prefix)
	if ncol >= 3 {
		cellWidth = 25
	}
	cell := func(it *Item) (string, int) {
		label := it.displayLabel(g, lang)
		kcol, pcol, lcol := it.keyColor(g, col), it.parenColor(col), ansi.FgWhite
		if it.Color != "" {
			lcol = it.Color
		}
		count, cw := it.countSuffix(g)
		s := fmt.Sprintf("  %s(%s%c%s)%s %s%s%s%s", pcol, kcol, it.Key, pcol, ansi.Reset, lcol, label, ansi.Reset, count)
		return s, 6 + utf8.RuneCountInString(label) + cw // "  (K) " is 6 visible cols
	}
	// renderBlock lays a run of items out column-major. With nrows =
	// ceil(len/ncol), cell (row r, col c) is item[c*nrows+r]: item indices fill
	// down column 0 first, so keys read top-to-bottom then left-to-right.
	renderBlock := func(items []*Item) {
		if len(items) == 0 {
			return
		}
		nrows := (len(items) + ncol - 1) / ncol
		for r := 0; r < nrows; r++ {
			// last = the rightmost populated column on this row (may be short on the
			// final row); indices grow with c, so every column left of it is filled.
			last := 0
			for c := 0; c < ncol; c++ {
				if c*nrows+r < len(items) {
					last = c
				}
			}
			for c := 0; c <= last; c++ {
				s, n := cell(items[c*nrows+r])
				if c < last { // pad all but the trailing cell so columns align
					pad := cellWidth - n
					if pad < 1 {
						pad = 1
					}
					s += strings.Repeat(" ", pad)
				}
				b.WriteString(s)
			}
			b.WriteString("\n")
		}
	}
	var block []*Item
	items := m.itemsFor(g)
	for i := range items {
		it := &items[i]
		if it.hidden(g) {
			continue
		}
		if it.Do == nil { // heading/separator: close the block, then a full-width line
			renderBlock(block)
			block = block[:0]
			fmt.Fprintf(b, "  %s\n", it.displayLabel(g, lang))
			continue
		}
		block = append(block, it)
	}
	renderBlock(block)
}
