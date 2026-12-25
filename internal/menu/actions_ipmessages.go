package menu

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/andy5995/immortal-barons/internal/ansi"
	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/session"
)

// The IP Messages screens: BRE's five addressing modes, its planet prompt and
// "List of Planets" table, and the relations line it shows before a message
// goes out. The model behind them — who a planet-addressed message reaches —
// is in game/ibbs_messages.go.

// Planet-list geometry, measured off a live BRE capture: a 75-column inset rule
// around the table, a 3-column number field ("## "), and the planet name in 27
// columns before the location.
const planetNameWidth = 27

// knownPlanets is World.PlayerPlanets under the world lock. Callers must not
// already hold it.
func knownPlanets(w *ctx) []game.LeagueNode {
	var planets []game.LeagueNode
	w.Read(func() { planets = w.PlayerPlanets() })
	return planets
}

// planetsNamed keeps the league planets whose names are in want, so a screen
// that can only target boards it has scores for still shows them with their
// roster number and location.
func planetsNamed(w *ctx, want []string) []game.LeagueNode {
	var list []game.LeagueNode
	for _, p := range knownPlanets(w) {
		if slices.Contains(want, p.Name) {
			list = append(list, p)
		}
	}
	return list
}

// addressablePlanets is knownPlanets for a screen that will SEND to whatever
// the player names. A board this one has only heard from over a packet is
// listed with an invented node number that routing cannot place, so a packet
// addressed to it is passed from board to board until the hop cap destroys it
// (game.Routable). It stays on the screens that merely SHOW the league — the
// planet list, the treaty chart, travel times — because a board heard from
// before the Coordinator's roster catches up is normal and becomes routable on
// its own. It just cannot be picked as a destination.
func addressablePlanets(w *ctx) []game.LeagueNode {
	var list []game.LeagueNode
	w.Read(func() {
		for _, p := range w.PlayerPlanets() {
			if w.Routable(p.Name) {
				list = append(list, p)
			}
		}
	})
	return list
}

// addressable keeps the boards a packet from here can actually reach.
func addressable(w *ctx, boards []string) []string {
	var out []string
	w.Read(func() {
		for _, b := range boards {
			if w.Routable(b) {
				out = append(out, b)
			}
		}
	})
	return out
}

// withPlayers keeps the boards a message could be read on: this one, and every
// board whose last scores packet named a player. Any other has sent no scores
// since it joined, or has no human realm to list, so a message there is only
// going to bounce (game.BounceNobodyAlive). When none is left it refuses, naming
// them all.
func withPlayers(s session.Session, w *ctx, boards ...string) []string {
	var out []string
	w.Read(func() {
		scored := w.ScoredBoards()
		for _, b := range boards {
			if b == w.Config.BoardID || slices.Contains(scored, b) {
				out = append(out, b)
			}
		}
	})
	if len(out) == 0 {
		ok(s, "No players are known at %s yet, so there is no one to write to.", strings.Join(boards, ", "))
	}
	return out
}

// pickAddressee is pickPlanetNamed for a screen that will send a packet to the
// planet chosen, so an unroutable one is never offered.
func pickAddressee(s session.Session, w *ctx, want []string) string {
	reach := addressable(w, want)
	if len(reach) == 0 {
		ok(s, "None of those planets is on the league roster, so nothing can be sent to them yet.")
		return ""
	}
	return pickPlanetNamed(s, w, reach)
}

// nodeLocation joins a roster entry's city/state/country the way BRE's planet
// list prints it, skipping the parts a sysop left blank.
func nodeLocation(n game.LeagueNode) string {
	var parts []string
	for _, p := range []string{n.City, n.State, n.Country} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, ", ")
}

// showPlanetList draws BRE's "List of Planets" table: a red-ruled board of
// number, planet name and location.
func showPlanetList(s session.Session, t Term, planets []game.LeagueNode) {
	rule := rule75(dim(ansi.FgBrightRed))
	fmt.Fprintf(s, "%s\n", tr(s, "List of Planets"))
	fmt.Fprintf(s, "%s\n", rule)
	fmt.Fprintf(s, "%s%-3s%-*s%s%s\n", ansi.FgWhite, tr(s, "##"), planetNameWidth, tr(s, "Planet Name"), tr(s, "Location"), ansi.Reset)
	for _, p := range planets {
		fmt.Fprintf(s, "%s%2d %s%s %s%s%s\n",
			ansi.FgBrightRed, p.Number,
			ansi.FgBrightWhite, padColumn(t, p.Name, planetNameWidth-1),
			ansi.FgWhite, nodeLocation(p), ansi.Reset)
	}
	fmt.Fprintf(s, "%s\n", rule)
}

// pickPlanet runs BRE's planet prompt: a name or a number, "?" for the list,
// and an empty line to stop (which the original answers "None"). It returns nil
// when the caller is done choosing. A chosen planet is followed by the standing
// with it, which is where the original prints that line.
func pickPlanet(s session.Session, w *ctx, planets []game.LeagueNode) *game.LeagueNode {
	for {
		// Colors from a live capture (cap/eots-ibbs-01.cap): the label and the
		// ": " white, the parens bright black, the "?" bright white, and what the
		// caller types echoes bright yellow.
		fmt.Fprintf(s, "\n%s%s %s(%s?%s %s%s)%s: %s",
			ansi.FgWhite, tr(s, "Enter Planet Name or Number"),
			ansi.FgBrightBlack, ansi.FgBrightWhite, ansi.FgWhite, tr(s, "for list"),
			ansi.FgBrightBlack, ansi.FgWhite, ansi.FgBrightYellow)
		// Peek the first key so "?" acts at once. It is a shortcut, not an
		// answer — asking to SEE the list and then pressing Enter to prove it is
		// a keystroke that buys nothing, and BRE's own single-key screens set the
		// expectation that "?" just shows you the list.
		r, err := readKey(s)
		if err != nil {
			fmt.Fprint(s, ansi.Reset)
			return nil
		}
		if r == '?' {
			fmt.Fprintf(s, "?%s\n", ansi.Reset)
			showPlanetList(s, w.Term, planets)
			continue
		}
		// Anything else is the start of a typed answer, read with the original's
		// live completion (see readPlanetAnswer).
		line := ""
		if r != '\r' && r != '\n' {
			line, err = readPlanetAnswer(s, planets, r)
		} else {
			fmt.Fprint(s, "\n")
		}
		fmt.Fprint(s, ansi.Reset)
		if err != nil {
			return nil
		}
		line = strings.TrimSpace(line)
		if line == "" {
			fmt.Fprintf(s, "%s%s%s\n", ansi.FgCyan, tr(s, "None"), ansi.Reset)
			return nil
		}
		if p := matchPlanet(planets, line); p != nil {
			// A planet holds no relation with itself, and a link warning about
			// it would be about nothing (the Spy Database lists this planet for
			// its local reports).
			var home string
			w.Read(func() { home = w.Config.BoardID })
			if p.Name != home {
				showRelation(s, w, p.Name)
			}
			return p
		}
	}
}

// readPlanetAnswer reads the planet prompt a keystroke at a time and COMPLETES
// the line the moment what has been typed matches exactly one planet, which is
// what the original does (#183). first is the key the caller already read.
//
// Why this is worth a loop of its own rather than ReadLineFrom: matching only on
// ENTER makes the player guess whether they have typed enough, and a wrong guess
// costs the whole prompt. Watching the line fill in tells them the moment it is
// unambiguous — with a substring match "s" and "st" can each still be several
// planets while "sta" is one, and nothing on screen says which until it happens.
//
// What the player typed is kept apart from what is DISPLAYED. Completing is a
// display decision, so it must not swallow the keys still to come: a player who
// keeps typing the rest of a name they already see, or a paste that arrives
// faster than they could read it, would otherwise append to the completed text
// and turn a match into nonsense. Every key goes into typed; shown follows from
// it and is redrawn only when it changes, which is why an ambiguous keystroke
// leaves the line alone exactly as the original leaves it.
//
// The LINE'S Color is the match count, and the whole line carries it: white
// while nothing matches, bright white while several do, bright yellow the moment
// exactly one does and the name fills in. BINARY-VERIFIED (select_planet, BRE.OVR
// 0x021dd9): it holds a state code per keystroke — 7 for none, 15 for several, 14
// for one (0x159c) — and compares it against the previous keystroke's (0x16a3) to
// pick between two redraws. IB drew only the ADDED text in the new color, which
// left a completed name half in the color the player typed it in.
//
// Backspace edits the typed text, not the completed name, which is also the
// original's (0x14a5 deletes the last character of the TYPED buffer at
// [bp-0x102], and the shown string at [bp-0x302] is rebuilt from it every
// keystroke). See #250: that means a backspace after a completion can leave the
// line looking unchanged while the invisible typed text shortens, and it is what
// the original does.
func readPlanetAnswer(s session.Session, planets []game.LeagueNode, first rune) (string, error) {
	return readCompletingAnswer(s, func(typed string) (string, int) {
		p, n := matchPlanetCount(planets, typed)
		if p == nil {
			return "", n
		}
		return p.Name, n
	}, first)
}

// readCompletingAnswer is that prompt's reader with the candidate set behind a
// match function, so the Attack Type help's topic prompt is the same prompt
// rather than a second one that merely looks like it (#253). match reports the
// single completion and how many candidates the typed text still fits.
func readCompletingAnswer(s session.Session, match func(string) (string, int), first rune) (string, error) {
	var typed, shown []rune
	shownColor := ""
	// redraw brings the line on screen up to date with want, erasing only what
	// actually has to change — appending a character to a line that is merely
	// growing must not rewrite the whole thing.
	//
	// A Color change is the exception and rewrites all of it, because the color
	// belongs to the whole line rather than to the characters added last: the
	// original erases the entire string and reprints it (0x1771) where an
	// unchanged color takes the common-prefix path (0x16b0).
	redraw := func(want []rune, color string) {
		common := 0
		if color == shownColor {
			for common < len(shown) && common < len(want) && shown[common] == want[common] {
				common++
			}
			if common == len(shown) && common == len(want) {
				return
			}
		}
		fmt.Fprint(s, strings.Repeat("\b \b", len(shown)-common))
		fmt.Fprintf(s, "%s%s", color, string(want[common:]))
		shown = append([]rune(nil), want...)
		shownColor = color
	}
	settle := func() {
		switch name, n := match(string(typed)); {
		case n == 1 && name != "":
			redraw([]rune(name), ansi.FgBrightYellow)
		case n > 1:
			redraw(typed, ansi.FgBrightWhite)
		default:
			redraw(typed, ansi.FgWhite)
		}
	}
	if first >= 32 {
		typed = append(typed, first)
		settle()
	}
	for {
		// readKey, not the session's own: it swallows escape sequences, and this
		// prompt used to take their tails as typed text. A click in SyncTERM sends
		// a mouse report, and its three coordinate bytes are printable — they went
		// into the field, repeatedly, with no way to clear them.
		r, err := readKey(s)
		if err != nil {
			return string(shown), err
		}
		switch {
		case r == '\r' || r == '\n':
			fmt.Fprint(s, "\n")
			// The completed name, when one resolved: it is what the player was
			// shown, so it is what they answered.
			return string(shown), nil
		case r == '\b' || r == 127:
			if len(typed) > 0 {
				typed = typed[:len(typed)-1]
				settle()
			}
		case r == session.KillLine: // Ctrl-U: start the answer again
			typed = typed[:0]
			settle()
		case r >= 32:
			typed = append(typed, r)
			settle()
		}
	}
}

// matchPlanet resolves a typed planet number or name, as BRE's prompt offers
// ("Enter Planet Name or Number"). BINARY-VERIFIED against select_planet
// (BRE.OVR 0x021dd9, container ovr_0209c5), which settles #183:
//
//   - An exact roster number resolves on its own, checked before anything else
//     and only when that slot is occupied (unit offset 0x1861: Val(typed), then
//     the slot's own occupied byte at +0x28ba).
//   - Otherwise the typed text is matched as a SUBSTRING, not a prefix —
//     confirmed by watching it, not only by reading it: against a roster of Nova
//     Hub / Starship Junkyard / Eye of the Storm / The Eclipse, "s" and "st"
//     both leave the line alone (3 matches then 2, counting Storm and Eclipse)
//     and "sta" completes. A prefix matcher would have finished on the "s". The
//     original upper-cases both sides and calls Turbo Pascal's Pos(typed, name)
//     — argument order confirmed at 0x1535-0x1560 — so "Bit" finds "The X-Bit
//     BBS" from the middle. It runs the same Pos against the planet's NUMBER
//     rendered as a string (0x1585), which is why a bare digit can match several
//     planets once the roster passes nine.
//   - It COUNTS the matches rather than taking the first ([bp-0x30e], 0x1521),
//     and only a count of exactly ONE resolves: 0 sets state 7, 1 sets 14, more
//     than 1 sets 15, and the loop that identifies the slot runs only for 1
//     (0x15c0). Nothing is selected for 0 or for many, and the routine holds no
//     message distinguishing them — an ambiguous answer is refused exactly like
//     an unknown one, which is the safe half of the question #183 left open.
//
// The original matches as you TYPE, completing the line the moment the count
// reaches one, which is what a capture shows as two characters erased and
// replaced by the full name (docs/dev/bre-screens.md). IB resolves the same
// text on ENTER instead; the accepted keystrokes are the same, the live
// completion is not built.
func matchPlanet(planets []game.LeagueNode, typed string) *game.LeagueNode {
	p, n := matchPlanetCount(planets, typed)
	if n != 1 {
		return nil
	}
	return p
}

// matchPlanetCount is matchPlanet with the match COUNT as well as the planet,
// which the live prompt needs and an accept/refuse caller does not: the original
// colors its line by that count — none, one, or several are three different
// states (BRE.OVR 0x159c) — while resolving on a count of exactly one.
//
// The planet is returned only when the count is one; at any other count there is
// nothing to return, which is the same refusal an unknown answer gets.
func matchPlanetCount(planets []game.LeagueNode, typed string) (*game.LeagueNode, int) {
	if n, err := strconv.Atoi(typed); err == nil {
		for i := range planets {
			if planets[i].Number == n {
				return &planets[i], 1
			}
		}
		return nil, 0
	}
	typed = strings.ToUpper(strings.TrimSpace(typed))
	if typed == "" {
		return nil, 0
	}
	var found *game.LeagueNode
	count := 0
	for i := range planets {
		if !strings.Contains(strings.ToUpper(planets[i].Name), typed) &&
			!strings.Contains(strconv.Itoa(planets[i].Number), typed) {
			continue
		}
		count++
		found = &planets[i]
	}
	if count != 1 {
		return nil, count // more than one: refused, as the original refuses it
	}
	return found, 1
}

// pickPlanetNamed is the whole prompt for a screen that already knows which
// planets it may target: BRE asks for a planet the same way everywhere, so
// every targeting screen goes through here. Returns "" if the caller cancels or
// none of the named planets is known.
func pickPlanetNamed(s session.Session, w *ctx, want []string) string {
	list := planetsNamed(w, want)
	if len(list) == 0 {
		return ""
	}
	if p := pickPlanet(s, w, list); p != nil {
		return p.Name
	}
	return ""
}

// relationColor is the color BRE prints each planetary status in (live
// capture): peace green, an alliance blue, and no standing in the body color.
// Enemy is the one value the capture never showed, so its red is IB's
// inference from the palette the rest of the game uses for hostility.
func relationColor(r game.PlanetRelation) string {
	switch r {
	case game.PlanetAllied:
		return ansi.FgBrightBlue
	case game.PlanetPeace:
		return ansi.FgBrightGreen
	case game.PlanetEnemy:
		return ansi.FgBrightRed
	}
	return ansi.FgWhite
}

// relationColored is one status ready to print. The word carries the meaning on
// its own, so a reader who cannot tell the colors apart loses nothing.
func relationColored(s session.Session, r game.PlanetRelation) string {
	return relationColor(r) + tr(s, string(r))
}

// showRelation prints BRE's "Our current relations with X" line. The original
// prints it from the shared planet prompt, so it follows every planet a player
// names — a message, a terror op, a database lookup.
func showRelation(s session.Session, w *ctx, planet string) {
	var r game.PlanetRelation
	var silent int
	w.Read(func() {
		r = w.PlanetRelationWith(planet)
		if w.LinkQuiet(planet, time.Now()) {
			silent = w.LinkSilentDays(planet, time.Now())
		}
	})
	fmt.Fprintf(s, "%s%s %s%s%s: %s%s\n",
		ansi.FgWhite, tr(s, "Our current relations with"),
		ansi.FgBrightWhite, planet, ansi.FgWhite,
		relationColored(s, r), ansi.Reset)
	// The other half of #187: a baron spending a turn on a planet nothing has
	// come back from is told so HERE, where the planet is chosen and the turn is
	// not yet spent. It is a warning about this action, not about the board's
	// health — the sysop's half of that is a count on Game Setup — and it does
	// not refuse the send: silence is not proof the link is down, and a packet
	// posted into a quiet link still arrives when the link comes back.
	if silent > 0 {
		fmt.Fprintf(s, "%s%s%s\n", ansi.FgBrightYellow,
			WrapIndented(fmt.Sprintf(
				tr(s, "Nothing has come from %s in %d days; anything sent there may be waiting a while."),
				planet, silent), "  "),
			ansi.Reset)
	}
}

// The five IP Messages items: one planet, as many as the sender keeps naming,
// the whole league, allied planets (which IB has no list for), and one planet's
// elected Coordinator.
func ipMessageSingle(s session.Session, w *ctx) Result {
	return ipMessageToOnePlanet(s, w, false)
}

func ipMessageCoordinator(s session.Session, w *ctx) Result {
	return ipMessageToOnePlanet(s, w, true)
}

// ipMessageToOnePlanet is Single Planet and Planet Coordinator, which differ
// only in how narrowly the far side delivers what arrives.
//
// Single Planet then asks WHO on that planet, as the original does: naming the
// planet is only half the address, and BRE follows it with the same
// `(A-Y,Z=All,?=List) Send to:` toggle list local mail uses
// (send_interbbs_message, BRE.OVR 0x1f335, calling the recipient prompt at
// 0x1ed14 and its per-letter toggle at 0x1f1ac). IB went straight to the editor
// and had no way to write to one baron (#193).
//
// Planet Coordinator skips the roster: that address names an office, not a
// realm.
func ipMessageToOnePlanet(s session.Session, w *ctx, toCoordinator bool) Result {
	planets := addressablePlanets(w)
	if noPlanets(s, len(planets)) {
		return Stay
	}
	p := pickPlanet(s, w, planets)
	if p == nil {
		return Stay
	}
	if len(withPlayers(s, w, p.Name)) == 0 {
		return Stay
	}
	if toCoordinator {
		return composeIPMessage(s, w, []string{p.Name}, true)
	}
	// This board holds no scores for itself, so its own planet has no roster
	// here; a message home is delivered at once to the whole planet (sendIP).
	var home string
	w.Read(func() { home = w.Config.BoardID })
	if p.Name == home {
		return composeIPMessage(s, w, []string{p.Name}, false)
	}
	rows := remoteRecipients(w, p.Name)
	picked := runPicker(s, w, rows, 0, pickOpts{
		prompt: "Send to:", allowAll: true,
		title: fmt.Sprintf(tr(s, "Players at %s"), p.Name),
	})
	if len(picked) == 0 {
		return Stay
	}
	barons := make([]string, 0, len(picked))
	for _, i := range picked {
		barons = append(barons, rows[i].name)
	}
	return composeIPMessageToBarons(s, w, p.Name, barons)
}

// remoteRecipients is the barons on another planet for the Send Message picker,
// from the last scores packet that board sent, each under its letter at home.
func remoteRecipients(w *ctx, board string) []pickRow {
	var rows []pickRow
	w.Read(func() {
		for _, b := range w.RemoteBoards {
			if b.BoardID != board {
				continue
			}
			for _, sc := range b.LetteredScores() {
				if sc.Letter == "" {
					continue // more realms than a planet holds: no key to pick it by
				}
				rows = append(rows, pickRow{
					letter: rune(sc.Letter[0]), name: sc.Empire, protected: sc.Protected,
					land: sc.Land, score: sc.Score, nw: sc.NetWorth,
				})
			}
		}
	})
	return rows
}

// composeIPMessageToBarons writes one message per named baron on board, each
// addressed with game.IPMessage.ToEmpire so the far side drops it in that
// realm's mailbox alone. Several recipients are several messages rather than a
// recipient list on one, which is what lets this ride the packet unchanged.
func composeIPMessageToBarons(s session.Session, w *ctx, board string, barons []string) Result {
	if len(addressable(w, []string{board})) == 0 {
		ok(s, "None of those planets is on the league roster, so nothing can be sent to them yet.")
		return Stay
	}
	text, send := composeMessage(s)
	if !send || strings.TrimSpace(text) == "" {
		return Stay
	}
	fmt.Fprintf(s, "\n%s%s%s\n", ansi.FgBrightCyan, tr(s, "Saving..."), ansi.Reset)
	err := w.mutatePlayer(func(p *game.Empire) error {
		w.World.SendIPMessageToBarons(p, board, barons, text)
		return nil
	})
	if err != nil {
		fail(s, err)
		return Stay
	}
	ok(s, "Your message is on its way to %d baron(s) on %s.", len(barons), board)
	return Stay
}

func ipMessageSelect(s session.Session, w *ctx) Result {
	planets := addressablePlanets(w)
	if noPlanets(s, len(planets)) {
		return Stay
	}
	fmt.Fprintf(s, "\n%s%s%s\n", ansi.FgWhite, tr(s, "To end selection, hit enter at the prompt."), ansi.Reset)
	var chosen []string
	for {
		p := pickPlanet(s, w, planets)
		if p == nil {
			break
		}
		if !slices.Contains(chosen, p.Name) && len(withPlayers(s, w, p.Name)) > 0 {
			chosen = append(chosen, p.Name)
		}
	}
	if len(chosen) == 0 {
		return Stay
	}
	return composeIPMessage(s, w, chosen, false)
}

// ipMessageAll writes to the whole league, this board included: its own realms
// are delivered here at once, as a message addressed home always is (sendIP). A
// planet with no known player is left out, and with no player known anywhere
// else there is no league to write to.
func ipMessageAll(s session.Session, w *ctx) Result {
	var home string
	var all []string
	w.Read(func() { home, all = w.Config.BoardID, w.PlayerBoards() })
	if noPlanets(s, len(all)) {
		return Stay
	}
	if all = withPlayers(s, w, all...); len(all) == 0 {
		return Stay
	}
	return composeIPMessage(s, w, append([]string{home}, all...), false)
}

// ipMessageAllied writes to every planet the Coordinator's diplomacy chart
// calls Allied. It is the one thing that chart drives rather than describes.
func ipMessageAllied(s session.Session, w *ctx) Result {
	var allied []string
	w.Read(func() { allied = w.AlliedPlanetNames() })
	if len(allied) == 0 {
		ok(s, "We have no allied planets.")
		return Stay
	}
	if allied = withPlayers(s, w, allied...); len(allied) == 0 {
		return Stay
	}
	fmt.Fprintf(s, "\n%s%s %s%s%s\n", ansi.FgWhite, tr(s, "Writing to:"),
		ansi.FgBrightWhite, strings.Join(allied, ", "), ansi.Reset)
	return composeIPMessage(s, w, allied, false)
}

// composeIPMessage runs the same multi-line editor local mail uses and queues
// the result for each named planet. It leaves with the packets in the outbox —
// they travel on the sysop's next inter-BBS run, which is why the reply comes
// back in hours or days rather than in the same turn.
func composeIPMessage(s session.Session, w *ctx, boards []string, toCoordinator bool) Result {
	// The whole-league and allied modes never went through the picker, and a
	// board can stop being routable between the pick and the send, so the list is
	// filtered once more here — before the sender types anything.
	boards = addressable(w, boards)
	if len(boards) == 0 {
		ok(s, "None of those planets is on the league roster, so nothing can be sent to them yet.")
		return Stay
	}
	text, send := composeMessage(s)
	if !send || strings.TrimSpace(text) == "" {
		return Stay
	}
	fmt.Fprintf(s, "\n%s%s%s\n", ansi.FgBrightCyan, tr(s, "Saving..."), ansi.Reset)
	err := w.mutatePlayer(func(p *game.Empire) error {
		w.World.SendIPMessage(p, boards, toCoordinator, text)
		return nil
	})
	if err != nil {
		fail(s, err)
		return Stay
	}
	ok(s, "Your message is on its way to %d planet(s).", len(boards))
	return Stay
}
