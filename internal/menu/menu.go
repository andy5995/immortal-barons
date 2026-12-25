// Package menu is the presentation-abstracted menu engine plus the BRE
// menu tree. menu.go is the generic framework; tree.go is the BRE-specific
// content. The framework knows nothing about which menus exist.
package menu

import (
	"fmt"
	"io"
	"strconv"
	"unicode"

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
	// Keyed by Message.Key, as applyMailActions matches them.
	ignoredMail map[string]bool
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

// mutateAttacker is mutatePlayer for an action against another realm. The League
// Coordinator can protect the player's realm while they are at its prompts, after
// the menu's own check (refuseInProtection), so it is checked again in the save.
func (c *ctx) mutateAttacker(fn func(p *game.Empire) error) error {
	return c.mutatePlayer(func(p *game.Empire) error {
		if p.LeagueProtection > 0 {
			return errLeagueProtected
		}
		return fn(p)
	})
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

func gotoMenu(m *Menu) Action {
	return func(session.Session, *ctx) Result { return Goto(m) }
}

func back(session.Session, *ctx) Result { return Back }
func quit(session.Session, *ctx) Result { return Quit }
