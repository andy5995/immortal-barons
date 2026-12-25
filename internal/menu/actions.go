package menu

import (
	"errors"
	"fmt"
	"strings"

	"github.com/andy5995/immortal-barons/internal/ansi"
	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/session"
)

// errRealmChanged is the abort-on-conflict notice: a mutating action re-resolves
// the active empire inside its transaction and, if it has been removed between
// the prompt and the write, aborts cleanly with this rather than dereferencing a
// nil empire. Elimination does not remove a realm (its husk stays until a
// sweep); what does is a maintenance sweep of dead or unplayed realms, a sysop
// delete or rename, or a reset.
var errRealmChanged = errors.New("The realm has changed — try again.")

// errTargetGone aborts a targeted action (attack, strike, covert op) when the
// chosen target empire is no longer among the actor's valid targets after the
// world reloads inside the transaction — eliminated, abdicated, or shielded by
// another node between the target pick and the write.
var errTargetGone = errors.New("Your target is no longer there.")

// errLeagueProtected refuses an action against another realm while the player's
// own is under the League Coordinator's protection.
var errLeagueProtected = errors.New("Your realm is under the League Coordinator's protection.")

// buyGood is the Spending menu's action for one row of the goods table (#209):
// the row carries the label, the price and the stock, so the three cannot be
// paired up wrongly at the call site the way twelve hand-written items could.
func buyGood(g *game.Good) Action {
	return buyUnit(g.Plural, g.Military,
		func(w *ctx) int { return w.UnitPrice(w.Player(), g) }, buyer(g))
}

// buyUnit is the mechanism under it — prompt for a quantity, apply, report —
// with the price and the transaction passed in. Kept separate from the row so a
// test can drive it with a price that moves under the prompt, which is how the
// lock discipline is checked.
func buyUnit(label string, military bool, unit func(*ctx) int, apply func(*game.World, *game.Empire, int) error) Action {
	return func(s session.Session, w *ctx) Result {
		p := w.Player()
		if military && !buyMilitaryAllowed(s, w) {
			return Stay
		}
		n := promptQuantity(s, label, unit(w), p.Gold)
		if n <= 0 {
			return Stay
		}
		return applyBuy(s, w, label, n, apply)
	}
}

// affordOrBank is what happens when a quoted price is beyond the gold in hand:
// the refusal, and then the bank, opened where the player stands. It reports
// whether they can now pay — a trip to the bank changes the answer, so the cost
// is measured again on the way out, and someone who comes back no richer simply
// stops, the refusal already said.
//
// EVERY path that quotes a price and then spends it goes through this: the
// covert menu, terror ops, the interplanetary Special Operations, and the
// SpyGuy's stay. Each passes its own refusal, because the original words them
// differently per menu. Reach for it wherever a new one appears — a price a
// player has just agreed to should not fail against a bank balance they were
// never offered the chance to draw on.
func affordOrBank(s session.Session, w *ctx, cost int64, refusal error) bool {
	n, present := shortOf(w, cost)
	if !present || n <= 0 {
		return true
	}
	// One beat, not two: the refusal prints WITHOUT its pause, because the
	// question that follows is what the player is being asked to answer. A pause
	// between them makes the refusal look like the end of the road, which is
	// exactly what it no longer is.
	failNoPause(s, refusal)
	return bankTheShortfall(s, w, cost, n, refusal)
}

// bankTheShortfall is affordOrBank after its opening refusal, for a caller that
// has already said why the gold is needed: offer the bank for the shortfall,
// then measure again.
func bankTheShortfall(s session.Session, w *ctx, cost, short int64, refusal error) bool {
	visited := offerBank(s, w, short)
	if n, present := shortOf(w, cost); !present || n <= 0 {
		return true
	}
	// Came back from the bank no richer: say why nothing is going to happen. The
	// first refusal is a screen of bank menu away by now, and an action that just
	// stops is the thing this whole path exists to avoid.
	if visited {
		fail(s, refusal)
	}
	return false
}

// shortOf is how far the caller's gold in hand falls short of cost. present
// reports the caller's own empire; gone is a realm that changed under the
// session (another node, a reset). The helpers above stand aside then rather
// than refusing on a zero purse, so the action that follows reports what
// actually happened instead of a shortfall that was never the problem.
func shortOf(w *ctx, cost int64) (n int64, present bool) {
	var gold int64
	w.Read(func() {
		if p := w.Player(); p != nil {
			gold, present = p.Gold, true
		}
	})
	return cost - gold, present
}

// buyer adapts one row to applyBuy's transaction shape.
func buyer(g *game.Good) func(*game.World, *game.Empire, int) error {
	return func(w *game.World, e *game.Empire, n int) error { return w.Buy(e, g, n) }
}

// sellGood is the same for the Sell menu.
func sellGood(g *game.Good) Action {
	return sellUnit(g.Plural, func(e *game.Empire) int { return *g.Count(e) },
		func(w *game.World, e *game.Empire, n int) error { return w.Sell(e, g, n) })
}

// buyMilitaryAllowed reports whether the league lets army units be bought on the
// open market, printing the refusal when it does not. The knob's other setting
// makes players build them through industry instead; Limited mode's daily market
// pool isn't built yet, so it behaves like Yes.
func buyMilitaryAllowed(s session.Session, w *ctx) bool {
	if !militaryForSale(w) {
		fail(s, game.ErrMilitaryNotForSale)
		return false
	}
	return true
}

// militaryForSale is that gate without the refusal, for a caller that words its
// own (bombersOrBuy).
func militaryForSale(w *ctx) bool { return w.Config.BuyMilitary != game.BuyNo }

// promptQuantity asks how many of a unit to buy, offering as the ceiling what
// the treasury can afford at that price.
func promptQuantity(s session.Session, label string, price int, gold int64) int {
	return promptSuggested(s, fmt.Sprintf(tr(s, "%s — %d gold each. How many?"), tr(s, label), price),
		0, game.UnitsAffordable(gold, price))
}

// buyCarriers is the plain carrier buy, preceded by a note of how many more the
// realm's own jets need. Jets bought without lift are silently inert — the
// Offense screen grounds them and nothing before it says so — and the carrier
// screen is where a player can do something about it. The note is information
// only: it changes neither the prompt nor its default.
func buyCarriers(s session.Session, w *ctx) Result {
	if !buyMilitaryAllowed(s, w) {
		return Stay
	}
	p := w.Player()
	if short := game.CarrierShortfall(p); short > 0 {
		note := fmt.Sprintf(tr(s, "Your %s Jets need %s more Carriers before they can all fly."),
			comma(p.Jets), comma(short))
		fmt.Fprintf(s, "\n%s\n", hiNums(WrapIndented(note, "  ")))
	}
	n := promptQuantity(s, "Carriers", w.UnitPrice(p, game.Carrier), p.Gold)
	if n <= 0 {
		return Stay
	}
	return applyBuy(s, w, "Carriers", n, buyer(game.Carrier))
}

// buyJets buys jets, offering — for an order big enough to need one — to fold
// carriers into the same gold so the jets can actually reach a battle. Jets are
// the one unit that is inert without another (JetsPerCarrier of them per
// carrier), and a player who buys the flight and forgets the lift finds out at
// the attack screen. IB's own; the original leaves the two purchases separate.
func buyJets(s session.Session, w *ctx) Result {
	if !buyMilitaryAllowed(s, w) {
		return Stay
	}
	n := promptQuantity(s, "Jets", w.UnitPrice(w.Player(), game.Jet), w.Player().Gold)
	if n <= 0 {
		return Stay
	}
	if n <= game.JetsPerCarrier || !askCarriersIncluded(s, w, n) {
		return applyBuy(s, w, "Jets", n, buyer(game.Jet))
	}
	var jets, carriers int
	err := w.mutatePlayer(func(p *game.Empire) error {
		var e error
		jets, carriers, e = w.World.BuildJetsWithCarriers(p, n)
		return e
	})
	if err != nil {
		fail(s, err)
		return Stay
	}
	fmt.Fprintf(s, "\n  %s%s%s\n", ansi.FgGreen,
		fmt.Sprintf(tr(s, "%s Jets and %s Carriers purchased."), comma(jets), comma(carriers)), ansi.Reset)
	return Stay
}

// askCarriersIncluded puts the carrier offer to the player, quoting the exact
// counts the same gold would buy rather than saying only that there will be
// fewer jets — the trade is a question of how many, so the screen answers it
// before asking. The explanation is a wrapped line of its own rather than a
// longer question, because a translated question runs past 80 columns where
// AskYesNo cannot break it.
func askCarriersIncluded(s session.Session, w *ctx, n int) bool {
	jets, carriers := w.JetCarrierBundle(w.Player(), n)
	fmt.Fprintf(s, "\n%s%s%s\n", ansi.FgWhite, WrapIndented(fmt.Sprintf(tr(s,
		"For the same gold you can have %s Jets and %s Carriers to lift them, instead of %s Jets on their own."),
		comma(jets), comma(carriers), comma(n)), "  "), ansi.Reset)
	return askYesNoHere(s, "  Include carriers?", false)
}

// applyBuy is the shared "charge it, then say so" tail of the buy actions.
func applyBuy(s session.Session, w *ctx, label string, n int, apply func(*game.World, *game.Empire, int) error) Result {
	// Re-resolve the empire against the freshly reloaded world and let apply
	// check gold there, in the same transaction that charges it.
	if err := w.mutatePlayer(func(p *game.Empire) error {
		return apply(w.World, p, n)
	}); err != nil {
		fail(s, err)
		return Stay
	}
	// No pause: the Spending menu redraws right after with updated Owned
	// counts, so the confirmation stays visible above it instead of
	// forcing an extra keypress (BRE-style). Gold isn't repeated here —
	// it's in the Spending menu's status footer.
	fmt.Fprintf(s, "\n  %s%s%s\n", ansi.FgGreen,
		fmt.Sprintf(tr(s, "%s %s purchased."), comma(n), tr(s, label)), ansi.Reset)
	return Stay
}

// sellUnit wraps a "prompt for quantity, sell, report" unit-selling action.
// The max offered is what the empire currently owns.
func sellUnit(plural string, owned func(*game.Empire) int, apply func(*game.World, *game.Empire, int) error) Action {
	return func(s session.Session, w *ctx) Result {
		p := w.Player()
		max := owned(p)
		n := promptSuggested(s, fmt.Sprintf(tr(s, "Sell %s (half price)?"), tr(s, plural)), 0, max)
		if n <= 0 {
			return Stay
		}
		var sold int
		err := w.mutatePlayer(func(p *game.Empire) error {
			// The game-level sell clamps to the CURRENT stock, which a concurrent
			// node's strike may have thinned since the prompt was drawn — report
			// what was actually sold, not what was asked for.
			sold = min(n, owned(p))
			return apply(w.World, p, n) // apply re-checks stock atomically
		})
		if err != nil {
			fail(s, err)
		} else {
			// No pause: like buyUnit, the Spending/Sell menu redraws with updated
			// counts right after, so the confirmation stays visible above it.
			okNoPause(s, "Sold %s.", comma(sold))
			if sold < n {
				fmt.Fprintf(s, "  %s%s%s\n", ansi.FgBrightRed,
					tr(s, "Your holdings changed while you decided — only what remained was sold."),
					ansi.Reset)
			}
		}
		return Stay
	}
}

// buildHQ starts HeadQuarters construction for the acting empire.
func buildHQ(s session.Session, w *ctx) Result {
	err := w.mutatePlayer(func(p *game.Empire) error {
		return w.World.StartHQ(p)
	})
	if err != nil {
		fail(s, err)
	} else {
		okNoPause(s, "You have started work on your HeadQuarters.")
	}
	return Stay
}

// macroKeys is BRE's fixed set of macro slots, each triggered in game by
// Ctrl-<letter> (see the Macro Editor, Image #9).
const macroKeys = "DEFRIOKL"

// macroMaxLen caps a recorded macro's length, matching BRE's editor (127 keys,
// from a disassembly of its record loop).
const macroMaxLen = 127

// writeMacros is BRE's Macro Editor: it lists the eight macro slots, lets the
// player pick one, then records keystrokes live until the player presses that
// same Ctrl-<letter> to end the edit. In game the macro replays when the player
// presses Ctrl-<letter> (see session.MacroExpander).
func writeMacros(s session.Session, w *ctx) Result {
	// Snapshot for display only — no unlocked writes to the shared empire. The
	// save path (mutatePlayer below) does its own nil-map init under the lock,
	// and delete on a nil map is a no-op, so nothing here needs to initialize
	// p.Macros.
	macros := map[string]string{}
	withPlayer(w, func(p *game.Empire) {
		for k, v := range p.Macros {
			macros[k] = v
		}
	})
	fmt.Fprintf(s, "\n%s%s%s\n", ansi.FgBrightCyan, tr(s, "Macro Editor"), ansi.Reset)
	fmt.Fprintf(s, "%s%s%s\n", ansi.FgBrightCyan, InsetRule, ansi.Reset)
	for _, k := range macroKeys {
		val := macros[string(k)]
		if val == "" {
			val = tr(s, "None")
		}
		fmt.Fprintf(s, "Ctrl-%c: %s%s%s\n", k, ansi.FgGreen, val, ansi.Reset)
	}
	fmt.Fprintf(s, "%s%s%s\n", ansi.FgBrightCyan, InsetRule, ansi.Reset)

	fmt.Fprintf(s, "\n%s ", tr(s, "Edit which macro [D,E,F,R,I,O,K,L]?"))
	r, err := readKey(s)
	if err != nil {
		return Stay
	}
	letter := byte(r)
	if letter >= 'a' && letter <= 'z' {
		letter -= 'a' - 'A'
	}
	if !strings.ContainsRune(macroKeys, rune(letter)) {
		fmt.Fprint(s, "\n")
		return Stay
	}
	fmt.Fprintf(s, "%c\n", letter)

	// Clear the slot first so pressing its own Ctrl-<letter> ends the edit
	// (passes through the expander) instead of replaying the old macro.
	w.With(func() {
		if p := w.Player(); p != nil {
			delete(p.Macros, string(letter))
		}
	})
	ctrl := rune(letter - 'A' + 1)
	fmt.Fprintf(s, "\n"+tr(s, "Editing Macro Ctrl-%c    Press Ctrl-%c to end edit.")+"\n", letter, letter)
	// Record like BRE's editor (disassembled): only printable ASCII and Enter
	// go into the macro; Backspace edits the recording; other control keys are
	// ignored; capped at macroMaxLen. Ending on the macro's own Ctrl-key is
	// handled by the loop condition (the slot was cleared above so it passes
	// through the expander instead of replaying).
	var seq []rune
	for {
		k, err := readKey(s)
		if err != nil || k == ctrl {
			break
		}
		switch {
		case k == '\b' || k == 127: // Backspace: delete the last recorded key
			if len(seq) > 0 {
				seq = seq[:len(seq)-1]
				fmt.Fprint(s, "\b \b")
			}
		case len(seq) >= macroMaxLen:
			// full: ignore further keys until the end key
		case k == '\r' || k == '\n': // Enter is part of the macro (BRE records CR)
			seq = append(seq, '\r')
			fmt.Fprint(s, "\r\n")
		case k >= 0x20 && k <= 0x7e: // printable ASCII: record and echo
			seq = append(seq, k)
			fmt.Fprintf(s, "%c", k)
		}
	}
	if len(seq) > 0 {
		saveErr := w.mutatePlayer(func(p *game.Empire) error {
			if p.Macros == nil {
				p.Macros = map[string]string{}
			}
			p.Macros[string(letter)] = string(seq)
			return nil
		})
		if saveErr != nil {
			fail(s, saveErr)
			return Stay
		}
		ok(s, "Macro Ctrl-%c saved.", letter)
	} else {
		ok(s, "Macro Ctrl-%c cleared.", letter)
	}
	return Stay
}

// centered prints text centered on the rule's display width in the given color.
func centered(s session.Session, color, text string) {
	pad := (len([]rune(rule)) - len([]rune(text))) / 2
	if pad < 0 {
		pad = 0
	}
	fmt.Fprintf(s, "%s%s%s%s\n", strings.Repeat(" ", pad), color, text, ansi.Reset)
}

func setTaxRate(s session.Session, w *ctx) Result {
	p := w.Player()
	maxRate := w.Config.MaxTaxRate
	fmt.Fprintf(s, "\n%s"+tr(s, "Current tax rate: %d%%")+"%s\n", ansi.FgBrightCyan, p.Tax, ansi.Reset)
	// Suggest the current rate so a bare Enter keeps it (promptSuggested clamps to
	// [0, maxRate]); the old promptInt read empty input as 0 and zeroed the tax.
	rate := promptSuggested(s, "New tax rate?", p.Tax, maxRate)
	w.With(func() {
		if p := w.Player(); p != nil {
			w.World.SetTax(p, rate)
			rate = p.Tax
		}
	})
	ok(s, "Tax rate set to %d%%.", rate)
	return Stay
}

// noPlanets and noScoredPlanets are the guard every interplanetary action opens
// with: this board knows of no other planet, so there is nothing to act on. The
// GATHER differs from one caller to the next — some want travel times, some the
// SpyGuy's rate, some the roster's relations — so what is shared is the check
// and its wording, which was written out a dozen times in two variants.
//
// The two differ in what a player can do about it. A board with no roster is
// waiting on the Coordinator; a board with a roster but no SCORES is waiting on
// the next exchange, and only that one is worth telling them to wait for.
func noPlanets(s session.Session, n int) bool {
	if n > 0 {
		return false
	}
	ok(s, "No other planets are known yet.")
	return true
}

func noScoredPlanets(s session.Session, n int) bool {
	if n > 0 {
		return false
	}
	ok(s, "No other planets are known yet. Wait for inter-BBS scores to arrive.")
	return true
}

// coordinatorOnly gates an action on the elected BBS Coordinator's office,
// printing the caller's own refusal when the player does not hold it. Each site
// words the refusal for what it is refusing, which is why the message is a
// parameter rather than one sentence for all of them.
func coordinatorOnly(s session.Session, w *ctx, refusal string) bool {
	var held bool
	w.Read(func() { held = w.BBSCoordinator() == w.Player() })
	if !held {
		ok(s, refusal)
	}
	return held
}
