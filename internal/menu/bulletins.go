package menu

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"unicode"

	"github.com/andy5995/immortal-barons/internal/ansi"
	"github.com/andy5995/immortal-barons/internal/bulletin"
	"github.com/andy5995/immortal-barons/internal/session"
)

// The Game Bulletins screen: the league's bulletins under a Galactic heading,
// then the board's own, numbered straight on from the last galactic one so a
// player picks by number without minding which list a bulletin came from.
//
// The original keeps every bulletin in one bulletin.lst with ^NAME markers.
// IB uses a file per bulletin under bull/ instead (see internal/bulletin): a
// league's bulletins have to travel between boards as files anyway, and .ans
// artwork does not survive being pasted into a list file.

// gameBulletins lists the bulletins and shows whichever one is chosen.
func gameBulletins(s session.Session, w *ctx) Result {
	dataDir := w.Config.DataDir
	for {
		league, badLeague := bulletin.List(dataDir, bulletin.League)
		local, badLocal := bulletin.List(dataDir, bulletin.Local)
		bad := append(append([]bulletin.Unreadable(nil), badLeague...), badLocal...)
		all := append(append([]bulletin.Bulletin(nil), league...), local...)
		if len(all) == 0 && len(bad) == 0 {
			okNoPause(s, "There are no bulletins to read.")
			pause(s)
			return Stay
		}
		listBulletins(s, league, local, bad)
		n := chooseBulletin(s, len(all))
		if n <= 0 {
			return Stay
		}
		showBulletinFile(s, all[n-1])
	}
}

// listBulletins draws the numbered list, each group under its own heading. A
// group with nothing in it gets no heading — a stand-alone board is not in a
// league and has no galactic bulletins to head. Files that could not be read are
// named under the list. The sysop is the one to tell for a league bulletin too:
// it is this board's copy that is unreadable, which the Coordinator cannot fix.
func listBulletins(s session.Session, league, local []bulletin.Bulletin, bad []bulletin.Unreadable) {
	fmt.Fprintf(s, "\n%s%s%s\n", ansi.FgBrightCyan, tr(s, "Game Bulletins"), ansi.Reset)
	n := 0
	group := func(heading string, items []bulletin.Bulletin) {
		if len(items) == 0 {
			return
		}
		fmt.Fprintf(s, "\n%s  %s%s\n", ansi.FgBrightYellow, tr(s, heading), ansi.Reset)
		for _, b := range items {
			n++
			fmt.Fprintf(s, "%s  %2d)%s %s%s%s\n",
				ansi.FgBrightWhite, n, ansi.Reset, ansi.FgWhite, bulletinTitle(b), ansi.Reset)
		}
	}
	group("Galactic", league)
	group("Local", local)
	if len(bad) > 0 {
		names := make([]string, len(bad))
		for i, b := range bad {
			names[i] = b.File()
		}
		msg := fmt.Sprintf(tr(s, "Could not read %s. Please inform the sysop."), strings.Join(names, ", "))
		fmt.Fprintf(s, "\n%s%s%s\n", ansi.FgBrightRed, wrapHanging(msg, "  ! ", "    "), ansi.Reset)
	}
	fmt.Fprintf(s, "\n%s   0)%s %s%s%s\n",
		ansi.FgBrightWhite, ansi.Reset, ansi.FgWhite, tr(s, "Quit"), ansi.Reset)
}

// bulletinTitle keeps a title inside the screen. A title comes from the first
// line of a file the sysop wrote, so nothing upstream has bounded its length.
func bulletinTitle(b bulletin.Bulletin) string {
	const max = 66
	title := []rune(b.Title)
	if len(title) <= max {
		return string(title)
	}
	return string(title[:max-3]) + "..."
}

// chooseBulletin reads the selection. Up to nine bulletins it is the menu
// engine's one-key prompt; past that a number needs more than one key, so the
// list falls back to reading a line, as the help browser's numbered list does.
func chooseBulletin(s session.Session, max int) int {
	if max <= 9 {
		return ChoiceQuit(s, max)
	}
	for {
		in := strings.TrimSpace(prompt(s, ">"))
		if in == "" {
			return 0 // Enter takes the shown Quit, as ChoiceQuit does
		}
		if q := unicode.ToLower([]rune(in)[0]); q == 'q' {
			return 0
		}
		n, err := strconv.Atoi(in)
		if err != nil || n < 0 || n > max {
			continue
		}
		return n
	}
}

// showBulletinFile prints one bulletin a screen at a time. Autowrap is off
// because ANSI artwork fills all 80 columns, and column 80 would otherwise wrap
// the cursor on top of the row's own CR/LF (see ansi.WrapOff). Clients that
// ignore the toggle (mTelnet, NetRunner, RGTerm) still double-space full-width
// rows here; the splash avoids that by positioning each row, which a paged,
// scrolling bulletin cannot do as simply.
func showBulletinFile(s session.Session, b bulletin.Bulletin) {
	data, err := os.ReadFile(b.Path)
	if err != nil {
		fail(s, err)
		return
	}
	fmt.Fprint(s, "\n", ansi.WrapOff)
	defer fmt.Fprint(s, ansi.WrapOn, ansi.Reset)
	page := &linePager{s: s, perPage: pageLines}
	for _, line := range strings.Split(strings.ReplaceAll(bulletin.Text(data), "\r\n", "\n"), "\n") {
		if !page.line(line) {
			return
		}
	}
	page.finish()
}
