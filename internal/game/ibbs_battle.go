package game

import (
	"fmt"

	"github.com/andy5995/immortal-barons/internal/numfmt"
)

// ibbs_battle.go — an interplanetary attack landing on this planet: the battle,
// the land it takes, and the report the defender reads.

// offenseAgainstSDI is the strike's offense once the defender's shield has taken
// its share of the jets and bombers. Offense arrives already scaled by the
// strike's kind, so the shield is applied as the ratio between the blunted and
// the whole force rather than recomputed from scratch.
//
// A GROUP attack passes through untouched, which is the original's behavior and
// not an oversight: it feeds the planet's land-weighted average shield through
// an expression that divides by 100 a second time (BRE.OVR ovr_03f4a0 +0xf18),
// and since no average can reach 100 the truncated result is always zero. Only a
// named baron's own shield ever defends anything.
func (w *World) offenseAgainstSDI(atk RemoteAttack, d *Empire) int {
	if atk.Group || len(atk.Contributors) == 0 {
		return atk.Offense
	}
	sdi := w.SDIStrength(d)
	if sdi <= 0 {
		return atk.Offense
	}
	var whole, blunted int64
	for _, c := range atk.Contributors {
		whole += int64(c.offense())
		blunted += int64(c.offenseAgainstSDI(sdi, w.rules().SDI))
	}
	if whole <= 0 {
		return atk.Offense
	}
	return int(int64(atk.Offense) * blunted / whole)
}

// resolveRemoteAttack resolves a remote strike against its target empire (or,
// for a whole-planet attack, this board's strongest baron).
//
// Both armies press until they have spent the attack type's share of what they
// brought and then break off — BRE states that for the interplanetary variants
// outright ("both sides will only fight until they suffer 8% losses",
// game/attack.hlp), which is why this does not run the local Regular Attack's
// round-by-round attrition. That resolver exists to make the WINNER's casualties
// an outcome rather than a rate; here the rate is the published mechanic. The
// sysop's Attack Damage rescales it (Level.InterplanetaryLossPct).
func (w *World) resolveRemoteAttack(atk RemoteAttack) AttackResult {
	target := w.remoteTarget(atk.TargetEmpire)
	res := AttackResult{ID: atk.ID, TargetBoard: w.Config.BoardID, TargetEmpire: atk.TargetEmpire}
	kind := atk.Kind
	// A group attack has no type of its own, so it fights on the normal
	// attack's terms — and it is the baseline the individual strike's doubled
	// returns are measured against.
	returnsPct := 100
	if atk.Group {
		kind = NormalAttack
		res.Kind = msgid("Group Attack")
	} else {
		res.Kind = kind.String()
		returnsPct = IndividualAttackReturnsPct
	}
	lossPct := w.Config.AttackDamage.InterplanetaryLossPct(kind.lossPct())
	// The whole force goes home unless a battle is fought below.
	res.Survivors = atk.Contributors
	if target == nil {
		res.Outcome = OutcomeNotFound
		return res
	}
	// Logged where it RESOLVES, which is the board that can see the outcome.
	// The attacker's own board learns it from the result packet and would
	// otherwise record the same battle a second time.
	defer func() {
		attacker := atk.FromEmpire
		if attacker == "" {
			// A group attack is the whole planet's, not one realm's: BRE names
			// the board rather than inventing a leader for it.
			attacker = atk.FromBoard
		}
		w.logBattle(BattleLogEntry{
			Attacker: attacker, Defender: atk.TargetEmpire,
			Won: res.Won, Land: res.LandTaken, Remote: true,
		})
	}()
	// Who stands. A strike that names no baron is aimed at the PLANET and fights
	// every living realm at once; the strongest of them only names the report.
	planetWide := atk.TargetEmpire == ""
	defenders := []*Empire{target}
	if planetWide {
		defenders = w.planetDefenders()
		target = nil
		for _, e := range defenders {
			if target == nil || w.NetWorth(e) > w.NetWorth(target) {
				target = e
			}
		}
		if target == nil {
			// Realms that are all protected are not "no such realm": the strike
			// found the planet and was turned away, which is what the attackers
			// should read and the planet should hear.
			res.Outcome = OutcomeNotFound
			if w.anyLivingRealm() {
				res.Outcome = OutcomeProtected
				w.postNews(fmt.Sprintf("A strike by %s found every realm on the planet under protection.", raider(atk)))
			}
			return res
		}
	}
	res.TargetEmpire = target.Name
	// A target under protection is shielded, same as an incoming terror op
	// (resolveRemoteTerror). Protection can end or be placed in transit, so this
	// arrival-time check — not the sender's view days earlier — is authoritative.
	// planetDefenders has already left protected realms out of the pool.
	if !planetWide && target.Protected() {
		res.Outcome = OutcomeProtected
		target.addEvent(say("An interplanetary strike from {board} was stopped by your realm's protection.", "board", atk.FromBoard))
		w.postNews(fmt.Sprintf("A strike by %s broke on %s's protection.", raider(atk), target.Name))
		return res
	}
	// Measure the defense BEFORE the battle costs it — the fight is decided by
	// what was standing when the force arrived, not by what is left afterward.
	// The shield takes its share of the arriving jets and bombers first.
	offense := w.offenseAgainstSDI(atk, target)
	var def, pooledJets int64
	for _, e := range defenders {
		def += int64(e.remoteDefense())
		pooledJets += int64(e.Jets)
	}
	// Fight it out. What each side loses is the OUTCOME of the attrition, not
	// lossPct: that only says where the loop stops. Handing the defender lossPct
	// outright made a strike's damage independent of its size, so a token force
	// cost a large realm the full share every time (#199).
	won, atkLost, defLost, jetLost := w.remoteBattleAttrition(offense, fitInt(def), fitInt(pooledJets), w.arrivingBombers(atk, target), lossPct)
	res.Survivors = survivorsOfFrac(atk.Contributors, atkLost)
	// One battle, then the same two fractions applied to everyone who stood in it.
	// What the attackers lost, for every defender's report: the same reckoning
	// their own returning report makes (forceLosses).
	theirs := forceLosses(forceOf(atk.Contributors), forceOf(res.Survivors))
	// Each realm's OWN losses are kept apart from the planet's total: the report
	// a realm reads names what it lost, and on a planet-wide strike every realm
	// that stood used to be handed the planet's figure as if it were its own.
	losses := make([]UnitLoss, len(defenders))
	// What a mod's effects took from the realms that stood, for the attacker's
	// report. Empty in the base rules.
	var extra AttackLoss
	for i, e := range defenders {
		losses[i] = loseForcesSplit(e, defLost, jetLost)
		res.Enemy.Troopers += losses[i].Troopers
		res.Enemy.Jets += losses[i].Jets
		res.Enemy.Turrets += losses[i].Turrets
		res.Enemy.Tanks += losses[i].Tanks
	}
	if !won {
		res.Outcome = OutcomeRepelled
		// Say who held the field BEFORE the casualties, and say whose the
		// casualties are. A defender who beat the strike off still loses units,
		// and pairing a bare "repelled" with a count of the reader's own dead
		// reads as a contradiction (#201) — the original settles the battle first
		// and itemises afterward (BRE.OVR resolve_received_invasion). Everyone
		// who stood is told: a planet-wide strike bleeds every realm, and only
		// the strongest of them was hearing about it.
		for i, e := range defenders {
			also, got := w.remoteAttackEffects(EffectIPAttackLost, e, &extra)
			res.LandTaken += got
			ev := invasionReport(atk, false, losses[i], got, theirs)
			if got > 0 {
				ev = sentences(ev, sayN("You also lost {n} region!", "You also lost {n} regions!", "n", "n", got))
			}
			e.addEvent(sentences(ev, also))
		}
		w.tellInvasionBystanders(atk, planetWide, target, false, losses[0], res.LandTaken, theirs)
		res.Extra = optLoss(extra)
		w.remoteSeize(false, &res, defenders)
		// The whole planet hears it: an interplanetary exchange is planet against
		// planet, and until this the defending board printed nothing at all while
		// its scores moved (#108).
		if planetWide {
			w.postNews(fmt.Sprintf("The whole planet held the field against a strike by %s, losing %s of our forces.",
				raider(atk), numfmt.Comma(int64(res.Enemy.Total()))))
		} else {
			w.postNews(fmt.Sprintf("%s held the field against a strike by %s, losing %s of its own forces.",
				target.Name, raider(atk), numfmt.Comma(int64(res.Enemy.Total()))))
		}
		return res
	}
	// Overwhelmed: take a bite of land proportional to the margin, scaled by what
	// this kind of strike can carry off (capped). The margin is widened to int64
	// first: a league-sized strike can pass 21 million offense, and multiplying
	// that by 100 wraps a 32-bit int on the door builds this project supports.
	// A FLAT SHARE of what the defender holds, not a share of the margin. BRE
	// (resolve_received_invasion +0x1862) calls total_regions on the target,
	// multiplies by the capture percentage it built, divides by 100, truncates,
	// and takes max_i32 against a floor of 10.
	//
	// The percentage is the Attack Rewards ladder, doubled for a strike a baron
	// sent alone, then scaled by the type: Quick halves it, Extended multiplies
	// by 5/4 (+0x1338 onwards). None of it looks at how lopsided the battle was
	// — a squeaker and a rout carry off the same share, which is what makes an
	// interplanetary campaign a grind rather than one decisive blow.
	//
	// IB used to take a share of the MARGIN and quarter it, which is its own and
	// had no support.
	pct := float64(w.rules().Combat.InterplanetaryCapture.At(w.Config.AttackRewards)) *
		float64(returnsPct) / 100 * float64(kind.capturePct()) / 100
	// The share is charged against each realm that stood, because the capture
	// reads total_regions on the realm it is taking from (+0x1862) and a
	// planet-wide strike ran that inside the same per-realm loop.
	land := 0
	for i, e := range defenders {
		take := int(float64(e.Land) * pct / 100)
		if take < InterplanetaryCaptureFloor {
			take = InterplanetaryCaptureFloor
		}
		if take > e.Land {
			take = e.Land
		}
		if take > 0 {
			e.Regions.remove(take)
			e.syncLand()
		}
		land += take
		// The same block knocks a fifth off the realm's HeadQuarters
		// (InvasionHQLossDivisor), whatever the regions came to.
		e.HQ -= e.HQ / InvasionHQLossDivisor
		also, got := w.remoteAttackEffects(EffectIPAttackWon, e, &extra)
		land += got
		e.addEvent(sentences(invasionReport(atk, true, losses[i], take+got, theirs), also))
	}
	w.tellInvasionBystanders(atk, planetWide, target, true, losses[0], land, theirs)
	res.Extra = optLoss(extra)
	w.remoteSeize(true, &res, defenders)
	if planetWide {
		w.postNews(fmt.Sprintf("%s struck the whole planet, carrying off %s regions and %s of our forces!",
			raider(atk), numfmt.Comma(int64(land)), numfmt.Comma(int64(res.Enemy.Total()))))
	} else {
		w.postNews(fmt.Sprintf("%s overran %s, carrying off %s of its regions and %s of its forces!",
			raider(atk), target.Name, numfmt.Comma(int64(land)), numfmt.Comma(int64(res.Enemy.Total()))))
	}
	res.LandTaken = land
	res.Won = true
	res.Outcome = OutcomeWon
	return res
}

// MissileEffect is the answer to a missile that landed under a mod whose rules
// for it reach the realm that fired it (#422). Captured is the regions the
// Target set took from the realm it hit. Kind is the row that landed, whose
// Attacker set the firing board applies: for an S3-Sabre only the target's
// board knows which that was.
type MissileEffect struct {
	Kind     EffectKind
	Captured int `json:",omitempty"`
}

// EffectLoss is an AttackLoss on the wire. Units is in AttackKillGoods order.
type EffectLoss struct {
	Waste     int   `json:",omitempty"`
	Destroyed int   `json:",omitempty"`
	People    int   `json:",omitempty"`
	Food      int   `json:",omitempty"`
	HQ        int   `json:",omitempty"`
	Morale    int   `json:",omitempty"`
	Support   int   `json:",omitempty"`
	Units     []int `json:",omitempty"`
	// Taken is the military units the attackers captured from the defenders,
	// in MilitaryGoods order, which come home with the result and are split
	// among the contributors (#373).
	Taken []int `json:",omitempty"`
}

// optLoss is l to send home, or nil when it took nothing. Captured stays
// behind: it travels as LandTaken.
func optLoss(l AttackLoss) *EffectLoss {
	l.Captured = 0
	if l == (AttackLoss{}) {
		return nil
	}
	e := &EffectLoss{Waste: l.Waste, Destroyed: l.Destroyed, People: l.People, Food: l.Food,
		HQ: l.HQ, Morale: l.Morale, Support: l.Support, Units: l.Units[:]}
	if !l.Taken.isZero() {
		e.Taken = l.Taken[:]
	}
	return e
}

// loss is e back as an AttackLoss. A Units list of another length fills what
// it can.
func (e *EffectLoss) loss() AttackLoss {
	l := AttackLoss{Waste: e.Waste, Destroyed: e.Destroyed, People: e.People, Food: e.Food,
		HQ: e.HQ, Morale: e.Morale, Support: e.Support}
	copy(l.Units[:], e.Units)
	copy(l.Taken[:], e.Taken)
	return l
}

// invasionReport is the private report a realm reads after an interplanetary
// strike landed on it, laid out as the original's (resolve_received_invasion,
// BRE.OVR 0x040012; captured in eots-ibbs-03.cap): the header naming where the
// strike came from, then indented under it the attacking force by unit type,
// the verdict, what THIS realm lost by unit type, and the regions lost. A type
// that lost nothing is left out of its line, and a defense that lost nothing
// says so. The words are IB's, beside the original's line shapes.
func invasionReport(atk RemoteAttack, won bool, lost UnitLoss, regions int, theirs AttackForce) Msg {
	// DELIBERATE DIVERGENCE: the defender is told HOW the strike was pressed.
	// BRE names the type to the attacker ("Extended Battle Results.") and never
	// to the defender, whose recap says only that a force "attacked!". That gap
	// is not cosmetic — the type sets the attacker's strength, the share of land
	// it takes and, through the shared retreat fraction, how noisy the battle
	// was — so a defender cannot tell a cheap probe from a committed assault
	// even after the fact. Group attacks get no choice of type in the original,
	// and Kind's zero value is QuickStrike, so Group MUST be tested first.
	kind := say("group attack")
	if !atk.Group {
		kind = say(atk.Kind.String())
	}
	// The header is the original's: the planet, then the realm when one is
	// named, and "Global" for a strike on the whole planet (eots-ibbs-03.cap).
	from := invasionSource(atk)
	head := say("Invasion From {from} ({kind})", "from", from, "kind", kind)
	// DELIBERATE DIVERGENCE: the original says only "Global", which reads as
	// easily as a strike aimed at this realm. The defense was the whole planet's
	// pooled, and the losses below are this realm's share of it.
	var whole Msg
	if atk.TargetEmpire == "" {
		head = say("Global Invasion From {from} ({kind})", "from", from, "kind", kind)
		whole = say("It struck the whole planet.")
	}
	verdict := say("Your forces won the battle!")
	var took Msg
	if won {
		verdict = say("Your forces lost the battle!")
		took = sayN("You also lost {n} region!", "You also lost {n} regions!", "n", "n", regions)
	}
	lostLine := unitLineOr(msgid("You lost {units}!"), msgid("You lost nothing!"), defenseUnits(lost))
	// DELIBERATE DIVERGENCE: the original tells a defender only its own losses.
	theirLine := unitLine(msgid("The attackers lost {units}!"), attackUnits(theirs))
	return lines(head,
		indent(whole, 2),
		indent(unitLine(msgid("{units} attacked!"), attackUnits(forceOf(atk.Contributors))), 2),
		indent(verdict, 2),
		indent(lostLine, 2),
		indent(took, 2),
		indent(theirLine, 2))
}

// invasionSource is where an arriving strike came from, as its reports name
// it: the planet, and the realm when the packet names one.
func invasionSource(atk RemoteAttack) Msg {
	if atk.FromEmpire != "" {
		return say("{board} by {who}", "board", atk.FromBoard, "who", atk.FromEmpire)
	}
	return say("{board}", "board", atk.FromBoard)
}

// arrivingBombers is the whole arriving force's bomber count once the defender's shield
// has taken its share — the only thing that decides the air battle against the
// defender's jets. A group attack faces no shield at all, for the reason
// offenseAgainstSDI gives.
func (w *World) arrivingBombers(a RemoteAttack, d *Empire) int {
	sdi := 0
	if !a.Group {
		sdi = w.SDIStrength(d)
	}
	var n int64
	for _, c := range a.Contributors {
		n += int64(c.bombersAgainstSDI(sdi, w.rules().SDI))
	}
	return fitInt(n)
}

// remoteTarget finds the empire a remote attack should hit: the named baron, or
// (for a whole-planet strike) this board's strongest living human empire.
func (w *World) remoteTarget(name string) *Empire {
	if name != "" {
		// Through the former name too, so a strike, message or op sent before the
		// realm renamed still finds it (see RenameEmpire).
		if e := w.FindByNameOrFormer(name); e != nil && e.Alive {
			return e
		}
		return nil
	}
	var best *Empire
	for _, e := range w.Empires {
		if e.Alive && e.Owner != "" && (best == nil || w.NetWorth(e) > w.NetWorth(best)) {
			best = e
		}
	}
	return best
}

// planetDefenders is everyone who stands when a strike is aimed at the PLANET
// rather than at a named baron.
//
// BRE marks that target with the letter Z — "Z=All" in its own picker — and on
// seeing it loops A..Y, summing each realm's defense and pooling their jets
// before ONE battle (resolve_received_invasion +0x0d3d, the loop at +0x0d47).
// Each realm is measured exactly as a lone defender would be, technology factor
// and all; the planet is simply the sum. IB used to send the whole strike
// against the single strongest baron, which made a planet-wide attack far
// cheaper than the original's and left everyone else untouched.
//
// Realms under protection are left out of the pool: the loop skips a
// realm on a per-letter flag whose meaning is not read, and protection is what
// excludes a realm from every other arriving strike.
func (w *World) planetDefenders() []*Empire {
	var out []*Empire
	for _, e := range w.Empires {
		if e.Alive && e.Owner != "" && !e.Protected() {
			out = append(out, e)
		}
	}
	return out
}

// anyLivingRealm reports whether the planet has a realm a strike could have
// fought but for its protection: planetDefenders without the protection test.
func (w *World) anyLivingRealm() bool {
	for _, e := range w.Empires {
		if e.Alive && e.Owner != "" {
			return true
		}
	}
	return false
}

// raider names the far realm behind an incoming strike, for the defending
// planet's news: "Ironhold of Alpha" when the packet says which realm sent it,
// and the bare planet name otherwise (#108). A group attack is deliberately
// anonymous — it is the whole planet's doing — and so is a packet from a board
// old enough not to carry the field.
func raider(atk RemoteAttack) string {
	if atk.FromEmpire == "" {
		return atk.FromBoard
	}
	return atk.FromEmpire + " of " + atk.FromBoard
}

// remoteSeize runs the attacker table's unit capture of an interplanetary
// attack that fought a battle, here on the defending board, where the units
// are: the defenders take their share of what the arriving force has left, and
// res.Survivors loses it before it goes home (#373). The capture is of each
// contributor's own survivors, drawn once for the whole force. What was taken
// is shared out evenly among the defenders that stood, the remainder going to
// the first, and noted on res.Seized so each contributor is told.
func (w *World) remoteSeize(won bool, res *AttackResult, defenders []*Empire) {
	fx := w.attackEffects(remoteAttackKind(won)).Attacker
	if !fx.capturesUnits() || len(defenders) == 0 {
		return
	}
	srcs := make([]captureSource, len(res.Survivors))
	for i := range res.Survivors {
		srcs[i] = forceSource(&res.Survivors[i].AttackForce)
	}
	var total [numCaptureGoods]int64
	anyTaken := false
	for i, t := range w.takeUnits(fx, srcs) {
		if t.isZero() {
			continue
		}
		res.Seized = append(res.Seized, Contribution{Owner: res.Survivors[i].Owner, Realm: res.Survivors[i].Realm, AttackForce: forceOfCounts(t)})
		for j := range t {
			total[j] += int64(t[j]) // int64: contributors near MaxUnits wrap a 32-bit int
		}
		anyTaken = true
	}
	if !anyTaken {
		return
	}
	n := int64(len(defenders))
	for k, e := range defenders {
		var got unitCounts
		for j, g := range MilitaryGoods {
			share := total[j] / n
			if k == 0 {
				share += total[j] % n
			}
			got[j] = int(min(share, MaxUnits))
			*g.Count(e) = addUnits(*g.Count(e), got[j])
		}
		if ev := unitsTaken(got, short[int], msgid("You captured {units} of the attacking force.")); !ev.IsZero() {
			e.addEvent(ev)
		}
	}
}
