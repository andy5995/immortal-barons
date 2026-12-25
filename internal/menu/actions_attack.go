package menu

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/andy5995/immortal-barons/internal/ansi"
	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/numfmt"
	"github.com/andy5995/immortal-barons/internal/session"
)

// targetRow snapshots the identity plus displayed fields of one living rival,
// taken under the world lock so the picker list can be rendered and prompted
// over safely (the snapshot ranges the shared w.Empires slice). The realm name
// is the identity the resolving w.With re-finds by (see targetList.find); a
// pre-gathered pointer is not carried across the reload. attackable is false for
// a realm the player can see in the list but cannot hit (shielded by New Realm
// Protection or an alliance); protected says which of the two shields it is,
// because only one of them is announced on the row.
//
// people and troopers are NOT displayed: they are carried so a missile can be
// priced off the target without a second trip under the lock (the chemical and
// biological missiles read both, see game.ChemCostForTarget).
type targetRow struct {
	name                  string
	letter                string // the realm's permanent slot letter; its selection key
	land, score, netWorth int
	people, troopers      int
	attackable            bool
	protected             bool
	presence              string
	pact                  string // the relation attacking this realm would break, "" for none
}

// targetList is one picker's posture toward an alliance partner: the rows it
// shows, the wording it uses, and the pool a chosen name is re-resolved from
// under the lock. The three must agree, so the choice is made once.
//
// BRE has ONE picker, choose_target_empire (BRE.OVR 0x01aa99). An ally is always
// on its roster; the only thing that varies is the breach flag its caller pushes
// at `[bp+0x8]`, tested at +0xc5f. So `breach` is the whole of IB's posture too,
// and no list hides a realm a pact merely stands in front of.
type targetList struct{ breach bool }

// warTargets asks before it lets you take an alliance partner — "Are you sure
// you wish break your agreement?", then the broken-treaty revolt. The four
// attacks use it, and so does every covert operation that spends an agent:
// run_covert_operations_menu pushes the breach flag as 1 for all of them, and
// `cap/kd3-01.cap` catches a Demoralize Forces raising the same question, word
// for word, as a regular attack. IB kept an ally off the covert list until
// 2026-09-06, which made the question unreachable there.
var warTargets = targetList{breach: true}

// covertTargets reaches an alliance partner without a word. The covert menu
// pushes the breach flag as 0 for exactly two choices, '1' and '6' — Send Spy
// and Spy on Relations — and the picker then skips its break block and returns
// the letter as it would for any rival: looking at an ally costs the pact
// nothing. IB refused the target outright until 2026-09-06.
var covertTargets = targetList{}

func (l targetList) rows(w *ctx) []targetRow { return snapshotTargets(w) }

// prompts is the list's wording around ask. New Realm Protection is the only
// thing either list can blame for an empty roster: a pact never withholds a
// realm from one, it only decides whether taking it asks first.
func (l targetList) prompts(ask string) targetPrompt {
	return targetPrompt{
		ask: ask,
		// The original's own words, from its shared target picker
		// (choose_target_empire). A short refusal is functional furniture, so it
		// may match, and it names no realm because the player just typed one.
		// BRE scopes six of these: this picker says "That empire…", the covert
		// menu and the trade offer have their own, and a returning strike that
		// finds its target shielded has a fifth. Do not reuse one for another.
		refuse:  "That empire is in protection.",
		nothing: "None of these realms can be attacked — they are all under protection.",
	}
}

// snapshotTargets copies every LIVING rival (not just the attackable ones) under
// the lock, marking which can be attacked. Listing the shielded realms — rather
// than hiding them — keeps a player from reading "all rivals protected" as "the
// world is empty". attackable is New Realm Protection and nothing else — a pact
// is settled by the breach question, not by withholding the row; an empty result
// means no rivals are left at all.
func snapshotTargets(w *ctx) []targetRow {
	var rows []targetRow
	// Read, not With: this only gathers, and With would save the world back once
	// per visit to a target picker (see draw in menu.go).
	w.Read(func() {
		p := w.Player()
		if p == nil {
			return
		}
		for _, e := range w.Empires {
			if e == p || !e.Alive {
				continue
			}
			protected := e.Protected()
			attackable := !protected
			rows = append(rows, targetRow{
				name: e.Name, letter: e.Letter(),
				land: e.Land, score: e.Score, netWorth: w.NetWorth(e),
				people: e.People, troopers: e.Troopers,
				attackable: attackable, protected: protected,
				presence: presenceOf(w, e, false, w.Today),
				pact:     w.Relation(p, e),
			})
		}
	})
	return rows
}

// find re-resolves a target empire by realm name among attacker's
// CURRENT valid targets. Call only from inside a w.With block, after the world
// has reloaded. Matching by name (not by a pre-gathered pointer) is what makes
// this safe across a reload: json.Unmarshal reuses *Empire pointers by slice
// INDEX, so when the empire set changes shape — a rival is eliminated or
// abdicates and the slots shift — a cached pointer silently rebinds to a
// DIFFERENT realm. Names are unique (RealmNameTaken guards onboarding), so this
// returns the intended realm or nil (gone/dead/protected/allied → not a target).
func (l targetList) find(w *ctx, attacker *game.Empire, name string) *game.Empire {
	// Every list resolves through the oath-breaker pool, because every list can
	// reach an ally: the breach path breaks the pact on the way through, and the
	// two info operations leave it standing.
	for _, t := range w.OathBreakerTargets(attacker) {
		if t.Name == name {
			return t
		}
	}
	return nil
}

// blockedByProtection reports whether the acting empire is still under new-realm
// protection and may not attack yet, printing the refusal when it is. The gate
// belongs on the attack ATTEMPT, so players can still browse the war menus; only
// launching a local attack — including a pirate raid — is refused.
//
// The wording is the original's own, from its shared target picker
// (choose_target_empire), which tests the caller's shield on entry. It is one of
// several scoped protection refusals (docs/dev/bre-screens.md); the
// interplanetary items have their own, blockedByIPProtection.
func blockedByProtection(s session.Session, w *ctx) bool {
	return refuseInProtection(s, w, "You are in protection.")
}

// blockedByIPProtection is the caller's own shield on the InterPlanetary menu,
// in the original's words: run_interbbs_menu tests it when an item that acts on
// another planet is chosen, before the item runs (docs/mechanics-reference.md).
func blockedByIPProtection(s session.Session, w *ctx) bool {
	return refuseInProtection(s, w, "Sorry....You are under New Realm Protection!")
}

// refuseInProtection prints refusal and reports true while the player's New
// Realm Protection lasts. The refusals are the original's and some name that
// protection, so the League Coordinator's has a line of its own.
func refuseInProtection(s session.Session, w *ctx, refusal string) bool {
	switch p := w.Player(); {
	case p.LeagueProtection > 0:
		ok(s, errLeagueProtected.Error())
	case p.Protection > 0:
		ok(s, refusal)
	default:
		return false
	}
	return true
}

func regularAttack(s session.Session, w *ctx) Result {
	if blockedByProtection(s, w) || blockedByLocalCap(s, w) {
		return Stay
	}
	rows := warTargets.rows(w)
	if len(rows) == 0 {
		ok(s, "There are no rival empires left to attack.")
		return Stay
	}
	name, chosen := pickAttackTarget(s, w.Term, rows, warTargets.prompts(tr(s, "Attack which realm? (letter, RETURN to abort)")))
	if !chosen {
		return Stay
	}
	if !confirmBreach(s, w, rows, name) {
		return Stay
	}

	// BRE's regular-attack force selection: show the available forces and prompt
	// how many of each to commit (jets are only usable up to what the carriers can
	// transport). Held-back units stay home and out of harm's way. clampTo in
	// Attack re-checks against the reloaded empire, so a concurrent change is safe.
	p := w.Player()
	usableJets := game.UsableJets(p)
	// The four counts are shortened (numfmt.Short) — the original's
	// create_individual_attack runs each through the same helper its score table
	// uses. The prompts below still quote the exact figure, because that is the
	// number being typed; BRE's own capture shows the pair that way.
	fmt.Fprintf(s, "\n%s"+tr(s, "You have %s Troopers, %s usable Jets, %s Tanks, and %s Bombers.")+"%s\n",
		ansi.FgBrightCyan, numfmt.Short(p.Troopers), numfmt.Short(usableJets),
		numfmt.Short(p.Tanks), numfmt.Short(p.Bombers), ansi.Reset)
	force := game.AttackForce{
		Troopers: promptSuggestedTight(s, "Send how many Troopers?", p.Troopers, p.Troopers),
		Jets:     promptSuggestedTight(s, "Send how many Jets?", usableJets, usableJets),
		Tanks:    promptSuggestedTight(s, "Send how many Tanks?", p.Tanks, p.Tanks),
		Bombers:  promptSuggestedTight(s, "Send how many Bombers?", p.Bombers, p.Bombers),
	}
	if force.Empty() {
		ok(s, "You committed no forces; the attack is called off.")
		return Stay
	}
	// IB's own: the original confirms only the interplanetary attacks, where the
	// prompt follows the gold cost it is really asking about. A local attack
	// costs nothing and BRE launches it off the last force prompt — but every one
	// of those prompts defaults to ALL, so a held Enter commits the whole army
	// irreversibly. Recorded in docs/mechanics-reference.md.
	fmt.Fprint(s, "\n")
	if !askYesNoHere(s, "Send this Attack?", true) {
		return Stay
	}

	var report string
	var captured int
	var trimmed bool
	err := w.mutateAttacker(func(p *game.Empire) error {
		d := warTargets.find(w, p, name)
		if d == nil {
			return errTargetGone
		}
		// The committed force was typed against the pre-prompt holdings; if a
		// concurrent node's strike thinned them meanwhile, clampTo in Attack sends
		// only what remains — note it so the player learns the numbers moved.
		trimmed = force.Troopers > p.Troopers || force.Tanks > p.Tanks ||
			force.Bombers > p.Bombers || force.Jets > game.UsableJets(p)
		// The captured land arrives as Coastal; park it untyped in the same save
		// so the picker below types it (#58) and a dropped session cannot lose it.
		report, captured = w.World.Attack(p, d, force)
		w.World.ParkUntyped(p, captured)
		chargeAttackStage(p)
		return nil
	})
	if err != nil {
		fail(s, err)
		return Stay
	}
	warnTrimmedForce(s, trimmed)
	fmt.Fprintf(s, "\n%s\n", hiNums(wrapReport(report)))
	if captured > 0 {
		allocateCaptured(s, w, captured)
	}
	pause(s)
	// One attack per turn: leave the War menu so the turn moves forward (BRE-
	// style — the player can't keep attacking until their next turn).
	return Back
}

// chargeAttackStage spends the turn's one local attack. It runs inside the
// transaction that applies the strike, not after the Attack menu returns: the
// strike is saved before its report's pause, and a session ending there would
// otherwise resume the turn at the Attack menu with a second attack to make.
//
// It also counts the attack against Config.MaxLocalAttacks, in the same save,
// so the day's count and the turn's charge cannot disagree.
func chargeAttackStage(p *game.Empire) {
	p.TurnProgress.AttackDone = true
	p.LocalAttacksToday++
}

// blockedByLocalCap refuses a local attack once the day's Config.MaxLocalAttacks
// is spent. That limit is IB's own and off by default; the turn's one attack is
// the original's rule and is enforced by the Attack menu stage.
func blockedByLocalCap(s session.Session, w *ctx) bool {
	if w.CanAttackLocally(w.Player()) {
		return false
	}
	ok(s, "You have already made all %d of your attacks for today.", w.Config.MaxLocalAttacks)
	return true
}

// warnTrimmedForce tells the player their committed force was clamped because
// a concurrent node's strike thinned their holdings between the prompt and the
// launch (regular attacks and pirate raids both clamp silently at game level).
func warnTrimmedForce(s session.Session, trimmed bool) {
	if !trimmed {
		return
	}
	fmt.Fprintf(s, "\n%s%s%s\n", ansi.FgBrightRed,
		tr(s, "Your forces changed while you prepared the attack — only units still under your command were sent."),
		ansi.Reset)
}

// targetPrompt is the wording one target list uses: what it asks, what it says
// when a shielded realm is picked, and what it says when nothing on the list can
// be chosen at all. A parameter because the same table serves a strike, a covert
// op and an interplanetary trade deal (#195), and only the words differ.
type targetPrompt struct {
	ask     string
	refuse  string // takes the realm name
	nothing string
}

// pickAttackTarget renders the living rivals in IB's familiar scores-table
// layout (Id / Empire Name / Territory / Score / Net Worth, lettered ids) and
// reads the player's single-key choice. Returns the chosen realm name, or
// chosen=false if the player aborts (RETURN / any non-letter), picks a realm
// that cannot be targeted, or nothing is attackable.
//
// A REALM'S LETTER IS ITS OWN — its permanent slot letter, not a count of the
// rows above it. A fallen realm therefore leaves a gap, exactly as it does in
// the message picker. Numbering the rows instead re-letters everyone the moment
// a neighbor dies, so the key that attacked one realm yesterday attacks a
// different one today.
//
// A realm under protection KEEPS ITS LETTER and wears it in brackets
// (#214). It withheld the letter until 2026-08-26, which said only that
// something about the row was different and left the player to guess what; the
// bracket says it outright, and pressing the letter now answers with the reason
// rather than behaving like a mistyped key. An ALLIANCE PARTNER wears its
// letter on every list, as the original does it: the operations that spend an
// agent take it through the breach question, and the two info operations reach
// it without one (see warTargets and covertTargets).
func pickAttackTarget(s session.Session, t Term, rows []targetRow, p targetPrompt) (name string, chosen bool) {
	scoreTableHead(s, t)
	byLetter := make(map[string]targetRow, len(rows))
	attackable := 0
	for _, r := range rows {
		id := "" // no selection letter for a realm allied with the player
		if r.attackable || r.protected {
			id = scoreID(r.letter, r.protected)
			byLetter[r.letter] = r
		}
		if r.attackable {
			attackable++
		}
		scoreTableRow(s, t, id, r.name, ansi.FgBrightWhite, r.presence, r.land, r.score, r.netWorth)
	}
	scoreTableRule(s)
	if attackable == 0 {
		ok(s, p.nothing)
		return "", false
	}
	fmt.Fprintf(s, "\n%s%s%s ", ansi.FgBrightWhite, p.ask, ansi.Reset)
	r, err := readKey(s)
	if err != nil {
		return "", false
	}
	// A letter with no realm behind it — a gap, or past the end — aborts rather
	// than selecting a neighbor.
	row, found := byLetter[string(unicode.ToUpper(r))]
	if !found {
		fmt.Fprint(s, "\n")
		return "", false
	}
	fmt.Fprintf(s, "%c\n", unicode.ToUpper(r))
	if !row.attackable {
		// A refusal may or may not name the realm: the local list uses the
		// original's wording, which does not, while the interplanetary one names
		// the baron because the player chose from several planets' rosters.
		// Tested on the ENGLISH format — a translation has to carry the same
		// verbs, which is what the catalogs are checked for.
		if strings.Contains(p.refuse, "%s") {
			ok(s, p.refuse, row.name)
		} else {
			ok(s, p.refuse)
		}
		return "", false
	}
	return row.name, true
}

// costOf prices a gold-fee op against the target it is aimed at. The three
// missiles read different fields of it — the nuclear one only the land, the
// chemical one the people too, the biological one the troopers as well — so
// they are all handed the whole snapshotted row.
type costOf func(t targetRow) int64

// localAttack shares the target-selection loop used by the nuclear, chemical,
// and biological attacks and by the covert/bomb ops — every attack aimed at a
// realm on the local planet (as opposed to an interplanetary/group attack).
// endsTurn is true only for the War-menu WMD (one attack per turn); covert ops
// stay in their own menu.
//
// price is nil for an op with no fee. The original quotes the figure only once
// a target is named — the three missile screens all reach the same arms-dealer
// routine, which prints it and asks for a yes before anything is deducted — so
// a missile priced off the target has somewhere to read that target from.
func localAttack(s session.Session, w *ctx, label string, price costOf, endsTurn bool, strike func(a, d *game.Empire) (game.Msg, error)) Result {
	if blockedByProtection(s, w) || (endsTurn && blockedByLocalCap(s, w)) {
		return Stay
	}
	// The three missiles pass the picker's breach flag in the original; the
	// covert menu, which calls pickAndStrike directly, does not.
	return pickAndStrike(s, w, label, price, endsTurn, true, strike)
}

// confirmBreach is the original's guard on attacking a realm you hold a pact
// with: the target picker asks before the force is chosen, a refusal aborts the
// whole attack, and a yes tears the pact up and charges support and morale on
// the spot (game.BreachTreaty). Keeping the charge here rather than inside the
// resolver is what makes the battle fight at the reduced morale, and what makes
// an attack that ends up committing nothing still cost the pact.
//
// Returns false when the player backed out.
func confirmBreach(s session.Session, w *ctx, rows []targetRow, name string) bool {
	pact := ""
	for _, r := range rows {
		if r.name == name {
			pact = r.pact
		}
	}
	if pact == "" || pact == game.RelationEnemy {
		return true
	}
	fmt.Fprintf(s, "\n%s"+tr(s, "%s stands between you and %s.")+"%s\n",
		ansi.FgBrightYellow, tr(s, pact), name, ansi.Reset)
	if !AskYesNo(s, "Break the agreement?", true) {
		return false
	}
	var broke string
	w.mutateAttacker(func(p *game.Empire) error {
		if d := warTargets.find(w, p, name); d != nil {
			broke = w.World.BreachTreaty(p, d)
		}
		return nil
	})
	if broke != "" {
		// No pause: the original prints the revolt and goes straight on to the
		// operation, whether that is the force prompts or an agent going out
		// (`cap/kd3-01.cap`, both hits for "wish break your agreement").
		okNoPause(s, "Agreement broken! Revolts spread through your realm — your people will not be ruled by an oath-breaker, and the army's morale goes with them.")
	}
	return true
}

// pickAndStrike is localAttack without the New Realm Protection gate: the
// target list, the arms-broker quote, and the strike itself. The covert menu
// calls it directly for the two info operations the original lets a sheltered
// realm still run.
func pickAndStrike(s session.Session, w *ctx, label string, price costOf, endsTurn, breach bool, strike func(a, d *game.Empire) (game.Msg, error)) Result {
	// A caller that asks the breach question can reach an alliance partner; one
	// that does not, cannot.
	list := covertTargets
	if breach {
		list = warTargets
	}
	rows := list.rows(w)
	if len(rows) == 0 {
		ok(s, "There are no rival empires left to attack.")
		return Stay
	}
	name, chosen := pickAttackTarget(s, w.Term, rows, list.prompts(tr(s, "Choose a target (letter, RETURN to abort)")))
	if !chosen {
		return Stay
	}
	if breach && !confirmBreach(s, w, rows, name) {
		return Stay
	}
	if price != nil {
		var target targetRow
		for _, r := range rows {
			if r.name == name {
				target = r
			}
		}
		fmt.Fprintf(s, "\n%s"+tr(s, "%s — an arms broker wants %s gold for the missile.")+"%s\n",
			ansi.FgBrightCyan, tr(s, label), comma(price(target)), ansi.Reset)
		// Default NO: a missile can cost tens of millions, and Enter is the
		// default-accept key everywhere else in the turn.
		if !AskYesNo(s, "Buy it?", false) {
			return Stay
		}
		// Accepted but short: the refusal, then the bank, rather than the sale
		// failing at a price the player has just agreed to. The same helper the
		// ops menus use — and the reason payArmsDealer no longer reaches into
		// the bank on its own.
		if !affordOrBank(s, w, price(target), game.ErrCantAfford) {
			return Stay
		}
	}
	var report game.Msg
	var seized int
	err := w.mutateAttacker(func(p *game.Empire) error {
		d := list.find(w, p, name)
		if d == nil {
			return errTargetGone
		}
		var e error
		pending := p.PendingRegions
		report, e = strike(p, d)
		// A mod can make any strike seize land; it is parked untyped, and the
		// same picker a Regular Attack opens types it now.
		seized = p.PendingRegions - pending
		if e == nil && endsTurn {
			chargeAttackStage(p)
		}
		return e
	})
	if err != nil {
		fail(s, err)
		return Stay
	}
	fmt.Fprintf(s, "\n%s\n", hiNums(wrapReport(report.In(sessionLang(s)))))
	if seized > 0 {
		allocateCaptured(s, w, seized)
	}
	pause(s)
	if endsTurn {
		return Back // one War-menu attack per turn (see regularAttack)
	}
	return Stay
}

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
