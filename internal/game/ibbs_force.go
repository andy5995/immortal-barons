package game

import "math"

// ibbs_force.go — the detachment sent to another planet: its units, what each
// baron put into it, what it is worth in battle, and how a report lists it.

// AttackForce is the detachment a baron commits to a group attack (BRE lets you
// send troopers, jets, tanks, and bombers — real units, deducted from your
// army, not gold).
type AttackForce struct {
	Troopers int
	Jets     int
	Tanks    int
	Bombers  int
	// Carriers are the lift the jets took with them, CarriersToLift(Jets) at
	// departure. They do not fight, are not chosen by the player, and come home
	// with the survivors like any other unit. Units leaves them out.
	Carriers int `json:",omitempty"`
}

// perType is f with fn applied to each unit type's count.
func (f AttackForce) perType(fn func(n int) int) AttackForce {
	var out AttackForce
	for _, g := range MilitaryGoods {
		if g.Force != nil {
			*g.Force(&out) = fn(*g.Force(&f))
		}
	}
	return out
}

// perTypeWith pairs each unit type's count in f with the same type's in o.
func (f AttackForce) perTypeWith(o AttackForce, fn func(a, b int) int) AttackForce {
	var out AttackForce
	for _, g := range MilitaryGoods {
		if g.Force != nil {
			*g.Force(&out) = fn(*g.Force(&f), *g.Force(&o))
		}
	}
	return out
}

// plus is f and o together.
func (f AttackForce) plus(o AttackForce) AttackForce {
	return f.perTypeWith(o, func(a, b int) int { return a + b })
}

// Empty reports whether no units were committed. Each count is tested on its
// own: their sum can wrap on a 32-bit build.
func (f AttackForce) Empty() bool {
	return f.Troopers <= 0 && f.Jets <= 0 && f.Tanks <= 0 && f.Bombers <= 0
}

// Units counts the fighting detachment, whatever the type; the carriers lifting
// it are not counted.
func (f AttackForce) Units() int { return f.Troopers + f.Jets + f.Tanks + f.Bombers }

// jetsAgainstSDI is the jets' value (2 each) as a defender's shield leaves
// them, blunted in proportion to the percentage. Basis points, so the ceiling
// lands exactly where the original's reals do. The shield's effect on the
// BOMBERS is not here — they carry no offense at all, so it lands on the air
// battle instead (bombersAgainstSDI).
func (f AttackForce) jetsAgainstSDI(sdi int, r SDIRules) int64 {
	return int64(f.Jets) * 2 * int64(10_000-r.JetReduction*sdi) / 10_000
}

// bombersAgainstSDI is the bomber count that reaches the airfields, which is the
// only thing the air battle is decided by. BRE hands the SDI percentage to the
// bomber-count routine (ovr_03f4a0 +0x015a) exactly as it hands it to the
// offense builder, and that routine returns trunc((1 - SDI*0.2/100) * bombers).
func (f AttackForce) bombersAgainstSDI(sdi int, r SDIRules) int {
	return fitInt(int64(f.Bombers) * int64(10_000-r.BomberReduction*sdi) / 10_000)
}

// Contribution records one baron's committed detachment, so the strike's
// strength and the returning survivors split per baron.
type Contribution struct {
	Owner string
	AttackForce
	// Tech is the contributor's Technology military factor at the moment the
	// detachment was committed, in TechFactorUnit fixed point (10000 = x1.0), and
	// it rides the packet so the target board can weigh this slot by it.
	//
	// BINARY-VERIFIED, and the piece #200 recorded as unread: the original's
	// force slot carries a Real48 at +0x1c that the offense builder multiplies
	// into that slot's troopers/jets/tanks total. Its writer is
	// configure_attack_forces (BRE.OVR ovr_02b783 +0x7f2..+0x825): it loads 1.4,
	// pushes slot 5, calls technology_factor, and stores the result into the
	// CALLER's own slot — so each contributor to a group attack brings their own
	// research, fixed when they joined, and the target board never recomputes
	// it. Zero in a packet written before this field existed, which reads as x1:
	// the strength that packet was sent with.
	Tech int `json:",omitempty"`
	// TankPct and MoralePct are the contributor's tank strength, in hundredths
	// of a trooper, and morale factor, in percent, fixed when the strike leaves
	// this board — at once for an individual strike, at departure for a group
	// one, so what a realm suffers or repairs while the group forms counts —
	// on the invasion resolver's own curves (remoteTankPct, remoteMoraleFactor),
	// the ones the defender in the same battle fights with.
	//
	// IB'S OWN (#404). The original's offense builder reads neither: its force
	// slot holds unit counts and the technology factor and nothing else
	// (configure_attack_forces, BRE.OVR ovr_02b783 +0x5e2..+0x825), so a
	// demoralized realm struck another planet at full strength and a
	// HeadQuarters did nothing for an army that left. Zero in a record made
	// before these existed reads as that old flat value: a tank at 4, morale
	// at 100%.
	TankPct   int `json:",omitempty"`
	MoralePct int `json:",omitempty"`
	// Realm is the contributor's Empire.RealmID on its own board, which the
	// target sends back with the survivors. Owner alone cannot say whose they
	// are: a removed realm's handle may belong to a new realm by then, and a
	// sysop can change a handle while the force is away. Zero was not recorded.
	Realm int `json:",omitempty"`
}

// legacyTankPct is a tank's flat value in a contribution recorded before
// TankPct existed, which is what it fought at then.
const legacyTankPct = 400

// newContribution is e's detachment f, with e's technology, HeadQuarters and
// morale fixed as they stand now.
func newContribution(e *Empire, f AttackForce) Contribution {
	c := Contribution{Owner: e.Owner, Realm: e.RealmID, AttackForce: f}
	c.stamp(e)
	return c
}

// stamp records e's current technology on the slot, and its readiness until the
// strike leaves (stampReadiness). A rejoin restamps, so the whole detachment
// fights at the last join's technology, as the original does.
func (c *Contribution) stamp(e *Empire) {
	c.Tech = e.TechMilitaryFactor()
	c.stampReadiness(e)
}

// stampReadiness records e's current tank strength and morale factor on the
// slot.
func (c *Contribution) stampReadiness(e *Empire) {
	c.TankPct = remoteTankPct(e.HQ)
	c.MoralePct = remoteMoraleFactor(e.Morale)
}

// techFactor is the slot's factor, x1 for a packet that carries none.
func (c Contribution) techFactor() int {
	if c.Tech <= 0 {
		return TechFactorUnit
	}
	return c.Tech
}

// tankPct and moralePct are the slot's values, held to what a realm can reach:
// they arrive in the sending board's packet, and the ruleset fingerprint does
// not cover them.
func (c Contribution) tankPct() int {
	if c.TankPct <= 0 {
		return legacyTankPct
	}
	return min(max(c.TankPct, remoteTankPct(0)), remoteTankPct(100))
}

func (c Contribution) moralePct() int {
	if c.MoralePct <= 0 {
		return 100
	}
	return min(max(c.MoralePct, remoteMoraleFactor(0)), remoteMoraleFactor(100))
}

// offense and offenseAgainstSDI are the detachment's values with the
// contributor's own technology, HeadQuarters and morale applied — the first is
// what the original's builder computes per slot, the other two are IB's (#404).
// Every site summing contributors — the group's total, the SDI ratio, the
// spoils split — goes through them (sumOffense), so each baron is weighed by
// what their forces are really worth.
func (c Contribution) offense() int {
	return c.value(int64(c.Jets) * 2)
}

func (c Contribution) offenseAgainstSDI(sdi int, r SDIRules) int {
	return c.value(c.jetsAgainstSDI(sdi, r))
}

// value is the slot's strength with its jets already valued: troopers 1, jets
// as given, tanks at the slot's own strength, then technology and morale in the
// order remoteDefense applies them to the other side of the battle. int64
// throughout, clamped like remoteTankStrength, for the 32-bit door builds.
//
// BOMBERS ADD NOTHING. BRE's interplanetary offense builder (ovr_03f4a0 +0x0000)
// reads the force record's troopers, jets and tanks (+0x4, +0x8, +0xc) and never
// its bombers (+0x10), because bombers fight the air battle against the
// defender's jets instead (remoteBattleAttrition). IB used to value one at a
// tank's 4, a placeholder from before this was read. Note the LOCAL resolver is
// different and does consult bombers — the two are separate subsystems.
func (c Contribution) value(jets int64) int {
	sum := int64(c.Troopers) + jets + int64(c.Tanks)*int64(c.tankPct())/100
	wide := sum * int64(c.techFactor()) / TechFactorUnit * int64(c.moralePct()) / 100
	return int(min(wide, math.MaxInt32))
}

// forceOf is every unit a strike's contributors committed, taken together.
func forceOf(cs []Contribution) AttackForce {
	var f AttackForce
	for _, c := range cs {
		f = f.plus(c.AttackForce)
	}
	return f
}

// Summary lists the units in f in a returning report's order and shape, but
// with exact counts ("31,204 Troopers and 66,110 Bombers"), for the sysop
// panel; the reports themselves shorten them. "" for an empty force.
func (f AttackForce) Summary() string {
	l := unitList(attackUnits(f), comma[int])
	if len(l) == 0 {
		return ""
	}
	return listIn("", nil, l)
}

// unitCount is one entry of a battle report: how many of one unit type.
type unitCount struct {
	n    int
	unit *Good
}

// attackUnits and defenseUnits are the two sides' unit lists in the order the
// original's reports print them — an attacker fields troopers, jets, tanks and
// bombers; a defender loses troopers, jets, tanks and turrets.
func attackUnits(f AttackForce) []unitCount {
	return []unitCount{{f.Troopers, Trooper}, {f.Jets, Jet}, {f.Tanks, Tank}, {f.Bombers, Bomber}}
}

// The order is the original's own: Troopers, Jets, Turrets, Tanks. Two captures
// pin it between them — cap/20240527-134Pho_Lazarus_Public.cap has
// "1111 Troopers, 115k Turrets, and 105k Tanks" (turrets BEFORE tanks) and
// cap/eots-ibbs-02.cap has "86k Jets and 1009k Tanks" (jets before tanks).
func defenseUnits(u UnitLoss) []unitCount {
	return []unitCount{{u.Troopers, Trooper}, {u.Jets, Jet}, {u.Turrets, Turret}, {u.Tanks, Tank}}
}

// unitLine is ONE line naming every unit type that took a loss, joined
// with commas and an "and" before the last, and SKIPS a type that lost nothing.
//
// This corrects a reading that stood until 2026-09-01. The comment here used to
// say the original unrolled a line per unit with no test on the count, citing
// "1000k Tanks returned." from cap/20240527-134Pho_Lazarus_Public.cap — but that
// attacker sent only tanks, so the line is a one-item list, not a per-unit line.
// The same capture's next line, "You destroyed 1111 Troopers, 115k Turrets, and
// 105k Tanks!", is the same list with three items, and cap/eots-ibbs-02.cap has
// all three lines with mixed counts:
//
//	31k Troopers, 18m Jets, 1506k Tanks, and 66k Bombers returned.
//	You lost 5924 Troopers, 3429k Jets, 280k Tanks, and 12k Bombers!
//	You destroyed 86k Jets and 1009k Tanks!
//
// The destroyed line naming two of four types is what settles the zero question.
//
// The count is SHORTENED (numfmt.Short). That half of the old comment stands: BRE's interplanetary reports run counts through the
// same helper its score table uses, while its LOCAL resolver prints them whole
// (a staged local battle printed "10469 Troopers", and resolve_regular_attack is
// absent from the helper's caller list). Do not make the two agree.
func unitLine(t string, units []unitCount) Msg {
	l := unitList(units, short[int])
	if len(l) == 0 {
		return Msg{}
	}
	return say(t, "units", l)
}

// unitList is the list unitLine prints, each count written by count; empty
// when every count is zero.
func unitList(units []unitCount, count func(int) Arg) []Msg {
	var l []Msg
	for _, u := range units {
		if u.n > 0 {
			l = append(l, counted(u.unit, count(u.n)))
		}
	}
	return l
}

// survivorsOfFrac returns each contributor's detachment reduced by the fraction
// the battle actually cost the attacker, for a strike that was fought. Each type
// is rounded, as BRE's resolve_returning_attack does (#380); a lone carrier
// comes home from a light loss. A force
// far stronger than the defense is barely touched; an evenly matched one pays
// close to the full retreat share.
func survivorsOfFrac(cs []Contribution, lost float64) []Contribution {
	keep := 1 - lost
	if keep < 0 {
		keep = 0
	}
	out := make([]Contribution, 0, len(cs))
	for _, c := range cs {
		s := c
		s.AttackForce = c.perType(func(n int) int { return keptShare(n, keep) })
		out = append(out, s)
	}
	return out
}

// forceOfCounts is u as a detachment: the units one can carry.
func forceOfCounts(u unitCounts) AttackForce {
	var f AttackForce
	for i, g := range MilitaryGoods {
		if g.Force != nil {
			*g.Force(&f) = u[i]
		}
	}
	return f
}
