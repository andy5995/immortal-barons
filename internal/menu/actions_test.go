package menu

import (
	"fmt"
	"strings"
	"testing"

	"github.com/andy5995/immortal-barons/internal/ansi"
	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/help"
)

// TestShowInstructions pages through the whole linear manual: the overview leads
// and the assembled help topics follow (BRE's Instructions item).
func TestShowInstructions(t *testing.T) {
	w := newWorld()
	f := &fakeSession{keys: []rune(strings.Repeat(" ", 200))} // continue past every page
	showInstructions(f, w)
	out := f.out.String()
	if !strings.Contains(out, "How to Play") {
		t.Errorf("overview should lead the instructions; got:\n%.200s", out)
	}
	if !strings.Contains(out, "Troopers") {
		t.Error("instructions should stitch in help topics like Troopers")
	}
}

// TestShowInstructionsQuitsEarly: Q on the first page stops before later topics.
func TestShowInstructionsQuitsEarly(t *testing.T) {
	w := newWorld()
	f := &fakeSession{keys: []rune("Q")}
	showInstructions(f, w)
	out := f.out.String()
	if !strings.Contains(out, "How to Play") {
		t.Error("the overview should print before an early quit")
	}
	if strings.Contains(out, "Troopers") {
		t.Error("Q on the first page should stop before the topic sections")
	}
}

// hiNums highlights numeric runs (BRE makes figures pop) and leaves words alone;
// a grouping comma between digits stays inside one highlighted run.
func TestHiNumsHighlightsFigures(t *testing.T) {
	out := hiNums("You broke the Sharks and recovered 848 troopers, 9,999 gold.")
	if !strings.Contains(out, ansi.FgBrightYellow+"848"+ansi.Reset) {
		t.Errorf("848 should be a highlighted run; got %q", out)
	}
	if !strings.Contains(out, ansi.FgBrightYellow+"9,999"+ansi.Reset) {
		t.Errorf("grouped 9,999 should be one highlighted run; got %q", out)
	}
	if strings.Contains(out, ansi.FgBrightYellow+"Sharks") {
		t.Errorf("words must not be highlighted; got %q", out)
	}
}

// placeCaptured parks n untyped regions, as a won attack does in its own save,
// so the picker has land to place.
func placeCaptured(t *testing.T, w *ctx, n int) {
	t.Helper()
	if err := w.mutatePlayer(func(p *game.Empire) error {
		p.PendingRegions += n
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// allocateCaptured lets the winner split the captured regions across types
// (#58): assign 6 as River then 4 as Mountain; the loop ends when all 10 are
// placed and the empire gains exactly that split.
func TestAllocateCapturedSplitsByType(t *testing.T) {
	w := newWorld()
	p := w.Player()
	beforeLand, beforeRiver, beforeMtn := p.Land, p.Regions.River, p.Regions.Mountain
	f := &fakeSession{keys: []rune("R6\rM4\r")} // River 6, Mountain 4 -> 10 placed
	placeCaptured(t, w, 10)
	allocateCaptured(f, w, 10)
	p = w.Player()
	if p.Regions.River != beforeRiver+6 {
		t.Errorf("River = %d, want %d", p.Regions.River, beforeRiver+6)
	}
	if p.Regions.Mountain != beforeMtn+4 {
		t.Errorf("Mountain = %d, want %d", p.Regions.Mountain, beforeMtn+4)
	}
	if p.Land != beforeLand+10 {
		t.Errorf("Land = %d, want %d", p.Land, beforeLand+10)
	}
}

// The captured-region picker carries the Buy Regions screen's Advisors entry,
// because BRE draws both screens from one routine (docs/dev/bre-screens.md).
// It went missing here while the two screens shared only their table.
func TestAllocateCapturedOffersAdvisors(t *testing.T) {
	w := newWorld()
	p := w.Player()
	beforeLand := p.Land
	f := &fakeSession{keys: []rune("*0\rR10\r")} // Advisors, leave it, then place all 10
	placeCaptured(t, w, 10)
	allocateCaptured(f, w, 10)

	out := plainLines(f.out.String())
	if findLine(out, "(*) Advisors") == "" {
		t.Error("the picker does not list the Advisors entry")
	}
	// Reaching an advisor screen proves '*' was acted on rather than ignored.
	if findLine(out, "Advisors]") == "" {
		t.Errorf("'*' did not open the advisors screen; got:\n%s", f.out.String())
	}
	if p = w.Player(); p.Land != beforeLand+10 {
		t.Errorf("Land = %d, want %d — the picker did not resume after the advisors", p.Land, beforeLand+10)
	}
}

// A session that drops mid-picker must not lose captured land: what was placed
// is granted and the rest stays parked for the next turn's picker, not typed
// as Coastal behind the player's back.
func TestAllocateCapturedRemainderStaysParked(t *testing.T) {
	w := newWorld()
	p := w.Player()
	beforeLand, beforeCoastal, beforeRiver := p.Land, p.Regions.Coastal, p.Regions.River
	f := &fakeSession{keys: []rune("R3\r")} // River 3, then the stream ends: 7 remain
	placeCaptured(t, w, 10)
	allocateCaptured(f, w, 10)
	p = w.Player()
	if p.Regions.River != beforeRiver+3 {
		t.Errorf("River = %d, want %d", p.Regions.River, beforeRiver+3)
	}
	if p.Regions.Coastal != beforeCoastal {
		t.Errorf("Coastal = %d, want %d — the remainder was typed for the player", p.Regions.Coastal, beforeCoastal)
	}
	if p.PendingRegions != 7 {
		t.Errorf("PendingRegions = %d, want 7 (the unplaced remainder)", p.PendingRegions)
	}
	if p.Land != beforeLand+3 {
		t.Errorf("Land = %d, want %d", p.Land, beforeLand+3)
	}
}

// The picker's table shows land held, not the land being placed, and a redraw
// shows what has been placed so far. It used to count the untyped land as
// Coastal, so a player placing 31 of 33 as Coastal watched Coastal fall by 2
// and reported the regions lost.
func TestAllocateCapturedTableExcludesUnplacedLand(t *testing.T) {
	w := newWorld()
	coastal := w.Player().Regions.Coastal
	f := &fakeSession{keys: []rune("C31\r?D2\r")}
	placeCaptured(t, w, 33)
	allocateCaptured(f, w, 33)

	out := plainLines(f.out.String())
	var rows []string
	for _, l := range out {
		if strings.Contains(l, "(C) Coastal") {
			rows = append(rows, strings.Join(strings.Fields(l), " "))
		}
	}
	want := []string{
		fmt.Sprintf("(C) Coastal %d", coastal),
		fmt.Sprintf("(C) Coastal %d", coastal+31),
	}
	if len(rows) != 2 || rows[0] != want[0] || rows[1] != want[1] {
		t.Errorf("Coastal rows = %q, want %q", rows, want)
	}
	if p := w.Player(); p.Regions.Coastal != coastal+31 || p.PendingRegions != 0 {
		t.Errorf("Coastal = %d, pending = %d; want %d, 0", p.Regions.Coastal, p.PendingRegions, coastal+31)
	}
}

// '0' and Enter do not leave the picker while land is still untyped: BRE's own
// loop (select_regions_to_lose, BRE.OVR +0x124c) re-prompts until the remaining
// count reaches zero. IB used to take '0' as quit and retype the rest as
// Coastal, so a player who pressed it lost the choice they were making.
func TestAllocateCapturedZeroDoesNotQuit(t *testing.T) {
	w := newWorld()
	p := w.Player()
	beforeMtn, beforeCoastal := p.Regions.Mountain, p.Regions.Coastal
	// '0' twice, then Enter, then the real answer: none of the three may end it.
	f := &fakeSession{keys: []rune("00\rM10\r")}
	placeCaptured(t, w, 10)
	allocateCaptured(f, w, 10)
	p = w.Player()
	if p.Regions.Mountain != beforeMtn+10 {
		t.Errorf("Mountain = %d, want %d — '0' quit the picker instead of re-prompting",
			p.Regions.Mountain, beforeMtn+10)
	}
	if p.Regions.Coastal != beforeCoastal {
		t.Errorf("Coastal = %d, want %d — the remainder was dumped as Coastal", p.Regions.Coastal, beforeCoastal)
	}
}

// A number typed at the captured-region prompt is told what the prompt wants,
// rather than silently redrawing it: a player read "[N Regions left]" as a
// question about how many and was stuck until the idle timeout.
func TestAllocateCapturedExplainsANumber(t *testing.T) {
	w := newWorld()
	beforeMtn := w.Player().Regions.Mountain
	// A typed line, a bare Enter, then the real answer: one hint per line, not
	// one per key.
	f := &fakeSession{keys: []rune("12\r\rM10\r")}
	placeCaptured(t, w, 10)
	allocateCaptured(f, w, 10)
	out := stripANSI(f.out.String())
	hint := "Press the letter of a region type to place the remaining 10."
	if n := strings.Count(out, hint); n != 2 {
		t.Errorf("hint printed %d times, want 2 (once for \"12\", once for the bare Enter):\n%s", n, out)
	}
	if got := w.Player().Regions.Mountain; got != beforeMtn+10 {
		t.Errorf("Mountain = %d, want %d: the picker did not finish after the hint", got, beforeMtn+10)
	}
}

// The macro-slot list is framed top and bottom by BRE's inset rule — a
// double-line (═) segment set into a single-line rule (from a live capture).
func TestWriteMacrosFramesListWithInsetRule(t *testing.T) {
	w := newWorld()
	f := &fakeSession{keys: []rune{'0'}} // '0' isn't a macro key: draw the list, then exit
	writeMacros(f, w)
	out := f.out.String()
	if n := strings.Count(out, InsetRule); n != 2 {
		t.Errorf("macro list should be framed by the inset rule top and bottom (want 2), got %d:\n%s", n, out)
	}
	// The list must sit between the two rules, not outside them.
	first := strings.Index(out, InsetRule)
	last := strings.LastIndex(out, InsetRule)
	if ctrl := strings.Index(out, "Ctrl-D:"); !(first < ctrl && ctrl < last) {
		t.Errorf("Ctrl-D slot should fall between the two rules (first=%d ctrl=%d last=%d)", first, ctrl, last)
	}
}

// TestWriteMacrosBackspaceEdits: recording a macro, Backspace deletes the last
// key and Enter is recorded — mirroring BRE's editor.
func TestWriteMacrosBackspaceEdits(t *testing.T) {
	w := newWorld()
	// Edit Ctrl-D: 6, X, Backspace (removes X), C, 5, Enter, then Ctrl-D to end.
	f := &fakeSession{keys: []rune{'D', '6', 'X', '\b', 'C', '5', '\r', 4}}
	writeMacros(f, w)
	if got := w.Player().Macros["D"]; got != "6C5\r" {
		t.Errorf("macro D: want %q, got %q", "6C5\r", got)
	}
}

// TestWriteMacrosIgnoresControlKeys: stray control keys are not recorded.
func TestWriteMacrosIgnoresControlKeys(t *testing.T) {
	w := newWorld()
	// Edit Ctrl-D: 6, a stray Ctrl-G (bell, rune 7, ignored), C, then Ctrl-D.
	f := &fakeSession{keys: []rune{'D', '6', 7, 'C', 4}}
	writeMacros(f, w)
	if got := w.Player().Macros["D"]; got != "6C" {
		t.Errorf("control key should be ignored: want %q, got %q", "6C", got)
	}
}

// TestAdvisorsWarnLowSupport checks the Civilian advisor surfaces the
// low-support nudge when Support drops below the threshold.
func TestAdvisorsWarnLowSupport(t *testing.T) {
	w := newWorld()
	p := w.Player()
	p.Support = 20

	f := &fakeSession{}
	renderAdvisor(f, w, advisorCivilian)
	out := f.out.String()
	if !strings.Contains(out, "Popular support is low") {
		t.Errorf("expected low-support advice; output:\n%s", out)
	}
}

// TestAdvisorsWarnFoodDeficit checks the Civilian advisor surfaces the
// food-shortfall nudge when the realm ends the turn with negative food:
// production trails consumption and stores can't bridge the gap.
func TestAdvisorsWarnFoodDeficit(t *testing.T) {
	w := newWorld()
	p := w.Player()
	p.Regions = game.RegionMix{Agricultural: 1} // barely any production
	p.Troopers = 1000                           // a hungry army outruns it
	p.Food = 0

	f := &fakeSession{}
	renderAdvisor(f, w, advisorCivilian)
	out := f.out.String()
	if !strings.Contains(out, "food will not last the turn") {
		t.Errorf("expected food-deficit advice; output:\n%s", out)
	}
}

// TestAdvisorsNoFalseFoodWarning guards against issue where the Civilian
// advisor cried "food will not last" whenever stored food was below one turn's
// consumption, ignoring production. A realm that grows more than it eats never
// starves however empty its stores are.
func TestAdvisorsNoFalseFoodWarning(t *testing.T) {
	w := newWorld()
	p := w.Player()
	p.Food = 0          // empty pre-growth stores, but a fresh realm runs a food surplus
	w.World.GrowFood(p) // this turn's growth is credited at turn start, as a real turn does

	f := &fakeSession{}
	renderAdvisor(f, w, advisorCivilian)
	out := f.out.String()
	if strings.Contains(out, "will not last") {
		t.Errorf("surplus realm must not warn of starvation; output:\n%s", out)
	}
}

// TestAdvisorsWarnGrowthOutrunsFood checks the Civilian advisor warns while a
// realm is still fed now but its support-driven population is growing toward a
// capacity whose food need outruns production (issue #35).
func TestAdvisorsWarnGrowthOutrunsFood(t *testing.T) {
	w := newWorld()
	p := w.Player()
	p.People = 100  // tiny now → current consumption is trivial
	p.Support = 100 // high support → large population capacity
	// Capacity comes from the region MIX, and urban housing dominates it, so a
	// realm of urban regions with one farm grows far past what it can feed.
	p.Regions = game.RegionMix{Urban: 199, Agricultural: 1}
	p.Land = p.Regions.Total()
	p.Troopers, p.Jets, p.Tanks = 0, 0, 0 // isolate the population food need
	p.Food = 10_000_000                   // stores comfortably cover this turn

	f := &fakeSession{}
	renderAdvisor(f, w, advisorCivilian)
	out := f.out.String()
	if !strings.Contains(out, "still growing") {
		t.Errorf("expected the grow-past-food warning; output:\n%s", out)
	}
}

// TestAdvisorsWarnLowMorale checks the Military advisor surfaces the
// desertion-risk nudge when Morale drops below the threshold.
func TestAdvisorsWarnLowMorale(t *testing.T) {
	w := newWorld()
	p := w.Player()
	p.Morale = 20

	f := &fakeSession{}
	renderAdvisor(f, w, advisorMilitary)
	out := f.out.String()
	if !strings.Contains(stripANSI(out), "may desert") {
		t.Errorf("expected low-morale advice; output:\n%s", out)
	}
}

// TestAdvisorsMenuSelectsAdvisor drives BRE's four-advisor submenu: it lists the
// four advisors, and picking one shows that advisor's greeting and its domain's
// advice before returning to the list.
func TestAdvisorsMenuSelectsAdvisor(t *testing.T) {
	w := newWorld()
	w.Player().Morale = 20 // triggers the desertion nudge under the Military advisor

	f := &fakeSession{keys: []rune("3 0")} // 3=Military, space clears its pause, 0=quit
	visitAdvisors(f, w)
	out := f.out.String()
	for _, want := range []string{
		"Civilian", "Economic", "Military", "Technology", // the submenu list
		"Krane, your war advisor", // the named military advisor's greeting
		"may desert each",         // the Military advisor's advice
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in advisor output; got:\n%s", want, out)
		}
	}
}

// TestAdvisorsHealthyEmpire checks that a healthy empire's advisors report their
// figures and raise none of the warning lines.
// TestAdvisorKeyTermColors pins BRE's advisor highlighting (captured live, see
// docs/dev/bre-screens.md): the Military advisor colors the unit type it names
// in a piece of ADVICE bright-yellow, while the force tally leaves unit names
// plain and colors only the counts; the Technology advisor colors the aspect
// name bright-white and the percentage bright-yellow.
func TestAdvisorKeyTermColors(t *testing.T) {
	w := newWorld()
	p := w.Player()
	p.Tanks, p.Troopers, p.Agents = 10, 100, 5
	p.HQ = 0 // triggers the "no HeadQuarters" advice
	p.Land = 100
	p.Regions.Technology = 20
	p.TechSlots[game.TechSlotGold] = 200 // researched, so the effect lines print

	f := &fakeSession{}
	renderAdvisor(f, w, advisorMilitary)
	renderAdvisor(f, w, advisorTechnology)
	out := f.out.String()

	// Advice: the named unit is bright-yellow.
	if !strings.Contains(out, ansi.FgBrightYellow+"tanks") {
		t.Errorf("the unit named in military advice should be bright-yellow; got:\n%s", out)
	}
	// The force tally is the exception — BRE leaves those names plain and colors
	// the counts bright-white.
	if strings.Contains(out, ansi.FgBrightYellow+"troopers") {
		t.Errorf("force-tally unit names must stay plain; got:\n%s", out)
	}
	if !strings.Contains(out, ansi.FgBrightWhite+"100") {
		t.Errorf("force-tally counts should be bright-white; got:\n%s", out)
	}
	// Technology: aspect name bright-white, percentage bright-yellow.
	if !strings.Contains(out, ansi.FgBrightWhite+"gold producing regions") {
		t.Errorf("a Technology aspect name should be bright-white; got:\n%s", out)
	}
	// Braces are display markup and must never reach the player.
	if strings.ContainsAny(stripANSI(out), "{}") {
		t.Errorf("key-term braces leaked into the output:\n%s", stripANSI(out))
	}
}

func TestAdvisorsHealthyEmpire(t *testing.T) {
	w := newWorld()
	p := w.Player()
	p.HQ = 100
	p.Land = 100
	p.Regions.Technology = 20
	p.TechSlots[game.TechSlotGold] = 200 // well-researched: the advisor reports each effect
	p.Agents = 5
	p.Support = 100
	p.Tax = 10
	p.Morale = 100
	p.Gold = 100_000
	p.Food = 1_000_000
	p.Jets = 0
	p.Debt = 0

	f := &fakeSession{}
	for _, d := range []advisorDomain{advisorCivilian, advisorEconomic, advisorMilitary, advisorTechnology} {
		renderAdvisor(f, w, d)
	}
	// Match against the visible text: key terms are wrapped in color codes now
	// (BRE highlights the unit type in advice and the aspect name in a Technology
	// report), which would otherwise split a plain substring in two.
	out := stripANSI(f.out.String())
	// The informational report is always present.
	for _, want := range []string{
		"Our people number", "We earn about", "Troopers", "Our gold producing regions are at",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected the report line %q; output:\n%s", want, out)
		}
	}
	// No warning line fires for a healthy empire.
	for _, warn := range []string{
		"no HeadQuarters", "more jets than our carriers", "desert",
		"will not last", "support is low", "riot breaks out", "treasury is empty",
		"no covert agents",
	} {
		if strings.Contains(out, warn) {
			t.Errorf("did not expect the warning %q for a healthy empire; output:\n%s", warn, out)
		}
	}
}

// The League Coordinator's protection is not the player's to end: X is not on the
// System menu and does nothing, the status screen counts the days, and an attack
// is refused by naming whose protection it is.
func TestLeagueProtectionCannotBeEndedByThePlayer(t *testing.T) {
	w := newWorld()
	p := w.Player()
	p.Protection, p.LeagueProtection = 0, 4
	f := newStepSession([]step{{"Abdicate", "X"}, {"", "0"}})
	if err := Run(f, w, BuildMenus().System); err != nil {
		t.Fatal(err)
	}
	if out := stripANSI(f.out.String()); strings.Contains(out, "End Protection") {
		t.Errorf("End Protection is offered:\n%s", out)
	}
	if p.LeagueProtection != 4 {
		t.Errorf("X left %d days, want 4", p.LeagueProtection)
	}
	if got := stripANSI(reignLine(f, p)); got != "Days left under the League Coordinator's protection: 4" {
		t.Errorf("status line = %q", got)
	}
	a := &fakeSession{keys: []rune(" ")}
	regularAttack(a, w)
	if out := a.out.String(); !strings.Contains(out, "Your realm is under the League Coordinator's protection.") {
		t.Errorf("the attack was not refused:\n%s", out)
	}
}

// protectOnPrompt places the caller's realm under protection when the screen first
// shows want, as a -planetary run on another node would.
type protectOnPrompt struct {
	*fakeSession
	want string
	p    *game.Empire
}

func (s *protectOnPrompt) ReadKey() (rune, error) {
	if strings.Contains(s.out.String(), s.want) {
		s.p.LeagueProtection = 3
	}
	return s.fakeSession.ReadKey()
}

// Protection placed while the player is choosing a force stops the attack.
func TestProtectionPlacedAtTheAttackPromptStopsTheAttack(t *testing.T) {
	w := newWorld()
	p, target := w.Player(), w.Empires[0]
	p.Protection, target.Protection = 0, 0
	p.Troopers, target.Troopers = 5000, 100
	s := &protectOnPrompt{&fakeSession{keys: []rune(strings.ToLower(target.Letter()) + "\r\r\r\r\r\r\r\r\r")}, "Send this Attack?", p}
	regularAttack(s, w)
	out := stripANSI(s.out.String())
	if p.LeagueProtection != 3 {
		t.Fatalf("the script never reached the last prompt:\n%s", out)
	}
	if !strings.Contains(out, errLeagueProtected.Error()) || p.Troopers != 5000 || target.Troopers != 100 {
		t.Errorf("the attack went ahead: %d and %d troopers left:\n%s", p.Troopers, target.Troopers, out)
	}
}

// TestEndProtectionEarly: confirming ends new-realm protection (one-way);
// declining leaves it; a realm not under protection is a no-op.
func TestEndProtectionEarly(t *testing.T) {
	w := newWorld()

	w.Player().Protection = 0
	endProtection(&fakeSession{}, w)
	if got := w.Player().Protection; got != 0 {
		t.Errorf("no protection: should stay 0, got %d", got)
	}

	w.Player().Protection = 5
	endProtection(&fakeSession{keys: []rune{'n'}}, w) // decline
	if got := w.Player().Protection; got != 5 {
		t.Errorf("declining should keep protection, got %d", got)
	}

	// Confirming drops protection to its last turn (still protected now); the
	// turn-end tick in PlayTurn clears it.
	endProtection(&fakeSession{keys: []rune{'y'}}, w) // confirm
	if got := w.Player().Protection; got != 1 {
		t.Errorf("confirming should leave one turn of protection, got %d", got)
	}
}

// TestAttackGatedByProtection: a protected realm is refused (Stay + message) on
// a regular attack AND a pirate raid — the gate covers pirates too.
func TestAttackGatedByProtection(t *testing.T) {
	w := newWorld() // a new realm starts under protection
	if w.Player().Protection == 0 {
		t.Fatal("expected a protected new realm")
	}
	f := &fakeSession{}
	if r := regularAttack(f, w); r != Stay {
		t.Errorf("regular attack under protection: want Stay, got %v", r)
	}
	if !strings.Contains(f.out.String(), "You are in protection.") {
		t.Errorf("expected the protection message; got:\n%s", f.out.String())
	}
	f2 := &fakeSession{}
	if r := attackPirates(f2, w); r != Stay {
		t.Errorf("pirate raid under protection: want Stay, got %v", r)
	}
	if !strings.Contains(f2.out.String(), "You are in protection.") {
		t.Errorf("pirate raid should be gated by protection; got:\n%s", f2.out.String())
	}
}

// A raid committing no units is called off, as a regular attack is, and does
// not spend the turn's attack.
func TestPirateRaidWithNoForcesIsCalledOff(t *testing.T) {
	w := newWorld()
	p := w.Player()
	p.Protection = 0
	f := &fakeSession{keys: []rune("1\r\r\r ")} // faction 1 (one key), the 0 defaults, a key for the pause
	if r := attackPirates(f, w); r != Stay {
		t.Errorf("want Stay, got %v", r)
	}
	if !strings.Contains(f.out.String(), "You committed no forces; the attack is called off.") {
		t.Errorf("raid with no forces was not called off; output:\n%s", f.out.String())
	}
	if p := w.Player(); p.TurnProgress.AttackDone || p.LocalAttacksToday != 0 {
		t.Errorf("a called-off raid spent the attack: done=%v today=%d", p.TurnProgress.AttackDone, p.LocalAttacksToday)
	}
}

// TestRegularAttackAdvancesTurn: a completed War-menu attack returns Back so the
// turn pipeline moves forward (one attack per turn).
func TestRegularAttackAdvancesTurn(t *testing.T) {
	w := newWorld()
	w.Player().Protection = 0
	v := w.AddHuman("victim", "Victimville")
	v.Protection = 0
	// Every rival must be attackable, or the seeded computer realm holds (A) as
	// a gap and the scripted key below selects nothing: a target's letter is its
	// place in the whole list, not a count of the pickable ones.
	for _, e := range w.Empires {
		e.Protection = 0
	}

	f := &fakeSession{keys: []rune("A\r\r\r\r\r ")} // target A, full-force defaults, Enter to send, then a key to clear the report pause
	if r := regularAttack(f, w); r != Back {
		t.Errorf("completed attack should advance the turn (Back), got %v", r)
	}
}

// A help topic longer than a screen is shown a screen at a time, as the
// Instructions reader is, and Q leaves it for the topic list. It was printed
// whole, so all but its last screen scrolled away before the pause.
func TestHelpTopicIsPaged(t *testing.T) {
	var n int
	for i, tp := range help.Topics("controls", "") {
		if tp.Title == "How to Play" {
			n = i + 1
		}
	}
	if n == 0 {
		t.Fatal("no How to Play topic to page through")
	}
	f := &fakeSession{keys: []rune(fmt.Sprintf("%d\rQ0\r", n))}
	browseCategory(f, true, "controls", "")
	out := stripANSI(f.out.String())
	if !strings.Contains(out, "How to Play") || !strings.Contains(out, "Enter to continue, Q to quit") {
		t.Fatalf("the long topic was not paged:\n%s", out)
	}
	last := strings.Split(strings.TrimSpace(stripANSI(help.Topics("controls", "")[n-1].RenderANSI(78))), "\n")
	if tail := strings.TrimSpace(last[len(last)-1]); strings.Contains(out, tail) {
		t.Errorf("Q on the first page still printed the topic's last line %q", tail)
	}
}
