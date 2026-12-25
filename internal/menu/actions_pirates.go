package menu

import (
	"fmt"
	"strings"

	"github.com/andy5995/immortal-barons/internal/ansi"
	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/session"
)

// actions_pirates.go — the Attack Pirates screen.

// pirateColors are the per-faction name colors, in game.PirateFactions order.
// The palette is BRE's, verified from BRE.EXE's color table (the 9 bytes right
// after the faction-name array): 0a 0e 0c 04 05 0d 09 03 0b.
//
// The lookup is by SLOT, not by name, so a saved world whose factions carry
// other names still gets colored (see pirateColor). That leaves this list
// paired with a list in another package by position alone, so each row carries
// the faction it paints and TestPirateColorsMatchTheFactions checks the pairing
// — a reordering of game.PirateFactions would otherwise repaint every faction
// silently.
var pirateColors = []struct {
	Faction string
	Color   string
}{
	{"Humans", ansi.FgBrightGreen},         // 10 light green
	{"Barbarians", ansi.FgBrightYellow},    // 14 yellow
	{"Nightjackals", ansi.FgBrightRed},     // 12 light red
	{"Sharks", ansi.FgRed},                 // 4 red
	{"Dunkleoids", ansi.FgMagenta},         // 5 magenta
	{"Trilobarians", ansi.FgBrightMagenta}, // 13 light magenta
	{"Raptorians", ansi.FgBrightBlue},      // 9 light blue
	{"Gorgonoids", ansi.FgCyan},            // 3 cyan
	{"Ammonians", ansi.FgBrightCyan},       // 11 light cyan
}

// pirateRaiderMark FOLLOWS the name of whichever faction raided the player at
// the start of this turn (Empire.RaidersThisTurn) — IB's own addition, not BRE's;
// see the online-baron mark it borrows its treatment from (actions_info.go).
// Translatable like scoreOnlineMark, though an arrow is unlikely to need it.
// CP437 174, pointing back at the name it marks — an arrow drawn `->` to the
// RIGHT of a name points away from it at nothing. It is the head alone: the
// guillemet is a text glyph and sits off the horizontal centerline the rule
// characters are drawn on, so `«═` reads as two separate marks rather than one
// arrow. An ASCII session gets pirateRaiderMarkASCII instead: session/ascii.go
// would render the guillemet as a bare `<`, which reads as a stray character
// rather than a mark.
//
// It sat to the LEFT of the name until 2026-08-25, with every unmarked row
// holding the column blank so the names stayed in one column. That reserved
// indent read as a formatting fault on a screen where nothing had raided (#197),
// which is the common case; the mark trails the name now and an unmarked row
// carries nothing at all.
const pirateRaiderMark = "«"

// pirateRaiderMarkASCII is the mark for a session held to 7-bit ASCII. Not
// translated: such a session is held to English (see session/ascii.go). The
// shaft is welcome here — `<` and `=` are both drawn on the baseline, which is
// the alignment the CP437 pair lacks.
const pirateRaiderMarkASCII = "<="

// raiderMark renders the mark after a single space, and nothing whatsoever for
// a faction that did not raid.
//
// The mark carries its meaning alone, so it takes the same brighter gray
// (FgWhite) the online mark's letter does — measured 9.04:1 on VGA/CP437 and
// 11.54:1 on xterm against black, where dark gray manages 2.82:1 / 5.32:1. A
// translation that reinstates a shaft (`<-`) still gets the online mark's split:
// rule characters are decoration and take the dark gray.
func raiderMark(s session.Session, raided bool) string {
	if !raided {
		return ""
	}
	mark := tr(s, pirateRaiderMark)
	if session.IsASCII(s) {
		mark = pirateRaiderMarkASCII
	}
	var b strings.Builder
	b.WriteString(" ")
	for _, r := range mark {
		if r == '═' || r == '-' || r == '=' {
			b.WriteString(ansi.FgBrightBlack)
		} else {
			b.WriteString(ansi.FgWhite)
		}
		b.WriteRune(r)
	}
	if b.Len() == 1 {
		return ""
	}
	b.WriteString(ansi.Reset)
	return b.String()
}

// raidedSlot reports whether slot is in raiders — the factions that hit the
// player at the start of this turn (Empire.RaidersThisTurn).
func raidedSlot(raiders []int, slot int) bool {
	for _, r := range raiders {
		if r == slot {
			return true
		}
	}
	return false
}

func attackPirates(s session.Session, w *ctx) Result {
	if blockedByProtection(s, w) || blockedByLocalCap(s, w) {
		return Stay
	}
	// BRE lists only the colored faction names — a faction's strength and hoard
	// are hidden, so raiding blind (not knowing which of them is fat or lean) is
	// part of the game.
	var names []string
	var raiders []int
	w.Read(func() {
		for _, p := range w.Pirates {
			names = append(names, p.Name)
		}
		if p := w.Player(); p != nil {
			raiders = p.RaidersThisTurn
		}
	})
	fmt.Fprintf(s, "\n%s%s%s\n", ansi.FgBrightCyan, tr(s, "Attack Pirates"), ansi.Reset)
	for i, name := range names {
		color := ""
		if i < len(pirateColors) {
			color = pirateColors[i].Color
		}
		fmt.Fprintf(s, "  %d) %s%s%s%s\n", i+1, color, name, ansi.Reset, raiderMark(s, raidedSlot(raiders, i)))
	}
	fmt.Fprintf(s, "  0) %s\n", tr(s, "Quit"))
	f := ChoiceQuit(s, len(names))
	if f < 1 {
		return Stay
	}
	p := w.Player()
	fmt.Fprint(s, "\n")
	troopers := promptSuggestedTight(s, "Commit how many Troopers?", 0, p.Troopers)
	jets := promptSuggestedTight(s, "Commit how many Jets?", 0, p.Jets)
	tanks := promptSuggestedTight(s, "Commit how many Tanks?", 0, p.Tanks)
	if (game.AttackForce{Troopers: troopers, Jets: jets, Tanks: tanks}).Empty() {
		ok(s, "You committed no forces; the attack is called off.")
		return Stay
	}

	// RaidFaction bounds-checks the faction index itself, so a faction that
	// vanished between the snapshot above and here just reports "no such
	// faction" instead of a stale read. Re-resolve the raider inside the
	// transaction: the p gathered above (before the commit prompts) is stale
	// after a concurrent node's reload, and clamps against the fresh stock.
	var report game.Msg
	var captured int
	var trimmed bool
	err := w.mutateAttacker(func(fp *game.Empire) error {
		// Like regularAttack: the committed force was typed against pre-prompt
		// holdings; RaidFaction clamps to the fresh stock, so say when it did.
		trimmed = troopers > fp.Troopers || jets > fp.Jets || tanks > fp.Tanks
		report, captured = w.World.RaidFaction(fp, f-1, troopers, jets, tanks)
		chargeAttackStage(fp)
		return nil
	})
	if err != nil {
		fail(s, err)
		return Stay
	}
	warnTrimmedForce(s, trimmed)
	fmt.Fprintf(s, "\n%s\n", hiNums(wrapReport(report.In(sessionLang(s)))))
	// A pirate win with land opens the same type picker a Regular Attack uses; a
	// landless faction wins gold/military only, so no picker appears (#21, BRE).
	if captured > 0 {
		allocateCaptured(s, w, captured)
	}
	pause(s)
	return Back // one attack per turn (see regularAttack)
}
