package menu

import (
	"fmt"
	"strings"
	"time"

	"github.com/andy5995/immortal-barons/internal/ansi"
	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/session"
)

// incoming.go — the Incoming view: what other planets have aimed at this one,
// counting down live (#268).
//
// IB's own screen. The original has no such list: its warnings are news lines
// and nothing else, so a baron reading "leaves in 12 hours" six hours later has
// to know when the line was written to make anything of it. The lines stay
// exactly as they are — a frozen log is the right shape for a log — and this
// screen reads the records that ride beside them.
//
// It is not a new source of knowledge. Every row came from a SpyGuy posted on
// the planet it names; a planet with no watcher out sees an empty list, and
// learns of a Gooie Kablooie only when it lands, as in the original.

// Column widths. Sized to this screen's own content, as BRE sizes each of its
// boxes: 2 of indent and four columns with a space between them come to the
// 62-column house rule the menus are drawn to.
//
// Threat is 16 rather than 15 because of the TRANSLATIONS, not the English:
// "Групповая атака" is exactly 15 and filled the cell edge to edge, leaving no
// gap before the column after it. English is the shortest thing this table ever
// holds, so sizing to it is how a table comes out looking broken in every other
// language.
const (
	inWidthPlanet = 17
	inWidthThreat = 16
	inWidthTarget = 18
	inWidthWhen   = 6
)

// inRow is one thing aimed at this planet.
type inRow struct {
	planet string
	threat string
	color  string // the threat word's color; the WORDS differ too
	target string
	when   string
	away   bool // its hour has come and it is on its way here
	// intel says how old the report is and whether a SpyGuy of ours could still
	// correct it. A threat reaches this screen only through a watcher, and the
	// reader may not be the baron who posted him.
	intel string
	stale bool // no watcher is posted there now: the report is last-known
}

// showIncoming draws the list.
func showIncoming(s session.Session, w *ctx) Result {
	rows := incomingRows(s, w)
	drawIncoming(s, w, rows)
	pause(s)
	return Stay
}

func drawIncoming(s session.Session, w *ctx, rows []inRow) {
	head := tr(s, "Incoming Attacks")
	banner := dim(ansi.FgBrightRed) + "──" + ansi.FgBrightRed + "═" + ansi.FgBrightWhite + head +
		ansi.FgBrightRed + "═" + dim(ansi.FgBrightRed) + "──" + ansi.Reset
	indent := (len([]rune(rule)) - (5 + visWidth(w.Term, head))) / 2
	if indent < 0 {
		indent = 0
	}
	fmt.Fprintf(s, "\n%s%s\n", strings.Repeat(" ", indent), banner)
	// The house inset rule under the banner, as the screens that head a table
	// draw it; the closing rules are the dim accent the menu engine closes a box
	// with, so this screen sits among the others rather than beside them.
	fmt.Fprintf(s, "%s%s%s\n", dim(ansi.FgBrightRed), insetRule(len([]rune(rule)), 12), ansi.Reset)

	if len(rows) == 0 {
		okNoPause(s, "Nothing is aimed at this planet.")
		fmt.Fprintf(s, "%s%s%s\n", dim(ansi.FgBrightRed), rule, ansi.Reset)
		return
	}
	// Where this comes from. Said only when there is something listed, so an
	// empty screen stays a bare line.
	fmt.Fprintf(s, "%s  %s%s\n", ansi.FgWhite, tr(s, "Reports from SpyGuys posted on those planets."), ansi.Reset)

	// The heading is laid out to the same widths as a row, with the last column
	// right-aligned over its right-aligned figures.
	fmt.Fprintf(s, "%s  %s %s %s %*s%s\n", ansi.FgBrightCyan,
		padColumn(w.Term, tr(s, "Planet"), inWidthPlanet),
		padColumn(w.Term, tr(s, "Threat"), inWidthThreat),
		padColumn(w.Term, tr(s, "Aimed At"), inWidthTarget),
		inWidthWhen, fitColumn(w.Term, tr(s, "When"), inWidthWhen), ansi.Reset)
	fmt.Fprintf(s, "%s%s%s\n", dim(ansi.FgBrightRed), rule, ansi.Reset)
	for _, r := range rows {
		// A force already away is painted bright red rather than yellow — and it
		// also says "away" where the others carry a figure, so the color is
		// never the only thing that marks it.
		whenColor := ansi.FgBrightYellow
		if r.away {
			whenColor = ansi.FgBrightRed
		}
		fmt.Fprintf(s, "  %s%s %s%s %s%s %s%*s%s\n",
			ansi.FgBrightWhite, padColumn(w.Term, fitColumn(w.Term, r.planet, inWidthPlanet), inWidthPlanet),
			r.color, padColumn(w.Term, r.threat, inWidthThreat),
			ansi.FgWhite, padColumn(w.Term, fitColumn(w.Term, r.target, inWidthTarget), inWidthTarget),
			whenColor, inWidthWhen, fitColumn(w.Term, r.when, inWidthWhen), ansi.Reset)
		// The age of the report and whether a watcher is still there to correct
		// it. A last-known row is dimmed, never the only sign: the text says so.
		const lead = "    "
		col := ansi.FgCyan
		if r.stale {
			col = dim(ansi.FgYellow)
		}
		// Wrapped, never cut: a translation runs longer than the English, and
		// the end of the line is where "may be out of date" sits.
		wrapped := wrapHangingTo(r.intel, lead, lead, len([]rune(rule))-2)
		for _, line := range strings.Split(wrapped, "\n") {
			fmt.Fprintf(s, "  %s%s%s\n", col, line, ansi.Reset)
		}
	}
	fmt.Fprintf(s, "%s%s%s\n", dim(ansi.FgBrightRed), rule, ansi.Reset)
}

// incomingRows gathers the list under the lock, so every countdown on the screen
// is measured from one moment.
func incomingRows(s session.Session, w *ctx) []inRow {
	var rows []inRow
	now := game.Now()
	w.Read(func() {
		for _, t := range w.IncomingThreats() {
			d, listed := incomingListed(w, t)
			if !listed {
				continue
			}
			r := inRow{}
			r.planet = t.FromBoard
			r.intel, r.stale = incomingIntel(s, now, w.HeardAt(t), w.WatchDays(t.FromBoard))
			r.when, r.away = incomingWhen(s, now, t)
			// Past its hour but not yet down, it lands on the next planetary run.
			// A weapon already down is besieging, so a row it shares a builder
			// with is about the next one, whose arrival d does not hold.
			if d != nil && d.DaysLeft == 0 && r.away && !d.ArrivesAt.IsZero() && !now.Before(d.ArrivesAt) {
				r.when = tr(s, "now")
			}
			switch t.Kind {
			case game.ThreatGooie:
				r.threat, r.color = tr(s, "Gooie Kablooie"), ansi.FgBrightRed
				r.target = tr(s, "this planet")
			default:
				r.threat, r.color = tr(s, "Group attack"), ansi.FgBrightYellow
				r.target = t.Target
				if r.target == "" {
					// The whole-planet form the group-attack table uses, so the two
					// screens spell the same thing the same way.
					r.target = tr(s, "ALL")
				}
			}
			rows = append(rows, r)
		}
	})
	return rows
}

// incomingIntel is the second line of a row: when the report came in, and
// whether a SpyGuy of ours is still posted there. Without one nothing can
// correct the report, so it reads as last-known rather than as fact.
func incomingIntel(s session.Session, now time.Time, heardAt time.Time, watchDays int) (string, bool) {
	// One whole template per case, so a language can order the clauses its own
	// way. The date is the UTC day, the same for every reader of the same report.
	if at := heardAt; !at.IsZero() {
		date, ago := at.UTC().Format("2006-01-02"), shortElapsed(now.Sub(at))
		if watchDays > 0 {
			return pluralOf(s, "reported %s (%s ago); SpyGuy there, %d day left", "reported %s (%s ago); SpyGuy there, %d days left", watchDays, date, ago), false
		}
		return fmt.Sprintf(tr(s, "reported %s (%s ago); no SpyGuy there, may be out of date"), date, ago), true
	}
	if watchDays > 0 {
		return pluralOf(s, "report date unknown; SpyGuy there, %d day left", "report date unknown; SpyGuy there, %d days left", watchDays), false
	}
	return tr(s, "report date unknown; no SpyGuy there, may be out of date"), true
}

// incomingListed reports whether the Incoming view lists t, and for a Gooie
// Kablooie the launched weapon it is about, if any. A Gooie that has landed is
// besieging rather than incoming, and the jets' picker at the top of the turn
// shows it. Only a record about THAT weapon is left out: the builder may
// already be at work on its next, and a record naming no hour or a later one is
// that. Must run under the world lock.
func incomingListed(w *ctx, t game.Threat) (*game.Annihilator, bool) {
	if t.Kind != game.ThreatGooie {
		return nil, true
	}
	d := w.IncomingFrom(t.FromBoard)
	if d == nil || !d.Launched {
		return nil, true
	}
	at := t.When()
	if d.DaysLeft > 0 && !at.IsZero() && !at.After(d.ArrivesAt) {
		return d, false
	}
	// A report that names no hour, about a weapon already in the air, is the
	// one the launch should have replaced and did not (a lapsed watcher, a lost
	// packet). Builders hold one weapon at a time until it lands, so it can only
	// be stale; showing "?" beside a weapon that has launched is the bug of #6.
	// "About that weapon" is judged by when the report was filed against when
	// the weapon went: a report heard after the launch is the next weapon's.
	if at.IsZero() && d.DaysLeft == 0 {
		if h := w.HeardAt(t); h.IsZero() || d.LaunchAt.IsZero() || h.Before(d.LaunchAt) {
			return d, false
		}
	}
	return d, true
}

// incomingCount is the number the Incoming Attacks menu item carries: the
// threats still to come. A group attack stops counting once it departs, since
// nothing here records when it lands; a Gooie counts while the view lists it,
// which is until it lands. Must run under the world lock.
func incomingCount(w *ctx) int {
	now := game.Now()
	n := 0
	for _, t := range w.Threats {
		if _, listed := incomingListed(w, t); !listed {
			continue
		}
		if at := t.When(); t.Kind == game.ThreatGooie || at.IsZero() || at.After(now) {
			n++
		}
	}
	return n
}

// incomingWhen spells the wait in the short form the Join Group Attack table
// uses (#269), so a force leaving and a force arriving read alike. A threat past
// its hour says so instead of counting down to nothing, and one whose hour was
// never named — a Gooie still being paid for — says that too.
// It reports whether the threat is already away as a flag rather than leaving
// the caller to compare the rendered text — which stopped being possible the
// moment the text was translated.
func incomingWhen(s session.Session, now time.Time, t game.Threat) (string, bool) {
	at := t.When()
	if at.IsZero() {
		return "?", false
	}
	if left := at.Sub(now); left > 0 {
		return shortDuration(left), false
	}
	// Its hour has come: the force has left, or the weapon has gone up. Either
	// way it is on its way here and the row stays for a day (ThreatMemoryHours),
	// because that is the moment the warning matters most.
	return tr(s, "away"), true
}
