package menu

import (
	"fmt"
	"strconv"
	"time"

	"github.com/andy5995/immortal-barons/internal/ansi"
	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/session"
)

// actions_weapons.go — the nuclear, chemical and biological weapons, the SDI
// program and the Gooie Kablooie.

// The missile prices, each reading only the target fields its own routine
// reads in the original. A mod may set the rates (game.MissileRules).
func nukePrice(w *ctx) costOf {
	return func(t targetRow) int64 { return w.World.NukeCostForLand(t.land) }
}
func chemPrice(w *ctx) costOf {
	return func(t targetRow) int64 { return w.World.ChemCostForTarget(t.people, t.land) }
}
func bioPrice(w *ctx) costOf {
	return func(t targetRow) int64 { return w.World.BioCostForTarget(t.troopers, t.people, t.land) }
}

func nuclearAttack(s session.Session, w *ctx) Result {
	return localAttack(s, w, "Nuclear Attack", nukePrice(w), true, func(a, d *game.Empire) (game.Msg, error) { return w.NuclearStrike(a, d) })
}

func chemicalAttack(s session.Session, w *ctx) Result {
	return localAttack(s, w, "Chemical Attack", chemPrice(w), true, func(a, d *game.Empire) (game.Msg, error) { return w.ChemicalStrike(a, d) })
}

func biologicalAttack(s session.Session, w *ctx) Result {
	return localAttack(s, w, "Biological Attack", bioPrice(w), true, func(a, d *game.Empire) (game.Msg, error) { return w.BiologicalStrike(a, d) })
}

func sdiProgram(s session.Session, w *ctx) Result {
	// BRE's SDI screen: four figures, then the turn's allowance and the
	// increments note, then the funding prompt. Labels white, figures
	// bright-yellow, the note gray (docs/dev/bre-screens.md).
	var funding, maint, perRegion, allowance, step, gold int64
	var strength int
	w.Read(func() {
		p := w.Player()
		funding, strength = p.SDIFunding, w.SDIStrength(p)
		step = w.SDIFundingStep()
		maint = w.SDIMaintenance(p)
		perRegion = w.SDIFundingPerRegion(p)
		allowance = min(w.SDISpendAllowance(p), p.Gold)
	})
	fmt.Fprintln(s)
	for _, row := range []struct {
		label string
		value string
	}{
		{"Total Funding: %s Gold", comma(funding)},
		{"Yearly Maintenance: %s Gold", comma(maint)},
		{"Funding / Region: %s Gold", comma(perRegion)},
		{"Current SDI Strength: %s%%", strconv.Itoa(strength)},
	} {
		fmt.Fprintf(s, "%s%s%s\n", ansi.FgWhite, hiNumsReset(fmt.Sprintf(tr(s, row.label), row.value), ansi.FgBrightYellow, ansi.FgWhite), ansi.Reset)
	}
	fmt.Fprintf(s, "\n%s%s%s\n", ansi.FgWhite,
		hiNumsReset(fmt.Sprintf(tr(s, "Maximum productive spending this year is: %s Gold."), comma(allowance)), ansi.FgBrightYellow, ansi.FgWhite), ansi.Reset)
	// The original prints this figure ungrouped ("1000 Gold"), unlike every other
	// number on the screen.
	fmt.Fprintf(s, "%s%s%s\n", ansi.FgBrightBlack,
		fmt.Sprintf(tr(s, "Note: You should only fund the SDI in increments of %d Gold."), step), ansi.Reset)
	gold = promptSuggested(s, "Add how much gold for funding?", 0, allowance)
	if gold <= 0 {
		return Stay
	}
	var level int
	var added int64
	// Re-resolve inside the transaction: FundSDI checks gold and the allowance
	// against the reloaded empire. What it took is read off the total, since it
	// keeps only whole steps of what was asked for (#290).
	err := w.mutatePlayer(func(fp *game.Empire) error {
		before := fp.SDIFunding
		var e error
		level, e = w.World.FundSDI(fp, gold)
		added = fp.SDIFunding - before
		return e
	})
	if err != nil {
		fail(s, err)
		return Stay
	}
	if added <= 0 {
		ok(s, "Nothing added: the SDI is funded only in increments of %s Gold.", comma(step))
		return Stay
	}
	fmt.Fprintf(s, "%s\n", hiNums(fmt.Sprintf(tr(s, "%s Gold added."), comma(added))))
	fmt.Fprintf(s, "%s\n", hiNums(fmt.Sprintf(tr(s, "Current SDI Strength: %s%%"), strconv.Itoa(level))))
	return Stay
}

// gooieKablooie is the planet's doomsday-weapon desk, BRE's "Gooie Kablooie
// Ops": start one, put money in, launch it, or scrap it. A planet builds one at
// a time and the barons fund it between them (#16).
func gooieKablooie(s session.Session, w *ctx) Result {
	// The InterPlanetary menu's gate, not fund_gooie_kablooie's own "not
	// available in protection" refusal: the menu tests the same predicate first
	// and that routine has no other caller, so its string is never shown.
	if blockedByIPProtection(s, w) {
		return Stay
	}
	var d *game.Annihilator
	var enabled bool
	w.Read(func() {
		enabled = w.Config.GooieKablooie
		if w.Annihilator != nil {
			c := *w.Annihilator
			d = &c
		}
	})
	if !enabled {
		ok(s, "Gooie Kablooie operations are switched off in this game.")
		return Stay
	}
	if d == nil {
		return startAnnihilator(s, w)
	}
	showAnnihilator(s, w, d)
	switch {
	case d.Launched:
		ok(s, "The Gooie Kablooie is on its way. Nothing more can be done with it.")
	case d.Funded:
		// Nobody presses a button here: the weapon launches itself once
		// construction has run, and only the Coordinator can stand it down (#114).
		var left time.Duration
		w.Read(func() { left = d.LaunchIn(game.Now(), w.GameDay) })
		if left <= 0 {
			// Its hour has come and it goes on the next run. "in 0 hours" was what
			// this said for the whole of launch day, which is what sent us looking.
			ok(s, "The Gooie Kablooie is complete and launches at %s on the next run.", d.TargetBoard)
			break
		}
		ok(s, "The Gooie Kablooie is complete. It launches at %s in %s.", d.TargetBoard, shortDuration(left))
	default:
		fundAnnihilatorPrompt(s, w, d)
	}
	return Stay
}

// fundAnnihilatorPrompt asks how many million to put in, offering at most what
// the weapon still needs and what the baron's gold in hand covers — the
// original's "(0; 105)" beside a 327 million shortfall was the baron's 105
// million (cap/eots-ibbs-03.cap). A partial payment prints nothing, as it does in
// the original; only the payment that completes the weapon is reported.
func fundAnnihilatorPrompt(s session.Session, w *ctx, d *game.Annihilator) {
	var gold int64
	w.Read(func() {
		if p := w.Player(); p != nil {
			gold = p.Gold
		}
	})
	most := min(d.CostMillion-d.PaidMillion, int(gold/game.AnnihilatorMillion))
	millions := promptSuggested(s, "How many Million Gold do you wish to put in?", 0, most)
	if millions <= 0 {
		return
	}
	var done *game.Annihilator
	err := w.mutateAttacker(func(p *game.Empire) error {
		if _, e := w.World.FundAnnihilator(p, millions); e != nil {
			return e
		}
		if a := w.World.Annihilator; a != nil && a.Funded {
			c := *a
			done = &c
		}
		return nil
	})
	if err != nil {
		fail(s, err)
		return
	}
	if done != nil {
		var left time.Duration
		w.Read(func() { left = done.LaunchIn(game.Now(), w.GameDay) })
		ok(s, "The Gooie Kablooie is complete. It launches at %s in %s.", done.TargetBoard, shortDuration(left))
	}
}

// startAnnihilator offers to begin construction, quoting what the planet will have to
// raise for the target it picks.
func startAnnihilator(s session.Session, w *ctx) Result {
	okNoPause(s, "This planet has no Gooie Kablooie.")
	if !AskYesNo(s, "Would you like to begin construction?", false) {
		return Stay
	}
	var boards []string
	w.Read(func() { boards = w.ScoredBoards() })
	if noScoredPlanets(s, len(boards)) {
		return Stay
	}
	fmt.Fprintf(s, "\n%s%s%s\n", ansi.FgBrightCyan, tr(s, "Target which planet?"), ansi.Reset)
	board := pickAddressee(s, w, boards)
	if board == "" {
		return Stay
	}
	var quote int
	w.Read(func() { quote = w.AnnihilatorQuote(board) })
	// The original's question, and its default: Yes.
	if !AskYesNo(s, fmt.Sprintf(tr(s, "It will cost your planet %s Million Gold to fund.  Accept?"), comma(quote)), true) {
		return Stay
	}
	var d *game.Annihilator
	err := w.mutateAttacker(func(p *game.Empire) error {
		if e := w.World.StartAnnihilator(p, board); e != nil {
			return e
		}
		c := *w.World.Annihilator
		d = &c
		return nil
	})
	if err != nil {
		fail(s, err)
		return Stay
	}
	// The Queen Royale's share is all that is paid on a weapon just begun, and
	// the original reports it even when it is nothing; then it goes straight on
	// to the status board and the funding prompt.
	fmt.Fprintf(s, "\n%s\n", hiNums(fmt.Sprintf(tr(s, "The Queen Royale puts %d million gold toward the Gooie Kablooie."), d.PaidMillion)))
	showAnnihilator(s, w, d)
	fundAnnihilatorPrompt(s, w, d)
	return Stay
}

// showAnnihilator prints the weapon's status board as the original draws it
// (cap/eots-ibbs-03.cap, cap/20240527-134Pho_Lazarus_Public.cap): a blank line
// before each of Target / Total Cost / Creator, the target and both figures in
// bright yellow, the creator in bright white, and fifteen spaces before
// "Cost Left:" (fund_gooie_kablooie's own string). The creator is shown by
// realm name, as the original shows it; the record keeps the builder's handle,
// which is how this board identifies them, so it is looked up here.
func showAnnihilator(s session.Session, w *ctx, d *game.Annihilator) {
	creator := d.Creator
	w.Read(func() {
		if e := w.World.SenderRealm(d.Creator, d.Realm); e != nil {
			creator = e.Name
		}
	})
	fmt.Fprintf(s, "\n%sTarget:     %s%s%s\n", ansi.FgWhite, ansi.FgBrightYellow, d.TargetBoard, ansi.Reset)
	fmt.Fprintf(s, "\n%sTotal Cost: %s%s%s mil gold               Cost Left: %s%s%s mil gold%s\n",
		ansi.FgWhite, ansi.FgBrightYellow, comma(d.CostMillion), ansi.FgWhite,
		ansi.FgBrightYellow, comma(d.CostMillion-d.PaidMillion), ansi.FgWhite, ansi.Reset)
	fmt.Fprintf(s, "\n%sCreator:    %s%s%s\n", ansi.FgWhite, ansi.FgBrightWhite, creator, ansi.Reset)
}

// annihilatorDefense is the planet's answer to a Gooie Kablooie squatting on
// it: throw jets at the thing until it dies. The original forces it on every
// baron as a turn stage rather than hiding it behind a menu item — stage 12 of
// run_player_turn, after the Attack menu — because the weapon needs the whole
// planet's air forces and a baron who never opens the InterPlanetary menu would
// never see it (#112). gameflow.go calls it from the same place.
//
// Several planets can be besieging this one at once, so the weapons are listed
// and picked by number, as the original does.
//
// The ORDER of the three questions is the original's and is not arbitrary. The
// yes/no comes first, as an early way out: this screen is forced on every baron
// on every turn, and one who is not spending jets today should not
// have to read a table to say so. In the original a "no" leaves the routine
// before the table is drawn at all (BRE.OVR 0x0f29), and the jets check sits
// between the two, so a baron with no jets is told so rather than shown a list
// of things they cannot touch. The number is asked last, and asked even when
// there is only ONE weapon on the ground — verified from the row loop, which
// has no count comparison before the prompt. IB skipped it in that case for a
// few hours on 2026-09-13, on the reasoning that asking which of one is noise;
// that was invented before the original's screen had been read.
func annihilatorDefense(s session.Session, w *ctx) {
	var landed []game.Annihilator
	var jets int
	w.Read(func() {
		for _, d := range w.Landed() {
			landed = append(landed, *d)
		}
	})
	if len(landed) == 0 {
		return
	}
	withPlayer(w, func(p *game.Empire) { jets = p.Jets })

	if !AskYesNo(s, "Do you wish to attack a Gooie Kablooie?", false) {
		return
	}
	if jets < 1 {
		ok(s, "Only jets can attack a Gooie Kablooie, and you have none.")
		return
	}

	// The list is framed like every other one the game draws — heading, rule,
	// rows, rule — rather than left as bare columns. No capture of this screen
	// exists, so the divider is the house one (rule75, as Travel Times and the
	// scores board use) in the dark gray rule characters take as decoration.
	rule := rule75(ansi.FgBrightBlack)
	fmt.Fprintf(s, "\n%s%-4s %-24s %-14s %s%s\n", ansi.FgWhite, tr(s, "#"),
		tr(s, "From"), tr(s, "Strength"), tr(s, "Days Until Self-Destruct"), ansi.Reset)
	fmt.Fprintf(s, "%s\n", rule)
	for i, d := range landed {
		fmt.Fprintf(s, "%s%-4d %s %-14s %d%s\n", ansi.FgBrightWhite, i+1,
			padColumn(w.Term, d.Creator, 24), fmt.Sprintf("%d%%", d.Intact), d.DaysLeft, ansi.Reset)
	}
	fmt.Fprintf(s, "%s\n", rule)

	// A number past the end is ASKED AGAIN, not taken as a cancel: the original's
	// bounded-integer reader loops back to its input loop on an over-max value
	// and shows the limit (BRE.EXE 0x92eb, reached from both of this screen's
	// number prompts), so only an empty answer leaves. IB canceled on any
	// out-of-range value until 2026-09-13, which threw a baron out of a forced
	// turn screen for a typo.
	var target game.Annihilator
	for {
		pick := promptInt(s, "Enter Gooie Number (0 to cancel)?")
		if pick < 1 {
			return
		}
		if pick <= len(landed) {
			target = landed[pick-1]
			break
		}
		// failNoPause, not fail: the original loops straight back to its input
		// loop, so a keypress between the refusal and the re-ask is one the
		// original does not want and the baron did not earn.
		failNoPause(s, fmt.Errorf(tr(s, "There are only %d to choose from."), len(landed)))
	}
	send := promptSuggested(s, "Send how many jets?", 0, jets)
	if send < 1 {
		return
	}
	var knocked, lost int
	err := w.mutatePlayer(func(p *game.Empire) error {
		var e error
		knocked, lost, e = w.World.InterceptAnnihilator(p, target.Creator, send)
		return e
	})
	if err != nil {
		fail(s, err)
		return
	}
	var gone bool
	w.Read(func() { gone = w.IncomingFrom(target.Creator) == nil })
	fmt.Fprintf(s, "%s\n", hiNums(fmt.Sprintf(tr(s, "%s jets were destroyed in the attack!"), comma(lost))))
	if gone {
		ok(s, "The Gooie Kablooie was DESTROYED!")
		return
	}
	ok(s, "%d%% of the Gooie Kablooie destroyed!", knocked)
}
