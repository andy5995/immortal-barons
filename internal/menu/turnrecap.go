package menu

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/andy5995/immortal-barons/internal/ansi"
	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/i18n"
	"github.com/andy5995/immortal-barons/internal/session"
)

// turnrecap.go — what a player is shown when their turn opens and when it
// closes: the "since your last play" recap, the planetary bulletin, the mail
// waiting for them, and the income and end-of-turn reports.

// showBulletinToday is the Today's News menu action.
func showBulletinToday(s session.Session, w *ctx) Result { return showBulletin(s, w, false) }

// showBulletinYesterday is the Yesterday's News menu action.
func showBulletinYesterday(s session.Session, w *ctx) Result { return showBulletin(s, w, true) }

// showBulletin prints the Daily Bulletin header plus that day's planetary
// news lines, or a note if there is no news. yesterday selects
// BulletinYesterday/NewsYesterday instead of today's.
func showBulletin(s session.Session, w *ctx, yesterday bool) Result {
	var bulletin game.DailyBulletin
	var news game.NewsFeed
	var boardID, date string
	w.Read(func() {
		if yesterday {
			bulletin, news = w.BulletinYesterday, w.NewsYesterday
		} else {
			bulletin, news = w.TodaysBulletin(), w.NewsToday
		}
		// Only name the board in a league, where several planets file news into
		// one feed. On a stand-alone board the prefix is noise — and the default
		// name makes it read "local — Daily Bulletin" (#68).
		if w.Config.IBBS {
			boardID = w.Config.BoardID
		}
		date = w.LastMaintDate
	})
	if yesterday {
		date = prevISODate(date)
	}
	renderNewsMasthead(s, w.Term, newsDate(date))
	renderDailyBulletin(s, w.Term, bulletin, boardID)
	if len(news) == 0 {
		fmt.Fprintf(s, "\n%s\n", tr(s, "No planetary bulletins."))
		pause(s)
	} else {
		// Each item led by the red arrow, blank-line separated, with empire /
		// faction / number highlights over a white body (BRE layout). A day's
		// news can run past the screen, so it goes through the shared pager;
		// the masthead and box above it have already spent newsChromeRows of
		// the first page.
		terms := newsHighlightTerms(w)
		page := &linePager{s: s, perPage: pageLines, count: newsChromeRows}
		for _, b := range news {
			// Wrapped continuation lines indent 5 spaces, as BRE draws them
			// (docs/dev/bre-screens.md). Wrap before coloring: hiNewsItem's
			// escapes are invisible on screen but count against the margin.
			body := hiNewsItem(wrapHanging(newsStamped(s, b), "", newsItemIndent), terms)
			keepGoing := page.line("")
			for i, line := range strings.Split(body, "\n") {
				if !keepGoing {
					break
				}
				if i == 0 {
					line = newsItemArrow + " " + line
				}
				keepGoing = page.line(line)
			}
			if !keepGoing {
				break
			}
		}
		page.finish()
	}
	return Stay
}

// openTurnRecap runs the "since your last play" opening in BRE's order, read out
// of run_player_turn (BRE.EXE 0x36E1): it prints the header, then calls
// process_trade_offer (0x3855), then process_diplomatic_proposal (0x385A), then
// write_data_report (0x385F) for the numbered entries, then read_local_messages
// (0x3869). So a pending offer is answered BEFORE the recap entries it sits
// above, and the trade barter comes before the treaty. IB ran both the other way
// round until this was read.
//
// It is one function rather than four calls in playTurn so the order is
// testable: no capture can settle it, because no BRE screen anywhere shows an
// offer and numbered entries in the same recap.
func openTurnRecap(s session.Session, w *ctx) {
	reviewTradeDeals(s, w)   // pending trade-deal barters (accept/decline)
	reviewTreatyOffers(s, w) // pending treaty offers, with proposer stats
	showTurnEvents(s, w)
	lateFillStage(s, w) // goods waiting for their late bid to be paid
	spoilsStage(s, w)   // parked untyped land still needs its region types
}

// eventLog is the Messages menu's Event Log: the turn-start recap, shown on
// demand. It consumes the events the same way, so Play does not repeat them.
func eventLog(s session.Session, w *ctx) Result {
	if !showTurnEvents(s, w) {
		ok(s, "You have no new events.")
	}
	return Stay
}

// noTurnEvents reports that the recap has nothing to show. Must run under the
// world lock.
func noTurnEvents(w *ctx) bool { return eventCount(w) == 0 }

// showTurnEvents prints and clears the active empire's accumulated events, if
// any, and reports whether there were any to print. The read and clear happen together under w's lock so a concurrent
// maintenance tick or another session's action can't append between the two,
// and the empire is re-resolved inside the lock so a reload can't rebind it.
func showTurnEvents(s session.Session, w *ctx) bool {
	var events []game.Event
	var realmNames []string
	var lost *game.MailLoss
	withPlayer(w, func(p *game.Empire) {
		events = p.Events
		p.Events = nil
		lost, p.MailLost = p.MailLost, nil
		// The recap consumed everything; re-baseline the mid-session notice so an
		// event appended right after this clear still shows (takeSessionNews's
		// shrink-reset alone couldn't tell it from part of the cleared backlog).
		w.seenEvents, w.seenEventsSet = 0, true
		realmNames = recapRealmNames(w)
	})
	if lost != nil {
		// Worded here rather than filed as an event, so the date reads on this
		// reader's clock and in their language (game.MailLoss).
		when := game.StampIn(lost.Oldest, sessionZone(s))
		text := fmt.Sprintf(tr(s, "Mailbox full, deleting message from %s."), when)
		if lost.Count > 1 {
			text = fmt.Sprintf(tr(s, "Mailbox full, deleted %d messages, the oldest from %s."), lost.Count, when)
		}
		events = append(events, game.Event{When: lost.At, Text: text})
	}
	if len(events) == 0 {
		return false
	}
	showEventList(s, tr(s, "Since your last play, this has happened:"), events, realmNames)
	return true
}

// recapRealmNames is every realm's name, for showEventList to highlight. Must
// run under the world lock.
func recapRealmNames(w *ctx) []string {
	var names []string
	for _, e := range w.World.Empires {
		if e.Name != "" {
			names = append(names, e.Name)
		}
	}
	return names
}

// showEventList draws events under heading the way the recap does, a page at a
// time. The Terrorist Ops item draws its reports with it too, so they read as
// the events do.
func showEventList(s session.Session, heading string, events []game.Event, realmNames []string) {
	// Realm names and treaty types paint bright-cyan, BRE's color for both in
	// this recap (docs/dev/bre-screens.md, "Since your last play" capture).
	recapTokens := append(realmNames, game.TreatyTypes...)
	fmt.Fprintf(s, "\n%s%s%s\n\n", ansi.FgWhite, heading, ansi.Reset)
	rows := recapHeaderRows
	for i, ev := range countRepeats(events) {
		text := ev.Render(sessionLang(s), sessionZone(s))
		if ev.Count > 1 {
			text = fmt.Sprintf("%s %s", text, fmt.Sprintf(tr(s, "(%d times)"), ev.Count))
		}
		body := hiTokens(wrapReport(text), recapTokens, ansi.FgBrightCyan)
		// Rule, the body's own lines, and the blank line after it.
		entryRows := 2 + strings.Count(body, "\n")
		if rows+entryRows > recapPageRows {
			pauseTight(s)
			rows = 0
		}
		rows += entryRows
		fmt.Fprintf(s, "%s\n%s\n\n", eventRule(i+1, ev.When, sessionZone(s)), hiNums(body))
	}
	pauseTight(s)
}

// eventCount is the Event Log item's count: the entries the recap would show,
// a repeated event counted once as the recap draws it, and the mailbox-full
// line among them. Must run under the world lock.
func eventCount(w *ctx) int {
	p := w.Player()
	if p == nil {
		return 0
	}
	n := len(countRepeats(p.Events))
	if p.MailLost != nil {
		n++
	}
	return n
}

// terrorReportCount is the Terrorist Ops item's count: the entries the list
// will show, a repeated report counted once as the list draws it. Must run
// under the world lock.
func terrorReportCount(w *ctx) int {
	p := w.Player()
	if p == nil {
		return 0
	}
	return len(countRepeats(p.TerrorReports))
}

// messagesCount is the Messages item's count: the mail and the Event Log
// entries waiting behind it. Must run under the world lock.
func messagesCount(w *ctx) int { return mailCount(w) + eventCount(w) }

// systemMenuCount is the Spending menu's System Menu item's count: the Event
// Log entries and terror-op reports waiting, not mail. Terrorist Ops is hidden
// outside an inter-BBS game, so its reports count only where they can be read.
// Must run under the world lock.
func systemMenuCount(w *ctx) int {
	n := eventCount(w)
	if !ibbsHidden(w) {
		n += terrorReportCount(w)
	}
	return n
}

// terrorReports shows the interplanetary terror ops this realm was not part of,
// on its planet's side or against it, and then clears them (#384).
func terrorReports(s session.Session, w *ctx) Result {
	var reports []game.Event
	var realmNames []string
	withPlayer(w, func(p *game.Empire) {
		reports, p.TerrorReports = p.TerrorReports, nil
		realmNames = recapRealmNames(w)
	})
	if len(reports) == 0 {
		ok(s, "No terrorist operations have been reported since you last looked.")
		return Stay
	}
	showEventList(s, tr(s, "Terrorist operations since you last looked:"), reports, realmNames)
	return Stay
}

// recapPageRows is how much of the recap goes by before it waits for a key, and
// recapHeaderRows is what its own heading has already spent. An 80x24 screen
// with the Paused bar on the last row is what these leave room for; the recap is
// the one screen a player can arrive at with a whole day of entries queued, and
// a terminal without scrollback loses everything above the fold.
const (
	recapPageRows   = 22
	recapHeaderRows = 2
)

// countedEvent is one recap line and how many times its exact text was filed
// since the last play. Repeats are counted rather than listed, which is what the
// original does with a batch of interplanetary terror operations: `ipreport.dat`
// carries a MULTI_ and a SINGLE_ template per outcome and the multi form counts
// the occurrences ("... %N times!"). BRE only does this for that one report —
// its local covert resolver writes a line per operation — so counting the local
// ones too is IB's own, recorded in docs/mechanics-reference.md.
type countedEvent struct {
	game.Event
	Count int
}

// countRepeats folds events sharing the same text into one entry apiece, in the
// order each text first appeared, keeping that first entry's timestamp. Repeats
// need not be adjacent: five covert operations resolving in one maintenance pass
// interleave their successes and failures, and the player wants two lines, not
// five.
func countRepeats(events []game.Event) []countedEvent {
	var out []countedEvent
	at := make(map[string]int, len(events))
	for _, ev := range events {
		if i, seen := at[ev.Text]; seen {
			out[i].Count++
			continue
		}
		at[ev.Text] = len(out)
		out = append(out, countedEvent{Event: ev, Count: 1})
	}
	return out
}

// Recap-rule geometry, measured off a live BRE capture: the rule runs 76 columns
// and the timestamp always starts at column 48.
const (
	eventRuleWidth   = 76
	eventStampColumn = 48
)

// eventRule is the numbered, timestamped rule BRE draws above each recap entry:
//
//	─────(1)────────────────────────────────────────07/31/2026  07:43:11────────
//
// The stamp sits at a fixed column so the times line up however many entries
// there are; a world saved before events carried one draws an unbroken rule.
// The capture only shows single-digit counters, so which of the two the original
// holds fixed past nine — the column or the 76-column width — is a guess.
func eventRule(n int, when time.Time, loc *time.Location) string {
	head := fmt.Sprintf("─────%s(%s%d%s)", dim(ansi.FgBrightYellow), ansi.FgBrightYellow, n, dim(ansi.FgBrightYellow))
	plain := len([]rune(fmt.Sprintf("─────(%d)", n)))
	stamp := ""
	if !when.IsZero() {
		stamp = game.Stamp(when, loc)
	}
	fill := eventStampColumn - plain
	if fill < 1 {
		fill = 1
	}
	tail := eventRuleWidth - eventStampColumn - len([]rune(stamp))
	if tail < 0 {
		tail = 0
	}
	return ansi.FgBrightBlack + head + ansi.FgBrightBlack +
		strings.Repeat("─", fill) + stamp + strings.Repeat("─", tail) + ansi.Reset
}

// readTurnMail is the mail stop at the head of a turn. BRE asks nothing: the
// messages simply follow the recap, each read in its own box, and an empty inbox
// says so. IB used to state a count and gate the reader behind "Read them now?
// (Y/n)", which is not what the original does.
//
// atEntry is true for the stop made when Play Game is chosen, the only place BRE
// reads mail: run_player_turn calls read_local_messages once, before its turn
// loop (BRE.EXE 0x3869, loop head 0x38D7). There the whole inbox is shown, as
// BRE's does, including anything ignored earlier in the session, and an empty
// one says "You have no messages." A later turn re-checks so mail arriving from
// another node mid-session is seen (#3) — IB's own stop — but passes over what
// the player has already ignored and stays quiet when there is nothing, rather
// than repeating itself up to ten times a day.
func readTurnMail(s session.Session, w *ctx, atEntry bool) {
	skipIgnored := !atEntry
	if len(unreadMail(w, skipIgnored, false)) == 0 {
		if atEntry {
			fmt.Fprintf(s, "\n%s%s%s\n", ansi.FgWhite, tr(s, "You have no messages."), ansi.Reset)
		}
		return
	}
	mailReader(s, w, skipIgnored, false)
}

// manufacturedUnits lists what the Industrial Zones built this turn, as the
// bracketed cells the Empire Status block draws its Military row with — the
// figure and the unit in one cell, three to a line, the rest indented under the
// first bracket. It drew one line per unit type until 2026-09-10, which spent
// six lines of a screen the player reads every turn on six figures.
//
// A type that produced none is left out, as every other line of this report is,
// and a turn that built nothing prints nothing at all.
//
// The block sits between two short rules, the same divider the gold total is
// drawn under, because it is the one part of the income report that is not
// gold and it now runs across rather than down.
//
// This is a DELIBERATE DIVERGENCE from the original, which ends every one of
// those lines with "were manufactured by Industrial Zones." — five words
// repeated six times for the sake of six figures. Recorded in
// docs/dev/bre-screens.md and docs/mechanics-reference.md; do not "fix" it back
// to match a capture.
func manufacturedUnits(s session.Session, made []int, producers []*game.Region) {
	var cells []statusItem
	for i, g := range game.MilitaryGoods {
		if made[i] == 0 {
			continue
		}
		name := g.Plural
		if made[i] == 1 {
			name = g.Singular
		}
		cells = append(cells, statusCell(comma(made[i]), tr(s, name)))
	}
	if len(cells) == 0 {
		return
	}
	// The label is laid out plain and colored on the way out: statusRows
	// measures it with a rune count, which an escape sequence would inflate.
	// The original's own label while Industrial alone builds, as it does in
	// every game without a mod; otherwise the types the rules have building.
	label := tr(s, "Your Industrial Zones built:") + " "
	if len(producers) != 1 || producers[0] != game.Industrial {
		label = fmt.Sprintf(tr(s, "Your %s regions built:"), regionList(s, producers, false)) + " "
	}
	bar := strings.Repeat("─", utf8.RuneCountInString(label))
	indent := strings.Repeat(" ", utf8.RuneCountInString(label)+2)

	fmt.Fprintf(s, "  %s%s%s\n", dim(ansi.FgBrightBlue), bar, ansi.Reset)
	for _, l := range statusRows("  "+label, indent, cells, statusMilitaryPerLine) {
		fmt.Fprintf(s, "%s%s%s\n", ansi.FgWhite, l, ansi.Reset)
	}
	fmt.Fprintf(s, "  %s%s%s\n", dim(ansi.FgBrightBlue), bar, ansi.Reset)
}

// incomeReport itemizes p's per-turn income by source. It shows exactly the
// values CollectIncome credits: both derive from World.IncomeThisTurn.
func incomeReport(s session.Session, w *ctx) {
	var b game.IncomeBreakdown
	var raids []game.PirateHit
	var interest, invested, loanPaid int64
	made := make([]int, len(game.MilitaryGoods))
	var producers []*game.Region
	if !withPlayer(w, func(p *game.Empire) {
		producers = heldRegions(p, w.RegionTypesWith(p, func(r game.RegionRules) bool { return r.UnitPoints > 0 }))
		b = w.IncomeThisTurn(p)
		raids = p.PirateHits
		p.PirateHits = nil
		p.RaidersThisTurn = raiderSlots(raids)
		interest = p.LastInterest
		invested = p.InvestPaid
		loanPaid = p.LoanPaid
		for i, g := range game.MilitaryGoods {
			made[i] = *g.Made(p)
		}
	}) {
		return
	}

	type line struct {
		amount int64
		text   string
	}
	// Each region type's lines come from its row (game.Region's GoldText and
	// FoodText), in game.GoldReportOrder: the original's five gold lines in its
	// order, then any type a mod has made pay.
	golds := []line{{int64(b.Taxes), game.TaxGoldText}}
	for _, g := range game.GoldReportOrder {
		golds = append(golds, line{b.GoldFrom(g), g.GoldText})
	}
	golds = append(golds, line{int64(b.Trade), game.TradeGoldText})
	var foods []line
	for _, g := range game.FoodReportOrder {
		foods = append(foods, line{int64(b.FoodFrom(g)), g.FoodText})
	}
	// Right-align every amount to one column width so the report scans cleanly.
	var total int64
	width := 0
	for _, l := range foods {
		width = max(width, len(comma(l.amount)))
	}
	for _, l := range golds {
		if l.amount > 0 {
			total += l.amount
			if w := len(comma(l.amount)); w > width {
				width = w
			}
		}
	}
	for _, n := range []int64{total, interest, invested, loanPaid} {
		if w := len(comma(n)); w > width {
			width = w
		}
	}

	// BRE opens the income lines under its 75-column blue rule and gives them no
	// heading at all (docs/dev/bre-screens.md, "Turn income, status block,
	// maintenance"). IB drew a blue-backed "Income Report" bar of its own here
	// until 2026-08-25.
	fmt.Fprintf(s, "\n%s\n", rule75(dim(ansi.FgBrightBlue)))
	amt := func(color string, n int64, text string) {
		fmt.Fprintf(s, "  %s%*s%s  %s\n", color, width, comma(n), ansi.Reset, i18n.T(sessionLang(s), text))
	}
	for _, l := range golds {
		if l.amount > 0 {
			amt(ansi.FgBrightCyan, l.amount, l.text)
		}
	}
	if total > 0 {
		fmt.Fprintf(s, "  %s%s%s\n", dim(ansi.FgBrightBlue), strings.Repeat("─", width), ansi.Reset)
		amt(ansi.FgBrightYellow, total, "gold earned this turn.")
	}
	for _, l := range foods {
		if l.amount > 0 {
			amt(ansi.FgBrightCyan, l.amount, l.text)
		}
	}
	manufacturedUnits(s, made, producers)
	// The bank's two returns close the report, interest first (#216) and then the
	// matured investments — which is where BRE puts that line, after the
	// manufacturing figures (cap/eots-ibbs-01.cap). BRE prints no interest line at
	// all; the wording is IB's own, in the style of the lines above it.
	if interest > 0 || invested > 0 {
		// No blank line: the production block closes on a rule of its own, which
		// already separates what the realm produced from what the bank paid. BRE
		// runs its investment line straight on from the production lines too.
		if interest > 0 {
			amt(ansi.FgBrightCyan, interest, "gold was earned in bank interest.")
		}
		if invested > 0 {
			amt(ansi.FgBrightCyan, invested, "gold was earned from investment returns.")
		}
	}
	// The loan installment follows the investment line, in red, as BRE prints it.
	if loanPaid > 0 {
		amt(ansi.FgBrightRed, loanPaid, "gold was paid to the bank for loans.")
	}
	if len(raids) > 0 {
		// A blank line before the raid notices. BRE runs them straight on from
		// the production lines; separating them is IB's own readability choice
		// (docs/dev/bre-screens.md).
		fmt.Fprintln(s)
		for _, r := range raids {
			pirateHitLine(s, r)
		}
	}
	pause(s)
}

// pirateColor returns a faction's color by its slot — pirateColors, the palette
// the Attack Pirates menu paints. Keyed on the slot rather than the name so a
// world whose factions carry other names still colors them.
func pirateColor(slot int) string {
	if slot >= 0 && slot < len(pirateColors) {
		return pirateColors[slot].Color
	}
	return ansi.FgWhite
}

// raiderSlots is the distinct set of faction slots that hit in raids, in the
// order first seen — feeds Empire.RaidersThisTurn (nil when raids is empty,
// which is what leaves an old turn's mark cleared).
func raiderSlots(raids []game.PirateHit) []int {
	var slots []int
	for _, h := range raids {
		seen := false
		for _, s := range slots {
			if s == h.Slot {
				seen = true
				break
			}
		}
		if !seen {
			slots = append(slots, h.Slot)
		}
	}
	return slots
}

// pirateHitLine reports one raid the way BRE does: the faction in its own
// color, then the single thing it carried off, its figure highlighted. BRE
// writes "has captured" for every faction; IB uses "have", since the names are
// plural.
func pirateHitLine(s session.Session, h game.PirateHit) {
	unit := h.Spoil.Label()
	faction := pirateColor(h.Slot) + h.Faction + ansi.Reset
	amount := ansi.FgBrightCyan + comma(h.Amount) + ansi.Reset
	fmt.Fprintf(s, "  %s\n", fmt.Sprintf(tr(s, "%s have captured %s %s"), faction, amount, tr(s, unit)))
}

// peopleMood returns an end-of-turn flavor line keyed to popular support, on
// the original's eleven bands (game.SupportMoodBands) in IB's own wording,
// translated. Each line goes through tr() where it is written, so the string
// extractor sees it.
func peopleMood(s session.Session, support int) string {
	b := game.SupportMoodBands
	switch {
	case support <= b[0]:
		return tr(s, "The mob is at your gates — your people would be rid of you by any means.")
	case support <= b[1]:
		return tr(s, "Your people seethe with open hatred for your rule.")
	case support <= b[2]:
		return tr(s, "Riots flare through the streets almost daily.")
	case support <= b[3]:
		return tr(s, "Unrest simmers; angry crowds gather against your decrees.")
	case support <= b[4]:
		return tr(s, "Discontent runs deep — your people grumble at every order.")
	case support <= b[5]:
		return tr(s, "Your people endure your rule, but take little joy in it.")
	case support <= b[6]:
		return tr(s, "Your people go about their business, content enough.")
	case support <= b[7]:
		return tr(s, "Your people are glad to live under your banner.")
	case support <= b[8]:
		return tr(s, "Your people admire your leadership and prosper gladly.")
	case support <= b[9]:
		return tr(s, "Your people praise your name in every market square.")
	default:
		return tr(s, "Your people revere you — faith in your rule has never been higher.")
	}
}

// endOfTurnStats prints a short flavor line and the remaining turns. It does
// not pause — the caller (runTurn) immediately follows it with the "Continue
// to your next turn?" prompt, and a pause here plus that prompt were two
// consecutive single-key reads that could cross a fast typist's input.
// endOfTurnStats snapshots p under the lock first, since the daily-
// maintenance ticker (or another session) can mutate these same fields
// concurrently.
func endOfTurnStats(s session.Session, w *ctx) {
	var snap game.Empire
	if !withPlayer(w, func(p *game.Empire) { snap = *p }) {
		return
	}
	p := &snap
	fmt.Fprintf(s, "\n%s%s%s\n", ansi.FgBrightCyan, tr(s, "End of Turn Statistics:"), ansi.Reset)
	fmt.Fprintf(s, "%s\n", rule75(dim(ansi.FgBrightBlue)))
	// BRE sets the mood line off with a blank line, and sets the random event
	// off with another below (cap/kd3-01.cap, raw \r\n).
	fmt.Fprintf(s, "  %s\n\n", peopleMood(s, p.Support))
	// A flat turn prints "gained 0" rather than nothing: BRE does (cap/kd3-01.cap,
	// twice, both on riot turns), and IB used to skip the line entirely, so a
	// realm whose growth was suppressed — most often by an empty granary — was
	// told nothing at all.
	if p.LastPopGrowth >= 0 {
		fmt.Fprintf(s, "  "+tr(s, "Your dominion gained %s%s%s people.")+"\n", ansi.FgBrightCyan, comma(p.LastPopGrowth), ansi.Reset)
	} else {
		fmt.Fprintf(s, "  "+tr(s, "Your dominion lost %s%s%s people.")+"\n", ansi.FgBrightRed, comma(-p.LastPopGrowth), ansi.Reset)
	}
	statLine(s, p.LastSpoiled, "units of food spoiled.")
	if p.LastRiot {
		fmt.Fprintf(s, "  %s%s%s\n", ansi.FgBrightRed, tr(s, "Riots have broken out due to high tax rates!"), ansi.Reset)
	}
	if n := p.LastWasteSpread; n > 0 {
		// %[1]s is the grouped, colored figure; pluralOf appends the raw count
		// after it to choose the form, and the explicit index leaves it unprinted.
		fmt.Fprintf(s, "  %s\n", pluralOf(s, "%[1]s region was lost to spreading waste.", "%[1]s regions were lost to spreading waste.", n, ansi.FgBrightRed+comma(n)+ansi.Reset))
	}
	// The random event closes the block, which is where the original prints it:
	// three instances across cap/kd3-01.cap and cap/eots-ibbs-01.cap all sit as
	// the last line before the closing rule ("54 troopers are killed in a riot at
	// a local tavern.", "1050218 jets claiming to have been abducted by aliens
	// have returned."). It is the turn's own report, not an asynchronous notice.
	if p.LastRandomEvent != "" {
		fmt.Fprintf(s, "\n%s\n", hiNums(WrapIndented(tr(s, p.LastRandomEvent), "  ")))
	}
	fmt.Fprintf(s, "%s\n", rule75(dim(ansi.FgBrightBlue)))
}

// reportCivilUnrest prints what the civil-unrest step did, where the original's
// resolve_civil_unrest prints it: before any menu of the turn. Nothing prints,
// and there is no pause, on a turn with neither a civil war nor desertions.
func reportCivilUnrest(s session.Session, civilWar, deserted int) {
	if civilWar <= 0 && deserted <= 0 {
		return
	}
	if civilWar > 0 {
		fmt.Fprintf(s, "\n  %s%s%s\n", ansi.FgBrightRed, hiNums(fmt.Sprintf(civilWarLine(s, civilWar), civilWar)), ansi.Reset)
	}
	statLine(s, deserted, "troops deserted due to low morale.")
	pause(s)
}

// civilWarLine words a civil war by how much it destroyed, as the original does
// — five messages on the severity bands in game.CivilWarReportBands.
//
// None of them says what caused it, and none may: severity is filed by a food
// shortfall AND by unpaid region maintenance, and the second is the easier
// trigger by far (anything under 90% of what land upkeep was due). IB blamed
// famine outright here until 2026-09-16, which told a realm sitting on a food
// surplus that its granary had emptied.
//
// Each branch translates its own literal so the string extractor sees it; a
// helper that returns an untranslated literal for the caller to tr() is what
// kept peopleMood's lines out of the catalogs until 2026-09-25.
func civilWarLine(s session.Session, sev int) string {
	b := game.CivilWarReportBands
	switch {
	case sev <= b[0]:
		return tr(s, "Civil war! Scattered revolts cost you %d%% of your realm and its forces.")
	case sev <= b[1]:
		return tr(s, "Civil war! The revolt spreads, taking %d%% of your realm and its forces.")
	case sev <= b[2]:
		return tr(s, "Civil war! Rebellion costs you %d%% of your realm and its forces.")
	case sev <= b[3]:
		return tr(s, "Civil war! Whole provinces revolt, taking %d%% of your realm and its forces.")
	}
	return tr(s, "Civil war! Your realm all but falls apart — %d%% of it is gone.")
}
