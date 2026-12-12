package game

import (
	"fmt"
	"strings"

	"github.com/andy5995/immortal-barons/internal/i18n"
	"github.com/andy5995/immortal-barons/internal/numfmt"
)

// returningForces opens a battle report. BRE puts the casualties first and the
// verdict last, under a line about the army coming home worn out, and it prints
// the same opening whether the attack won or lost — so a player reads what the
// fight cost before learning how it went. The wording is IB's own; only the
// order and the per-unit breakdown are the original's (docs/dev/bre-screens.md).
const returningForces = "Your forces have returned from the field, exhausted."

// CanAttack reports whether e may send another Individual Attack Force to
// another board today. Config.MaxIndividualAttacks <= 0 means unlimited
// (matching the MaxRegions "<= 0 = no cap" convention).
//
// It is an INTERPLANETARY allowance and nothing else. The original's own editor
// help names the setting "InterBBS: Max Individual Attacks" and describes it as
// "the number of individual Inter-BBS Attacks allowed per day" (game/reset.hlp),
// and its three local launch routines hold no counter and no such refusal — the
// "… individual Strike(s) per day!" string belongs to run_interbbs_attack_menu.
// A local attack is paced by the turn instead: run_attack_menu (BRE.OVR 0x3621)
// clears a flag on entry and breaks its loop the moment a handler sets it, so
// one completed attack of any kind ends that turn's visit to the menu.
func (w *World) CanAttack(e *Empire) bool {
	return underDailyCap(e.AttacksToday, w.Config.MaxIndividualAttacks)
}

// CanAttackLocally reports whether e may make another attack on this board
// today. It is IB's own allowance, off at its default of 0: the turn already
// limits a local attack to one, as in the original.
func (w *World) CanAttackLocally(e *Empire) bool {
	return underDailyCap(e.LocalAttacksToday, w.Config.MaxLocalAttacks)
}

// LocalAttacksAllowed reports whether barons on this board may attack each
// other. The Local Attacks switch is a league setting and only bites in a league
// game — BRE's help scopes it to "the ability to attack other local empires in
// Interplanetary games" — so a stand-alone board always fights.
func (w *World) LocalAttacksAllowed() bool {
	return !w.Config.IBBS || w.Config.LocalAttacks
}

// localAttacksScore reports whether winning a local attack moves either side's
// score. BRE's Local Attack Scoring is off by default so barons cannot farm
// score off their neighbors; off a league it never applies.
func (w *World) localAttacksScore() bool {
	return !w.Config.IBBS || w.Config.LocalAttackScoring
}

// underDailyCap reports whether one more of something is allowed today. A limit
// of 0 or less means no cap, matching the MaxRegions convention.
func underDailyCap(used, limit int) bool { return limit <= 0 || used < limit }

// CanGroupAttack, CanTerrorOp and CanBombingOp are the interplanetary
// equivalents of CanAttack, against their own per-day allowances.
func (w *World) CanGroupAttack(e *Empire) bool {
	return underDailyCap(e.GroupAttacksToday, w.Config.MaxGroupAttacks)
}

func (w *World) CanTerrorOp(e *Empire) bool {
	return underDailyCap(e.TerrorOpsToday, w.Config.MaxTerrorOps)
}

// TerrorOpsLeft is how many agents may still go out on terrorist operations
// today, since each agent is one operation: fifteen, then seven once eight have
// gone. It is one of the bounds TerrorAgentsSendable folds into the prompt's
// maximum. Zero or less from the config means no cap, and reports 0 for "no
// limit to show"; callers test the cap with CanTerrorOp first.
func (w *World) TerrorOpsLeft(e *Empire) int {
	if w.Config.MaxTerrorOps <= 0 {
		return 0
	}
	return max(w.Config.MaxTerrorOps-e.TerrorOpsToday, 0)
}

// TerrorAgentsSendable is the most agents one Terrorist Ops send may commit
// now: the agents held, the day's remaining allowance where there is a cap,
// and TerrorAgentsPerSendMax. Gold is left out on purpose: a baron short of it
// is offered the bank after choosing the count, as everywhere else in IB.
func (w *World) TerrorAgentsSendable(e *Empire) int {
	n := min(e.Agents, TerrorAgentsPerSendMax)
	if w.Config.MaxTerrorOps > 0 {
		n = min(n, w.TerrorOpsLeft(e))
	}
	return max(n, 0)
}

func (w *World) CanBombingOp(e *Empire) bool {
	return underDailyCap(e.BombingOpsToday, w.Config.MaxBombingOps)
}

// BombingRunsSendable is the most runs one bombing-op send may commit now: the
// day's remaining allowance where there is a cap, and BombingRunsPerSendMax.
// Bombers and gold are left out on purpose: a baron short of either is offered
// them after choosing the count.
func (w *World) BombingRunsSendable(e *Empire) int {
	n := BombingRunsPerSendMax
	if w.Config.MaxBombingOps > 0 {
		n = min(n, w.Config.MaxBombingOps-e.BombingOpsToday)
	}
	return max(n, 0)
}

// Attack resolves a regular attack. On a win the loser bleeds its regions as a
// proportional mix, and the winner holds the same count as Coastal, in the same
// save; captured returns that count for the caller to retype (#58 — BRE
// decouples the loser's mix from the winner's freely-chosen composition).
// captured is 0 on a loss, and includes any waste taken: BRE adds the whole
// count to the winner's untyped pool (BRE.OVR 0x0103db), so ruin
// changes hands as clean land.
func (w *World) Attack(a, d *Empire, f AttackForce) (report string, captured int) {
	// No daily counter here: the local attack is limited by the turn, not by a
	// per-day allowance (see CanAttack). AttacksToday counts interplanetary
	// individual strikes alone.
	f = f.clampTo(a) // only units the attacker actually holds can be committed
	// Attacking a realm you hold an agreement with tears the agreement up and
	// costs a quarter of both support and morale (BreachTreaty). The menu asks
	// first and charges it there, so this is normally a no-op by the time the
	// battle starts; it stands for the AI and for any caller that did not ask.
	// Either way it runs before the strengths are read, so the battle is fought
	// at the reduced morale and the alliance reinforcement below sees the break.
	w.BreachTreaty(a, d)
	var b strings.Builder
	// The report is written in the ATTACKER's language: it is what that player
	// reads at the end of their own turn. The defender's copy is filed as an
	// event further down and translated into THEIR language instead, because the
	// two players need not share one.
	tr := func(msgid string) string { return i18n.T(a.Language, msgid) }

	// Full Defense Alliance: each of the defender's partners sends 30% of its
	// troopers and tanks to reinforce the defense (BRE-verified). Reported to the
	// attacker, matching BRE's "the empire's allies send N Troopers and M Tanks".
	allyTroopers, allyTanks := 0, 0
	for _, ally := range w.alliesOf(d, fullDefenseAlliance) {
		allyTroopers += allySent(ally.Troopers)
		allyTanks += allySent(ally.Tanks)
	}
	// GroupLong, not bare and not Format: the original groups THIS line past four
	// digits while leaving the casualty lines on the same screen bare at any size
	// — a live capture has it sending "8636 Tanks" and, in another battle,
	// "11,508 Troopers" and "248,073,416 Tanks", beside "You lost 81294 Jets".
	// The spelling is chosen per line here, not per screen.
	if allyTroopers+allyTanks > 0 {
		fmt.Fprintf(&b, tr("%s's allies send %s troopers and %s tanks to aid the defense.")+"\n\n",
			d.Name, numfmt.GroupLong(allyTroopers, a.Language), numfmt.GroupLong(allyTanks, a.Language))
	}

	// Military morale scales each side's unit effectiveness (the land defense
	// bonus is terrain, not troops, so morale doesn't touch it).
	// Only the COMMITTED force adds offense; the defender fights with everything.
	// There is no jitter on the inputs: the variance lives inside the battle,
	// where BRE puts it, and rolling the strengths beforehand as well would
	// double-count it.
	ap := float64(w.groundOffense(f, a)) * float64(moraleFactor(a.Morale)) / 100
	dp := float64(w.Defense(d))*float64(moraleFactor(d.Morale))/100 + float64(w.allyDefenseBoost(d))

	// Fight it out. Both sides grind each other down until one has lost the share
	// of its force it is willing to lose, so the loser always pays the full
	// retreat share and the winner pays whatever the strength ratio cost it.
	attackerWins, aLoss, dLoss := w.battleAttrition(ap, dp, w.rules().Combat.Retreat.At(w.Config.AttackDamage))
	aloss := loseCommitted(a, f, aLoss)
	// What a mod's unit capture may take: the attacker's survivors and each
	// ally's surviving detachment, read before the allies bleed.
	bf := battleForces{sent: survivingForce(f, aloss), allies: w.allyDetachments(d, dLoss)}
	dheld := UnitLoss{Troopers: d.Troopers, Jets: d.Jets, Turrets: d.Turrets, Tanks: d.Tanks}
	dloss := loseForces(d, dLoss)
	w.bleedAllies(a, d, dLoss, f, aloss) // the allies' committed 30% bleeds at the defender's rate, and each is told

	// A beaten defender's HeadQuarters is knocked back, and can be flattened by
	// repeated defeats. BINARY-VERIFIED (BRE.OVR 0xFFA2: Random(3)+5 subtracted
	// from the defender's HQ field, then clamped at zero). IB had no HQ damage
	// at all, which made a finished HeadQuarters permanent once built.
	if attackerWins && d.HQ > 0 {
		hq := w.rules().HQ
		d.HQ -= hq.BattleLossMin + w.rng.Intn(hq.BattleLossJitter)
		if d.HQ < 0 {
			d.HQ = 0
		}
	}

	// Casualty lines list each side's losses by unit type (BRE shows the same
	// breakdown). The field order mirrors what each side fields: the attacker
	// commits troopers/jets/tanks/bombers, the defender holds troopers/turrets/
	// tanks/jets.
	attackerCas := func(u UnitLoss) string { return attackerCasualties(f, u).In(a.Language) }
	defenderCasIn := func(u UnitLoss) string { return defenderCas(dheld, u).In(a.Language) }

	if attackerWins {
		// BRE's Normal Attack yields LAND ONLY — "a successful assault brings you
		// extra regions" (breins.txt); no gold is plundered (that's the pirate-raid
		// path). One attack always captures the same SHARE of regions no matter how
		// lopsided the strength: a far stronger army takes ground faster over many
		// attacks, it does not annihilate an empire in a single blow.
		// min(the loser's land, max(floor, the Attack Rewards share of it)) — BRE's
		// own chain, BINARY-VERIFIED: total_regions x pct / 100, truncated, then
		// max against the floor and min against the land. The floor makes a
		// decisive win on a small realm take (up to) all of it. IB multiplied a
		// net-worth density factor into the share until #200; the original reads
		// the defender's region count and the level constant and nothing else.
		cr := w.rules().Combat
		captured = int(int64(d.Land) * int64(cr.Capture.At(w.Config.AttackRewards)) / 100)
		if captured < cr.CaptureFloor {
			captured = cr.CaptureFloor
		}
		if captured > d.Land {
			captured = d.Land
		}
		captured = d.Regions.remove(captured).Total() // remove caps at the defender's land
		d.syncLand()
		// A mod's effects for a win come before the total-conquest test, so one
		// that takes the last regions is a conquest, and before the capture is
		// placed, so an attacker set that wastes or destroys land cannot reach
		// regions the session is about to park. Empty in the base rules.
		wonEvent, wonReport, modCaptured := w.conventionalEffects(EffectConventionalWon, a, d, bf)
		captured += modCaptured
		// Placed in this same save as Coastal, where the AI keeps it; a player's
		// session parks it untyped for the picker (ParkUntyped).
		a.Regions.Coastal += captured
		a.syncLand()
		w.Tally.battle(true, captured)

		// Score is per REGION taken, and a total conquest pays better than an
		// ordinary win — BRE's two award sites in resolve_regular_attack, told
		// apart by the report each one follows. Nothing is awarded for losing and
		// nothing is taken from the loser: the original writes only the acting
		// player's Score field, ever.
		// A total conquest is the capture taking every region, and nothing else:
		// the original's BRCRUSH path is reached from the land test alone. IB also
		// crowned one when the defender was left with no people, until #200.
		crushed := d.Land <= 0
		gain := 0
		if w.localAttacksScore() {
			per := cr.ScoreWin
			if crushed {
				per = cr.ScoreCrush
			}
			gain = fitInt(int64(captured) * int64(per))
		}
		addScore(a, gain)

		fmt.Fprint(&b, tr(returningForces)+"\n")
		fmt.Fprintf(&b, tr("Your casualties: %s.")+"\n\n", attackerCas(aloss))
		fmt.Fprintf(&b, tr("The enemy lost: %s.")+"\n\n", defenderCasIn(dloss))
		fmt.Fprintf(&b, tr("Victory! You captured %d regions.")+"\n", captured)
		if gain > 0 {
			fmt.Fprintf(&b, tr("Your score rose by %d.")+"\n", gain)
		}
		// Total conquest only when the capture actually reduces the defender to
		// nothing — the final blow after grinding them down. You take their last
		// regions and seize the remains of their military (BRE's BRCRUSH.DSP).
		if crushed {
			absorbMilitary(a, d)
			w.Kill(d)
			fmt.Fprintf(&b, "\n"+tr("You crushed %s completely and seized the remains of its military!")+"\n", d.Name)
		}
		if !wonReport.IsZero() {
			fmt.Fprintf(&b, "\n%s\n", wonReport.In(a.Language))
		}
		d.addEvent(sentences(
			say("{who} attacked you and took {n} regions. You lost {lost}.",
				"who", a.Name, "n", captured, "lost", defenderCas(dheld, dloss)),
			say("{who} lost {lost}.", "who", a.Name, "lost", attackerCasualties(f, aloss)),
			wonEvent))
		w.postCombatNews(a, d, true, !d.Alive, captured)
	} else {
		// A repelled attack scores nothing for either side. The original's only two
		// Score writes are on the winning-ATTACK paths, and neither touches a
		// second realm's record — a successful defense is its own reward.

		fmt.Fprint(&b, tr(returningForces)+"\n")
		fmt.Fprintf(&b, tr("Your casualties: %s.")+"\n\n", attackerCas(aloss))
		fmt.Fprintf(&b, tr("The enemy lost: %s.")+"\n\n", defenderCasIn(dloss))
		fmt.Fprint(&b, tr("Defeat! Your forces were beaten off the field.")+"\n")
		// A beaten attacker's army loses heart (LostAttackMoraleMin). Silent, as
		// in the original: the loss report says nothing about morale.
		a.Morale -= LostAttackMoraleMin + w.rng.Intn(LostAttackMoraleJitter)
		if a.Morale < 0 {
			a.Morale = 0
		}
		w.Tally.battle(false, 0)
		lostEvent, lostReport, _ := w.conventionalEffects(EffectConventionalLost, a, d, bf)
		if !lostReport.IsZero() {
			fmt.Fprintf(&b, "\n%s\n", lostReport.In(a.Language))
		}
		d.addEvent(sentences(
			say("{who} attacked you and was repelled. You lost {lost}.",
				"who", a.Name, "lost", defenderCas(dheld, dloss)),
			say("{who} lost {lost}.", "who", a.Name, "lost", attackerCasualties(f, aloss)),
			lostEvent))
		w.postCombatNews(a, d, false, false, 0)
	}
	return b.String(), captured
}

// defenderCas lists a defender's losses by unit type — the attacker's report
// and the defender's own event both read it, each in its reader's language. A
// total on its own ("lost N units") is what the defender's event used to get,
// and it is not what a player wants to know after a battle.
func defenderCas(held, u UnitLoss) Msg {
	return casualtyList([]fieldedLoss{
		{Trooper, held.Troopers, u.Troopers}, {Turret, held.Turrets, u.Turrets},
		{Tank, held.Tanks, u.Tanks}, {Jet, held.Jets, u.Jets},
	})
}

// attackerCasualties is defenderCas for the side that attacked: what it
// commits, in the order it commits them. DELIBERATE DIVERGENCE where a
// defender or its allies read it: BRE tells them only their own losses.
func attackerCasualties(f AttackForce, u UnitLoss) Msg {
	return casualtyList([]fieldedLoss{
		{Trooper, f.Troopers, u.Troopers}, {Jet, f.Jets, u.Jets},
		{Tank, f.Tanks, u.Tanks}, {Bomber, f.Bombers, u.Bombers},
	})
}

// fieldedLoss is one unit type's line in a casualty list: how many went into
// the battle and how many of those were lost.
type fieldedLoss struct {
	unit          *Good
	fielded, lost int
}

// casualtyList names each type that went into the battle with its loss, 0
// included; a type that was not there is left out, where BRE prints "0 Bombers"
// for it. "nothing" when no type was there at all.
func casualtyList(rows []fieldedLoss) Msg {
	if l := fieldedList(rows, comma[int]); len(l) > 0 {
		return say("{units}", "units", l)
	}
	return say("nothing")
}

// fieldedList is casualtyList's list, each loss written by count; empty when
// no type was fielded.
func fieldedList(rows []fieldedLoss, count func(int) Arg) []Msg {
	var l []Msg
	for _, r := range rows {
		if r.fielded > 0 {
			l = append(l, counted(r.unit, count(r.lost)))
		}
	}
	return l
}

// absorbMilitary transfers a conquered empire's surviving military to the
// conqueror — BRE's total-conquest reward ("you also get all the remains of
// your opponent's military", BRCRUSH.DSP). The loser is left with nothing.
func absorbMilitary(a, d *Empire) {
	a.Troopers += d.Troopers
	a.Jets += d.Jets
	a.Turrets += d.Turrets
	a.Tanks += d.Tanks
	a.Carriers += d.Carriers
	a.Bombers += d.Bombers
	d.Troopers, d.Jets, d.Turrets, d.Tanks, d.Carriers, d.Bombers = 0, 0, 0, 0, 0, 0
}

// battleAttrition fights a regular attack out and reports who won and what it
// cost each side, as a fraction of what that side brought.
//
// BINARY-VERIFIED against BRE's resolver (BRE.OVR 0xE81F). Both armies grind
// each other down a round at a time and the fight ends the moment EITHER side
// has lost the share it is willing to lose (retreatPct, the sysop's Attack
// Damage). That structure is the whole point: the side that breaks off has lost
// exactly the retreat share, while the other has lost only what the strength
// ratio cost it — so a lopsided attacker walks away almost intact and an evenly
// matched one pays nearly as much as the loser. IB used to hand the winner a
// flat 8% and the loser a flat 20%, which is roughly the even-match case applied
// to every battle.
//
// Each round a side is hit with a probability equal to its OPPONENT's share of
// the two strengths, and failing that on a flat BattleUpsetPct chance — so the
// weaker army still lands blows. Termination is not in doubt: the two hit
// probabilities sum to 1, so at least one side is hit with probability 0.77 or
// better every round, and about 30 hits carry a side to the deepest threshold.
// The strengths arrive as float64 because the original keeps them in Real48 the
// whole way. Truncating them to integers first is not a rounding detail: a live
// capture had 3 jets at full morale attack 112 turrets, and BRE reported ZERO
// jets lost where a truncated 6.6 -> 6 loses one (see TestCapturedJetsVersusTurrets).
//
// Verified in the running binary, not only by decode: six staged battles (763
// troopers + 525 tanks + 140 bombers against a 1.35M-unit defender) repelled
// the attacker at ~20.5% every time while the defender lost nothing in three,
// ~1% in one and ~2% in two — the upset roll's 1%-per-hit quanta
// (cap/small-vs-large-20260830.cap, 2026-08-30). A token force stripping
// thousands of units off a giant is the original's behavior, not a defect.
func (w *World) battleAttrition(ap, dp float64, retreatPct int) (attackerWins bool, aLost, dLost float64) {
	survive := float64(100-retreatPct) / 100
	a0, d0 := ap, dp
	a, d := a0, d0
	aFloor, dFloor := a0*survive, d0*survive
	for a > aFloor && d > dFloor {
		total := a + d
		if w.rng.Float64()*total < a || w.rng.Intn(100) < BattleUpsetPct {
			d = d*BattleRoundSurvival - BattleRoundFlatLoss
		}
		total = a + d // the second exchange sees the first one's damage
		if w.rng.Float64()*total < d || w.rng.Intn(100) < BattleUpsetPct {
			a = a*BattleRoundSurvival - BattleRoundFlatLoss
		}
	}
	return a > aFloor, lossFraction(a0, a), lossFraction(d0, d)
}

// remoteBattleAttrition fights an ARRIVING interplanetary strike. It is
// battleAttrition's sibling, not a caller of it, because BRE gives the two
// resolvers different loops (see RemoteJetBomberWeight): there is no upset roll
// here, and the defender's jets fight their own battle against the attacker's
// bombers alongside the ground one.
//
// BINARY-VERIFIED against BRE.OVR 0x03f4a0 +0x0647: the exit tests at +0x068d
// and +0x06b7, the three rolls at +0x06e1, +0x0744 and +0x07cb with their hits
// at +0x0718, +0x079f and +0x0802, the clamps at +0x082e/+0x0853/+0x0878, the
// fractions written out at +0x08e7 and +0x094a, and the outcome at +0x08c0.
//
// The fractions are OUTCOMES of the fight. retreatPct is only where the loop
// stops, which is what keeps a token force from hurting anybody: a strike far
// weaker than the defense reaches its own threshold almost at once, so the
// defender's fraction comes out near zero. Handing the defender retreatPct
// outright instead is what let a 1,100-unit strike destroy 7,696 units (#199).
func (w *World) remoteBattleAttrition(ap, dp, jets, bombers, retreatPct int) (attackerWins bool, aLost, dLost, jetLost float64) {
	survive := float64(100-retreatPct) / 100
	a0, d0, j0 := float64(ap), float64(dp), float64(jets)
	a, d, j := a0, d0, j0
	air := float64(bombers) * RemoteJetBomberWeight
	aFloor, dFloor := a0*survive, d0*survive
	for a > aFloor && d > dFloor {
		total := a + d
		if w.rng.Float64()*total < a {
			d = max(0, d*BattleRoundSurvival-BattleRoundFlatLoss)
		}
		// The air battle is decided by the bombers alone and never feeds back
		// into the ground one; with no bombers sent, air is 0 and no jet dies.
		if air > 0 && w.rng.Float64()*(air+j) < air {
			j = max(0, j*BattleRoundSurvival-BattleRoundFlatLoss)
		}
		total = a + d // the second exchange sees the first one's damage
		if w.rng.Float64()*total < d {
			a = max(0, a*BattleRoundSurvival-BattleRoundFlatLoss)
		}
	}
	return a > aFloor, lossFraction(a0, a), lossFraction(d0, d), lossFraction(j0, j)
}

// lossFraction is how much of a starting strength was ground away, counting a
// side that was driven to nothing as a total loss.
func lossFraction(start, left float64) float64 {
	if left <= 0 || start <= 0 {
		return 1
	}
	return 1 - left/start
}

// UnitLoss is a per-type casualty breakdown, so a battle report can show each
// side's losses by unit type (as BRE does) instead of one lump total.
type UnitLoss struct {
	Troopers, Jets, Turrets, Tanks, Bombers int
}

// Total is the combined casualty count, for the score math and event lines that
// only care about the aggregate.
func (u UnitLoss) Total() int {
	return u.Troopers + u.Jets + u.Turrets + u.Tanks + u.Bombers
}

// loseForcesSplit removes a fraction of an empire's combat units and returns the
// per-type breakdown lost (the defender fights with everything, so all four
// types bleed). Jets take the air fraction; troopers, turrets and tanks take the
// ground one. An interplanetary battle sets the two apart — see
// remoteBattleAttrition.
//
// The shares are fractions rather than whole percent because the winner of a
// lopsided battle walks away having lost well under one percent, and rounding
// that to zero or one would erase the difference between a cheap win and an
// expensive one.
func loseForcesSplit(e *Empire, ground, air float64) UnitLoss {
	l := UnitLoss{
		Troopers: shareOf(e.Troopers, ground),
		Jets:     shareOf(e.Jets, air),
		Turrets:  shareOf(e.Turrets, ground),
		Tanks:    shareOf(e.Tanks, ground),
	}
	e.Troopers -= l.Troopers
	e.Jets -= l.Jets
	e.Turrets -= l.Turrets
	e.Tanks -= l.Tanks
	return l
}

// loseForces is loseForcesSplit for a battle fought on one planet, where the
// ground and the air bleed at the same rate.
func loseForces(e *Empire, frac float64) UnitLoss {
	return loseForcesSplit(e, frac, frac)
}

// AttackForce (defined in ibbs.go for group attacks — Troopers/Jets/Tanks/Bombers)
// doubles as a regular attack's committed detachment: BRE prompts "Send how many
// Troopers/Jets/Tanks/Bombers?" so a player can hold units back. Only the committed
// units add offense and only they take losses.

// FullForce commits every usable unit (jets capped at what the carriers can
// transport) — the AI's choice and the max the force-selection prompt offers.
func FullForce(e *Empire) AttackForce {
	return AttackForce{
		Troopers: e.Troopers,
		Jets:     UsableJets(e),
		Tanks:    e.Tanks,
		Bombers:  e.Bombers,
	}
}

// clampTo trims the committed force to what e actually holds (jets to usable),
// so a stale or over-stated force can't attack with units the empire lacks.
func (f AttackForce) clampTo(e *Empire) AttackForce {
	return AttackForce{
		Troopers: min(max(f.Troopers, 0), e.Troopers),
		Jets:     min(max(f.Jets, 0), UsableJets(e)),
		Tanks:    min(max(f.Tanks, 0), e.Tanks),
		Bombers:  min(max(f.Bombers, 0), e.Bombers),
	}
}

// groundOffense is the committed force f's regular-attack strength, each sent
// unit valued by its Offense under w's rules (base: troopers 1, jets 2, tanks
// 3.5–4.5 by HQ), scaled by e's Technology. Bombers weigh 0 in the base rules:
// the original's local resolver keeps them out of the offense sum
// (docs/mechanics-reference.md) though it bleeds them with the rest.
// (Distinct from Contribution.offense, which values an interplanetary
// detachment on the invasion resolver's curves.)
func (w *World) groundOffense(f AttackForce, e *Empire) int {
	var sum int64
	for _, g := range MilitaryGoods {
		if g.Force != nil {
			sum += w.unitStrength(g, *g.Force(&f), w.unit(g).Offense, e.HQ)
		}
	}
	return techStrength(sum, e)
}

// loseCommitted removes frac of the committed force from e, every type at the
// SAME fraction, and returns the per-type breakdown — so holding units back
// keeps them out of harm's way. BINARY-VERIFIED (resolve_regular_attack, proc
// +0x1581..+0x1631): one Real48 loss fraction is multiplied into each of the
// four committed counts in turn and subtracted from troopers, jets, tanks and
// bombers alike. Bombers add no offense locally but bleed with the rest; IB
// used to fly them on a bombing run of its own instead, with anti-air losses
// and grounded-jet kills the original has no trace of (#200).
func loseCommitted(e *Empire, f AttackForce, frac float64) UnitLoss {
	l := UnitLoss{
		Troopers: shareOf(f.Troopers, frac),
		Jets:     shareOf(f.Jets, frac),
		Tanks:    shareOf(f.Tanks, frac),
		Bombers:  shareOf(f.Bombers, frac),
	}
	e.Troopers -= l.Troopers
	e.Jets -= l.Jets
	e.Tanks -= l.Tanks
	e.Bombers -= l.Bombers
	return l
}

// shareOf is frac of n, rounded down and never more than n.
func shareOf(n int, frac float64) int {
	return min(max(int(float64(n)*frac), 0), n)
}

// keptShare is frac of n, rounded to the nearest and never more than n.
func keptShare(n int, frac float64) int {
	return min(max(roundShare(n, frac), 0), n)
}

// addScore adjusts an empire's Score, never letting it fall below zero.
func addScore(e *Empire, n int) {
	e.Score = fitInt(max(int64(e.Score)+int64(n), 0))
}

// CarrierShortfall is how many more carriers the realm needs before every jet it
// holds can reach a battle. Zero when its lift already covers them.
func CarrierShortfall(e *Empire) int {
	return max(CarriersToLift(e.Jets)-e.Carriers, 0)
}

// UsableJets is how many of e's jets its carriers can lift. The plain
// min(jets, carriers × JetsPerCarrier) wraps on a 32-bit build past about 21.4
// million carriers; here the product is formed only when the carriers fall
// short of the jets, so it is always below the jet count.
func UsableJets(e *Empire) int {
	if CarriersToLift(e.Jets) <= e.Carriers {
		return e.Jets
	}
	return e.Carriers * JetsPerCarrier
}

// CarriersToLift is how many carriers jets need: a part-load still takes a
// whole carrier. Divided first so a count near MaxUnits cannot wrap.
func CarriersToLift(jets int) int {
	n := jets / JetsPerCarrier
	if jets%JetsPerCarrier > 0 {
		n++
	}
	return n
}
