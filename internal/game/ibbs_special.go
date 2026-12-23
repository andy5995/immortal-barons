package game

import (
	"fmt"
	"slices"
)

// Interplanetary Special Operations (#49) — the InterPlanetary Ops menu's
// Special Operations submenu, where every op is aimed at another planet: the
// four bombing ops at the planet as a whole, the three missiles at one baron
// on it.
//
// The original resolves these the same way IB already resolves terror ops: its
// menu handler (`run_bombing_operations_menu`, BRE.OVR 0x029ea9) calls
// `write_special_operation_packet` rather than touching the target, so the
// effect lands when the packet does. That is what this file implements — the
// launch side deducts the cost and books the op in flight, the target board
// applies it and answers, and the lost-forces timer hands the op back if the
// answer never arrives.
//
// The bombing EFFECTS live in bombing.go, the S3-Sabre's in sabre.go, and the
// nuclear and chemical strikes' at the end of this file. None is the local
// menu's: the original resolves an arriving op in receivers of its own, with
// their own rolls and bands, and IB follows those.
// The attacker is not present on the board that resolves it, so its score is
// awarded when the answer comes home rather than on the spot.

// SpecialOp names one interplanetary Special Operation. The values are IB's own
// wire strings, not the original's op codes: the packet format is a clean-room
// JSON design, so a readable discriminator costs nothing and survives a field
// being added beside it.
type SpecialOp string

const (
	OpBombFood   SpecialOp = "bomb-food"
	OpBombMarket SpecialOp = "bomb-market"
	OpBombRoutes SpecialOp = "bomb-routes"
	OpUndermine  SpecialOp = "undermine"
	OpNuclear    SpecialOp = "nuclear"
	OpChemical   SpecialOp = "chemical"
	// The wire string stays "slappenheimer", the name IB shipped the op under
	// before it took BRE's own name back: a renamed discriminator would strand
	// every op already in flight when a league updates board by board.
	OpSabre SpecialOp = "slappenheimer"
)

// SpecialOpLabel is the op's menu label, used in the reports both boards file.
// One table, so the news a target reads names the op the attacker chose.
func SpecialOpLabel(op SpecialOp) string {
	switch op {
	case OpBombFood:
		return msgid("Bomb Food Market")
	case OpBombMarket:
		return msgid("Bomb Trading Market")
	case OpBombRoutes:
		return msgid("Bomb Trade Routes")
	case OpUndermine:
		return msgid("Undermine Investments")
	case OpNuclear:
		return msgid("Nuclear Assault")
	case OpChemical:
		return msgid("Chemical Bombing")
	case OpSabre:
		return msgid("S3-Sabre")
	}
	return string(op) //i18n:skip an op this build does not know
}

// isMissileOp reports whether op is one of the three the sysop's Missile Ops
// switch governs; the other four answer to Bombing Ops. Same split as the local
// menu, so one switch cannot disable an op on one menu and leave it on the
// other.
//
// It is also the line between the two kinds of target below, which is not a
// coincidence: the original's menu handler branches the same way. Keys '1'-'4'
// all jump to ONE shared handler differing only by an index into a price table,
// while '5', '6' and '7' each have their own branch (BRE.OVR 0x029ea9, the
// dispatch at 0x105a-0x124c).
func isMissileOp(op SpecialOp) bool {
	return op == OpNuclear || op == OpChemical || op == OpSabre
}

// TargetsPlanet reports whether op is aimed at the PLANET rather than at a named
// baron on it.
//
// The four bombing ops are: what they wreck belongs to the whole planet, not to
// one realm. The Food Market is the planet's, the Trading Market is the planet's
// (every realm lists on the one board), and the bank the investments sit in is
// the planet's. Aiming them at a single baron — which is what IB did at first,
// by copying the lettered submenu it wrongly gave the LOCAL Covert menu —
// misreads one menu as the model for the other. The three missiles are the other
// way round: they ruin land and kill people, so they must name the realm that
// owns them.
func (op SpecialOp) TargetsPlanet() bool { return !isMissileOp(op) }

// RemoteSpecialOp is one op in flight to another planet. FromEmpire travels
// because the target's event log names who struck it, and the target board has
// no other way to know.
type RemoteSpecialOp struct {
	ID           int
	FromBoard    string
	FromEmpire   string
	TargetEmpire string
	Op           SpecialOp
	// Dial is the S3-Sabre's aim, 0-10, and is meaningless for every other op.
	// Optional and omitted when zero, which is the shape the Protocol comment
	// calls a safe wire change: a board that predates it sends nothing and the
	// receiver reads 0, a dial the mapper defines.
	Dial int `json:",omitempty"`
}

// CanSpecialOp reports whether e may launch op right now, on the per-day rule
// that op is subject to: a missile is once a day each, a bombing op counts
// against MaxBombingOps. The menu asks so a spent missile can be left off the
// list, which is what the original does rather than refusing on selection.
func (w *World) CanSpecialOp(e *Empire, op SpecialOp) bool {
	if isMissileOp(op) {
		return !e.MissileUsedToday[op]
	}
	return w.CanBombingOp(e)
}

// RemoteLand is the last-known region count for a realm on another planet, from
// the scores this board has imported, or 0 when no packet has named it yet.
// That figure is what the original prices an interplanetary missile off — the
// Territory column of the IPScores screen, which is this field.
//
// It goes stale between packets, and that is the original's behavior too: it
// quotes from whatever the last scores said, so a realm that has grown since is
// nuked at the old price.
func (w *World) RemoteLand(board, empire string) int {
	for i := range w.RemoteBoards {
		if w.RemoteBoards[i].BoardID != board {
			continue
		}
		for _, s := range w.RemoteBoards[i].Scores {
			if s.Empire == empire {
				return s.Land
			}
		}
	}
	return 0
}

// SpecialOpGoldCost prices one op against a target holding targetLand regions.
//
// The four bombing ops carry the flat prices the original prints in the menu's
// own price column (captured live; see docs/dev/bre-screens.md) and ignore the
// target entirely — they are aimed at a planet, not a baron.
//
// The three missiles are priced off the TARGET's last-known territory, at a rate
// of their own per missile (IPNukeGoldPerRegion and friends, binary-verified and
// capture-confirmed; see balance.go), then held between IPMissileCostMin and
// IPMissileCostMax. StrikeCostCap is the local path's ceiling and does not
// appear on this one.
//
// No sysop dial scales either. BINARY-VERIFIED: the bombing handler
// (run_bombing_operations_menu's shared routine, BRE.OVR ovr_029088 +0x10b)
// charges the price table at DS:0x7c2 + 4 x key as it stands, and nothing in
// either binary writes that table, so the Terror Costs level the terrorist
// ops answer to never reaches it. IB scaled the bombing ops by it until
// 2026-10-01.
func (w *World) SpecialOpGoldCost(op SpecialOp, targetLand int) int64 {
	var rate int64
	switch op {
	case OpBombFood:
		return IPBombFoodCost
	case OpBombMarket:
		return IPBombMarketCost
	case OpBombRoutes:
		return IPBombRoutesCost
	case OpUndermine:
		return IPUndermineCost
	case OpNuclear:
		rate = w.rules().Missiles.IPNuclearPerRegion
	case OpChemical:
		rate = w.rules().Missiles.IPChemicalPerRegion
	case OpSabre:
		rate = IPSabreGoldPerRegion
	}
	return min(max(int64(targetLand)*rate, IPMissileCostMin), IPMissileCostMax)
}

// BomberShortfall is how many Bombers e lacks for runs Special Operations,
// each of which spends BombingBombersRequired, and what they cost at e's market
// price.
func (w *World) BomberShortfall(e *Empire, runs int) (need int, cost int64) {
	need = max(runs*BombingBombersRequired-e.Bombers, 0)
	return need, goldCost(need, w.UnitPrice(e, Bomber))
}

// BuyBomberShortfall buys the Bombers a BomberShortfall quote named, refusing
// with ErrBomberQuoteMoved when the shortfall or its price is no longer what
// was quoted, so the player is never charged a figure they were not shown.
func (w *World) BuyBomberShortfall(e *Empire, runs, need int, cost int64) error {
	if w.Config.BuyMilitary == BuyNo {
		return ErrMilitaryNotForSale
	}
	if n, c := w.BomberShortfall(e, runs); n != need || c != cost {
		return ErrBomberQuoteMoved
	}
	return w.Buy(e, Bomber, need)
}

// BombingRunsCost is what runs of one bombing op cost together: each run pays
// the op's flat price. The menu quotes it and SendBombingRuns checks it, so the
// two cannot disagree.
func (w *World) BombingRunsCost(op SpecialOp, runs int) int64 {
	return int64(runs) * w.SpecialOpGoldCost(op, 0)
}

// MsgError is a refusal whose words are a Msg, so the menu can put it in the
// reader's language when the text carries a figure that a fixed msgid cannot.
// Error gives the English.
type MsgError struct{ Msg Msg }

func (e MsgError) Error() string { return e.Msg.English() } //i18n:skip failText renders the Msg

// msgErr is a MsgError for a package-level sentinel. A MsgError holds a map, so
// comparing two of them panics; the wrapper is a pointer, which == and
// errors.Is can compare, and errors.As still finds the MsgError inside.
func msgErr(m Msg) error { return fmt.Errorf("%w", MsgError{m}) }

// NeedBombersError is the refusal for runs that the Bombers held cannot carry:
// ErrNeedBombers for one, and for a batch the figure the whole batch needs.
func NeedBombersError(runs int) error {
	if runs <= 1 {
		return ErrNeedBombers
	}
	return MsgError{sayN("{n} run needs {bombers} Bombers to deliver its payload.",
		"{n} runs need {bombers} Bombers to deliver their payloads.", "n",
		"n", runs, "bombers", comma(runs*BombingBombersRequired))}
}

// SendBombingRuns sends runs of one bombing op at targetBoard, all or none:
// every run is checked against the day's allowance, the Bombers and the gold
// before the first goes. Each run is its own packet record and comes back as
// its own result, exactly as runs sent one at a time would, so a batch needs
// no protocol change. The original sends one bomb per pass through the menu;
// the count is IB's.
func (w *World) SendBombingRuns(e *Empire, targetBoard string, op SpecialOp, runs int) error {
	if !op.TargetsPlanet() {
		return fmt.Errorf("SendBombingRuns: %s is not a bombing op", op) //i18n:skip a programming error
	}
	if runs < 1 {
		return nil
	}
	if runs > w.BombingRunsSendable(e) {
		return ErrBombingOpsExhausted
	}
	if e.Bombers < runs*BombingBombersRequired {
		return NeedBombersError(runs)
	}
	if e.Gold < w.BombingRunsCost(op, runs) {
		return ErrCantAfford
	}
	for range runs {
		if err := w.SendSpecialOp(e, targetBoard, "", op, 0); err != nil {
			return err
		}
	}
	return nil
}

// SendSpecialOp queues an op against targetEmpire on targetBoard. The gold and
// the 500 Bombers go now and the op is booked in flight, so a packet that never
// comes back is swept by the same lost-forces timer that returns an attack.
func (w *World) SendSpecialOp(e *Empire, targetBoard, targetEmpire string, op SpecialOp, dial int) error {
	// The menu hides an op the settings turn off; the engine refuses it too, so
	// no other caller can send one.
	if err := w.SpecialOpDisabled(op); err != nil {
		return err
	}
	if isMissileOp(op) {
		// Each missile is its own once-a-day gate, not a share of the bombing
		// allowance — see Empire.MissileUsedToday.
		if e.MissileUsedToday[op] {
			return ErrMissileSpentToday
		}
	} else if !w.CanBombingOp(e) {
		return ErrBombingOpsExhausted
	}
	// The original requires the bombers for every op on this menu, missiles
	// included: "All missiles and bombs require 500 Bombers to deliver their
	// payloads". The local menu enforces the same floor.
	if e.Bombers < BombingBombersRequired {
		return ErrNeedBombers
	}
	// Priced off what the last scores said the target holds, which is what the
	// original quotes from; a planet-wide op ignores it.
	targetLand := w.RemoteLand(targetBoard, targetEmpire)
	if isMissileOp(op) && targetLand <= 0 {
		// No scores for that realm, so no price — and a missile that costs
		// nothing is worse than one that cannot be sent. The menu only offers
		// barons this board holds scores for, so this is the engine refusing a
		// call the menu would not have made.
		return ErrNoTargetSize
	}
	cost := w.SpecialOpGoldCost(op, targetLand)
	if e.Gold < cost {
		return ErrCantAfford
	}
	if op.TargetsPlanet() {
		targetEmpire = "" // nothing on the far side should look for a realm
	}
	if op == OpSabre {
		dial = w.sabreDialFor(dial)
	}
	e.Gold -= cost
	// The bombers that carry the payload are spent with the launch, whatever
	// happens to it. BINARY-VERIFIED: the bombing handler subtracts 500 from
	// record +0x7a beside the gold, after the confirmation and before any
	// landing roll, which is the target board's (ovr_029088 +0x3d0..+0x3e1),
	// and each missile branch does the same once prepare_bombing_attack has
	// charged it (+0x1146, +0x1233, +0x1689). IB checked for the 500 and never
	// took them until 2026-10-01.
	e.Bombers -= BombingBombersRequired
	if isMissileOp(op) {
		if e.MissileUsedToday == nil {
			e.MissileUsedToday = map[SpecialOp]bool{}
		}
		e.MissileUsedToday[op] = true
	} else {
		e.BombingOpsToday++
	}
	w.NextAttackID++
	w.sendOff(InFlightStrike{
		ID:           w.NextAttackID,
		Kind:         SentSpecial,
		TargetBoard:  targetBoard,
		TargetEmpire: targetEmpire,
		LaunchedDay:  w.GameDay,
		Owner:        e.Owner,
		Realm:        e.RealmID,
		Op:           op,
	})
	p := w.outboxFor(targetBoard)
	p.SpecialOps = append(p.SpecialOps, RemoteSpecialOp{
		ID:           w.NextAttackID,
		FromBoard:    w.Config.BoardID,
		FromEmpire:   e.Name,
		TargetEmpire: targetEmpire,
		Op:           op,
		Dial:         dial,
	})
	return nil
}

// specialOutcome is how one arriving Special Operation ended on the board it
// landed on. The target board's single news line is chosen by it (#288), so
// the planet reads the same outcome the firer's report carries home.
type specialOutcome int

const (
	specialHit         specialOutcome = iota // it landed and did damage
	specialNothing                           // it landed on nothing worth damaging
	specialMisfire                           // a missile that failed on its own
	specialIntercepted                       // a missile the target's SDI shot down
	specialBackfire                          // an S3-Sabre that developed land for its target
	specialGuarded                           // a missile the target's garrison brought down
	specialDrivenOff                         // a bombing run that never reached what it was sent at

	// specialOutcomeCount is not an outcome but the number of them, so a test
	// can hold both boards' news lines to every one.
	specialOutcomeCount
)

// resolveRemoteSpecialOp applies an inbound op to this board's target and
// returns the answer that rides home.
//
// A realm under New Realm Protection is untouched, as it is for a terror op and
// an attack: the protection is the point, and an op that could slip past it
// would make the strongest weapon the one that ignores the only shield a new
// player has.
//
// Every outcome but a missing realm posts one line to this planet's news, and
// the line is chosen by the outcome. BINARY-VERIFIED: the original's two
// receivers (resolve_received_sabre_strike, BRE.OVR 0x04546e, for the three
// missiles; resolve_received_bombing, 0x04a09a, for the four bombing ops) each
// make one call to the news writer, reached by every outcome past the realm
// lookup, and pick a failure or a success line from ipreport.dat's
// SPECIAL_OPERATIONS and BOMBING_HITS sections. IB posted "X struck Y" for
// every outcome until #288, so a missile that backfired read as a hit here while
// the firer's own report said it failed.
func (w *World) resolveRemoteSpecialOp(op RemoteSpecialOp) AttackResult {
	res := AttackResult{
		ID:           op.ID,
		TargetBoard:  w.Config.BoardID,
		TargetEmpire: op.TargetEmpire,
		Kind:         string(op.Op), //i18n:skip never a strike
	}
	from := fmt.Sprintf("%s of %s", op.FromEmpire, op.FromBoard)

	// A weapon switched off here does nothing on arrival, whatever the sender's
	// board allowed when it left. As with a protected realm, what it cost the
	// sender is not given back. The group switches and Sabre Handling are about
	// sending only, as in the original, so they are not read here.
	if w.Config.WeaponsOff.Op(op.Op) {
		res.Outcome = OutcomeRefused
		w.postNews(fmt.Sprintf("%s from %s was refused. That weapon is not part of this game.", SpecialOpLabel(op.Op), from))
		return res
	}

	// A planet op wrecks what the whole planet shares, so there is no realm to
	// look up and New Realm Protection does not enter into it — a new realm is
	// shielded from being singled out, not from the planet's market burning
	// down around it. BINARY-VERIFIED: resolve_received_bombing (BRE.OVR
	// 0x04a09a) calls no protection test, and its per-realm loops (+0x1d7,
	// +0x308) skip only an empty slot, so a protected realm's listings and
	// investments are hit with everyone else's.
	if op.Op.TargetsPlanet() {
		report, outcome := w.applyPlanetOp(op.Op)
		res.Report = optMsg(report)
		res.Won = outcome == specialHit
		res.Outcome = planetOpOutcome(outcome)
		w.postNews(planetOpNews(op.Op, from, outcome))
		return res
	}

	target := w.remoteTarget(op.TargetEmpire)
	if target == nil {
		res.Outcome = OutcomeNotFound
		return res
	}
	res.TargetEmpire = target.Name
	if target.Protection > 0 {
		res.Outcome = OutcomeProtected
		missile := missileNoun(op.Op)
		target.addEvent(say("Your New Realm Protection turned aside a {missile} from {from}.", "missile", say(missile), "from", from))
		w.postNews(fmt.Sprintf("%s's New Realm Protection turned aside the %s from %s.",
			target.Name, missile, from))
		return res
	}
	report, score, outcome, gained, home := w.applySpecialOp(op.Op, target, from, op.Dial)
	res.Report = optMsg(report)
	res.Score = score
	res.Won = outcome == specialHit
	res.Backfired = outcome == specialBackfire
	res.Outcome = missileOutcome(outcome)
	res.Missile = home
	// A misfire is the target's personal event alone; the planet hears nothing.
	if line := missileNews(op.Op, from, target.Name, outcome, gained); line != "" {
		w.postNews(line)
	}
	return res
}

// missileOutcome is the verdict an arriving missile's answer carries home, so
// the firer's planet can word its line by the same outcome this one did. A
// backfire travels as a failure with Backfired set, the shape it had before.
func missileOutcome(outcome specialOutcome) AttackOutcome {
	switch outcome {
	case specialHit:
		return OutcomeWon
	case specialMisfire:
		return OutcomeMisfire
	case specialIntercepted:
		return OutcomeIntercepted
	case specialGuarded:
		return OutcomeGuarded
	case specialNothing:
		return OutcomeNegligible
	}
	return OutcomeRepelled
}

// planetOpOutcome is the verdict a bombing run's answer carries home, so the
// firer's planet can word its line by the same outcome this one did.
func planetOpOutcome(outcome specialOutcome) AttackOutcome {
	switch outcome {
	case specialHit:
		return OutcomeWon
	case specialDrivenOff:
		return OutcomeDrivenOff
	}
	return OutcomeNothing
}

// missileNews is the line this planet reads about a Special Operation aimed at
// one of its realms, worded by how it ended. The original has a failure and a
// success form per missile, and appends a sentence naming the SDI to the
// failure form when the shield was what stopped it; IB has one line per
// outcome, and its own words. A misfire has none: the target reads it as a
// personal event (stopArrivingMissile), and "" is returned.
//
// A backfire is the one place IB's line departs from the original's choice
// rather than its wording: the original's receiver takes the success form for
// it (the backfire is a row of the damage mapper, not a failure), so its planet
// reads that the S3-Sabre struck. IB says what happened, which is what the
// firer's report and the target's own recap already say. gained is the land a
// backfire opened.
func missileNews(op SpecialOp, from, target string, outcome specialOutcome, gained int) string {
	missile := missileNoun(op)
	switch outcome {
	case specialMisfire:
		return ""
	case specialIntercepted:
		return fmt.Sprintf("The %s from %s was shot down by %s's SDI system.", missile, from, target)
	case specialBackfire:
		if gained <= 0 {
			return fmt.Sprintf("The %s from %s backfired over %s.", missile, from, target)
		}
		return fmt.Sprintf("The %s from %s backfired, expanding %s's territory by %s.", missile, from, target, regionCount(gained))
	case specialGuarded:
		return fmt.Sprintf("%s's defenses brought down the %s from %s.", target, missile, from)
	case specialNothing:
		return fmt.Sprintf("The %s from %s barely scratched %s.", missile, from, target)
	}
	return fmt.Sprintf("The %s from %s hit %s.", missile, from, target)
}

// missileNoun is what the reports call a missile in flight. The menu labels
// (Nuclear Assault, Chemical Bombing) name the operation, not the thing that
// can misfire or be shot down.
func missileNoun(op SpecialOp) string {
	switch op {
	case OpNuclear:
		return msgid("nuclear missile")
	case OpChemical:
		return msgid("chemical missile")
	}
	return SpecialOpLabel(op)
}

// planetOpNews is the line this planet reads about a bombing op aimed at the
// whole of it, worded by how it ended. The original always posts one — the
// run that fails its landing roll names the realm that sent it, and each
// operation has a success line of its own — but has no form for a run that
// landed on nothing, because its receiver applies the percentage whatever is
// there. IB says so.
func planetOpNews(op SpecialOp, from string, outcome specialOutcome) string {
	switch outcome {
	case specialDrivenOff:
		return fill(bomberDrivenOff, "from", from, "target", planetOpObject(op))
	case specialNothing:
		return fmt.Sprintf("Bombers from %s found nothing to destroy on the planet.", from)
	}
	switch op {
	case OpBombFood:
		return fmt.Sprintf("Bombers from %s burned the planet's food market.", from)
	case OpBombMarket:
		return fmt.Sprintf("Bombers from %s wrecked the planet's trading market.", from)
	case OpBombRoutes:
		return fmt.Sprintf("Bombers from %s hit trade routes across the planet.", from)
	case OpUndermine:
		return fmt.Sprintf("Bombers from %s undermined the planet's bank.", from)
	}
	return fmt.Sprintf("An operation from %s against this planet came to nothing.", from)
}

// planetOpObject names what a bombing op was sent at.
func planetOpObject(op SpecialOp) string {
	switch op {
	case OpBombFood:
		return "food market"
	case OpBombMarket:
		return "trading market"
	case OpBombRoutes:
		return "trade routes"
	case OpUndermine:
		return "bank"
	}
	return "planet"
}

// applyPlanetOp runs one of the four bombing ops against the whole planet.
//
// Each reaches what the whole planet holds, as the original's receiver does: the
// food market's supply, every listing on the Trading Market, every pending
// trade deal, every realm's investments near maturity. The landing roll comes
// first and covers all four.
//
// The planet learns of a run through its news alone. BINARY-VERIFIED:
// resolve_received_bombing (BRE.OVR 0x04a09a) makes one call to the news
// writer and none to the per-realm event writer, so no realm on the planet is
// told separately what it lost. IB filed an event with every living realm
// until 2026-10-01.
//
// The report rides home in the answer. For a run that landed it is the share
// destroyed, a third-person sentence the firer's planet news appends, as the
// original's success line names it (process_bombing_results prints it for the
// food market, the trading market and the investments, and no figure for the
// trade routes, which report ""). A run that failed reports "": the firer is
// told through its planet news alone, which words it from the outcome.
func (w *World) applyPlanetOp(op SpecialOp) (report Msg, outcome specialOutcome) {
	// One landing roll for the whole run, ahead of the op switch, as the
	// original rolls it; a run that fails it touches nothing on the planet.
	if !w.bombingLands() {
		return Msg{}, specialDrivenOff
	}

	switch op {
	case OpBombFood:
		lost, pct := w.bombFoodMarketEffect()
		if lost <= 0 {
			return Msg{}, specialNothing
		}
		return say("{pct} of the supply burned.", "pct", percent(pct)), specialHit

	case OpBombMarket:
		goods, pct := 0, w.bombMarketLossPct()
		for _, e := range w.Empires {
			if e.Alive {
				goods += w.bombMarketPosition(e, pct)
			}
		}
		if goods == 0 {
			return Msg{}, specialNothing
		}
		return say("{pct} of every listing was destroyed.", "pct", percent(pct)), specialHit

	case OpBombRoutes:
		if w.bombRoutesEffect() == 0 {
			return Msg{}, specialNothing
		}
		return Msg{}, specialHit

	case OpUndermine:
		var lost int64
		pct := w.undermineLossPct()
		for _, e := range w.Empires {
			if e.Alive {
				lost += w.undermineEffect(e, pct)
			}
		}
		if lost == 0 {
			return Msg{}, specialNothing
		}
		return say("{pct} of the investments coming due was lost.", "pct", percent(pct)), specialHit
	}
	return Msg{}, specialNothing
}

// applySpecialOp runs an arriving missile's effect against d and reports what it
// did, what the attacker earned, how it ended, and what a mod sends home with it
// (missileEffect).
//
// Only the three missiles reach it: resolveRemoteSpecialOp sends every op that
// TargetsPlanet down applyPlanetOp first. The four bombing ops had per-realm
// branches here, from when they were aimed at one baron, which no packet could
// reach once they were aimed at the planet; they were removed on 2026-09-23.
func (w *World) applySpecialOp(op SpecialOp, d *Empire, from string, dial int) (report Msg, score int, outcome specialOutcome, gained int, home *MissileEffect) {
	switch op {
	// The three missiles do NOT run the local helpers of the same name (#255).
	// The receiving board resolves all three in one routine with its own gates
	// and its own bands (BRE.OVR ovr_0450a9 +0x3c5) — an arriving nuclear strike
	// ruins a wider swath than a neighbor's, and an arriving chemical strike is
	// a population weapon that touches no land at all.
	case OpNuclear:
		if stopped, why := w.stopArrivingMissile(d, op, from); why != specialHit {
			return stopped, 0, why, 0, nil
		}
		event, report, home := w.arrivingEffects(EffectIPNuclear, d, from)
		score = w.rng.Intn(NukeScoreRoll)
		d.addEvent(event)
		return report, score, specialHit, 0, home

	case OpChemical:
		if stopped, why := w.stopArrivingMissile(d, op, from); why != specialHit {
			return stopped, 0, why, 0, nil
		}
		event, report, home := w.arrivingEffects(EffectIPChemical, d, from)
		score = w.rng.Intn(ChemScoreRoll)
		d.addEvent(event)
		return report, score, specialHit, 0, home

	case OpSabre:
		report, outcome, gained, home = w.sabreEffect(d, from, dial)
		return report, 0, outcome, gained, home
	}
	return say("Nothing came of the operation against {who}.", "who", d.Name), 0, specialNothing, 0, nil
}

// missileEffect is what the answer to a missile that landed as kind carries for
// a mod: the regions it captured, and the kind whose Attacker set the firing
// board is to apply. It is nil unless this board's rules give the kind one or
// the other, so a game without mods sends the packet it always did.
func (w *World) missileEffect(kind EffectKind, captured int) *MissileEffect {
	fx := w.attackEffects(kind)
	if fx.Target.Capture.IsZero() && fx.Attacker.idle() {
		return nil
	}
	return &MissileEffect{Kind: kind, Captured: captured}
}

// missileKinds are the kinds of the attack table a missile op can land as.
func missileKinds(op SpecialOp) []EffectKind {
	switch op {
	case OpNuclear:
		return []EffectKind{EffectIPNuclear}
	case OpChemical:
		return []EffectKind{EffectIPChemical}
	case OpSabre:
		var out []EffectKind
		for _, r := range sabreRows {
			out = append(out, r.kind)
		}
		return out
	}
	return nil
}

// missileComesHome applies what a landed missile's answer carries for a mod to
// e, the realm that fired it, and returns the lines for its report. A
// kind the op cannot land as is ignored, as is a missile that did not land. The
// land is credited whatever this board's rules say now: the target's board took
// it under the rules in force there, and -league-mods may have replaced them
// since. The Attacker set is this board's own, as it stands. A late answer is
// applied the same way, since the missile landed all the same (#392).
func (w *World) missileComesHome(sent InFlightStrike, res AttackResult, e *Empire, target string) Msg {
	m := res.Missile
	landed := res.outcome() == OutcomeWon || res.outcome() == OutcomeNegligible
	if m == nil || !landed || !slices.Contains(missileKinds(sent.Op), m.Kind) {
		return Msg{}
	}
	land := max(m.Captured, 0)
	// The Attacker set first: its percents are of the land held, and what was
	// captured is untyped until the owner's next turn.
	cost := w.homeAttackEffects(m.Kind, e)
	e.PendingRegions = addUnits(e.PendingRegions, land)
	return lines(cost, regionsTaken(takenWhos, land, "who", target))
}

// arrivingMissileStopped runs the three rolls the receiving board makes for ANY
// arriving missile, after the realm has been found and its New Realm Protection
// checked: the misfire, then SDI, then the target's garrison. BINARY-VERIFIED —
// the original resolves all three missiles in one routine (`BRE.OVR ovr_0450a9
// +0x3c5`) and all three rolls sit ahead of the damage switch, so a nuclear
// strike is stopped by the same shield an S3-Sabre is. A mod may set the
// nuclear and chemical missiles' misfire odds (MissileRules); the S3-Sabre
// keeps the base.
//
// guard is the target's count of the unit that stands against this missile —
// turrets for a nuclear strike, tanks for a chemical one, troopers for an
// S3-Sabre (`+0x4c7..+0x53c` pick record +0x82, +0x86 or +0x76 by op type).
// The resolver divides it by the target's regions plus one and fails the
// missile when Random(MissileDefenseRoll) falls under that and a second die
// rolls above MissileDefenseThrough (`+0x540..+0x5b6`). It sets the same
// failure flag the misfire does and not the SDI one, so the reader's line is
// the plain failure form; IB words it as the garrison it was.
//
// Returns which reason stopped the strike, or specialHit when it gets through.
// The reasons are separate lines to the reader in the original, and stay
// separate here: a shield that worked and a weapon that failed are different
// news.
func (w *World) arrivingMissileStopped(d *Empire, op SpecialOp, guard int) specialOutcome {
	if w.misfires(w.rules().Missiles.arriving(op)) {
		return specialMisfire
	}
	// The roll is drawn whatever the figures are, so a mod does not shift the
	// draws after it.
	roll, pct := w.rng.Intn(100), w.rules().SDI.MissileIntercept
	if pct > 0 && roll*100 <= w.SDIStrength(d)*pct {
		return specialIntercepted
	}
	if missileGuarded(guard, d.Land, w.rng.Intn(MissileDefenseRoll), w.rng.Intn) {
		return specialGuarded
	}
	return specialHit
}

// stopArrivingMissile runs arrivingMissileStopped and, when the strike was
// stopped, returns the firer's report and files the target's own line, unless
// SDI was what stopped it. An interception reaches the target only through its
// planet's news. BINARY-VERIFIED: the resolver (resolve_received_sabre_strike,
// ovr_0450a9 +0x0d1f..+0x0d33) skips its event-writer call when the SDI flag is
// set and makes it for every other failure. IB told the target of an
// interception too until 2026-10-01.
//
// The garrison is the target's unit that stands against op: turrets for a
// nuclear missile, tanks for a chemical one, troopers for an S3-Sabre (see
// arrivingMissileStopped). A misfire files the target's half of the misfire
// line and returns the firer's. Returns "" and specialHit when the missile gets
// through.
func (w *World) stopArrivingMissile(d *Empire, op SpecialOp, from string) (Msg, specialOutcome) {
	// The garrison's two lines, the target's and the firer's, by which unit it is.
	guard := d.Troopers
	theirs := msgid("Your troopers brought down a {missile} from {from}.")
	yours := msgid("{who}'s troopers on {board} brought down your {missile}.")
	switch op {
	case OpNuclear:
		guard = d.Turrets
		theirs = msgid("Your turrets brought down a {missile} from {from}.")
		yours = msgid("{who}'s turrets on {board} brought down your {missile}.")
	case OpChemical:
		guard = d.Tanks
		theirs = msgid("Your tanks brought down a {missile} from {from}.")
		yours = msgid("{who}'s tanks on {board} brought down your {missile}.")
	}
	why := w.arrivingMissileStopped(d, op, guard)
	missile := say(missileNoun(op))
	board := w.Config.BoardID
	switch why {
	case specialMisfire:
		d.addEvent(say(misfireTheirs, "missile", missile, "from", from))
		return say(misfireYours, "missile", missile, "target", d.Name, "board", board), why
	case specialIntercepted:
		return say("Your {missile} was shot down over {board} by {who}'s SDI system.", "who", d.Name, "missile", missile, "board", board), why
	case specialGuarded:
		d.addEvent(say(theirs, "missile", missile, "from", from))
		return say(yours, "who", d.Name, "board", board, "missile", missile), why
	}
	return Msg{}, specialHit
}

// missileGuarded is the garrison roll: roll is the Random(MissileDefenseRoll)
// draw, and the second die is drawn only when the first comes in under the
// garrison per region, as the original draws it.
func missileGuarded(guard, regions, roll int, intn func(int) int) bool {
	perRegion := int64(guard) / (int64(regions) + 1)
	return int64(roll) < perRegion && intn(MissileDefenseSides) > MissileDefenseThrough
}
