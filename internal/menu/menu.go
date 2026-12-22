// Package menu is the presentation-abstracted menu engine plus the BRE
// menu tree. menu.go is the generic framework; tree.go is the BRE-specific
// content. The framework knows nothing about which menus exist.
package menu

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/andy5995/immortal-barons/internal/ansi"
	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/i18n"
	"github.com/andy5995/immortal-barons/internal/session"
)

// ctx is the per-session menu context: one shared *game.World plus the caller's
// BBS handle, which identifies the active empire for THIS session. Storing the
// handle (not a cached *Empire pointer) is what keeps the active empire correct
// after the door's FileStore reloads the world inside a transaction — the old
// pointer would go stale, but the handle re-resolves against fresh state. It
// also lets a front-end run concurrent sessions against one world. It embeds
// *game.World so callback bodies keep using w.Config, w.Prices, w.NetWorth(...),
// etc. unchanged.
type ctx struct {
	*game.World
	handle string
	// justPaused is set when a Paused bar was dismissed and nothing has been drawn
	// since. The next screen starts on the row under the Paused line, so a menu
	// header that would open with a blank line leaves it out (#5). Touched only by
	// the session's own goroutine.
	justPaused bool
	// justBack is set when a sub-menu was left with Quit, so the menu it returns
	// to is drawn one blank line below the echoed "Quit".
	justBack bool
	// cached memoizes the active empire so unlocked reads (the macro expander on
	// each keypress, output-time language, action-body gathers) don't scan
	// w.Empires and race a concurrent AddHuman. It is re-resolved by handle
	// whenever the world's reload generation advances (a door FileStore reload);
	// a front-end holding one in-memory world never reloads, so after the first
	// resolve this is the same stable pointer the pre-handle code cached. ctx is
	// per-session, driven by one goroutine, so these fields need no locking.
	cached    *game.Empire
	cachedGen uint64
	cachedSet bool
	// bank is the Bank menu, so an action that finds the caller short of gold can
	// open it where they stand instead of telling them to go and find it (the
	// SpyGuy's stay is the first). Per-session, because BuildMenus is: a package
	// global would be shared by every session in one process.
	bank *Menu
	// noEmpire marks a session running before the caller has a realm (the Welcome
	// menu). It turns OFF the post-action elimination check, which reads a
	// missing empire as a dead one.
	noEmpire bool
	// lang is the language chosen by the first-run picker, before any empire
	// exists to carry it. The Welcome menu renders in it; once the realm is
	// created the empire's own Language is what playerLang reads.
	lang string
	// seenEvents high-water-marks how many of the active empire's Events this
	// session has already accounted for, so the post-action check can show only
	// the ones another node appended while the player sat at a menu. The first
	// check baselines (backlog belongs to the turn-start recap); see
	// takeSessionNews.
	seenEvents    int
	seenEventsSet bool
	// ignoredMail holds the messages this session has pressed [I]gnore on, so the
	// mail stop at the head of each later turn passes over them. Ignore means
	// "not now", and a barons plays up to ten turns a sitting; re-reading the same
	// box every one of them is what made [I] useless. Read Messages and the stop
	// made on choosing Play Game still show everything, as BRE's reader does.
	// Messages are comparable values, and applyMailActions already matches them
	// that way.
	ignoredMail map[game.Message]bool
	// turnPlayed records that this session has begun a turn, which is what the
	// InterPlanetary menu's turn gate tests (#162). The original keeps the same
	// thing in a process-lifetime global (BRE.EXE DS:0x22fe, zeroed once from
	// the program entry point at 0x4e94 and set at 0x628a when the turn state
	// machine reaches stage 2) — so it means THIS entry, never today, and
	// nothing about it is persisted. A session field is the same lifetime.
	turnPlayed bool
	// dealTurns holds the turns of the day on which a deal skipped by the last
	// trade-deal review lands, so the head of that turn reviews again. BRE keeps
	// the same set (DS:0x2692): process_trade_offer clears it on entry and adds
	// each in-transit deal's turn, and run_player_turn's stage 1 calls it again
	// when the turn now starting is in the set (BRE.EXE 0x3902-0x3936).
	dealTurns map[int]bool
	// dealsSeen holds the trade deals the last review found on the realm, so the
	// head of a later turn can tell a deal another node sent since. BRE has no
	// such case: it is single-node, and nothing arrives during a sitting.
	dealsSeen map[dealKey]bool
	// terror is the realm the Terrorist Ops menu is aimed at while it is open.
	// The original picks the planet and baron first and then runs its ops
	// menu against them until the agents or the allowance run out, so the
	// nine items share one target; terroristOps sets it and clears it.
	terror terrorTarget
	// noRealmPrefs backs ctx.prefs() when there is no active realm; see there.
	noRealmPrefs *game.Prefs
	// day is the date a bulletin file is written FOR. World.Today is
	// per-session and empty in the scheduled run that writes those files, so
	// they would otherwise carry no date; the game day is the right one anyway,
	// being the day the news belongs to rather than the clock of whoever ran the
	// step (#233). Empty in an ordinary session, which reads World.Today.
	day string
	Term
}

// Term is what the caller's terminal can do — the two independent axes a
// front-end resolves before a session starts: which character set the terminal
// reads, and whether it interprets ANSI escapes at all.
type Term struct {
	// UTF8 reports whether this session can display UTF-8. When false (a CP437 or
	// ASCII door/terminal) any language whose catalog does not survive the
	// transcoding falls back to English.
	UTF8 bool
	// ASCII reports that output is reduced to 7-bit ASCII (-ascii), for a terminal
	// that is neither CP437 nor UTF-8 and would render either as mojibake.
	ASCII bool
	// Plain reports that the session CANNOT render ANSI escapes (a legacy Windows
	// console, or a door caller whose dropfile clears the ANSI flag). The escapes
	// are stripped before they reach such a caller, so any screen that depends on
	// them for more than color — the lightbar, which also repaints in place —
	// needs a plain alternative. Negative so the zero value is the capable,
	// ordinary case.
	Plain bool
}

// prefs is the active player's own settings. A session with no realm — one that
// abdicated and is on its way out — still draws menus, so it falls back to a
// scratch copy of the defaults rather than dereferencing a nil empire.
func (c *ctx) prefs() *game.Prefs {
	if p := c.Player(); p != nil {
		return &p.Prefs
	}
	if c.noRealmPrefs == nil {
		d := game.DefaultPrefs()
		c.noRealmPrefs = &d
	}
	return c.noRealmPrefs
}

// Player is the active empire for this session (nil before onboarding / after
// abdication). It re-resolves by handle after a world reload (so a stale
// post-reload pointer is never returned) but otherwise returns the memoized
// empire, keeping unlocked reads off the shared w.Empires slice.
func (c *ctx) Player() *game.Empire {
	if gen := c.World.ReloadGen(); !c.cachedSet || c.cachedGen != gen {
		c.cached = c.World.FindByOwner(c.handle)
		c.cachedGen = gen
		c.cachedSet = true
	}
	return c.cached
}

// mutatePlayer runs fn inside a world transaction with the re-resolved active
// player, returning errRealmChanged if the realm has been removed between the
// prompt and the write (see errRealmChanged for what removes one). It
// centralizes the re-resolve-then-nil-check that every mutating menu action
// shares; callers capture any extra values (gold, land, a report) through the
// closure.
func (c *ctx) mutatePlayer(fn func(p *game.Empire) error) error {
	var err error
	c.With(func() {
		p := c.Player()
		if p == nil {
			err = errRealmChanged
			return
		}
		err = fn(p)
	})
	return err
}

// cp437SafeLangs records, per language code, whether that whole catalog maps to
// CP437 — computed once at startup (catalogs are static). A CP437 door can then
// render the catalogs that fit the code page (e.g. German) and fall back to
// English only for the ones that don't (Cyrillic, CJK, Central-European Latin).
// English ("") is trivially safe.
var cp437SafeLangs = func() map[string]bool {
	m := map[string]bool{"": true}
	for _, l := range i18n.Languages {
		// The endonym is vetted along with the catalog: the picker prints it, so
		// a language whose own name can't be shown in CP437 isn't safe either.
		m[l.Code] = session.CP437Encodable(l.Name) &&
			session.AllCP437Encodable(i18n.Strings(l.Code))
	}
	return m
}()

// cp437SafeLang reports whether lang's catalog can be shown on a CP437 terminal.
func cp437SafeLang(lang string) bool { return cp437SafeLangs[lang] }

// asciiSafeLangs is the same test for an ASCII session (-ascii). A letter that
// merely loses its accent still reads, so German qualifies; a catalog that would
// come out as question marks (Cyrillic, CJK) does not.
var asciiSafeLangs = func() map[string]bool {
	m := map[string]bool{"": true}
	for _, l := range i18n.Languages {
		m[l.Code] = session.ASCIIEncodable(l.Name) &&
			session.AllASCIIEncodable(i18n.Strings(l.Code))
	}
	return m
}()

// FittingLang is lang if t can render its catalog, otherwise "" (English): the
// guard playerLang applies, for a caller the menu engine does not have yet.
func FittingLang(t Term, lang string) string {
	if lang != "" && langFits(t, lang) {
		return lang
	}
	return ""
}

// langFits reports whether lang's catalog can be shown on this session's
// charset — every language on a UTF-8 session, and only what survives the
// transcoding on a CP437 or ASCII one.
func langFits(t Term, lang string) bool {
	switch {
	case t.UTF8:
		return true
	case t.ASCII:
		return asciiSafeLangs[lang]
	default:
		return cp437SafeLang(lang)
	}
}

// playerLang is the active caller's UI language ("" = English), used to
// localize menu chrome at render time.
func playerLang(c *ctx) string {
	if c == nil {
		return ""
	}
	lang := c.lang // the first-run pick, for a session with no empire yet
	if p := c.Player(); p != nil && p.Language != "" {
		lang = p.Language
	}
	if lang == "" {
		return ""
	}
	// A UTF-8 session renders any language. A CP437 or ASCII session renders only
	// a catalog that survives the transcoding (e.g. German); anything else
	// (Cyrillic, CJK) falls back to English rather than mojibake. This one render-time guard
	// also keeps a language set on a UTF-8 session from breaking when the same
	// empire is later reached through a CP437 door.
	if langFits(c.Term, lang) {
		return lang
	}
	return ""
}

// playerZone is the active caller's zone, from their Preferences ("" = UTC).
// Times are stored in UTC and rendered here, so two barons on boards an ocean
// apart each read a stamp on their own clock (#267).
func playerZone(c *ctx) *time.Location {
	if c == nil {
		return time.UTC
	}
	return c.Player().Location()
}

// langSession wraps a Session so downstream output helpers can learn the
// caller's language from the Session alone (they receive s but not the World).
// The language is read live from the active empire, so a mid-session change in
// Preferences takes effect immediately. This is per-session state, so it stays
// correct for a front-end running concurrent sessions in one process.
type langSession struct {
	session.Session
	c *ctx
}

func (l *langSession) Lang() string { return playerLang(l.c) }

// NotePause records that a Paused bar was just dismissed; see ctx.justPaused.
func (l *langSession) NotePause() { l.c.justPaused = true }

// Zone is read live from the active empire, for the same reason Lang is: a
// change in Preferences shows on the next screen drawn.
func (l *langSession) Zone() *time.Location { return playerZone(l.c) }

// SetInputLine forwards the prompt-restore hook down to the inner session so an
// idle/time warning can reprint the caller's current input line.
func (l *langSession) SetInputLine(line string) {
	if s, ok := l.Session.(session.InputLineSetter); ok {
		s.SetInputLine(line)
	}
}

// DrainInput forwards the single-key trailing-terminator drain to the inner
// session; the embedded Session promotes ReadKey but not this optional method.
func (l *langSession) DrainInput() { session.Drain(l.Session) }

// UTF8, ASCII and ANSI forward the caller's charset and ANSI markers down to the
// inner session. Embedding promotes only the Session interface's own methods, so
// without these session.IsASCII answers "not ASCII" for every caller inside the
// menu engine — and answers it silently, because it has a default. That is what
// kept the pirate raider's ASCII mark from ever being chosen (7e2e5630).
func (l *langSession) UTF8() bool  { return session.IsUTF8(l.Session) }
func (l *langSession) ASCII() bool { return session.IsASCII(l.Session) }
func (l *langSession) ANSI() bool  { return session.HasANSI(l.Session) }

// Column forwards the cursor column from the tracker below, which is what lets
// a prompt inside the menu engine erase back to where its answer began.
func (l *langSession) Column() int { n, _ := session.Column(l.Session); return n }

// sessionLang extracts the caller's language from a wrapped Session, or "" for
// a plain Session (e.g. tests) — which renders English.
func sessionLang(s session.Session) string {
	if lp, ok := s.(interface{ Lang() string }); ok {
		return lp.Lang()
	}
	return ""
}

// sessionZone extracts the caller's zone from a wrapped Session, or UTC for a
// plain Session (e.g. tests and the bulletin files, which have no reader).
func sessionZone(s session.Session) *time.Location {
	if z, ok := s.(interface{ Zone() *time.Location }); ok {
		return z.Zone()
	}
	return time.UTC
}

// tr translates msgid to the session's language, for direct-print call sites
// that don't go through a prompt/ok/fail helper. Keep color codes and layout
// whitespace outside the msgid so the catalog holds clean, translatable text.
func tr(s session.Session, msgid string) string {
	return i18n.T(sessionLang(s), msgid)
}

// Result tells the Run loop what to do after an action fires.
type Result struct {
	kind   resultKind
	target *Menu
}

type resultKind int

const (
	kindStay resultKind = iota
	kindBack
	kindQuit
	kindGoto
)

var (
	Stay = Result{kind: kindStay} // redraw the current menu
	Back = Result{kind: kindBack} // pop to the parent menu
	Quit = Result{kind: kindQuit} // exit the session
)

// Goto pushes a submenu onto the stack.
func Goto(m *Menu) Result { return Result{kind: kindGoto, target: m} }

// Action performs a menu item and reports what the loop should do next.
type Action func(s session.Session, g *ctx) Result

type Item struct {
	Key     rune
	Label   string
	LabelFn func(*ctx) string // dynamic label (e.g. toggle state); wins over Label
	Do      Action            // nil => heading/separator, not selectable
	Hidden  func(*ctx) bool   // nil => always shown
	Color   string            // overrides the menu color for this item's key+label; e.g. to tint an entry the color of the submenu it opens
	// Dimmed grays an item that is listed but cannot be used yet: its key is
	// drawn in dark gray instead of the accent. A menu's dim accent will not do:
	// red and blue have none, so the key came out no different. The label keeps
	// its normal white, since dark gray on black measures about 2.8:1 on a VGA
	// palette. The gray is a hint and nothing more — choosing
	// such an item says plainly why it is refused, so a caller who cannot see
	// the difference loses nothing.
	Dimmed func(*ctx) bool
	// Count, when it returns more than zero, is drawn after the label as
	// "(n)": white parens around a bright-red figure, the number of things
	// waiting behind the item.
	Count func(*ctx) int

	// Price and Owned drive the BRE-style Price / # Owned columns on the
	// Spending and Sell menus. When any item in a menu sets either, the menu
	// draws the column header and every item's values (blank where nil).
	Price func(*ctx) int
	Owned func(*ctx) int
}

// itemsFor is the menu's items for this caller: Items, with whatever Extra
// supplies spliced in at ExtraAt. Extra is for a menu whose rows depend on
// the world (the mods in play), which BuildMenus cannot know.
func (m *Menu) itemsFor(g *ctx) []Item {
	if m.Extra == nil {
		return m.Items
	}
	extra := m.Extra(g)
	if len(extra) == 0 {
		return m.Items
	}
	at := min(max(m.ExtraAt, 0), len(m.Items))
	out := make([]Item, 0, len(m.Items)+len(extra))
	out = append(out, m.Items[:at]...)
	out = append(out, extra...)
	return append(out, m.Items[at:]...)
}

// keyColor is the color this item's key is drawn in: its own Color override,
// dark gray for a dimmed item, or the menu's own key color.
func (it *Item) keyColor(g *ctx, menuColor string) string {
	if it.Color != "" {
		return it.Color
	}
	if it.Dimmed != nil && it.Dimmed(g) {
		return ansi.FgBrightBlack
	}
	return keyHi(menuColor)
}

// parenColor is the color of the parentheses around an item's key: the dim
// form of the item's own color, or of the menu's accent.
func (it *Item) parenColor(menuColor string) string {
	if it.Color != "" {
		return dim(it.Color)
	}
	return dim(menuColor)
}

// countSuffix is the item's Count as drawn, and its width in columns; both are
// empty when there is nothing to count.
func (it *Item) countSuffix(g *ctx) (string, int) {
	if it.Count == nil {
		return "", 0
	}
	n := it.Count(g)
	if n <= 0 {
		return "", 0
	}
	fig := strconv.Itoa(n)
	return fmt.Sprintf(" %s(%s%s%s)%s", ansi.FgWhite, ansi.FgBrightRed, fig, ansi.FgWhite, ansi.Reset),
		3 + len(fig)
}

func (it *Item) hidden(g *ctx) bool {
	return it.Hidden != nil && it.Hidden(g)
}

// displayLabel is the label as shown: a static Label is translated to lang; a
// dynamic LabelFn (toggle state, "Language: X") is left as its function
// produces it, since those are formatted, not catalog strings.
func (it *Item) displayLabel(g *ctx, lang string) string {
	if it.LabelFn != nil {
		return it.LabelFn(g)
	}
	return i18n.T(lang, it.Label)
}

type Menu struct {
	Title string
	Color string // ansi color escape for the title and item hotkeys; "" uses a default
	Items []Item
	// Extra, when set, supplies items that depend on the world, spliced into
	// Items at index ExtraAt wherever the menu is drawn or a key is looked up.
	Extra   func(*ctx) []Item
	ExtraAt int
	// ExitOnEnter marks a turn-pipeline menu whose '0' item is a safe exit
	// (back, not session quit). When the player's EnterExitsBuy preference is
	// on, that item is offered as the default and Enter selects it.
	ExitOnEnter bool
	// DefaultOnEnter picks a per-context default item (e.g. "Play" while
	// turns remain, "Quit" once they're gone): it's offered after the prompt
	// the same way the ExitOnEnter default is, and Enter selects it. nil
	// return means no default this time. Takes priority over ExitOnEnter.
	DefaultOnEnter func(*ctx) *Item
	// ExitWhen closes the menu before it is drawn again, for a menu whose whole
	// point has gone away while the player sat in it. BRE re-tests such a
	// condition on every pass of a menu's own loop, so an action that consumes
	// the last of something ends the menu on the spot rather than leaving the
	// player to press 0 past a screen that can only refuse them.
	ExitWhen func(*ctx) bool
	Status   func(*ctx) string // optional status bar under the menu
	// Notice is an optional block drawn under Status, just above the prompt,
	// written as given (it carries its own colors and line breaks). It is handed
	// the box's width to wrap to. An empty string draws nothing.
	Notice func(*ctx, int) string
	// Chart is an optional block drawn between the closing rule and Status,
	// written as given: it carries its own colors and line breaks. It is handed
	// the box's width to center in. An empty string draws nothing.
	Chart func(*ctx, int) string
	// Header is an optional line drawn ABOVE the title rule. BRE puts the game's
	// start date there, over the opening menu, rather than in a footer.
	Header func(*ctx) string
	// Columns opts a menu into a multi-column item block (BRE draws its menus
	// in columns). 0 or 1 keeps the default one-item-per-line layout; 2 or 3
	// lay the selectable items out row-major across that many columns. Only
	// used for menus without Price/# Owned columns.
	Columns int
	// Width overrides the decoration-rule width (title rule + status divider) in
	// columns. 0 uses the default full width; BRE draws some screens narrower
	// (the Spending Menu is 44) so its rules hug the content instead of running
	// past it.
	Width int
	// Fade draws the title and closing rules with fadeTitleRule and
	// fadeClosingRule instead of BRE's plain rules. Only the opening menu sets it
	// (docs/dev/bre-screens.md).
	Fade bool
}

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

// selectable reports whether it is a visible, choosable item (not a
// heading/separator, not hidden).
func (it *Item) selectable(g *ctx) bool {
	return it.Do != nil && !it.hidden(g)
}

// byKey returns the selectable item whose Key case-insensitively equals r.
func (m *Menu) byKey(r rune, g *ctx) *Item {
	key := unicode.ToUpper(r)
	items := m.itemsFor(g)
	for i := range items {
		it := &items[i]
		if it.selectable(g) && it.Key != 0 && unicode.ToUpper(it.Key) == key {
			return it
		}
	}
	return nil
}

// readChoice prints the "> " prompt, reads keypresses, and returns the matching menu
// item immediately (no Enter). It echoes the chosen item's label. Keys that match
// no visible selectable item are ignored in place — the menu is NOT redrawn — so
// an unbound keypress doesn't rescroll the screen.
func (m *Menu) readChoice(s session.Session, g *ctx) (*Item, error) {
	// With EnterExitsBuy on, a pipeline menu offers its '0' exit as the
	// default: show it after the prompt, and let Enter select it. Resolve the
	// default item and its label under the world lock (byKey/label read shared
	// state), before any I/O.
	var def *Item
	var defLabel string
	g.Read(func() {
		if m.DefaultOnEnter != nil {
			def = m.DefaultOnEnter(g)
		} else if g.prefs().EnterExitsBuy && m.ExitOnEnter {
			def = m.byKey('0', g)
		}
		if def != nil {
			defLabel = def.displayLabel(g, playerLang(g))
		}
	})
	// A bare ">" is the prompt — language-neutral, so it needs no translation
	// (replaces BRE's "Choice>"). The default action's label follows it.
	fmt.Fprintf(s, "%s>%s ", ansi.FgBrightWhite, ansi.Reset)
	if def != nil {
		fmt.Fprint(s, defLabel)
	}
	// Wait for a key that actually does something: Enter (the default) or a key
	// bound to a visible item. Keys bound to nothing are ignored in place — no
	// newline, no menu redraw — so mashing an unbound key doesn't rescroll the menu.
	for {
		r, err := readKey(s)
		if err != nil {
			return nil, err
		}
		drainInput(s) // drop a trailing Enter sent in one burst with the selection key
		if def != nil && (r == '\r' || r == '\n') {
			fmt.Fprint(s, "\n")
			return def, nil
		}
		// Match the keypress and read the chosen item's label under the lock.
		var it *Item
		var itLabel string
		g.Read(func() {
			it = m.byKey(r, g)
			if it != nil {
				itLabel = it.displayLabel(g, playerLang(g))
			}
		})
		if it == nil {
			continue // no item for this key: ignore it, keep waiting
		}
		if def != nil { // a real choice follows; erase the shown default first
			for range []rune(defLabel) {
				fmt.Fprint(s, "\b \b")
			}
		}
		fmt.Fprintf(s, "%s\n", itLabel)
		return it, nil
	}
}

// Run drives the menu loop against a Session. It keeps a stack of menus:
// draw the top, read a single keypress hotkey, dispatch, then
// push/pop/quit/redraw. The loop is flat (no recursion), which keeps it
// easy to test with a scripted Session. Returns nil on a clean Quit, or the
// ReadKey error otherwise.
func Run(s session.Session, g *ctx, root *Menu) error {
	s = &langSession{Session: s, c: g}
	// Baseline the mid-session news marker before the first draw, so an event
	// arriving during the very first action counts as news rather than being
	// mistaken for pre-session backlog. Guarded: only the outermost Run pays the
	// extra transaction.
	if !g.seenEventsSet {
		g.With(func() {
			if p := g.Player(); p != nil {
				g.takeSessionNews(p)
			}
		})
	}
	stack := []*Menu{root}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		// Tested before every draw, as BRE tests its own loop guards, so the
		// menu closes on the action that emptied it rather than one keypress
		// later.
		if cur.ExitWhen != nil && cur.ExitWhen(g) {
			stack = stack[:len(stack)-1]
			continue
		}
		draw(s, g, cur)

		item, err := cur.readChoice(s, g)
		if err != nil {
			return err
		}
		if item == nil {
			continue
		}
		switch res := item.Do(s, g); res.kind {
		case kindStay:
			// redraw on next iteration
		case kindBack:
			stack = stack[:len(stack)-1]
			g.justBack = true
		case kindQuit:
			return nil
		case kindGoto:
			stack = append(stack, res.target)
		}
		// One post-action transaction covers both mid-session hazards: events
		// another node appended while the player sat here (an attack, a covert
		// strike — shown as a notice so they aren't acting on stale numbers), and
		// elimination (another node's attack or a WMD strike killed this empire —
		// the caller may not keep playing the corpse). The news prints first so a
		// collapsing player sees what killed them; End unwinds the whole session
		// via session.End so it reaches GameLoop even from a nested Run (e.g. the
		// pre-turn Diplomacy menu); the collapse notice prints once.
		news, dead := postActionCheck(g)
		printSessionNews(s, news)
		if dead {
			endCollapsed(s, g)
		}
	}
	return nil
}

// postActionCheck runs the shared after-every-action inspection under one world
// transaction (on the door that is a reload, so it sees other nodes' commits):
// events that arrived mid-session, whether the empire is gone or dead, and the
// presence stamp the roster screens read. A nil Player (removed) counts as
// eliminated too.
//
// This is where the stamp is REFRESHED; play.Session sets it once more, before
// the opening menu, so a caller who never acts is still on the roster. Being
// the only per-action transaction, this refresh costs nothing beyond the write
// already happening here.
func postActionCheck(g *ctx) (news []game.Event, dead bool) {
	// The Welcome menu runs before there is an empire at all, so the nil below
	// means "not created yet" rather than "killed while you sat here". Without
	// this a newcomer reading the rules was told their empire had collapsed and
	// the session ended under them.
	if g.noEmpire {
		return nil, false
	}
	g.With(func() {
		p := g.Player()
		if p == nil {
			dead = true
			return
		}
		p.MarkActive()
		dead = !p.Alive
		news = g.takeSessionNews(p)
	})
	return news, dead
}

// takeSessionNews returns the events appended to p since this session last
// looked. It leaves them in p.Events, so the turn-start recap and the Event Log
// show them again: the notice has no pause, and a macro or a tall menu can carry
// it off the screen before it is read. Must run under the world lock, with p freshly resolved. The first call
// only baselines: the backlog that existed before the session's first action
// belongs to the "since your last play" recap, not to a mid-session notice.
func (c *ctx) takeSessionNews(p *game.Empire) []game.Event {
	if !c.seenEventsSet {
		c.seenEvents, c.seenEventsSet = len(p.Events), true
		return nil
	}
	if len(p.Events) < c.seenEvents {
		// The turn-start recap printed and cleared them; start over from here.
		c.seenEvents = len(p.Events)
	}
	if len(p.Events) == c.seenEvents {
		return nil
	}
	news := append([]game.Event(nil), p.Events[c.seenEvents:]...)
	c.seenEvents = len(p.Events)
	return news
}

// printSessionNews renders the mid-session notice: what other nodes did to this
// empire while its player sat at a menu or prompt. Printed after the action, so
// it lands above the next redraw (menus don't clear the screen) — the player
// sees it before they act again.
func printSessionNews(s session.Session, news []game.Event) {
	if len(news) == 0 {
		return
	}
	fmt.Fprintf(s, "\n%s%s%s\n", ansi.FgBrightRed,
		tr(s, "While you were at the menus, this has happened:"), ansi.Reset)
	for _, ev := range news {
		fmt.Fprintf(s, "%s\n", hiNums(WrapIndented(ev.Render(sessionLang(s), sessionZone(s)), "  ")))
	}
}

// endCollapsed prints the elimination notice and unwinds the whole session via
// session.End, so it reaches GameLoop even from a nested Run or from inside an
// action loop.
func endCollapsed(s session.Session, w *ctx) {
	if join := dupeJoinRefusal(s, w); join != "" {
		fmt.Fprintf(s, "\n%s%s%s\n", ansi.FgBrightRed,
			tr(s, "Your empire has collapsed — you have been eliminated."), ansi.Reset)
		fmt.Fprintf(s, "%s%s%s\n", ansi.FgYellow, WrapIndented(join, ""), ansi.Reset)
	} else {
		fmt.Fprintf(s, "\n%s%s%s\n", ansi.FgBrightRed,
			tr(s, "Your empire has collapsed — you have been eliminated. Return on a later day to build a new realm."),
			ansi.Reset)
	}
	pause(s)
	session.End(io.EOF)
}

// dupeJoinRefusal is what stands in for the promise of a new realm on a later
// day when another board lists this baron, since that board's listing refuses
// them one (game.DupeElsewhere); "" when the promise holds.
func dupeJoinRefusal(s session.Session, w *ctx) string {
	var board string
	w.Read(func() { board = w.DupeElsewhere(w.handle) })
	if board == "" {
		return ""
	}
	return game.DupeJoinMessage(board).In(sessionLang(s))
}

// flushSessionNews runs the post-action check immediately, for long in-action
// loops (Buy Regions) where the player may not return to a menu redraw for many
// prompts: mid-session news prints between prompts, and a player whose empire
// was crushed mid-loop stops here instead of shopping on as a corpse.
func flushSessionNews(s session.Session, g *ctx) {
	news, dead := postActionCheck(g)
	printSessionNews(s, news)
	if dead {
		endCollapsed(s, g)
	}
}

// The rule helpers from here on (rule, insetRule, rule75, InsetRule,
// closingRule, titleRule and the fade* functions) are text-mode art: before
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
// at the box's width. BRE closes every menu box this way whether or not a
// status line follows (live capture), so a screen that draws its own box calls
// this rather than printing the bare `rule` constant.
func closingRule(accent string, width int) string {
	return dim(accent) + strings.Repeat("─", width) + ansi.Reset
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

// titleRule renders a BRE-style header: the bracketed menu title centered on a
// rule line, e.g. "──────[Goldie Luck's Bank]──────". Per BRE (live capture) the
// dashes are the normal accent, the brackets the bright accent, and the title
// itself bright white.
// A title wider than its own box simply overhangs it, with no fill either side:
// BRE draws Specialization's 16-column [Specialization] over a 14-column box
// that way, brackets and title colored exactly as when the fill is present
// (cap/../bbskd3.cap). So the fill runs collapse to zero rather than the line
// falling back to a bare, uncolored label.
func titleRule(color, title string, width int) string {
	label := "[" + title + "]"
	fill := width - len([]rune(label))
	if fill < 0 {
		fill = 0
	}
	left := fill / 2
	right := fill - left
	return dim(color) + strings.Repeat("─", left) +
		color + "[" + ansi.FgBrightWhite + title + color + "]" +
		dim(color) + strings.Repeat("─", right) + ansi.Reset
}

// fadeSides builds the two halves of a fading rule, each written from the outer
// edge in: a square, then the stroke thinning from ≡ through ═ and ─, then tail.
// Both halves get the same ≡ and ═ runs and any odd column goes to the right
// half's ─, so the fade stays symmetric. All of it is CP437. Returns ok=false
// when a half is too short to hold the fade.
func fadeSides(left, right int, tail string) (l, r string, ok bool) {
	base := min(left, right) - 1 - len([]rune(tail))
	if base < 3 {
		return "", "", false
	}
	tri, dbl := base*3/8, base*2/8
	half := func(n int) string {
		return "■" + strings.Repeat("≡", tri) + strings.Repeat("═", dbl) +
			strings.Repeat("─", n-1-len([]rune(tail))-tri-dbl) + tail
	}
	return half(left), half(right), true
}

func reverseRunes(s string) string {
	r := []rune(s)
	for i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {
		r[i], r[j] = r[j], r[i]
	}
	return string(r)
}

// fadeTitleRule is titleRule with the fill fading toward the title from both
// edges. It falls back to titleRule when the box is too narrow for the fade.
func fadeTitleRule(color, title string, width int) string {
	fill := width - len([]rune(title)) - 2
	l, r, ok := fadeSides(fill/2, fill-fill/2, " ─ ─ · ")
	if !ok {
		return titleRule(color, title, width)
	}
	return dim(color) + l +
		color + "[" + ansi.FgBrightWhite + title + color + "]" +
		dim(color) + reverseRunes(r) + ansi.Reset
}

// fadeClosingRule closes a box opened by fadeTitleRule: the same fade, meeting
// at a dot in the center rather than leaving a gap.
func fadeClosingRule(color string, width int) string {
	fill := width - 1
	l, r, ok := fadeSides(fill/2, fill-fill/2, " ─ ─ ")
	if !ok {
		return closingRule(color, width)
	}
	return dim(color) + l + "·" + reverseRunes(r) + ansi.Reset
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
		if m.Fade {
			fmt.Fprintf(&b, "%s\n", fadeTitleRule(col, title, width))
		} else {
			fmt.Fprintf(&b, "%s\n", titleRule(col, title, width))
		}
		b.WriteString(body.String())
		// BRE closes every menu box with a normal-accent rule, whether or not the
		// menu carries a status line under it (live capture: the Attack Menu has
		// the rule and no status, the InterPlanetary menu has both). A Fade menu
		// closes with its own fading rule instead.
		if m.Fade {
			fmt.Fprintf(&b, "%s\n", fadeClosingRule(col, width))
		} else {
			fmt.Fprintf(&b, "%s\n", closingRule(col, width))
		}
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

func gotoMenu(m *Menu) Action {
	return func(session.Session, *ctx) Result { return Goto(m) }
}

func back(session.Session, *ctx) Result { return Back }
func quit(session.Session, *ctx) Result { return Quit }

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
