package game

import (
	"fmt"
	"math"
	"slices"
)

// The origin board's half of an interplanetary strike: what happens when the
// answer comes home. Until this existed a baron who sent a force abroad learned
// nothing about it — the survivors reappeared in their army and one line went to
// the planet's news, which every realm reads (#107).
//
// BRE files a private per-baron report instead, and its shape is read off the
// original's returning-attack routine (BRE.OVR 0x04136c, unit ovr_03f4a0
// +0x1ecc): a header naming the attack type and the target realm on its planet,
// a verdict of SUCCESS / FAILURE / NOT FOUND / PROTECTED, one sentence saying
// what happened, then per-unit-type lines for what was lost, what came back, and
// what it destroyed. The wording below is IB's own; only the structure is the
// original's.

// applyAttackResult takes one returning result — an attack's, a terror op's or a
// Special Operation's — and applies it by the rules of the item it answers.
// A late one brings the report and the spoils alone (ibbs_late.go).
// from is the board that sent the result.
// spy is the report that came home beside a terror op, or nil; a Send Spy
// shows its figures to the sender.
func (w *World) applyAttackResult(from answerer, res AttackResult, spy *SpyReport) {
	sent, waiting := w.takeAnswered(from, res.ID, res.answerKind())
	if !waiting {
		return // paying it out could pay twice, or pay for another board's word
	}
	// A result's answerKind is always a kind that has a handler for one.
	sent.Kind.row().result(w, sent, res, spy)
}

// applyStrikeResult is the returning half of an attack: each contributor gets
// their forces, their report, and their spoils.
func (w *World) applyStrikeResult(sent InFlightStrike, res AttackResult) {
	// Return each contributor's surviving forces to their army, and tell them
	// what their own detachment cost, took and destroyed. Captured land is
	// parked rather than granted: the winner chooses the region types at home,
	// exactly as they do after a Regular Attack (#58), and the result arrives
	// while they are not in a session. The menu asks at the start of their next
	// turn (menu.spoilsStage).
	//
	// A contributor whose realm has ended since gets nothing, and its share is
	// lost with it rather than passed to the others.
	if w.sendersGone(sent) {
		if !sent.late() {
			w.postNews(orphanNews(strikeTarget(sent, res).English()))
		}
		return
	}
	// The packet's figure is held to what a realm can hold, so that it cannot
	// wrap a count.
	shares := splitSpoils(sent.Contributors, min(max(res.LandTaken, 0), MaxUnits))
	// The units a mod's effects captured from the defenders, split the same way
	// the land is; each count is held to what the rules allow and a realm can
	// hold, since the packet is the target board's word.
	var unitShares [numCaptureGoods][]LandShare
	for u, n := range w.capturedHome(res) {
		unitShares[u] = splitSpoils(sent.Contributors, n)
	}
	o := res.outcome()
	for i, c := range sent.Contributors {
		e := w.homeFor(c.Owner, c.Realm)
		if e == nil {
			continue
		}
		back := survivorFor(res.Survivors, c).within(c.AttackForce)
		if o.turnedBack() {
			back = c.AttackForce
		}
		if !sent.late() {
			e.creditForce(back)
		}
		land := 0
		if shares != nil {
			land = shares[i].Land
		}
		e.PendingRegions = addUnits(e.PendingRegions, land)
		frac := killShare(sent.Contributors, c)
		kills := shareOfLoss(res.Enemy, frac)
		report := strikeReport(sent, res, c.AttackForce, back, land, kills)
		var spoils, cost Msg
		// A battle was fought only when the answer is a win or a repulse. What a
		// mod's effects took from the defenders, this realm's share as with its
		// kills, and what they cost this realm (each contributor as if it had
		// attacked alone), are told after it.
		if o == OutcomeWon || o == OutcomeRepelled {
			took := remoteAttackTook(res.Won, res.Extra, frac, land)
			var got unitCounts
			for u, g := range MilitaryGoods {
				if unitShares[u] != nil {
					got[u] = unitShares[u][i].Land
					*g.Count(e) = addUnits(*g.Count(e), got[u])
				}
			}
			seized := survivorFor(res.Seized, c)
			spoils = sentences(took,
				unitsTaken(got, short[int], msgid("You also captured {units} from the defenders.")),
				unitsTaken(seizedOf(c.AttackForce, seized), short[int], msgid("The defenders captured {units} of your returning force.")))
			cost = w.homeAttackEffects(remoteAttackKind(res.Won), e)
		}
		if o.turnedBack() {
			if sent.late() {
				report = lines(report, say("This result came late. Your whole force was already home."))
			}
			report = lines(report, w.turnedBack(e, sent))
		} else if sent.late() {
			// Ahead of the mod's cost, which a late result takes all the same.
			report = lines(report, spoils,
				say("This result came late. Your whole force was already home, so nothing more returns, and the losses above are not taken from you."), cost)
		} else {
			report = lines(report, sentences(spoils, cost))
		}
		e.addEvent(report)
	}
	w.tellReturnBystanders(sent, res)
	if line := w.returnNews(sent, res); line != "" {
		w.postNews(line)
	}
}

// applyTerrorResult is the returning half of a Terrorist Op: agents that reached
// their target are spent either way, so only the report comes home. A late one
// costs none: the lost-forces timer has given them back. It is the sender's alone —
// the original's returning-report routine (process_terrorist_report, BRE.OVR
// 0x04b38a) files recap entries and never calls the news writer, and IB posted
// "Our terror op on …" to the planet until #285.
func (w *World) applyTerrorResult(sent InFlightStrike, res AttackResult, spy *SpyReport) {
	e := w.homeFor(sent.Owner, sent.Realm)
	if e == nil {
		return
	}
	w.tellTerrorBystanders(bystanderTerrorReturn(e, sent, res), func(o *Empire) bool { return o == e })
	report := terrorReturnReport(sent, res)
	// A spy that got in reads its figures out on the recap, not only into the
	// Spy Database, so a spy sent after a strike shows what the strike did.
	if spy != nil {
		report = lines(report,
			say("Regions {regions}  Troopers {troopers}  Morale {morale}%",
				"regions", comma(spy.Land), "troopers", comma(spy.Troopers), "morale", spy.Morale),
			say("Jets {jets}  Turrets {turrets}  Tanks {tanks}",
				"jets", comma(spy.Jets), "turrets", comma(spy.Turrets), "tanks", comma(spy.Tanks)))
	}
	if sent.late() {
		report = lines(report, say("This result came late. Your agents were already home, and you keep them all."))
	}
	if res.outcome().turnedBack() {
		report = lines(report, w.turnedBack(e, sent))
	}
	e.addEvent(report)
}

// terrorReturnReport is what the sender reads when a terrorist op comes home.
// It names the operation and says WHY nothing happened, where the three silent
// outcomes — repelled, sheltered, no such realm — used to arrive as one
// sentence the sender could not tell apart (#165).
func terrorReturnReport(sent InFlightStrike, res AttackResult) Msg {
	op := say(sent.TerrorOp.String())
	switch res.outcome() {
	case OutcomeNotFound:
		return say("Your agents reached {board} and found no realm called {who}, so they came home.",
			"board", res.TargetBoard, "who", res.TargetEmpire)
	case OutcomeProtected:
		return say("Your {op} bounced off {who}'s New Realm Protection on {board}.",
			"op", op, "who", res.TargetEmpire, "board", res.TargetBoard)
	}
	if res.Report != nil {
		// The target board settled what the operation did and wrote the whole
		// report, naming the target and its own board; only it knows what was
		// there to damage (#166). It comes as a Msg, so it is put into words
		// here, in the sender's language (#297).
		return *res.Report
	}
	if res.Won {
		return say("Your {op} against {who} of {board} destroyed {n} of its forces.",
			"op", op, "who", res.TargetEmpire, "board", res.TargetBoard, "n", res.LandTaken)
	}
	return say("Your {op} against {who} of {board} was turned away.", "op", op, "who", res.TargetEmpire, "board", res.TargetBoard)
}

// within holds each figure of a returning force to 0..what was sent. The
// result packet is written by the defending board, and only the sender knows
// what left home: no more can come back than went out.
func (f AttackForce) within(sent AttackForce) AttackForce {
	return f.perTypeWith(sent, func(n, most int) int { return min(max(n, 0), max(most, 0)) })
}

// survivorFor picks one contributor's returning detachment out of the result.
// One the target board did not answer for gets nothing back, which is the safe
// reading: the alternative is inventing units.
func survivorFor(cs []Contribution, sent Contribution) AttackForce {
	for _, c := range cs {
		same := c.Realm == sent.Realm
		if c.Realm == 0 || sent.Realm == 0 { // not recorded on one side
			same = c.Owner == sent.Owner
		}
		if same {
			return c.AttackForce
		}
	}
	return AttackForce{}
}

// LandShare is one contributor's cut of a strike's captured regions.
type LandShare struct {
	Owner string
	Land  int
}

// splitSpoils divides captured land between the barons who paid for it, in
// proportion to the offense each committed. The remainder goes to the largest
// contributor rather than being dropped — a group attack that takes 3 regions
// between five barons must still hand over three.
func splitSpoils(cs []Contribution, land int) []LandShare {
	if land <= 0 || len(cs) == 0 {
		return nil
	}
	total, even := sumOffense(cs), false
	if total <= 0 { // a force of nothing captured something: split it evenly
		total, even = int64(len(cs)), true
	}
	shares := make([]LandShare, len(cs))
	left, biggest := land, 0
	for i, c := range cs {
		weight := int64(c.offense())
		if weight <= 0 && even {
			weight = 1
		}
		shares[i] = LandShare{Owner: c.Owner, Land: int(int64(land) * weight / total)}
		left -= shares[i].Land
		if weight > int64(cs[biggest].offense()) {
			biggest = i
		}
	}
	shares[biggest].Land += left
	return shares
}

// killShare is the part of a strike's kills one detachment's report claims:
// its offense over the whole force's, technology, HeadQuarters and morale
// included. The original's
// returning routine scales each slot's report this way (BRE.OVR ovr_03f4a0
// +0x24ca..+0x2986), but over the total plus 1 and with the regions scaled the
// same, which leaves a token strike only part of its land and lets rounding
// lose regions. IB keeps splitSpoils for the land and drops the guard here.
func killShare(cs []Contribution, c Contribution) float64 {
	total := sumOffense(cs)
	if total <= 0 {
		return 1 / float64(len(cs))
	}
	return float64(c.offense()) / float64(total)
}

// roundShare is n scaled by frac and rounded, where shareOf truncates: the
// original's returning routine rounds each share it prints.
func roundShare(n int, frac float64) int {
	return int(math.Round(float64(n) * frac))
}

func shareOfLoss(u UnitLoss, frac float64) UnitLoss {
	return UnitLoss{
		Troopers: roundShare(u.Troopers, frac),
		Jets:     roundShare(u.Jets, frac),
		Turrets:  roundShare(u.Turrets, frac),
		Tanks:    roundShare(u.Tanks, frac),
		Bombers:  roundShare(u.Bombers, frac),
	}
}

// strikeReport is the private report one baron reads when their force comes
// home: what it was, where it went, how it went, and what it cost them.
//
// The layout is the original's, from its captures (docs/mechanics-reference.md):
// a header naming the strike and its target, a Date line with the verdict, the
// outcome, then the three tallies indented under it — what came back, what was
// lost, what was destroyed, in that order.
//
// land and enemy are this baron's share of the strike's take, not the whole of
// it (splitSpoils, killShare).
func strikeReport(sent InFlightStrike, res AttackResult, committed, back AttackForce, land int, enemy UnitLoss) Msg {
	head := say("{kind} Results.  Target: {target}", "kind", say(res.Kind), "target", strikeHeadTarget(sent, res))
	verdict := say(strikeVerdict(res.outcome()))
	date := say("Result: {result}", "result", verdict)
	if !sent.Launched.IsZero() {
		date = say("Date: {when}    Result: {result}", "when", moment(sent.Launched), "result", verdict)
	}
	var how Msg
	switch res.outcome() {
	case OutcomeNotFound:
		how = say("Your forces crossed the void and found no such realm waiting.")
	case OutcomeProtected:
		how = say("Your forces found their target was in protection.")
	case OutcomeWon:
		how = say("Your forces broke the enemy and captured {n} regions.", "n", land)
	default:
		how = say("Your forces were beaten off the field.")
	}
	// One line each from here, naming only the types that took a loss, which is
	// the shape of the original's returning report (resolve_returning_attack,
	// BRE.OVR 0x04136c) in two captures. An empty tally still prints, as
	// "nothing" (see unitLineOr).
	lost := unitLineOr(msgid("You lost {units}!"), msgid("You lost nothing!"), attackUnits(forceLosses(committed, back)))
	// What the strike destroyed is only known where a battle was fought; a force
	// that found no realm, or found it shielded, fought nobody and has no
	// destroyed line at all.
	var destroyed Msg
	switch res.outcome() {
	case OutcomeWon, OutcomeRepelled:
		destroyed = unitLineOr(msgid("You destroyed {units}!"), msgid("You destroyed nothing!"), defenseUnits(enemy))
	}
	return lines(head, date, how,
		indent(unitLineOr(msgid("{units} returned."), msgid("nothing returned."), attackUnits(back)), 2),
		indent(lost, 2),
		indent(destroyed, 2))
}

// unitLineOr is unitLine, or the sentence none when every count is zero. The
// original prints a tally even when it is empty — its list formatter (resident
// 0dc9:0f87) writes "nothing" for an empty list, as in its captured "nothing
// returned.", "You lost nothing!" and "You destroyed nothing!" — but IB words
// each as a whole sentence so a catalog never gets a word glued into a template
// written for a list of units.
func unitLineOr(t, none string, units []unitCount) Msg {
	if m := unitLine(t, units); !m.IsZero() {
		return m
	}
	return say(none)
}

// strikeVerdict is the word the report's Date line gives the outcome: BRE's
// four, from its returning-attack routine (BRE.OVR 0x04123c-0x041256).
func strikeVerdict(o AttackOutcome) string {
	switch o {
	case OutcomeWon:
		return msgid("SUCCESS")
	case OutcomeNotFound:
		return msgid("NOT FOUND")
	case OutcomeProtected:
		return msgid("PROTECTED")
	}
	return msgid("FAILURE")
}

// strikeHeadTarget is the report header's Target: the realm with its planet in
// parentheses, or the planet alone for a strike on the whole of it, as the
// original's header reads ("Target: Jason Bourne (The Eclipse)", "Target: The
// Undermine").
func strikeHeadTarget(sent InFlightStrike, res AttackResult) Msg {
	name, whole := strikeRealm(sent, res)
	if whole {
		return say("{board}", "board", res.TargetBoard)
	}
	return say("{who} ({board})", "who", name, "board", res.TargetBoard)
}

// strikeTarget names what the strike was aimed at AND the board it went to,
// which the answer alone cannot: a whole-planet strike has no named realm on
// the way out, and one that found nothing has none on the way back either.
//
// strikeAim (ibbs_attack.go) is the same decision for a notice that has already
// named the board and so wants the target alone — hence "the whole planet"
// there against "the whole of <board>" here. The wordings differ because the
// sentences do; the whole-planet test is the part that must not.
func strikeTarget(sent InFlightStrike, res AttackResult) Msg {
	name, whole := strikeRealm(sent, res)
	if whole {
		return say("the whole of {board}", "board", res.TargetBoard)
	}
	return say("{who} of {board}", "who", name, "board", res.TargetBoard)
}

// strikeRealm is the realm a strike was aimed at, as the answer names it or as
// it left here, and whether it was aimed at the whole planet instead: a
// whole-planet strike has no named realm on the way out, and one that found
// nothing has none on the way back either.
func strikeRealm(sent InFlightStrike, res AttackResult) (name string, whole bool) {
	name = res.TargetEmpire
	if name == "" {
		name = sent.TargetEmpire
	}
	return name, sent.Whole || name == ""
}

// forceLosses is what a detachment lost, by unit type.
func forceLosses(committed, back AttackForce) AttackForce {
	return committed.perTypeWith(back, func(c, b int) int { return max(c-b, 0) })
}

// returnNews is the planet-wide line about a strike of ours coming home. BRE
// keeps six of these (game/ipnews.dat's IP-RET-INDIV / GROUPSINGLE / GROUPBBS,
// each with a win and a loss form), because who to congratulate differs: a solo
// baron is named, a group strike is the planet's doing, and a whole-planet raid
// names no enemy realm at all. Each line is a whole translatable sentence.
func (w *World) returnNews(sent InFlightStrike, res AttackResult) string {
	realm := strikeTarget(sent, res).English()
	// Won alone cannot pick the line: it is false for a strike that found no such
	// realm and for one turned away by New Realm Protection, and both were being
	// announced as a defeat in battle (#201). The original has no news category
	// for either — game/ipnews.dat carries a win and a loss form and nothing else
	// — so neither is planet news here.
	switch res.outcome() {
	case OutcomeNotFound, OutcomeProtected:
		return ""
	}
	won := res.outcome() == OutcomeWon
	if !sent.Group {
		// Name the baron who sent it. The planet's own news used to report the
		// strike anonymously, so nobody reading it knew which of their realms had
		// gone abroad (#108); a group attack stays the planet's doing.
		sender := strikeSender(w, sent)
		if won {
			return fmt.Sprintf("%s has returned in triumph from %s, carrying off %d regions!", sender, realm, res.LandTaken)
		}
		return fmt.Sprintf("%s has returned from %s with news of failure.", sender, realm)
	}
	if won {
		return fmt.Sprintf("Our planet's forces have returned in triumph from %s and captured %d regions!", realm, res.LandTaken)
	}
	return fmt.Sprintf("Our planet's forces have returned in disarray from a loss against %s.", realm)
}

// strikeSender is the realm behind an individual strike, for our own planet's
// news. A strike has one contributor; a realm that has since fallen leaves only
// the handle, so the line still names somebody rather than reading as nobody.
func strikeSender(w *World, sent InFlightStrike) string {
	owner, realm := sent.Owner, sent.Realm
	if owner == "" && len(sent.Contributors) > 0 {
		owner, realm = sent.Contributors[0].Owner, sent.Contributors[0].Realm
	}
	if e := w.SenderRealm(owner, realm); e != nil {
		return e.Name
	}
	if owner == "" {
		return "Our forces"
	}
	return owner
}

// applySpecialOpResult files the answer to an interplanetary Special Operation
// with the baron who sent it: what it did and what it earned.
//
// The target's board wrote the report as one sentence naming the target and its
// own board, and it is printed as it stands.
func (w *World) applySpecialOpResult(sent InFlightStrike, res AttackResult) {
	e := w.homeFor(sent.Owner, sent.Realm)
	if e == nil {
		return
	}
	label := SpecialOpLabel(sent.Op)
	missile := missileNoun(sent.Op)
	board := res.TargetBoard
	if board == "" {
		board = sent.TargetBoard
	}
	target := res.TargetEmpire
	if target == "" {
		target = sent.TargetEmpire
	}
	news := func() { w.postNews(missileReturnNews(e.Name, missile, target, board, res)) }
	if o := res.outcome(); o.turnedBack() {
		e.addEvent(lines(specialTurnedBack(sent, o, board, target), w.turnedBack(e, sent)))
		switch {
		case !isMissileOp(sent.Op):
			w.postNews(bombingReturnNews(e.Name, sent.Op, board, res))
		case o != OutcomeNotFound:
			news()
		}
		return
	}
	if res.Backfired {
		// A backfire costs the firer NOTHING. The original's return path composes a
		// report and writes no field of the firer's record at all
		// (process_sabre_return, BRE.OVR +0x0F9C through its retf at +0x1173) — the
		// harm is that the missile developed land for the realm it was aimed at,
		// which the target's own board applied when it resolved the strike
		// (sabreDevelop). IB damaged the firer here until 2026-09-14; that was
		// invented before the return path was read (#266).
		report := say("Your {missile} backfired on {who} of {board}.", "missile", say(missile), "who", target, "board", board)
		if res.Report != nil {
			report = *res.Report
		}
		e.addEvent(report)
		news()
		return
	}
	// A bombing run's firer learns of it through the planet news alone.
	// BINARY-VERIFIED: process_bombing_results (BRE.OVR 0x04a4a6) calls the
	// news writer at +0x0622 and never the per-realm event writer. IB filed an
	// event with the firer as well until 2026-10-01. A landed run's report is the
	// share destroyed, which the news line names as the original's does. A run
	// turned back is the exception, above: its refund is the firer's own business.
	if !isMissileOp(sent.Op) {
		w.postNews(bombingReturnNews(e.Name, sent.Op, board, res))
		return
	}
	// A failed S3-Sabre is told to its firer in person, as a failed nuclear or
	// chemical strike is. DELIBERATE DIVERGENCE: process_sabre_return (BRE.OVR
	// 0x046045) skips that event for the Sabre alone (+0x1056), so a failed
	// Sabre reached its firer only through the planet news.
	if res.Score > 0 {
		addScore(e, res.Score)
	}
	report := say("Your {op} against {target} is over.", "op", say(label), "target", strikeTarget(sent, res))
	if res.Report != nil {
		report = *res.Report
	}
	report = lines(report, w.missileComesHome(sent, res, e, target))
	e.addEvent(report)
	news()
}

// specialTurnedBack is why a Special Operation came back unused.
func specialTurnedBack(sent InFlightStrike, o AttackOutcome, board, target string) Msg {
	weapon := say(SpecialOpLabel(sent.Op))
	if isMissileOp(sent.Op) {
		weapon = say(missileNoun(sent.Op))
	}
	switch o {
	case OutcomeNotFound:
		return say("Your {missile} reached {board} and found no realm called {who}.",
			"missile", weapon, "board", board, "who", target)
	case OutcomeProtected:
		return say("Your {missile} bounced off {who}'s New Realm Protection on {board}.",
			"missile", weapon, "who", target, "board", board)
	}
	return say("{board} refused your {missile}. That weapon is not part of its game.",
		"missile", weapon, "board", board)
}

// bombingReturnNews is the line the FIRER's planet reads when a bombing run's
// answer comes home, one per outcome the target's planet can read about it
// (planetOpNews) and agreeing with it. BINARY-VERIFIED that there is one:
// process_bombing_results (BRE.OVR 0x04a4a6) has a single branch, at +0x501,
// which only picks the failure or success line, and reaches its news call at
// +0x0622 either way. The wording is IB's own. A run driven off reads one plain
// line here that names no cause, since a failed landing roll is nobody's doing.
//
// A result from a board that predates the narrower verdicts says only
// "failure", which covers both ways of coming to nothing.
func bombingReturnNews(firer string, op SpecialOp, board string, res AttackResult) string {
	switch res.outcome() {
	case OutcomeWon:
		line := fmt.Sprintf("%s's %s against %s landed.", firer, SpecialOpLabel(op), board)
		switch op {
		case OpBombFood:
			line = fmt.Sprintf("%s's bombers burned %s's food market.", firer, board)
		case OpBombMarket:
			line = fmt.Sprintf("%s's bombers wrecked %s's trading market.", firer, board)
		case OpBombRoutes:
			line = fmt.Sprintf("%s's bombers hit trade routes across %s.", firer, board)
		case OpUndermine:
			line = fmt.Sprintf("%s's bombers undermined %s's bank.", firer, board)
		}
		// The share destroyed, as the target board reported it.
		if res.Report != nil {
			line += " " + res.Report.English()
		}
		return line
	case OutcomeDrivenOff:
		return fmt.Sprintf("%s's bombers never reached %s's %s.", firer, board, planetOpObject(op))
	case OutcomeNothing:
		return fmt.Sprintf("%s's bombers found nothing to destroy on %s.", firer, board)
	case OutcomeRefused:
		return fmt.Sprintf("%s refused %s's %s. That weapon is not part of its game.", board, firer, SpecialOpLabel(op))
	}
	return fmt.Sprintf("%s's %s against %s came to nothing.", firer, SpecialOpLabel(op), board)
}

// misfireNews is the planet's line for a missile that misfired: firer, missile,
// and where it was headed (a board for an interplanetary strike, the target for
// a local one).
const misfireNews = "%s's %s vanished on the way to %s."

// missileReturnNews is the line the FIRER's planet reads when a missile's answer
// comes home, one for every outcome the target's planet can read about it
// (missileNews) and agreeing with it. BINARY-VERIFIED that there is one:
// process_sabre_return (BRE.OVR 0x046045) calls the news writer on both of its
// paths — at +0x1051 for a nuclear or chemical strike, and for any failed
// strike, and at +0x1107 for an S3-Sabre that landed — so the original's firing
// planet reads a line whatever happened. The wording is IB's own. A misfire
// reads one plain line here: the pool entry picked on the target's board does
// not travel.
//
// A result from a board that predates the narrower verdicts says only
// "failure", and gets a line that claims no more than that. A backfire's line
// gives no count: the land it opened is settled on the target's board and does
// not travel.
func missileReturnNews(firer, missile, target, board string, res AttackResult) string {
	if res.Backfired {
		return fmt.Sprintf("%s's %s backfired on %s of %s.", firer, missile, target, board)
	}
	switch res.outcome() {
	case OutcomeWon:
		return fmt.Sprintf("%s's %s hit %s of %s.", firer, missile, target, board)
	case OutcomeMisfire:
		return fmt.Sprintf(misfireNews, firer, missile, board)
	case OutcomeIntercepted:
		return fmt.Sprintf("%s's %s was shot down by %s's SDI system.", firer, missile, target)
	case OutcomeGuarded:
		return fmt.Sprintf("%s's defenses brought down %s's %s.", target, firer, missile)
	case OutcomeNegligible:
		return fmt.Sprintf("%s's %s barely scratched %s of %s.", firer, missile, target, board)
	case OutcomeProtected:
		return fmt.Sprintf("New Realm Protection turned aside %s's %s.", firer, missile)
	case OutcomeRefused:
		return fmt.Sprintf("%s refused %s's %s. That weapon is not part of its game.", board, firer, missile)
	}
	return fmt.Sprintf("%s's %s against %s of %s failed.", firer, missile, target, board)
}

// capturedHome is the units a returning result says were captured from the
// defenders. A unit counts only if this board's rules could have captured it:
// the kind's target set names it (capture_<unit>) or sets capture_random, and a
// unit that never stands in a defense (bombers, carriers) also needs
// capture_from_stock. The figure itself is held to 0 and what a realm can hold;
// the rules cannot say how many the defender had, so that part is the target
// board's word. A negative or ineligible figure is not credited.
func (w *World) capturedHome(res AttackResult) unitCounts {
	var out unitCounts
	if o := res.outcome(); res.Extra == nil || (o != OutcomeWon && o != OutcomeRepelled) {
		return out
	}
	fx := w.attackEffects(remoteAttackKind(res.Won)).Target
	for i := range out {
		if i >= len(res.Extra.Taken) || (fx.CaptureUnits[i].IsZero() && fx.CaptureRandom.IsZero()) {
			continue
		}
		if !slices.Contains(defenseGoods, MilitaryGoods[i]) && fx.CaptureFromStock == 0 {
			continue
		}
		out[i] = min(max(res.Extra.Taken[i], 0), MaxUnits)
	}
	return out
}

// seizedOf is what of a contributor's force a result says was captured, held to
// what that contributor sent, for the report alone: the survivors are already
// net of it.
func seizedOf(sent, seized AttackForce) unitCounts {
	var out unitCounts
	for i, g := range MilitaryGoods {
		if g.Force != nil {
			out[i] = min(max(*g.Force(&seized), 0), *g.Force(&sent))
		}
	}
	return out
}
