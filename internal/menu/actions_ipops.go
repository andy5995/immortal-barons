package menu

import (
	"fmt"
	"slices"
	"strings"

	"github.com/andy5995/immortal-barons/internal/ansi"
	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/numfmt"
	"github.com/andy5995/immortal-barons/internal/session"
)

// actions_ipops.go — the operations sent against another planet short of a
// battle: the spy guy, the InterPlanetary special ops, the spy database, the
// terror-bombing table, and global recon.

// needsTurnPlayed wraps an InterPlanetary item that the original refuses until
// the caller has begun a turn this entry, printing the refusal in place of the
// action. Five of the menu's items carry it, read out of the dispatch in
// run_interbbs_menu (BRE.OVR 0x020caf): Send Trade Deal, Create Group Attack,
// Indiv. Attack Force and Special Operations call
// enforce_interbbs_turn_requirement (0x020a12) at sites 0x021038, 0x021051,
// 0x021076 and 0x02109b, and Join Group Attack carries its own copy of the same
// refusal inside the routine (0x02d1c5). The other nine items — the scores, the
// terrorist ops, messages, the Gooie Kablooie, SDI, the diplomacy list, the spy
// database, travel times and the bank — are exempt, and the exemption of
// Terrorist Ops matches what play on a real board shows.
//
// Every refusal PRINTS: the helper's only job is to write the line, and the
// inline copy writes it too, so no gated item redraws silently.
func needsTurnPlayed(do Action) Action {
	return func(s session.Session, w *ctx) Result {
		if !turnPlayedThisEntry(s, w) {
			return Stay
		}
		return do(s, w)
	}
}

// turnPlayedThisEntry is the same gate as a check rather than a wrapper, for an
// action that has something to SHOW before it refuses. Join Group Attack is the
// one, and this is the ORIGINAL's shape rather than a liberty taken with it: its
// refusal for that item is inline rather than in the shared helper, after the
// party table is drawn (see #162 in docs/mechanics-reference.md).
func turnPlayedThisEntry(s session.Session, w *ctx) bool {
	if w.turnPlayed {
		return true
	}
	ok(s, "You must play at least one turn each entry into the game before you can use this option.")
	return false
}

// sendSpyGuy is the Special Operations "Send SpyGuy" item: post a watcher on
// another PLANET for a paid number of days. He is not a covert agent — no agent
// is spent, he cannot be caught, and he brings back no intelligence. What he
// does is send word home the moment his hosts aim a group attack or a Gooie
// Kablooie at his own planet, and that word arrives as planet news there.
// The model is BRE's, read out of the binary; see internal/game/spyguy.go.
func sendSpyGuy(s session.Session, w *ctx) Result {
	// The original gates the whole Special Operations node on the caller's own
	// protection — the InterPlanetary menu tests it when '8' is pressed, with no
	// exemption for any item inside (`BRE.OVR 0x020F88`). IB gates the items
	// instead, and this one had been missed.
	if blockedByIPProtection(s, w) {
		return Stay
	}
	var planets []string
	var perDay int64
	var out []game.SpyGuyPosted
	w.Read(func() {
		// Only a planet with realms on it: no op leaves an empty one.
		planets = w.ScoredBoards()
		perDay = w.SpyGuyCostPerDay()
		out = w.SpyGuysOut()
	})
	// A planet this board cannot route to is not offered: the man would be
	// discarded on the way out (game.ErrSpyGuyNoRoute).
	planets = addressable(w, planets)
	if noPlanets(s, len(planets)) {
		return Stay
	}
	showSpyGuysOut(s, out)
	// The price is quoted before the target is picked, as BRE quotes it: it is
	// the same on every planet, being drawn from the sender's own size.
	fmt.Fprintf(s, "\n%s"+tr(s, "A SpyGuy costs %s%s%s gold per day.")+"%s\n",
		ansi.FgWhite, ansi.FgBrightCyan, comma(perDay), ansi.FgWhite, ansi.Reset)
	board := pickAddressee(s, w, planets)
	if board == "" {
		return Stay
	}
	// The whole stay the man can be paid for, not the part this baron happens to
	// have the gold for. The original offers only what the gold covers, which
	// tells a short baron nothing about what the office is actually for; IB
	// offers the length and deals with the money afterward, where the bank is.
	days := promptSuggested(s, "How many days would you like him to remain?",
		game.SpyGuyDefaultDays, game.SpyGuyMaxDays)
	if days < 1 {
		return Stay
	}
	// The same helper every other op on this menu uses: the refusal, the bank,
	// and then the stay if they came back with the gold for it.
	if !affordOrBank(s, w, perDay*int64(days), game.ErrCantAfford) {
		return Stay
	}
	err := w.mutateAttacker(func(p *game.Empire) error {
		return w.World.SendSpyGuy(p, board, days)
	})
	if err != nil {
		fail(s, err)
		return Stay
	}
	ok(s, "Your SpyGuy leaves for %s, and will watch it for %d days.", board, days)
	return Stay
}

// bombersOrBuy reports whether the caller holds the bombers runs Special
// Operations need, offering the missing ones when they do not rather than
// sending the player off to the Spending menu and back. IB's own: the original
// refuses and stops. It runs once the op is priced, so the quote can show what
// the bombers and the op come to together, and the bank, when it is needed, is
// offered for both: bombers bought for an op the gold then cannot send are
// bombers the player did not want.
func bombersOrBuy(s session.Session, w *ctx, runs int, opCost int64) bool {
	var need int
	var cost int64
	w.Read(func() {
		if p := w.Player(); p != nil {
			need, cost = w.BomberShortfall(p, runs)
		}
	})
	if need == 0 {
		return true
	}
	failNoPause(s, game.NeedBombersError(runs))
	bombers := plural(s, float64(need), "%.0f Bomber", "%.0f Bombers")
	total := cost + opCost
	if runs == 1 {
		okNoPause(s, "Price of %s: %s gold, %s with the operation.", bombers, comma(cost), comma(total))
	} else {
		okNoPause(s, "Price of %s: %s gold, %s with the operations.", bombers, comma(cost), comma(total))
	}
	if short, present := shortOf(w, total); present && short > 0 &&
		!bankTheShortfall(s, w, total, short, game.ErrCantAfford) {
		return false
	}
	drawOfferBox(s, ansi.FgBrightRed, tr(s, "Bombers Needed"),
		[]string{fmt.Sprintf(tr(s, "Buy %s for %s gold"), bombers, comma(cost))})
	if ChoiceQuit(s, 1) != 1 {
		return false
	}
	if err := w.mutatePlayer(func(p *game.Empire) error {
		return w.World.BuyBomberShortfall(p, runs, need, cost)
	}); err != nil {
		fail(s, err)
		return false
	}
	okNoPause(s, "%s purchased.", bombers)
	return true
}

// showSpyGuysOut lists the watchers this planet already has out, so any baron
// can see them, and so a sender can see that a planet is already watched: the
// far board keeps only the longer of two stays, and a shorter one buys nothing.
// BRE keeps no such list.
func showSpyGuysOut(s session.Session, out []game.SpyGuyPosted) {
	if len(out) == 0 {
		fmt.Fprintf(s, "\n%s%s%s\n", ansi.FgWhite, tr(s, "This planet has no SpyGuys out."), ansi.Reset)
		return
	}
	fmt.Fprintf(s, "\n%s%s%s\n", ansi.FgWhite, tr(s, "This planet's SpyGuys:"), ansi.Reset)
	for _, o := range out {
		line := fmt.Sprintf(tr(s, "%s: %s left, sent by %s"), o.Board,
			plural(s, float64(o.Days), "%.0f day", "%.0f days"), o.By)
		// Wrapped before the names are colored: the escapes are invisible on
		// screen but would count against the margin.
		fmt.Fprintf(s, "%s\n", hiTokens(WrapIndented(line, "  "), []string{o.Board, o.By}, ansi.FgBrightCyan))
	}
}

// ipSpecialOp drives every item on the interplanetary Special Operations menu
// (#49): choose a target, quote the price, confirm, and send. What "a target"
// means depends on the op — a planet for the four bombing ops, a named baron for
// the three missiles — which is why the choice branches below.
//
// The strike itself happens on the target's board when the packet lands, so the
// screen promises a report rather than printing an outcome — the same shape as
// Terrorist Ops below, and for the same reason.
func ipSpecialOp(op game.SpecialOp) func(session.Session, *ctx) Result {
	return func(s session.Session, w *ctx) Result {
		if blockedByIPProtection(s, w) {
			return Stay
		}
		// Checked before a planet is picked so a baron who cannot deliver a
		// payload, and cannot buy the means, is not walked through choosing a
		// target first. One who can buy them is offered them once the op is
		// priced (bombersOrBuy).
		var short bool
		w.Read(func() {
			if p := w.Player(); p != nil {
				short = p.Bombers < game.BombingBombersRequired
			}
		})
		if short && !militaryForSale(w) {
			fail(s, game.ErrNeedBombers)
			return Stay
		}
		// The S3-Sabre's handling mode is the sysop's, and this is the only
		// menu that fires one: in BRE the missile is an interplanetary Special
		// Operation, so the local Covert menu never had it. Under None the item
		// is not on the menu at all (sabreUnavailable).
		dial := 0
		if op == game.OpSabre {
			var mode game.SabreMode
			w.Read(func() { mode = w.Config.SabreHandling })
			if mode == game.SabreUserSelect {
				// The dial aims the missile: it picks which of the target's assets
				// the payload goes for. It is nudged by one either way in flight,
				// so a setting is a tendency rather than a promise.
				dial = min(max(promptInt(s, "Set the S3-Sabre dial (0-10)"), game.SabreDialMin), game.SabreDialMax)
			}
			// Random and Constant handling settle the dial in the game package,
			// where the config and the RNG live; the value passed here is ignored
			// under those modes.
		}
		label := tr(s, game.SpecialOpLabel(op))
		var board, baron string
		if op.TargetsPlanet() {
			// The four bombing ops wreck what the whole planet shares — its food
			// market, its trading market, its bank — so there is no baron to
			// name and asking for one would be asking a question with no answer.
			var boards []string
			w.Read(func() { boards = w.ScoredBoards() })
			if noPlanets(s, len(boards)) {
				return Stay
			}
			fmt.Fprintf(s, "\n%s%s%s\n", ansi.FgBrightYellow, fmt.Sprintf(tr(s, "%s against which planet?"), label), ansi.Reset)
			if board = pickAddressee(s, w, boards); board == "" {
				return Stay
			}
		} else {
			var found bool
			board, baron, _, found = pickRemoteTarget(s, w,
				fmt.Sprintf(tr(s, "%s against which planet?"), label),
				fmt.Sprintf(tr(s, "%s against which baron?"), label))
			if !found {
				return Stay
			}
		}
		if op.TargetsPlanet() {
			return sendBombingRuns(s, w, op, board)
		}
		// After the target is chosen, because the three missiles are priced off
		// what that realm holds — which is also where the original quotes it
		// ("Cost: N Gold", prepare_bombing_attack).
		cost := w.World.SpecialOpGoldCost(op, w.World.RemoteLand(board, baron))
		okNoPause(s, "This operation will cost %s gold.", comma(cost))
		if !askYesNoHere(s, "Send this Operation?", true) {
			return Stay
		}
		if !bombersOrBuy(s, w, 1, cost) {
			return Stay
		}
		// Accepted but short: the refusal, then the bank, rather than the send
		// simply failing at a price the player has just agreed to.
		if !affordOrBank(s, w, cost, game.ErrCantAfford) {
			return Stay
		}
		err := w.mutateAttacker(func(p *game.Empire) error {
			return w.World.SendSpecialOp(p, board, baron, op, dial)
		})
		if err != nil {
			fail(s, err)
			return Stay
		}
		ok(s, "Your %s is away against %s of %s. Word will come back with the next packet.", label, baron, board)
		return Stay
	}
}

// sendBombingRuns sends one or more runs of a bombing op at board. The count
// is IB's: the original sends one bomb per pass through the menu, which made
// five runs five trips through it (#410). Each run still costs its own gold
// and 500 Bombers and counts against the day's allowance, and each comes back
// as its own result.
func sendBombingRuns(s session.Session, w *ctx, op game.SpecialOp, board string) Result {
	var allowed, carried int
	forSale := militaryForSale(w)
	w.Read(func() {
		if p := w.Player(); p != nil {
			allowed = w.BombingRunsSendable(p)
			carried = p.Bombers / game.BombingBombersRequired
		}
	})
	// With no market to buy more, the Bombers held are a limit too, and the
	// refusal names whichever limit is the one at zero.
	most := allowed
	if !forSale {
		most = min(most, carried)
	}
	if most < 1 {
		if allowed < 1 {
			fail(s, game.ErrBombingOpsExhausted)
		} else {
			fail(s, game.ErrNeedBombers)
		}
		return Stay
	}
	// A single run is quoted too, where Terrorist Ops sends a lone agent
	// unasked: the original confirms every bomb ("Send a bomb to <planet>?").
	runs, cost := sendHowMany(s, 1, most, func(n int) int64 {
		return w.World.BombingRunsCost(op, n)
	}, true)
	if runs <= 0 {
		return Stay
	}
	if !bombersOrBuy(s, w, runs, cost) {
		return Stay
	}
	if !affordOrBank(s, w, cost, game.ErrCantAfford) {
		return Stay
	}
	err := w.mutateAttacker(func(p *game.Empire) error {
		return w.World.SendBombingRuns(p, board, op, runs)
	})
	if err != nil {
		fail(s, err)
		return Stay
	}
	label := tr(s, game.SpecialOpLabel(op))
	if runs == 1 {
		ok(s, "Your %s is away against %s. Word will come back with the next packet.", label, board)
		return Stay
	}
	ok(s, "%s of %s are away against %s. Word will come back with the next packet.",
		plural(s, float64(runs), "%.0f run", "%.0f runs"), label, board)
	return Stay
}

// spyDatabase is the read-only Spy Database viewer (sending is Special
// Operations → Send SpyGuy, or Covert Operations → Send Spy, matching BRE). It
// walks the original's select_player_information (BRE.OVR, called from both the
// System Menu and InterPlanetary Ops): a planet, the players there we hold
// intel on, then one player's reports, and back to the planet prompt.
//
// IB diverges in two places. The planet prompt offers only the planets with
// intel, where the original lists every one and answers an empty player list.
// And a game with no league has no planets to choose from, so it goes straight
// to the players, which is what lets local Send Spy results (IB's own, see
// game.SpyEntry.By) be read in a local game at all.
func spyDatabase(s session.Session, w *ctx) Result {
	var db []game.SpyEntry
	var ibbs bool
	var home string
	w.Read(func() {
		if p := w.Player(); p != nil {
			db = w.SpyReportsFor(p)
		}
		ibbs = w.Config.InterBBSEnabled()
		home = w.Config.BoardID
	})
	// A report with no military figures would print a row of zeros, and a
	// change against it a drop that never happened.
	db = slices.DeleteFunc(db, func(r game.SpyEntry) bool { return !r.HasMilitary() })
	// A local report sits under this planet whatever it was called when the
	// report was filed: a board that joins a league, or renames itself, keeps
	// its reports at home rather than under a planet that no longer exists.
	for i := range db {
		if db[i].By != "" {
			db[i].Board = home
		}
	}
	if !ibbs {
		// Intel from another planet can outlive a board's time in a league, and
		// with no league there is no planet to file it under.
		db = slices.DeleteFunc(db, func(r game.SpyEntry) bool { return r.By == "" })
	}
	if len(db) == 0 {
		ok(s, "The spy database is empty. Spies that get in file their reports here.")
		return Stay
	}
	if !ibbs {
		for spyDatabasePlayers(s, w, db, home, false) {
		}
		return Stay
	}
	for {
		fmt.Fprintf(s, "\n%s%s%s\n", ansi.FgBrightCyan, tr(s, "Select Planet to view players:"), ansi.Reset)
		p := pickPlanet(s, w, spyPlanets(w, db))
		if p == nil {
			return Stay
		}
		spyDatabasePlayers(s, w, db, p.Name, true)
	}
}

// spyPlanets is the planet prompt's list for the Spy Database: the planets
// holding a realm we have intel on, with their roster number and location. A
// board the roster does not know yet is numbered after the last one it does.
func spyPlanets(w *ctx, db []game.SpyEntry) []game.LeagueNode {
	var boards []string
	for _, r := range db {
		if !slices.Contains(boards, r.Board) {
			boards = append(boards, r.Board)
		}
	}
	var list []game.LeagueNode
	next := 0
	// Numbered from every board, relays included, so a board the roster does
	// not know never takes a relay's number.
	var all []game.LeagueNode
	w.Read(func() { all = w.LeaguePlanets() })
	for _, p := range all {
		next = max(next, p.Number)
		if !p.Relay && slices.Contains(boards, p.Name) {
			list = append(list, p)
		}
	}
	for _, b := range boards {
		if !slices.ContainsFunc(list, func(p game.LeagueNode) bool { return p.Name == b }) {
			next++
			list = append(list, game.LeagueNode{Number: next, Name: b})
		}
	}
	return list
}

// spyDatabasePlayers lists the realms on board that db holds reports on, as the
// lettered score table every player list uses, and shows the one picked. It
// reports whether one was shown. ofBoard is false in a game with no league,
// where every report is local and there is no planet to choose by or name.
func spyDatabasePlayers(s session.Session, w *ctx, db []game.SpyEntry, board string, ofBoard bool) bool {
	var groups [][]game.SpyEntry
	for _, g := range spyReportsByRealm(db) {
		if !ofBoard || g[0].Board == board {
			groups = append(groups, g)
		}
	}
	rows := spyPlayerRows(w, groups, board)
	fmt.Fprintf(s, "\n%s%s%s\n", ansi.FgWhite, tr(s, "We have information on the following players:"), ansi.Reset)
	name, chosen := pickAttackTarget(s, w.Term, rows, targetPrompt{
		ask:     tr(s, "Select a player:"),
		nothing: "We have no information on anyone there.",
	})
	if !chosen {
		return false
	}
	for _, g := range groups {
		if g[0].Empire == name {
			printSpyRealm(s, w, g, ofBoard)
		}
	}
	pause(s)
	return true
}

// spyPlayerRows is one row per realm in groups, lettered as that realm is
// everywhere else, with the figures its planet's roster carries. A realm no
// longer on that roster shows the territory its newest report saw. It takes a
// letter nobody on the planet holds or, on a full planet, one free on this list.
func spyPlayerRows(w *ctx, groups [][]game.SpyEntry, board string) []targetRow {
	var roster []targetRow
	w.Read(func() {
		if board == w.Config.BoardID {
			for _, e := range w.Empires {
				roster = append(roster, targetRow{name: e.Name, letter: e.Letter(),
					land: e.Land, score: e.Score, netWorth: w.NetWorth(e)})
			}
			return
		}
		for _, b := range w.RemoteBoards {
			if b.BoardID != board {
				continue
			}
			for _, sc := range b.LetteredScores() {
				roster = append(roster, targetRow{name: sc.Empire, letter: sc.Letter,
					land: sc.Land, score: sc.Score, netWorth: sc.NetWorth})
			}
		}
	})
	claimed := make([]string, 0, len(roster)+len(groups))
	for _, r := range roster {
		claimed = append(claimed, r.letter)
	}
	// One blank claim per listed realm, for those the roster does not hold.
	spare := game.RealmLetters(append(claimed, make([]string, len(groups))...))[len(roster):]
	rows := make([]targetRow, len(groups))
	letters := make([]string, len(groups))
	for i, g := range groups {
		newest := g[len(g)-1]
		at := slices.IndexFunc(roster, func(r targetRow) bool { return r.name == newest.Empire })
		if at >= 0 {
			rows[i] = roster[at]
		} else {
			rows[i] = targetRow{name: newest.Empire, letter: spare[0], land: newest.Land}
			spare = spare[1:]
		}
		rows[i].attackable = true
		letters[i] = rows[i].letter
	}
	kept := rows[:0]
	for i, l := range game.RealmLetters(letters) {
		if l != "" { // past the 25th there is no letter to pick it by
			rows[i].letter = l
			kept = append(kept, rows[i])
		}
	}
	return kept
}

// printSpyRealm draws one realm's reports, newest first, and under the newest
// two the change between them, which is the before and after a spy sent around
// a strike is for. The columns are the figures the
// original's spy record holds.
func printSpyRealm(s session.Session, w *ctx, reports []game.SpyEntry, ofBoard bool) {
	r := reports[0]
	title := r.Empire
	if ofBoard {
		title = fmt.Sprintf(tr(s, "%s of %s"), r.Empire, r.Board)
	}
	fmt.Fprintf(s, "\n%s%s%s\n", ansi.FgBrightCyan, title, ansi.Reset)
	printTableHead(s, w.Term, spyColumns)
	n := len(reports)
	for i := n - 1; i >= 0; i-- {
		r := reports[i]
		// Where it is known, when the report arrived: two reports on one realm
		// often share a game day.
		when := r.Date
		if !r.Filed.IsZero() {
			when = r.Filed.In(sessionZone(s)).Format("01/02 15:04")
		}
		printSpyRow(s, w.Term, ansi.FgWhite+gaPad(w.Term, when, spyColumns[0].width, false),
			[]string{numfmt.Short(r.Land), numfmt.Short(r.Troopers), numfmt.Short(r.Jets),
				numfmt.Short(r.Turrets), numfmt.Short(r.Tanks), fmt.Sprintf("%d%%", r.Morale)})
		// The change sits under the two rows it measures, not under the oldest.
		if i == n-2 {
			a, b := reports[n-2], reports[n-1]
			printSpyRow(s, w.Term, ansi.FgBrightWhite+gaPad(w.Term, tr(s, "Change"), spyColumns[0].width, false),
				[]string{signed(int64(b.Land - a.Land)), signed(int64(b.Troopers - a.Troopers)),
					signed(int64(b.Jets - a.Jets)), signed(int64(b.Turrets - a.Turrets)),
					signed(int64(b.Tanks - a.Tanks)), signed(int64(b.Morale - a.Morale))})
		}
	}
}

// spyColumns is a Spy Database table read left to right, drawn in the Join
// Group Attack table's shape (printTableHead). Counts are shortened as that
// table's are (numfmt.Short), so no figure or change needs more than 6 columns
// ("+2147m"); the widths are set by the headings, and the seven come to 76 with
// their separators.
var spyColumns = []tableColumn{
	{"Arrived", 12},
	{"Regions", 10},
	{"Troopers", 10},
	{"Jets", 10},
	{"Turrets", 10},
	{"Tanks", 10},
	{"Morale", 8},
}

// printSpyRow draws one Spy Database row: the first cell already laid out, then
// each figure right-justified in its column. Figures are bright cyan and a
// rise's "+" bright green, as the news screen colors a change: the sign carries
// the direction, so color is never the only cue.
func printSpyRow(s session.Session, t Term, first string, figures []string) {
	cells := []string{first}
	for i, f := range figures {
		cell := ansi.FgBrightCyan + gaFigure(f, spyColumns[i+1].width)
		if strings.HasPrefix(f, "+") {
			cell = strings.Replace(cell, "+", ansi.FgBrightGreen+"+"+ansi.FgBrightCyan, 1)
		}
		cells = append(cells, cell)
	}
	fmt.Fprintf(s, "%s%s\n", strings.TrimRight(strings.Join(cells, ansi.FgBrightBlack+gaSep), " "), ansi.Reset)
}

// spyReportsByRealm groups the database by realm, keeping each realm's reports
// in arrival order and the realms in the order they first appear.
func spyReportsByRealm(db []game.SpyEntry) [][]game.SpyEntry {
	type key struct{ board, empire string }
	at := map[key]int{}
	var out [][]game.SpyEntry
	for _, r := range db {
		k := key{r.Board, r.Empire}
		i, seen := at[k]
		if !seen {
			i = len(out)
			at[k] = i
			out = append(out, nil)
		}
		out[i] = append(out[i], r)
	}
	return out
}

// signed renders a change shortened like the figures beside it, with its sign,
// so a rise and a fall read apart without relying on color. The magnitude is
// shortened, not the signed figure: numfmt.Short leaves a negative in full, as
// the original's score tables do, and a large fall would widen the row.
func signed(n int64) string {
	switch {
	case n > 0:
		return "+" + numfmt.Short(n)
	case n < 0:
		return "-" + numfmt.Short(-n)
	}
	return "0"
}

// terrorTarget is the realm the Terrorist Ops menu is aimed at.
type terrorTarget struct{ board, baron string }

// terroristOps is InterPlanetary item 2. It follows the original's order
// (launch_terrorist_operation, BRE.OVR 0x2afbf; captured in
// cap/eots-ibbs-02.cap): the refusals that need no target, then the planet,
// then the baron, and only then the ops menu, which runs against that one
// baron until the agents or the day's allowance are gone. Leaving the ops menu
// goes back to the baron prompt on the same planet, and Enter there leaves.
//
// Gold is not among the up-front refusals, though the original's is: IB
// offers the bank once the count is chosen, as it does everywhere else.
func terroristOps(ops *Menu) Action {
	return func(s session.Session, w *ctx) Result {
		if blockedByIPProtection(s, w) {
			return Stay
		}
		if w.Player().Agents < 1 {
			fail(s, game.ErrNoAgents)
			return Stay
		}
		var spent bool
		w.Read(func() { spent = !w.CanTerrorOp(w.Player()) })
		if spent {
			fail(s, game.ErrTerrorOpsExhausted)
			return Stay
		}
		board, barons := pickRemotePlanet(s, w, "Terrorize which planet?")
		if board == "" {
			return Stay
		}
		for terrorAgentsLeft(w) > 0 {
			baron := pickRemoteBaronFrom(s, w.Term, barons, tr(s, "Terrorize which baron?"), protectedNoStrike)
			if baron == "" {
				return Stay
			}
			w.terror = terrorTarget{board: board, baron: baron}
			err := Run(s, w, ops)
			w.terror = terrorTarget{}
			if err != nil {
				session.End(err)
			}
		}
		return Stay
	}
}

// terrorAgentsLeft is what the Terrorist Ops menu can still send; it closes
// the menu at zero, as the original's loop does (BRE.OVR 0x2afbf, the test
// after each send).
func terrorAgentsLeft(w *ctx) int {
	p := w.Player()
	if p == nil {
		return 0
	}
	return w.TerrorAgentsSendable(p)
}

// terrorOp is one item of the Terrorist Ops menu: send agents on op against
// the baron terroristOps chose.
func terrorOp(op game.TerrorOpType) Action {
	return func(s session.Session, w *ctx) Result {
		return sendTerrorOp(s, w, w.terror, op)
	}
}

// sendTerrorOp asks how many agents, confirms the price, and sends them. The
// strike resolves on the target board's next packet run.
func sendTerrorOp(s session.Session, w *ctx, t terrorTarget, op game.TerrorOpType) Result {
	most := terrorAgentsLeft(w)
	if most < 1 {
		return Back
	}
	// The original's own wording for the three lines of a dispatch — the count,
	// the price, and what went. They are prompts and labels rather than prose:
	// short, functional, and dictated by what is being asked (see AGENTS.md on
	// where that line falls). The suggested count is 1, as the original's
	// number reader returns its lower bound on Enter (056d:01bf → 0851:0bd9).
	//
	// The whole charge is quoted only for two or more agents: the original
	// sends a lone agent without asking (BRE.OVR 0x2afbf, unit ovr_02aca8
	// +0x79f), its price being the one already on the InterPlanetary menu.
	agents, cost := sendHowMany(s, 1, most, func(n int) int64 {
		return w.TerrorOpGoldCost(w.Player(), n)
	}, false)
	if agents <= 0 {
		return Stay
	}
	// Short: the bank is opened here rather than the send simply being
	// refused, and the refusal follows only if they come back no richer.
	if !affordOrBank(s, w, cost, game.ErrCantAfford) {
		return Stay
	}
	err := w.mutateAttacker(func(p *game.Empire) error {
		var err error
		agents, err = w.World.SendTerror(p, t.board, t.baron, agents, op)
		return err
	})
	if err != nil {
		fail(s, err)
		return Stay
	}
	// No pause: the original goes straight back to the ops menu (capture).
	okNoPause(s, "%s %s sent out.", comma(agents), agentWord(s, agents))
	return Stay
}

// globalReconRequest is Coordinator Ops item 3: one scouting sweep of the whole
// league, answered with a report on every realm every other board holds. The
// answers land in the planet-wide Spy Database, so the sweep is the Coordinator
// spending their agent on everyone's behalf.
func globalReconRequest(s session.Session, w *ctx) Result {
	var boards int
	err := w.mutatePlayer(func(p *game.Empire) error {
		n, e := w.World.GlobalReconRequest(p)
		boards = n
		return e
	})
	if err != nil {
		fail(s, err)
		return Stay
	}
	if boards == 0 {
		ok(s, "No other planets are known yet, so there is nobody to scout.")
		return Stay
	}
	ok(s, "Recon requests created to all %d planets. The reports will reach the Spy Database.", boards)
	return Stay
}

// opPrice is a special operation's menu price: the op's fixed cost, from the
// same function the bill uses, so the column and the bill agree.
//
// Only the four bombing ops carry one. A missile's price depends on the target,
// which nobody has picked yet at the time the menu is drawn — which is exactly
// why the original leaves those three cells of its price column blank and quotes
// the figure after target selection instead.
func opPrice(op game.SpecialOp) func(*ctx) int {
	return func(w *ctx) int { return int(w.World.SpecialOpGoldCost(op, 0)) }
}

// agentWord is "agent" or "agents", which the original picks the same way: the
// singular is the stem and the plural takes the "s".
func agentWord(s session.Session, n int) string {
	if n == 1 {
		return tr(s, "agent")
	}
	return tr(s, "agents")
}
