package game

import "slices"

// ai_attack.go — a computer baron's attack stage. A player gets one attack a
// turn from the Attack menu, and so does the AI: one of a regular attack, an
// attack that breaks a pact, a missile, or a raid on the pirates, tried in that
// order. Each goes through the World call the menu item uses, so a test run
// with barons in it exercises every kind of local attack a player can make.

// aiMayAttack holds the AI to the gates the Attack menu holds a player to — New
// Realm Protection, the league's Local Attacks switch and the sysop's daily
// cap — and to its own daily pacing.
func (w *World) aiMayAttack(e *Empire) bool {
	return e.Protection == 0 && w.LocalAttacksAllowed() && w.CanAttackLocally(e) &&
		e.LocalAttacksToday < AIMaxLocalAttacksPerDay
}

// aiWageWar is the AI's attack stage. It makes at most one attack.
func (w *World) aiWageWar(e *Empire) {
	if !w.aiMayAttack(e) {
		return
	}
	for _, try := range []func(*Empire) bool{w.aiRegularAttack, w.aiBreachAttack, w.aiMissile, w.aiRaidPirates} {
		if try(e) {
			e.LocalAttacksToday++
			return
		}
	}
}

// aiRegularAttack strikes the weakest valid target when the AI is clearly
// favored (#36, #71): its offense must beat the target's effective defense by
// its profile's margin, so it starts winnable wars rather than suicidal ones.
// Diplomats never start one.
//
// No pre-battle covert strike: an agent sent now lands at the NEXT daily
// maintenance, so it cannot soften this attack. aiCovertOps already
// demoralizes the realm this AI could follow up against, a day earlier, which
// is where the original puts it.
func (w *World) aiRegularAttack(e *Empire) bool {
	margin := aiWarMargin(e.aiProfile())
	if margin == 0 {
		return false
	}
	var target *Empire
	var targetDef int64
	for _, t := range w.Targets(e) {
		if d := w.effectiveDefense(t); target == nil || d < targetDef {
			target, targetDef = t, d
		}
	}
	if target == nil {
		return false
	}
	return w.aiAttackRealm(e, target, targetDef*int64(margin)/100)
}

// aiBreachAttack lets an aggressor, now and then, attack a Full Defense
// Alliance partner — the one pact aiRegularAttack never targets, since Targets
// leaves allies out. Without it no test run ever tears up an alliance by force.
func (w *World) aiBreachAttack(e *Empire) bool {
	if e.aiProfile() != AIProfileAggressor || w.aiDraw(e, 95, 100) >= AIBreachPct {
		return false
	}
	var target *Empire
	var targetDef int64
	for _, t := range w.OathBreakerTargets(e) {
		if !w.AreAllied(e, t) {
			continue
		}
		if d := w.effectiveDefense(t); target == nil || d < targetDef {
			target, targetDef = t, d
		}
	}
	need := targetDef * AIWarOffenseMargin / 100
	if target == nil || int64(w.Offense(e)) <= need {
		return false
	}
	return w.aiAttackRealm(e, target, need)
}

// aiAttackRealm attacks target with the whole army when its offense beats need,
// the offense the AI judged the fight takes, and attacks nothing otherwise.
// The whole army, not just enough of it: what a won battle captures grows with
// the force committed, and an AI sending only the margin it needed ground its
// rivals down without ever finishing one (TestGroundDownRealmsGetFinished, 0.6
// eliminations per run against 1.7).
//
// The AI ALLOCATES what it takes, the way a player does at the capture prompt
// (#58), instead of inheriting whatever mix the loser held. Attack placed the
// land as Coastal; it moves to whichever type this realm is furthest short of,
// judged without it.
func (w *World) aiAttackRealm(e, target *Empire, need int64) bool {
	full := int64(w.Offense(e))
	if full <= need {
		return false
	}
	// Attack breaks any pact with the target at the oath-breaker's price.
	if rel := w.Relation(e, target); rel != "" && rel != RelationEnemy {
		w.aiLog(e, "breaks its %s with %s", rel, target.Name)
	}
	w.aiLog(e, "attacks %s (offense %d, needed %d)", target.Name, full, need)
	if _, captured := w.Attack(e, target, FullForce(e)); captured > 0 {
		e.Regions.Coastal -= captured
		w.GrantRegions(e, e.aiNextRegionType(), captured)
	}
	return true
}

// aiCommitted scales the army down to the share of it that carries need out of
// the full offense, each type rounded up, held to what is there, for a pirate
// raid. Bombers stay home.
func aiCommitted(full AttackForce, need, offense int64) AttackForce {
	if offense <= 0 {
		return full
	}
	share := func(n int) int {
		return int(min(int64(n), (int64(n)*need+offense-1)/offense))
	}
	return AttackForce{Troopers: share(full.Troopers), Jets: share(full.Jets), Tanks: share(full.Tanks)}
}

// aiMissilePick is the missile the AI wants this turn, if any: now and then
// (AIStrikePct) a nuclear, chemical or biological strike on the realm
// aiCovertTarget picks. Diplomats never want one. The choice is fixed by the
// turn's draws, so the spending step and the attack stage see the same one.
type aiMissilePick struct {
	name   string
	target *Empire
	cost   int64
	strike func(a, d *Empire) (string, error)
}

func (w *World) aiPickMissile(e *Empire) (aiMissilePick, bool) {
	if e.aiProfile() == AIProfileDiplomat || w.aiDraw(e, 96, 100) >= AIStrikePct {
		return aiMissilePick{}, false
	}
	target := w.aiCovertTarget(e)
	if target == nil {
		return aiMissilePick{}, false
	}
	kinds := []aiMissilePick{
		{"nuclear", target, w.NukeCost(target), w.NuclearStrike},
		{"chemical", target, w.ChemCost(target), w.ChemicalStrike},
		{"biological", target, w.BioCost(target), w.BiologicalStrike},
	}
	kinds = slices.DeleteFunc(kinds, func(m aiMissilePick) bool { return w.Config.WeaponsOff.Strike(EffectKind(m.name)) })
	if len(kinds) == 0 {
		return aiMissilePick{}, false
	}
	return kinds[w.aiDraw(e, 97, len(kinds))], true
}

// aiMissileFund is the gold to hold back from this turn's spending for the
// missile the AI wants, or 0. A missile costs about a turn's income, so an AI
// that spent first and looked at the price after could never pay it; it holds
// the price back when it fits within AIStrikeBudgetPct of the gold in hand, as
// a player saving for one would. Only when it may attack at all: gold held back
// in protection would only slow its growth.
func (w *World) aiMissileFund(e *Empire) int64 {
	if !w.aiMayAttack(e) {
		return 0
	}
	m, ok := w.aiPickMissile(e)
	if !ok || m.cost > pctOf(e.Gold, AIStrikeBudgetPct) {
		if ok {
			w.aiLog(e, "cannot spare %d gold of %d for a %s strike on %s", m.cost, e.Gold, m.name, m.target.Name)
		}
		return 0
	}
	return m.cost
}

// aiMissile fires the missile aiMissileFund held the gold back for, when the
// attack stage reaches it. A strike on a pact partner breaks the pact, as it
// does for a player.
func (w *World) aiMissile(e *Empire) bool {
	m, ok := w.aiPickMissile(e)
	if !ok || m.cost > e.Gold {
		return false
	}
	report, err := m.strike(e, m.target)
	if err != nil {
		w.aiLog(e, "%s strike on %s refused: %v", m.name, m.target.Name, err)
		return false
	}
	w.aiLog(e, "%s strike on %s for %d gold: %s", m.name, m.target.Name, m.cost, report)
	return true
}

// aiRaidPirates raids the weakest pirate faction it can beat by
// AIPirateRaidMargin. A player raids blind; the AI reads the faction's
// strength, which is fine for a test baron and keeps it from throwing armies
// away. Any profile raids: pirates are nobody's treaty partner. Land won is
// typed the way aiAttackRealm types a capture.
func (w *World) aiRaidPirates(e *Empire) bool {
	best, bestDef := -1, 0
	for i := range w.Pirates {
		if d := w.Pirates[i].Defense(); best < 0 || d < bestDef {
			best, bestDef = i, d
		}
	}
	if best < 0 {
		return false
	}
	full := FullForce(e)
	offense := int64(raidOffense(full.Troopers, full.Jets, full.Tanks))
	need := int64(bestDef) * AIPirateRaidMargin / 100
	if offense <= need {
		return false
	}
	f := aiCommitted(full, need, offense)
	if raidOffense(f.Troopers, f.Jets, f.Tanks) <= bestDef {
		f = full // rounding left too little against a faction with next to nothing
	}
	report, captured := w.RaidFaction(e, best, f.Troopers, f.Jets, f.Tanks)
	w.aiLog(e, "raids %s: %s", w.Pirates[best].Name, report.English())
	w.aiPlaceSpoils(e, captured)
	return true
}

// aiPlaceSpoils types up to n regions of the land waiting on e, as a player's
// region picker would.
func (w *World) aiPlaceSpoils(e *Empire, n int) {
	if n = min(n, e.PendingRegions); n > 0 {
		e.PendingRegions -= n
		w.GrantRegions(e, e.aiNextRegionType(), n)
	}
}
