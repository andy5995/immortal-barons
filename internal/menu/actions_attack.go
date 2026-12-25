package menu

import (
	"fmt"
	"strings"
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
