package menu

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/andy5995/immortal-barons/internal/ansi"
	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/session"
)

// bulletinfiles.go — the scoreboard and news, written out as files a BBS can
// show on its own bulletin menu (#233). The original wrote these too; a sysop
// coming from it expects the entry on their menu to fill in.
//
// Every screen here is the one a player sees, rendered to a file instead of a
// terminal: a Session is an io.Writer, so the same function draws both. That
// is the point of the seam, and it is why these files cannot drift away from
// what the game shows. Do NOT add a second layout here.
//
// Two files per bulletin, as the original wrote them: .ans keeps the color,
// .txt is the same screen with the escapes stripped by the plain writer the
// door already uses for a caller with no ANSI.
//
// Both are CP437, not UTF-8. A .ans file is a CP437 artifact by definition --
// PabloDraw, Moebius and a BBS bulletin display all read it that way -- so
// emitting the box rules as UTF-8 gave every one of them two mojibake
// characters where one rule should be, which is how this was reported. It is
// also what the door's own default charset writes, so a bulletin now looks
// like the screen it was drawn from.

// bulletinRender is one bulletin: the file's base name, the name it goes by on
// its web page, and how to draw it. The title is a function of the session so
// it comes from the same place the screen's own heading does, rather than being
// restated here as a second copy that could drift.
type bulletinRender struct {
	base  string
	title func(s session.Session) string
	draw  func(s session.Session, w *ctx)
}

// WriteBulletins draws every bulletin file for this board. A blank directory
// means the sysop does not want them, which is how the original's own setting
// worked -- there, an empty path per file; here, one directory for the set.
//
// Errors are collected rather than returned on the first: a bulletin nobody can
// write is worth reporting, but it must not stop the rest, and it must never
// stop the run that called this.
func WriteBulletins(w *game.World, dir string) []error {
	if dir == "" {
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return []error{err}
	}
	// The game clock, never the session's wall-clock Today: it is the day the
	// news being reported belongs to, not the day of whoever ran the step, and
	// Today is a per-SESSION field that the scheduled run leaves empty anyway.
	// It is also the date the in-game news screen prints, so a bulletin file and
	// the screen showing the same news cannot disagree about what day it is.
	day := w.LastMaintDate
	// Term{} is CP437 -- the charset these files are written in, and the one the
	// column measuring has to agree with or a realm name pads short.
	c := &ctx{World: w, Term: Term{}, day: day}
	bulletins := []bulletinRender{
		{"scores", titled("Scoreboard"), func(s session.Session, c *ctx) { printScores(s, c) }},
		{"tdynews", titled("Today's News"), func(s session.Session, c *ctx) { writeNewsBulletin(s, c, true) }},
		{"yesnews", titled("Yesterday's News"), func(s session.Session, c *ctx) { writeNewsBulletin(s, c, false) }},
	}
	// The World Report, the planets list and the eight league rankings are the
	// LEAGUE's. A board that plays alone has no world to report on, and a page
	// headed "World Report" listing one planet's skirmishes would promise
	// something the board does not have; a "Top Planets" table of one planet
	// says as little.
	if w.Config.InterBBSEnabled() {
		bulletins = append(bulletins, bulletinRender{"world", titled("World Report"), writeWorldReport})
		bulletins = append(bulletins, bulletinRender{"planets", titled("Planets and Players"), writePlanetsBulletin})
		bulletins = append(bulletins, rankBulletins()...)
	}
	// The web pages are drawn from a UTF-8 pass rather than from the CP437 bytes:
	// a page is UTF-8, and the column measuring that pads a realm name has to
	// agree with the charset it is measuring for. It is the same draw function
	// either way, so this is one layout rendered twice, not two layouts.
	web := &ctx{World: w, Term: Term{UTF8: true}, day: day}
	// What the board calls itself on its own web pages. BoardID is the fallback
	// because for most boards the two are the same word; it is not the default
	// because BoardID has to match the league roster character for character,
	// and a name written for a reader should not be pinned to that.
	boardName := w.Config.BBSName
	if boardName == "" {
		boardName = w.Config.BoardID
	}

	errs := writeBulletinTemplates(dir)
	for _, b := range bulletins {
		var buf bytes.Buffer
		b.draw(session.NewCP437Writer(session.NewWriter(&buf)), c)
		if err := writeBulletinPair(dir, b.base, buf.Bytes()); err != nil {
			errs = append(errs, err)
		}
		var page bytes.Buffer
		s := session.NewWriter(&page)
		b.draw(s, web)
		names := pageNames{
			title:    b.title(s),
			bbs:      boardName,
			boardURL: w.Config.BoardURL,
			pageURL:  bulletinPageURL(w.Config.BulletinURL, b.base),
			date:     day,
			game:     tr(s, "Immortal Barons"),
		}
		if err := writeBulletinHTML(dir, b.base, names, page.Bytes()); err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}

// titled names a bulletin whose page heading is not drawn from a table.
func titled(name string) func(session.Session) string {
	return func(s session.Session) string { return tr(s, name) }
}

// writeBulletinPair writes the colored and the plain form of one bulletin.
// The plain one goes through the same writer a caller with no ANSI gets, so the
// two can never disagree about what stripping means.
func writeBulletinPair(dir, base string, ansi []byte) error {
	if err := writeFileIfChanged(filepath.Join(dir, base+".ans"), ansi); err != nil {
		return err
	}
	var plain bytes.Buffer
	if _, err := session.NewPlain(session.NewWriter(&plain)).Write(ansi); err != nil {
		return err
	}
	return writeFileIfChanged(filepath.Join(dir, base+".txt"), plain.Bytes())
}

// writeBulletinPair's files are read by whatever the BBS shows them with, which
// may be reading one at the moment it is rewritten. Writing only on a change
// keeps a quiet board's bulletins from being rewritten every run, and the
// rename makes the swap atomic for a reader.
func writeFileIfChanged(path string, data []byte) error {
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
		return nil
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// dayBefore is the previous calendar day, for the yesterday bulletin's
// masthead. An unparseable date is returned unchanged rather than guessed at:
// a wrong date on a bulletin is worse than the one the world already holds.
func dayBefore(date string) string {
	d, err := time.Parse("2006-01-02", date)
	if err != nil {
		return date
	}
	return d.AddDate(0, 0, -1).Format("2006-01-02")
}

// writeNewsBulletin draws one day's planet news, the same screen the news menu
// shows, with its masthead.
func writeNewsBulletin(s session.Session, w *ctx, today bool) {
	var date string
	var lines game.NewsFeed
	var bulletin game.DailyBulletin
	w.Read(func() {
		if today {
			date, lines, bulletin = w.day, w.NewsToday, w.TodaysBulletin()
		} else {
			// The frozen day carries no date of its own, so the masthead names
			// the day it is: the one before the board's current date.
			date, lines, bulletin = dayBefore(w.day), w.NewsYesterday, w.BulletinYesterday
		}
	})
	renderNewsMasthead(s, w.Term, date)
	renderDailyBulletin(s, w.Term, bulletin, w.Config.BoardID)
	fmt.Fprint(s, "\n")
	if len(lines) == 0 {
		okNoPause(s, "No news.")
		return
	}
	for _, line := range lines {
		fmt.Fprintf(s, "  %s\n", strings.TrimSpace(newsStamped(s, line)))
	}
}

// The report is wider than the menu rule because a board name and two realm
// names have to fit side by side, and BRE sizes each screen to its own content
// rather than to a house width. Still inside 80 columns.
const (
	dateCol   = 10 // YYYY-MM-DD
	planetCol = 17
	sideCol   = 17
)

// worldRule is the report's rule, with junction where it crosses the bar
// after the date column ("─" where nothing crosses it).
func worldRule(junction string) string {
	return strings.Repeat("─", 2+dateCol+1) + junction +
		strings.Repeat("─", 1+planetCol+1+sideCol+1+sideCol+1+8)
}

// writeWorldReport draws the league's wars: every attack fought anywhere the
// board has heard from, newest first. Asked for by a sysop who had each board's
// own scoreboard and wanted to see the fighting (#233).
//
// ATTACKS and WMD STRIKES. A terror op is still not here: the report is about
// force landing on a realm, and a covert operation is a different story the news
// already tells. Strikes were excluded until 2026-09-07 on the reasoning that a
// weapon landing on a city is not armies meeting -- true, but it left the report
// blank in a league whose fighting is mostly missiles, which is how it was first
// noticed. Nothing filters terror ops out at this end; they never enter the log.
func writeWorldReport(s session.Session, w *ctx) {
	var battles []game.BattleLogEntry
	var here string
	date := w.day
	w.Read(func() {
		here = w.Config.BoardID
		battles = append(battles, w.Battles...)
		if date == "" { // in-game: the game day, in the news screen's form
			date = newsDate(w.LastMaintDate)
		}
	})
	// Its own heading, not the news masthead: that one names the news file and
	// draws the planet's banner under it, neither of which belongs on a report
	// about the whole league.
	leagueHeading(s, date, "World Report", ansi.FgBrightRed+worldRule("─")+ansi.Reset)

	if len(battles) == 0 {
		okNoPause(s, "No battles have been fought yet.")
		return
	}
	bar := dim(ansi.FgBrightRed) + "│" + ansi.Reset
	fmt.Fprintf(s, "%s  %s %s%s %-*s %-*s %-*s %s%s\n", ansi.FgBrightCyan,
		padColumn(w.Term, tr(s, "Date"), dateCol), bar, ansi.FgBrightCyan,
		planetCol, tr(s, "Planet"), sideCol, tr(s, "Attacker"),
		sideCol, tr(s, "Defender"), tr(s, "Outcome"), ansi.Reset)
	fmt.Fprintf(s, "%s%s%s\n", dim(ansi.FgBrightRed), worldRule("┼"), ansi.Reset)
	for i := len(battles) - 1; i >= 0; i-- {
		b := battles[i]
		planet := b.Planet
		if planet == "" || planet == here {
			planet = tr(s, "here")
		}
		// The outcome is what a reader scans for, so it carries the color --
		// and the WORDS differ too, so the plain file and a monochrome terminal
		// say the same thing color alone would.
		outcome, color := worldReportOutcome(s, b)
		fmt.Fprintf(s, "  %s%s %s%s %s %s %s %s%s%s\n",
			ansi.FgWhite, padColumn(w.Term, b.Date, dateCol), bar, ansi.FgWhite,
			padColumn(w.Term, planet, planetCol),
			padColumn(w.Term, b.Attacker, sideCol),
			padColumn(w.Term, b.Defender, sideCol),
			color, outcome, ansi.Reset)
	}
	fmt.Fprintf(s, "%s%s%s\n", dim(ansi.FgBrightRed), worldRule("┴"), ansi.Reset)
}

// showWorldReport is the Entry menu's World Report (#343). The report can run
// to MaxBattleLog rows, so it is drawn into a buffer and paged; drawing through
// the pager directly would cut the bulletin file at its first page, since a
// file has no key to answer the pause with.
func showWorldReport(s session.Session, w *ctx) Result {
	var buf bytes.Buffer
	writeWorldReport(&langSession{Session: session.NewWriter(&buf), c: w}, w)
	page := &linePager{s: s, perPage: pageLines}
	for _, line := range strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n") {
		if !page.line(line) {
			return Stay
		}
	}
	page.finish()
	return Stay
}

// leagueHeading is the masthead of a bulletin about the whole league: the game,
// the bulletin's name, the game day, and a rule under them.
func leagueHeading(s session.Session, date, title, rule string) {
	fmt.Fprintf(s, "\n%s%s%s v%s%s", ansi.FgBrightYellow, tr(s, "Immortal Barons"),
		ansi.FgBrightWhite, game.Version, ansi.Reset)
	fmt.Fprintf(s, "  %s%s%s", ansi.FgWhite, tr(s, title), ansi.Reset)
	if date != "" {
		fmt.Fprintf(s, "%s%s%s", strings.Repeat(" ", 4), ansi.FgWhite, date)
	}
	fmt.Fprintf(s, "%s\n%s\n\n", ansi.Reset, rule)
}

// writePlanetsBulletin lists every planet in the league with the players on it,
// including a planet nobody plays on yet. The rankings cannot show that: they
// are built from realms, so a planet with none never gets a row.
//
// Human realms only, as the score packets carry them. A planet on the roster
// that has not yet sent scores is not shown as empty -- it may have players this
// board has not heard about -- so it says so instead.
func writePlanetsBulletin(s session.Session, w *ctx) {
	type planet struct {
		node    game.LeagueNode
		heard   bool
		players []string
	}
	var planets []planet
	w.Read(func() {
		players := map[string][]string{}
		for _, r := range ipScoreRowsLocked(w) {
			if r.name != "" {
				players[r.planet] = append(players[r.planet], r.name)
			}
		}
		heard := map[string]bool{w.Config.BoardID: true}
		for _, b := range w.RemoteBoards {
			heard[b.BoardID] = true
		}
		for _, n := range w.AllPlanets() {
			if n.Relay {
				continue
			}
			p := planet{node: n, heard: heard[n.Name], players: players[n.Name]}
			sort.Slice(p.players, func(i, j int) bool {
				return strings.ToLower(p.players[i]) < strings.ToLower(p.players[j])
			})
			planets = append(planets, p)
		}
	})
	leagueHeading(s, w.day, "Planets and Players", rule75(ansi.FgBrightRed))
	for _, p := range planets {
		fmt.Fprintf(s, "%s%2d %s%s%s\n",
			ansi.FgBrightRed, p.node.Number,
			ansi.FgBrightWhite, p.node.Name, ansi.Reset)
		// Words, not a blank, so an empty planet reads as one and not as a
		// gap in the file.
		switch {
		case !p.heard:
			fmt.Fprintf(s, "      %s%s%s\n", ansi.FgBrightYellow, tr(s, "(no report yet)"), ansi.Reset)
		case len(p.players) == 0:
			fmt.Fprintf(s, "      %s%s%s\n", ansi.FgWhite, tr(s, "(no players)"), ansi.Reset)
		}
		for _, name := range p.players {
			fmt.Fprintf(s, "      %s%s%s\n", ansi.FgBrightCyan, name, ansi.Reset)
		}
	}
	fmt.Fprintf(s, "%s\n", rule75(dim(ansi.FgBrightRed)))
}

// worldReportOutcome words one battle. Color never carries the meaning on its
// own -- the words differ too, so the report reads the same on a monochrome
// terminal and in the plain-text file.
func worldReportOutcome(s session.Session, b game.BattleLogEntry) (string, string) {
	switch {
	// A WMD strike is not an attack and does not win or hold ground, so it is
	// worded by its warhead instead of by an outcome. Its own color too, so a
	// reader scanning the column can tell the two kinds of violence apart --
	// and the WORD differs, which is what carries it in the plain-text file.
	case b.Weapon != "":
		return tr(s, b.Weapon), ansi.FgBrightMagenta
	case b.Crushed:
		return tr(s, "CRUSHED"), ansi.FgBrightRed
	case b.Won && b.Land > 0:
		return fmt.Sprintf(tr(s, "took %d"), b.Land), ansi.FgBrightYellow
	case b.Won:
		return tr(s, "won"), ansi.FgBrightGreen
	}
	return tr(s, "held"), ansi.FgBrightCyan
}

// rankBulletinFiles pairs each league ranking with the file it is written to.
// The original wrote these eight as BBSSCORE / PLYWLAND and the rest; IB keeps
// its own lower-case names, matching the three it already writes, but the
// ordering and the meanings are the original's. WLAND is net-worth DENSITY --
// net worth per region -- not world land, which the name does not give away.
var rankBulletinFiles = []struct {
	base string
	kind ipRankKind
}{
	{"bbsscore", ipRankPlanetScore},
	{"bbsworth", ipRankPlanetNW},
	{"bbsland", ipRankPlanetLand},
	{"bbswland", ipRankPlanetDensity},
	{"plyscore", ipRankPlayerScore},
	{"plyworth", ipRankPlayerNW},
	{"plyland", ipRankPlayerLand},
	{"plywland", ipRankPlayerDensity},
}

// rankBulletins is the eight league rankings as bulletin files: the same tables
// the InterBBS Scores menu draws, written out instead of paged.
//
// Each gathers its own rows rather than sharing one slice, because the renderer
// sorts what it is given in place and these run one after another.
func rankBulletins() []bulletinRender {
	out := make([]bulletinRender, 0, len(rankBulletinFiles))
	for _, r := range rankBulletinFiles {
		out = append(out, bulletinRender{
			r.base,
			func(s session.Session) string { return ipScoreViewName(s, r.kind) },
			func(s session.Session, c *ctx) {
				renderIPScoreRank(s, c.Term, ipScoreRows(c), r.kind)
			},
		})
	}
	return out
}

// bulletinPageURL is where this bulletin's page will be read from, for a header
// that wants to name its own address. It is empty when the sysop has not said
// where the directory is served from, which is the common case and not an error:
// a board serving no website still writes the files.
func bulletinPageURL(base, name string) string {
	if base == "" {
		return ""
	}
	return strings.TrimSuffix(base, "/") + "/" + name + ".html"
}
