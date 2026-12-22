package game

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"time"

	"github.com/andy5995/immortal-barons/internal/numfmt"
)

// ibbs_attack.go — interplanetary attacks: the force committed to one, the
// group and individual strikes that carry it, and the battle that resolves
// when it lands.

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
func (f AttackForce) jetsAgainstSDI(sdi int) int {
	return f.Jets * 2 * (10_000 - SDIJetReductionPct*sdi) / 10_000
}

// bombersAgainstSDI is the bomber count that reaches the airfields, which is the
// only thing the air battle is decided by. BRE hands the SDI percentage to the
// bomber-count routine (ovr_03f4a0 +0x015a) exactly as it hands it to the
// offense builder, and that routine returns trunc((1 - SDI*0.2/100) * bombers).
func (f AttackForce) bombersAgainstSDI(sdi int) int {
	return f.Bombers * (10_000 - SDIBomberReductionPct*sdi) / 10_000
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
	return c.value(c.Jets * 2)
}

func (c Contribution) offenseAgainstSDI(sdi int) int {
	return c.value(c.jetsAgainstSDI(sdi))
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
func (c Contribution) value(jets int) int {
	sum := int64(c.Troopers) + int64(jets) + int64(c.Tanks)*int64(c.tankPct())/100
	wide := sum * int64(c.techFactor()) / TechFactorUnit * int64(c.moralePct()) / 100
	return int(min(wide, math.MaxInt32))
}

// GroupAttack is a strike being assembled on this board. Until it leaves, other
// barons here may join it.
type GroupAttack struct {
	ID           int
	TargetBoard  string
	TargetEmpire string // "" = the whole planet: every unprotected realm defends together
	// DepartAt is the instant the force leaves. BRE asks for a delay in HOURS
	// (12-120) and stores the answer as a wall-clock departure, which is what
	// lets a strike be timed to land before an opponent's next turn; a day
	// number cannot express that (#124).
	DepartAt time.Time
	// DepartDay is the pre-hours field, kept so a world saved before the change
	// still knows when its pending attacks leave. Only read when DepartAt is
	// zero; never written for a new attack.
	DepartDay int `json:",omitempty"`
	// Slot is the small number the Join Group Attack table shows in its Id
	// column, and the number a player answers its prompt with. It is NOT the ID:
	// GroupAttack.ID comes from one monotonic counter shared with individual
	// attacks, special ops, trade bids and terror ops, so a game's third party
	// can be #4127 -- which no two-column field holds and which tells a player
	// nothing (docs/dev/bre-screens.md). The original numbers its parties by the
	// slot each occupies in a fixed array, freed when that party's forces come
	// home, so a list can show 2 and 3 with 1 absent while 1 is away.
	//
	// Local to this board and never on the wire: a packet carries the ID, which
	// is what pairs a returning result with the strike that left. Zero in a world
	// saved before the field existed, which EnsureAttackSlots fills in.
	Slot         int `json:",omitempty"`
	Contributors []Contribution
}

// Due reports whether this attack's force has left by now. A pre-hours attack
// has no DepartAt, so it falls back to the game day it was filed against.
func (g GroupAttack) Due(now time.Time, gameDay int) bool {
	if g.DepartAt.IsZero() {
		return gameDay >= g.DepartDay
	}
	return !now.Before(g.DepartAt)
}

// departure is when the party left: its scheduled time, or now for one
// scheduled by game day before departures were timed.
func (g GroupAttack) departure(now time.Time) time.Time {
	if g.DepartAt.IsZero() {
		return now
	}
	return g.DepartAt
}

// DepartureAfter is the instant a group attack filed now leaves, given a delay
// in hours. It clamps to BRE's own window rather than trusting the caller: a
// packet-driven or scripted launch must not slip past the bounds the prompt
// enforces.
func DepartureAfter(now time.Time, hours int) time.Time {
	if hours < GroupAttackHoursMin {
		hours = GroupAttackHoursMin
	}
	if hours > GroupAttackHoursMax {
		hours = GroupAttackHoursMax
	}
	return now.Add(time.Duration(hours) * time.Hour)
}

// ForcesAway is e's forces committed to interplanetary attacks, whether
// waiting with a group party or in flight. They have left the army but are still the realm's.
func (w *World) ForcesAway(e *Empire) AttackForce {
	var away AttackForce
	add := func(cs []Contribution) {
		for _, c := range cs {
			if !c.From(e) {
				continue
			}
			for _, g := range MilitaryGoods {
				if g.Force != nil {
					*g.Force(&away) += *g.Force(&c.AttackForce)
				}
			}
		}
	}
	for _, ga := range w.GroupAttacks {
		add(ga.Contributors)
	}
	for _, f := range w.InFlight {
		add(f.Contributors)
	}
	return away
}

// Offense is the strike's offensive strength: every contributor's detachment
// (Contribution.offense).
func (g GroupAttack) Offense() int {
	return int(min(sumOffense(g.Contributors), math.MaxInt32))
}

// sumOffense is the contributors' total offense, summed wide: two large slots
// overflow a 32-bit int. Left unclamped so each slot's share of it stays a
// share; only the figure sent on the wire is clamped.
func sumOffense(cs []Contribution) int64 {
	var total int64
	for _, c := range cs {
		total += int64(c.offense())
	}
	return total
}

// SharePct is owner's percentage of the strike's offense: their one detachment
// (addContribution) over the whole force. BINARY-VERIFIED: create_individual_attack
// prints it after a join (BRE.OVR ovr_02b783 +0x1be7) as the joiner's slot over
// the whole force, both valued by calculate_attack_force_offense, with 0.01 added
// to the divisor so an empty force cannot divide by zero. IB's offense is twice
// the original's units, so the guard is 0.02 here. The slots' values are IB's
// own where they carry morale and HeadQuarters (#404).
func (g GroupAttack) SharePct(owner string) float64 {
	var mine float64
	for _, c := range g.Contributors {
		if c.Owner == owner {
			mine += float64(c.offense())
		}
	}
	return mine / (float64(sumOffense(g.Contributors)) + GroupShareDivisorGuard) * 100
}

// AttackKind is how an individual interplanetary strike is pressed. The values
// are BRE's own: its IBBS attack record stores Quick=0, Normal=1, Extended=2.
// NOT for wire compatibility — IB defines its own JSON packets
// (docs/dev/ibbs-packet-format.md) and never exchanges them with the original,
// so no BRE board ever reads one of these. They match so that the encoding
// stays checkable against the disassembly and the docs' cross-references mean
// what they say. The zero value is QuickStrike rather than the common case,
// which is BRE's encoding and not a default — every send names its kind.
type AttackKind int

const (
	QuickStrike AttackKind = iota
	NormalAttack
	ExtendedBattle
)

// attackKindRates holds each variant's published figures in one row, so adding
// a variant is one entry rather than an arm in four parallel switches. The
// figures themselves live in balance.go; this only names them.
var attackKindRates = map[AttackKind]struct {
	name                    string
	strength, capture, loss int
}{
	QuickStrike:    {msgid("Quick Strike"), QuickStrikeStrengthPct, QuickStrikeCapturePct, QuickStrikeLossPct},
	NormalAttack:   {msgid("Normal Attack"), NormalAttackStrengthPct, NormalAttackCapturePct, NormalAttackLossPct},
	ExtendedBattle: {msgid("Extended Battle"), ExtendedBattleStrengthPct, ExtendedBattleCapturePct, ExtendedBattleLossPct},
}

// rates returns k's row, falling back to the normal attack for a value that is
// not one of the three — an unreadable kind in an arriving packet resolves as
// an ordinary attack rather than crashing the far board's maintenance run.
func (k AttackKind) rates() (name string, strength, capture, loss int) {
	r, ok := attackKindRates[k]
	if !ok {
		r = attackKindRates[NormalAttack]
	}
	return r.name, r.strength, r.capture, r.loss
}

// String names the kind as BRE's screens and result headers do.
func (k AttackKind) String() string { name, _, _, _ := k.rates(); return name }

// strengthPct is how hard the attacker fights, as a percentage of its offense.
func (k AttackKind) strengthPct() int { _, s, _, _ := k.rates(); return s }

// capturePct is how much land the strike takes, relative to a normal attack.
func (k AttackKind) capturePct() int { _, _, c, _ := k.rates(); return c }

// lossPct is the share of each side's committed force spent before it retreats.
func (k AttackKind) lossPct() int { _, _, _, l := k.rates(); return l }

// RemoteAttack is a departed strike aimed at an empire on another board.
type RemoteAttack struct {
	ID           int
	FromBoard    string
	TargetEmpire string
	Offense      int
	Contributors []Contribution
	// Kind is how an individual strike is pressed. A group attack leaves it at
	// the zero value and is resolved as a normal attack (see Group below), which
	// is why resolution reads Group first.
	Kind AttackKind
	// Group marks a strike assembled by CreateGroupAttack. BRE gives group
	// attacks no type choice — only individual strikes pick one — so this
	// distinguishes "a group attack" from "an individual quick strike", which
	// share Kind's zero value.
	Group bool
	// FromEmpire is the realm that sent an INDIVIDUAL strike, so the defending
	// planet's news can name it (#108). A group attack leaves it empty: it is the
	// whole planet's doing, and naming one of several contributors would be a
	// lie. Empty in a packet written before this existed, which reads as "we know
	// only the planet" — what those boards could say anyway.
	FromEmpire string `json:",omitempty"`
}

// AttackResult returns to the origin board after a remote strike resolves. For
// a terror op (Kind == "terror") LandTaken carries the troopers destroyed
// instead of regions.
type AttackResult struct {
	ID           int
	TargetBoard  string
	TargetEmpire string
	LandTaken    int
	Won          bool
	Survivors    []Contribution // forces returning to their contributors (per owner)
	// Kind is what came home: "terror" for a terror op, otherwise how the strike
	// was pressed — "Quick Strike", "Normal Attack", "Extended Battle" or
	// "Group Attack", which is what BRE heads each returning report with.
	Kind string
	// Outcome says WHY, which Won alone cannot: BRE's returning report prints
	// SUCCESS, FAILURE, NOT FOUND or PROTECTED, and a baron whose force never
	// found its target is owed a different sentence from one that was beaten.
	// Empty in a packet written before this existed, which reads as Won deciding
	// between success and failure — the behavior that packet was written under.
	Outcome AttackOutcome `json:",omitempty"`
	// Enemy is what the strike destroyed on the defender, by unit type. BRE's
	// returning report itemises it beside the attacker's own casualties; without
	// it the origin board can only say whether the strike won.
	Enemy UnitLoss `json:",omitempty"`
	// Report is what the target board wrote for what a Special Operation or a
	// terror op did (#49), and Score what the strike earned its sender. Both are
	// settled where the target lives, so neither can be worked out back home.
	// Report travels as a Msg, so the sender's board puts it into words in its
	// reader's language (#297); it was English text, under the key "Report",
	// until Protocol 4.
	Report *Msg `json:"ReportMsg,omitempty"`
	Score  int  `json:",omitempty"`
	// Extra is what a mod's ip.attack effects took from the defenders, as
	// figures rather than words, so the attacker's board can split it among
	// the contributors as it splits Enemy. Nil in the base rules.
	Extra *EffectLoss `json:",omitempty"`
	// Backfired says an S3-Sabre turned on the realm that fired it. The
	// target's board has already opened the land for the target; the firer's
	// board only reads the report.
	Backfired bool `json:",omitempty"`
	// Missile is what a mod's effects on an arriving missile send home, the way
	// Extra is for an attack. Nil in the base rules.
	Missile *MissileEffect `json:",omitempty"`
	// Seized is what the defenders captured of each contributor's force, by owner,
	// from a mod's capture_<unit> effects in the attacker table (#373). The
	// Survivors are already net of it; it is here so each contributor can be
	// told. Empty in the base rules.
	Seized []Contribution `json:",omitempty"`
	// Hit and Caught are how many of a terror op's agents got through and how
	// many the target's security caught, for the report the rest of the
	// sender's planet reads (#384).
	Hit    int `json:",omitempty"`
	Caught int `json:",omitempty"`
}

// AttackOutcome is a returning strike's verdict, matching the four BRE prints
// on its result header.
//
// A Special Operation's answer narrows "failure" further, so the firer's planet
// can read the same outcome the target's did (#288): a missile into misfire,
// intercepted, guarded or negligible, a bombing run into drivenoff or nothing.
// They are new VALUES of an existing field, not a new field, which is why they
// needed no Protocol bump: the bytes an older board signs and re-marshals are
// the same string either way (TestPacketWireShapeIsFrozen does not move), and
// an older firer that meets one falls through to the report it files for any
// failure.
type AttackOutcome string

const (
	OutcomeWon       AttackOutcome = "success"
	OutcomeRepelled  AttackOutcome = "failure"
	OutcomeNotFound  AttackOutcome = "notfound"  // no such realm on the target board
	OutcomeProtected AttackOutcome = "protected" // shielded by New Realm Protection

	OutcomeMisfire     AttackOutcome = "misfire"     // a missile that failed on its own
	OutcomeIntercepted AttackOutcome = "intercepted" // a missile the target's SDI shot down
	OutcomeGuarded     AttackOutcome = "guarded"     // a missile the target's garrison brought down
	OutcomeNegligible  AttackOutcome = "negligible"  // a missile that landed and did negligible damage
	OutcomeDrivenOff   AttackOutcome = "drivenoff"   // a bombing run that failed its landing roll
	OutcomeNothing     AttackOutcome = "nothing"     // a bombing run that landed on nothing to destroy
	OutcomeRefused     AttackOutcome = "refused"     // a weapon the target board's game has switched off
)

// outcome reads a result's verdict, falling back to Won for a packet written
// before Outcome existed.
func (r AttackResult) outcome() AttackOutcome {
	if r.Outcome != "" {
		return r.Outcome
	}
	if r.Won {
		return OutcomeWon
	}
	return OutcomeRepelled
}

// InFlightStrike is a strike that has left this board and has not been answered.
// An inter-BBS attack is away for a whole packet round trip — out on this board's
// schedule, resolved on the target's, home again on theirs — and packets go
// missing. Holding the committed forces here lets them be given back when no
// result arrives (#96), rather than being lost with the packet.
type InFlightStrike struct {
	ID           int
	Kind         string // "attack", "terror", "special", "trade" (a bid) or "deal"
	TargetBoard  string
	TargetEmpire string
	LaunchedDay  int
	// Launched is when the strike left this board. The returning report prints
	// it as its Date, in the reader's zone: BRE's attack record carries the
	// departure time at +0x35b, which validate_outbound_attack_file waits on
	// before packing it and resolve_returning_attack prints. Zero for a strike
	// saved before it was recorded, whose report leaves the date out.
	Launched     time.Time      `json:",omitempty"`
	Contributors []Contribution // an attack's detachments, by owner
	Owner        string         // the sender of anything but an attack
	Realm        int            `json:",omitempty"` // that sender's Empire.RealmID
	Agents       int            // a terror op's committed agents
	// TerrorOp is which terrorist operation went out, so the returning report can
	// name it even when the far board answers with none (#165). SpecialOp's own
	// Op field below is a different menu's.
	TerrorOp TerrorOpType `json:",omitempty"`
	// Group marks a strike assembled by CreateGroupAttack, and Whole a strike
	// aimed at the planet rather than a named baron. Both are needed to word the
	// returning report and its news line: BRE keeps separate copy for an
	// individual strike, a group strike on one realm, and a group strike on a
	// whole planet, and the target board's answer carries none of that.
	Group bool `json:",omitempty"`
	Whole bool `json:",omitempty"`
	// Slot is the group party's Id, carried while it is away so the number is
	// not handed to a new party until this one comes home. See GroupAttack.Slot.
	Slot int `json:",omitempty"`
	// An interplanetary trade bid's escrow (Kind "trade"): the gold held while
	// the bid is away, and what it was bidding for, so the lost-packet timer can
	// hand the money back and word the notice.
	Gold  int64  `json:",omitempty"`
	Good  string `json:",omitempty"`
	Qty   int    `json:",omitempty"`
	Price int    `json:",omitempty"`
	// An interplanetary trade deal (Kind "deal"): the goods shipped and the
	// carriers that took them, given back if no receipt comes home.
	Goods    *TradeBasket `json:",omitempty"`
	Carriers int          `json:",omitempty"`
	// Op is which Special Operation is away (Kind "special"), so a lost-packet
	// notice can name it.
	Op SpecialOp `json:",omitempty"`
	// The lost-forces timer stops while the target board's packets are held
	// (#190): the link is stalled, not gone, and its answer may be sitting in
	// the held directory. HeldDays is the game days already spent held in holds
	// that have cleared; Held and HeldSince mark a hold still in progress, which
	// began on game day HeldSince. Local state only — never in a packet.
	HeldDays  int  `json:",omitempty"`
	Held      bool `json:",omitempty"`
	HeldSince int  `json:",omitempty"`
	// HeldThere says the target board's last receipt listed the packet carrying
	// this item as held there for its ruleset (#397) or league game (#396).
	// The timer stops for it as
	// for a hold here, since the far board may yet apply it. Local state only.
	HeldThere bool `json:",omitempty"`
	// Delivered is the Recorded stamp of the receipt that confirmed the packet
	// carrying this item arrived (#393). Its answer was written when it was
	// applied, and the far board resends a lost answer for up to ReceiptAge, so
	// the timer waits that long after this. Local state only.
	Delivered string `json:",omitempty"`
	// GivenUpDay is the game day the lost-forces timer gave this item up, on an
	// item in World.GivenUp; 0 in flight.
	GivenUpDay int `json:",omitempty"`
}

// commitForce deducts the detachment f from e's army, with the carriers its jets
// need, and returns it with those carriers filled in; ErrCantAfford if e lacks
// any unit type, ErrJetsNeedCarriers if it lacks the lift. BINARY-VERIFIED,
// configure_attack_forces (BRE.OVR ovr_02b783): the jets prompt is capped at
// min(jets, carriers*100) (+0x138..+0x15b), the carriers sent are
// trunc(jets/100 + 0.99) (+0x1c8..+0x1ed), and they are subtracted beside the
// other units (+0x6ff..+0x70f).
func (e *Empire) commitForce(f AttackForce) (AttackForce, error) {
	for _, g := range MilitaryGoods {
		if g.Force != nil && g != Carrier && *g.Count(e) < *g.Force(&f) {
			return f, ErrCantAfford
		}
	}
	f.Carriers = CarriersToLift(f.Jets)
	if f.Carriers > e.Carriers {
		return f, ErrJetsNeedCarriers
	}
	for _, g := range MilitaryGoods {
		if g.Force != nil {
			*g.Count(e) -= *g.Force(&f)
		}
	}
	return f, nil
}

// creditForce puts a detachment back into e's army, each count held at
// MaxUnits.
func (e *Empire) creditForce(f AttackForce) {
	for _, g := range MilitaryGoods {
		if g.Force != nil {
			*g.Count(e) = addUnits(*g.Count(e), max(*g.Force(&f), 0))
		}
	}
}

// CreateGroupAttack starts a new group strike led by e, aimed at targetEmpire
// on targetBoard, leaving after hours hours (BRE's 12-120 window). e commits the
// detachment f (deducted from its army); ErrCantAfford if it lacks the units,
// ErrJetsNeedCarriers if its carriers cannot lift the jets.
func (w *World) CreateGroupAttack(e *Empire, targetBoard, targetEmpire string, hours int, f AttackForce) (*GroupAttack, error) {
	if !w.CanGroupAttack(e) {
		return nil, ErrGroupAttacksExhausted
	}
	// A group attack is priced exactly as a strike sent alone (#252): one routine
	// in the original prompts for the four counts and charges for them, and all
	// three attack paths call it. Charging on the way in is what stops a group
	// attack being the cheap way to move an army between planets.
	cost := w.AttackGoldCost(e, f)
	if e.Gold < cost {
		return nil, ErrCantAfford
	}
	f, err := e.commitForce(f)
	if err != nil {
		return nil, err
	}
	e.Gold -= cost
	e.GroupAttacksToday++
	w.NextAttackID++
	w.GroupAttacks = append(w.GroupAttacks, GroupAttack{
		ID:           w.NextAttackID,
		Slot:         w.freeAttackSlot(),
		TargetBoard:  targetBoard,
		TargetEmpire: targetEmpire,
		DepartAt:     DepartureAfter(timeNow(), hours),
		Contributors: []Contribution{newContribution(e, f)},
	})
	g := &w.GroupAttacks[len(w.GroupAttacks)-1]
	// A watcher from the target planet sees the force assembling and sends the
	// hours home — the whole reason his planet paid for him.
	w.reportGroupAttack(targetBoard, *g)
	return g, nil
}

// CreateIndividualAttack sends one baron's detachment against one named remote
// baron, BRE's "Indiv. Attack Force". Unlike a group attack it assembles nothing
// and waits for nobody: the force leaves on this run and the strike is in flight
// straight away. It spends one of the day's individual attacks — an allowance
// this strike draws on ALONE, since an attack at home is paced by the turn and
// counted nowhere (see CanAttack) — and it must name a target: there is no
// whole-planet form.
//
// kind picks how the strike is pressed; it scales the offense that leaves here
// and travels with the packet so the target board can apply the matching
// capture and casualty rates.
func (w *World) CreateIndividualAttack(e *Empire, targetBoard, targetEmpire string, kind AttackKind, f AttackForce) (int, error) {
	if targetEmpire == "" {
		return 0, ErrNoTarget
	}
	if !w.CanAttack(e) {
		return 0, ErrAttacksExhausted
	}
	cost := w.AttackGoldCost(e, f)
	if e.Gold < cost {
		return 0, ErrCantAfford
	}
	f, err := e.commitForce(f)
	if err != nil {
		return 0, err
	}
	e.Gold -= cost
	e.AttacksToday++
	w.NextAttackID++
	id := w.NextAttackID
	contributors := []Contribution{newContribution(e, f)}
	w.enqueue(targetBoard, RemoteAttack{
		ID:           id,
		FromBoard:    w.Config.BoardID,
		TargetEmpire: targetEmpire,
		Offense:      int(min(pctOf(int64(contributors[0].offense()), kind.strengthPct()), math.MaxInt32)),
		Contributors: contributors,
		Kind:         kind,
		FromEmpire:   e.Name,
	})
	w.InFlight = append(w.InFlight, InFlightStrike{
		ID:           id,
		Launched:     timeNow(),
		Kind:         "attack",
		TargetBoard:  targetBoard,
		TargetEmpire: targetEmpire,
		LaunchedDay:  w.GameDay,
		Contributors: contributors,
	})
	return id, nil
}

// JoinGroupAttack commits e's detachment f to a pending group attack (before it
// leaves). ErrCantAfford if e lacks the units, ErrJetsNeedCarriers if its
// carriers cannot lift the jets.
func (w *World) JoinGroupAttack(e *Empire, id int, f AttackForce) error {
	for i := range w.GroupAttacks {
		ga := &w.GroupAttacks[i]
		if ga.ID != id {
			continue
		}
		if ga.Due(timeNow(), w.GameDay) {
			return ErrDeparted
		}
		// Joining is not limited: the daily allowance counts the attacks a baron
		// creates.
		cost := w.AttackGoldCost(e, f)
		if e.Gold < cost {
			return ErrCantAfford
		}
		f, err := e.commitForce(f)
		if err != nil {
			return err
		}
		e.Gold -= cost
		ga.addContribution(e, f)
		return nil
	}
	return ErrNoAttack
}

// addContribution adds f to e's detachment in g, or opens one. The original
// keeps one force slot per realm, indexed by the joining realm's own letter
// (create_individual_attack, BRE.OVR 0x02d2c0), so a baron who joins twice,
// or joins the party they created, has one detachment and reads one report.
// A capture shows it: cap/20240527-134Pho_Lazarus_Public.cap has a realm
// joining its own party with tanks, the row then reading "1 Trooper ... 1000k
// Tanks" and the share "100.00%". Every join stores the joiner's current
// technology factor into the slot, replacing the one before, so the whole
// detachment fights at the factor of the last join — BINARY-VERIFIED,
// configure_attack_forces (BRE.OVR ovr_02b783 +0x7fe..+0x825).
func (g *GroupAttack) addContribution(e *Empire, f AttackForce) {
	for i := range g.Contributors {
		c := &g.Contributors[i]
		if c.From(e) {
			c.AttackForce = c.plus(f)
			c.stamp(e)
			return
		}
	}
	g.Contributors = append(g.Contributors, newContribution(e, f))
}

// LaunchDueGroupAttacks turns every group attack whose departure has arrived
// into an outbound RemoteAttack and removes it from the pending list. Run
// during the PLANETARY maintenance step, which is why the window is worth
// having in hours: the step runs several times a day, so a 12-hour delay really
// does leave before a day-long one.
func (w *World) LaunchDueGroupAttacks() { w.LaunchDueGroupAttacksAt(timeNow()) }

// LaunchDueGroupAttacksAt is LaunchDueGroupAttacks against a given instant, so a
// test can watch a strike sit and then leave without waiting for the clock.
func (w *World) LaunchDueGroupAttacksAt(now time.Time) {
	var remaining []GroupAttack
	for _, ga := range w.GroupAttacks {
		if !ga.Due(now, w.GameDay) {
			remaining = append(remaining, ga)
			continue
		}
		// Morale and HeadQuarters as they stand when the force leaves (#404).
		for i := range ga.Contributors {
			if e := w.SenderRealm(ga.Contributors[i].Owner, ga.Contributors[i].Realm); e != nil {
				ga.Contributors[i].stampReadiness(e)
			}
		}
		w.enqueue(ga.TargetBoard, RemoteAttack{
			ID:           ga.ID,
			FromBoard:    w.Config.BoardID,
			TargetEmpire: ga.TargetEmpire,
			Offense:      ga.Offense(),
			Contributors: ga.Contributors,
			Group:        true,
		})
		w.InFlight = append(w.InFlight, InFlightStrike{
			ID:           ga.ID,
			Launched:     ga.departure(now),
			Slot:         ga.Slot,
			Kind:         "attack",
			TargetBoard:  ga.TargetBoard,
			TargetEmpire: ga.TargetEmpire,
			LaunchedDay:  w.GameDay,
			Contributors: ga.Contributors,
			Group:        true,
			Whole:        ga.TargetEmpire == "",
		})
	}
	w.GroupAttacks = remaining
}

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
func (atk RemoteAttack) offenseAgainstSDI(d *Empire) int {
	if atk.Group || d.SDI <= 0 || len(atk.Contributors) == 0 {
		return atk.Offense
	}
	var whole, blunted int64
	for _, c := range atk.Contributors {
		whole += int64(c.offense())
		blunted += int64(c.offenseAgainstSDI(d.SDI))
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
	// Survivors return to their contributors whatever the outcome — the force
	// bleeds on the way in, not only when it wins.
	res.Survivors = survivorsOf(atk.Contributors, lossPct)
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
				w.postNews(fmt.Sprintf("A strike by %s broke on the planet's New Realm Protection.", raider(atk)))
			}
			return res
		}
	}
	res.TargetEmpire = target.Name
	// A target still under New Realm Protection is shielded, same as an incoming
	// terror op (resolveRemoteTerror). Protection counts down in transit, so this
	// arrival-time check — not the sender's view days earlier — is authoritative.
	// planetDefenders has already left protected realms out of the pool.
	if !planetWide && target.Protection > 0 {
		res.Outcome = OutcomeProtected
		target.addEvent(say("An interplanetary strike from {board} was stopped by your New Realm Protection.", "board", atk.FromBoard))
		w.postNews(fmt.Sprintf("A strike by %s broke on %s's New Realm Protection.", raider(atk), target.Name))
		return res
	}
	// Measure the defense BEFORE the battle costs it — the fight is decided by
	// what was standing when the force arrived, not by what is left afterward.
	// The shield takes its share of the arriving jets and bombers first.
	offense := atk.offenseAgainstSDI(target)
	def, pooledJets := 0, 0
	for _, e := range defenders {
		def += e.remoteDefense()
		pooledJets += e.Jets
	}
	// Fight it out. What each side loses is the OUTCOME of the attrition, not
	// lossPct: that only says where the loop stops. Handing the defender lossPct
	// outright made a strike's damage independent of its size, so a token force
	// cost a large realm the full share every time (#199).
	won, atkLost, defLost, jetLost := w.remoteBattleAttrition(offense, def, pooledJets, atk.bombers(target), lossPct)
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

// forceOf is every unit a strike's contributors committed, taken together.
func forceOf(cs []Contribution) AttackForce {
	var f AttackForce
	for _, c := range cs {
		f = f.plus(c.AttackForce)
	}
	return f
}

// Committed is every unit f took with it, all contributors together.
func (f InFlightStrike) Committed() AttackForce { return forceOf(f.Contributors) }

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

// bombers is the whole arriving force's bomber count once the defender's shield
// has taken its share — the only thing that decides the air battle against the
// defender's jets. A group attack faces no shield at all, for the reason
// offenseAgainstSDI gives.
func (a RemoteAttack) bombers(d *Empire) int {
	sdi := d.SDI
	if a.Group || sdi < 0 {
		sdi = 0
	}
	n := 0
	for _, c := range a.Contributors {
		n += c.bombersAgainstSDI(sdi)
	}
	return n
}

// survivorsOf returns each contributor's detachment reduced by lossPct — the
// forces that come home after the strike. Used where no battle was fought (the
// target had vanished, or was under New Realm Protection).
func survivorsOf(cs []Contribution, lossPct int) []Contribution {
	return survivorsOfFrac(cs, float64(lossPct)/100)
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
// Realms under New Realm Protection are left out of the pool: the loop skips a
// realm on a per-letter flag whose meaning is not read, and protection is what
// excludes a realm from every other arriving strike.
func (w *World) planetDefenders() []*Empire {
	var out []*Empire
	for _, e := range w.Empires {
		if e.Alive && e.Owner != "" && e.Protection <= 0 {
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

// takeInFlight removes the strike with this ID from the waiting list and returns
// it, because its result has come home. ok is false when nothing was waiting;
// the timer may have given it up (takeAnswered).
func (w *World) takeInFlight(id int) (InFlightStrike, bool) {
	i := w.findInFlight(id)
	if i < 0 {
		return InFlightStrike{}, false
	}
	f := w.InFlight[i]
	w.InFlight = append(w.InFlight[:i], w.InFlight[i+1:]...)
	w.noteStrikeEnded(f, false)
	return f, true
}

// StrikeEnd is how one strike, bid or deal that left this board ended: by its
// result coming home, or by the lost-forces timer when none did. Kept so a
// check of inter-BBS delivery (the integration rig, a sysop's question) reads
// a fact rather than the wording of the realm's event.
type StrikeEnd struct {
	ID          int
	Kind        string
	Owners      []string // the realm owners it belonged to: the sender, or an attack's contributors
	TargetBoard string
	Day         int  // game day it ended
	Timer       bool `json:",omitempty"` // the lost-forces timer ended it, not a result
}

// maxStrikeEnds is how many StrikeEnds are kept, the newest last.
const maxStrikeEnds = 50

func (w *World) noteStrikeEnded(f InFlightStrike, timer bool) {
	end := StrikeEnd{ID: f.ID, Kind: f.Kind, TargetBoard: f.TargetBoard, Day: w.GameDay, Timer: timer}
	if f.Owner != "" {
		end.Owners = append(end.Owners, f.Owner)
	}
	for _, c := range f.Contributors {
		if !slices.Contains(end.Owners, c.Owner) {
			end.Owners = append(end.Owners, c.Owner)
		}
	}
	w.StrikeEnds = append(w.StrikeEnds, end)
	if over := len(w.StrikeEnds) - maxStrikeEnds; over > 0 {
		w.StrikeEnds = slices.Delete(w.StrikeEnds, 0, over)
	}
}

// findInFlight is the index in InFlight of the strike with this id, or -1.
func (w *World) findInFlight(id int) int { return findStrike(w.InFlight, id) }

// strikeAim names what a stalled strike was aimed at, for the recovery notices,
// which have already named the board and so want the target alone. It is
// strikeTarget (ibbs_return.go) without a result to read: nothing came back,
// which is the whole reason these notices exist. Both take Whole OR an empty
// name as the whole-planet form — a group attack aimed at the planet rather
// than at one baron, and the four bombing ops, which TargetsPlanet routes past
// the target lookup entirely.
//
// Without it a timed-out planet-wide strike read "your force sent against  has
// returned home", with a hole where the name goes (league recap, 2026-09-19).
func strikeAim(f InFlightStrike) Msg {
	if f.Whole || f.TargetEmpire == "" {
		return say("the whole planet")
	}
	return say("{who}", "who", f.TargetEmpire)
}

// lostForceNews is the planet's news line for an attack given up on: a group
// attack or the realm that sent it, and where it went (#326). Only attacks make
// the news. A trade is private to its two realms, a terror op is told to its
// sender alone (#285), and a Special Operation follows the terror op.
func lostForceNews(w *World, f InFlightStrike) string {
	aim := f.TargetBoard
	if !f.Whole && f.TargetEmpire != "" {
		aim = f.TargetEmpire + " of " + f.TargetBoard
	}
	if f.Group {
		return fmt.Sprintf("A group attack on %s heard nothing back, and its forces came home.", aim)
	}
	who := "A realm"
	if len(f.Contributors) > 0 {
		if e := w.SenderRealm(f.Contributors[0].Owner, f.Contributors[0].Realm); e != nil {
			who = e.Name
		}
	}
	return fmt.Sprintf("%s's attack on %s heard nothing back, and its forces came home.", who, aim)
}

// ReturnLostForces gives back the forces of any strike still unanswered after
// its wait (waitDays), and reports how many items it recovered. This is what
// stops a lost packet — a board that stops running transfers, a sysop who drops
// out — from costing a player their army for good (#96). A LostForcesDays of 0
// or less turns the recovery off for forces, which then wait indefinitely; a
// trade always comes home (waitDays).
//
// held names the boards whose packets this board is holding for a protocol
// difference (the store knows; see store.HeldDir). Days an item spends aimed at
// one do not count toward the wait (#190): the link is stalled rather than gone,
// and the answer may be one of the held packets, which would then come late to
// forces already home in full.
// Nothing is given up while its board is held, and a hold in the middle of the
// window extends it by the held span.
// LostForcesHeldBackstop still gives an item up while held, counted from launch.
//
// Run from the planetary step, after inbound packets have been applied, so a
// result that did arrive this run is never overtaken by the timer.
func (w *World) ReturnLostForces(held map[string]bool) int {
	// The pause is tracked even with the recovery off, so a sysop who turns it
	// on later does not have a hold already under way counted as waiting time.
	for i := range w.InFlight {
		f := &w.InFlight[i]
		f.trackHold(held[f.TargetBoard] || f.HeldThere, w.GameDay)
	}
	w.expireGivenUp()
	var waiting []InFlightStrike
	recovered := 0
	for _, f := range w.InFlight {
		// Nothing is given up in the middle of a hold, even an item whose wait
		// ran out before the hold was first seen: its packet may have sat in
		// inbound for a day before this run met it.
		// Nor while its answer may still come (#393): see awaitingAnswer.
		days := w.waitDays(f)
		if days <= 0 || f.lostForcesDaysLeft(w.GameDay, days) > 0 || w.awaitingAnswer(f, timeNow()) {
			waiting = append(waiting, f)
			continue
		}
		recovered++
		w.noteStrikeEnded(f, true)
		w.noteGivenUp(f)
		if f.Kind == "trade" {
			if e := w.homeFor(f.Owner, f.Realm); e != nil {
				w.creditGold(e, f.Gold, say("a bid that never came home"))
				e.addEvent(say("No word came back from {board}. Your bid for {n} {good} was abandoned and the gold returned.",
					"board", f.TargetBoard, "n", f.Qty, "good", say(f.Good)))
			}
			continue
		}
		if f.Kind == "deal" {
			if e := w.homeFor(f.Owner, f.Realm); e != nil && f.Goods != nil {
				w.addBasket(e, *f.Goods)
				e.Carriers += f.Carriers
				e.addEvent(say("No word came back from {board}. Your trade deal to {who} has come home: {goods}.",
					"board", f.TargetBoard, "who", f.TargetEmpire, "goods", describeBasket(*f.Goods)))
			}
			continue
		}
		if f.Kind == "terror" {
			if e := w.homeFor(f.Owner, f.Realm); e != nil {
				e.Agents += f.Agents
				e.addEvent(sayN("No word came back from {board}. Your {op} against {target} has come home: {n} agent.",
					"No word came back from {board}. Your {op} against {target} has come home: {n} agents.", "n",
					"board", f.TargetBoard, "op", say(f.TerrorOp.String()), "target", strikeAim(f), "n", f.Agents))
			}
			continue
		}
		// A Special Operation commits no agents, and what it does spend — the
		// gold and the 500 Bombers that carry the payload — went with the launch,
		// as the original spends them. There is nothing to hand back, so the
		// baron is told the strike was never heard of again rather than left
		// waiting on a report that is not coming.
		if f.Kind == "special" {
			if e := w.homeFor(f.Owner, f.Realm); e != nil {
				e.addEvent(say("No word came back from {board}. Your {op} against {target} is presumed lost.",
					"board", f.TargetBoard, "op", say(SpecialOpLabel(f.Op)), "target", strikeAim(f)))
			}
			continue
		}
		for _, c := range f.Contributors {
			e := w.homeFor(c.Owner, c.Realm)
			if e == nil {
				continue
			}
			e.creditForce(c.AttackForce)
			e.addEvent(say("No word came back from {board}. Your force sent against {target} has come home: {units}.",
				"board", f.TargetBoard, "target", strikeAim(f), "units", unitList(attackUnits(c.AttackForce), comma[int])))
		}
		if w.sendersGone(f) {
			w.postNews(orphanNews(strikeTarget(f, AttackResult{TargetBoard: f.TargetBoard}).English()))
			continue
		}
		w.postNews(lostForceNews(w, f))
	}
	w.InFlight = waiting
	return recovered
}

// LostForcesDaysLeft is how many more game days f waits for an answer before
// the planetary step gives it up and returns what it committed; 0 or less means
// the next run does. ok is false only for forces and agents in a league with
// lost-forces recovery off, which then wait for good; a trade always has a wait
// (waitDays). While f's board is held the countdown is the backstop alone, since
// the ordinary wait is paused.
func (w *World) LostForcesDaysLeft(f InFlightStrike) (left int, ok bool) {
	days := w.waitDays(f)
	if days <= 0 {
		return 0, false
	}
	return f.lostForcesDaysLeft(w.GameDay, days), true
}

// waitDays is how many full game days f waits for its answer: for a trade the
// longer of IPTradeWaitDays and the league's LostForcesDays, for everything else
// LostForcesDays alone. 0 or less is never.
func (w *World) waitDays(f InFlightStrike) int {
	if f.Kind == "trade" || f.Kind == "deal" {
		return max(IPTradeWaitDays, w.Config.LostForcesDays)
	}
	return w.Config.LostForcesDays
}

// lostForcesDaysLeft is the rule ReturnLostForces applies: an item waits while
// its board is held or its unheld wait is under days, and never past the
// backstop counted from launch.
//
// The launch day does not count: an item sent minutes before the day rolls over
// would otherwise have a wait of 1 spent before any answer could make the round
// trip, and come home while the far board still delivers it.
func (f InFlightStrike) lostForcesDaysLeft(today, days int) int {
	age := today - f.LaunchedDay - 1
	left := days*LostForcesHeldBackstop - age
	if !f.Held {
		left = min(left, days-(age-f.HeldDays))
	}
	return left
}

// trackHold opens or closes the item's current hold on game day today.
func (f *InFlightStrike) trackHold(held bool, today int) {
	switch {
	case held && !f.Held:
		// The launch day never counts toward the wait, so a hold that covers it
		// must not take it off a second time.
		f.Held, f.HeldSince = true, max(today, f.LaunchedDay+1)
	case !held && f.Held:
		f.HeldDays += max(0, today-f.HeldSince)
		f.Held, f.HeldSince = false, 0
	}
}

// PausedRecovery lists, sorted, the boards that in-flight items are waiting on
// with the lost-forces timer stopped because their packets are held — what the
// planetary run reports, so a sysop sees the recovery paused rather than broken.
// Current as of the last ReturnLostForces.
func (w *World) PausedRecovery() []string {
	seen := map[string]bool{}
	var boards []string
	for _, f := range w.InFlight {
		// An item that never comes home is not paused: nothing is counting.
		if f.Held && w.waitDays(f) > 0 && !seen[f.TargetBoard] {
			seen[f.TargetBoard] = true
			boards = append(boards, f.TargetBoard)
		}
	}
	sort.Strings(boards)
	return boards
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

// AttackSlots is how many group attack parties one board numbers. The original's
// Id column is two characters wide (docs/dev/bre-screens.md), so 1..99 is every
// number that fits it.
const AttackSlots = 99

// freeAttackSlot is the lowest number no party is using: neither one still
// forming nor one away, since a party away still owns the number until its
// forces come home. 0 when every number is taken, which the table spells "?" --
// a board with 99 parties in the air at once is not a case worth a second
// numbering scheme.
func (w *World) freeAttackSlot() int {
	taken := make(map[int]bool, len(w.GroupAttacks)+len(w.InFlight))
	for _, ga := range w.GroupAttacks {
		taken[ga.Slot] = true
	}
	for _, f := range w.InFlight {
		if f.Group {
			taken[f.Slot] = true
		}
	}
	for n := 1; n <= AttackSlots; n++ {
		if !taken[n] {
			return n
		}
	}
	return 0
}

// EnsureAttackSlots numbers the parties in a world saved before they carried a
// slot, in the order they were created, and is idempotent: a world whose slots
// are all distinct and in range comes back unchanged, so it may run on every
// reload. A party away is numbered first, because it holds its number against
// the ones still forming.
func (w *World) EnsureAttackSlots() {
	var taken [AttackSlots + 1]bool
	claim := func(slot *int) bool {
		if *slot >= 1 && *slot <= AttackSlots && !taken[*slot] {
			taken[*slot] = true
			return true
		}
		*slot = 0
		return false
	}
	for i := range w.InFlight {
		if w.InFlight[i].Group {
			claim(&w.InFlight[i].Slot)
		}
	}
	for i := range w.GroupAttacks {
		claim(&w.GroupAttacks[i].Slot)
	}
	assign := func(slot *int) {
		if *slot != 0 {
			return
		}
		for n := 1; n <= AttackSlots; n++ {
			if !taken[n] {
				*slot, taken[n] = n, true
				return
			}
		}
	}
	for i := range w.InFlight {
		if w.InFlight[i].Group {
			assign(&w.InFlight[i].Slot)
		}
	}
	for i := range w.GroupAttacks {
		assign(&w.GroupAttacks[i].Slot)
	}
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
