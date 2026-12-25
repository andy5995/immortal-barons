package game

import (
	"math"
	"time"
)

// ibbs_attack.go — interplanetary attacks: assembling and launching a group or
// individual strike, and the records that travel with one. The force is in
// ibbs_force.go, the battle in ibbs_battle.go and the lost-forces timer in
// ibbs_lost.go.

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
	// Paid is what each contributor paid to commit its detachment.
	Paid goldPaid `json:",omitempty"`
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
	OutcomeProtected AttackOutcome = "protected" // the target was under protection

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
	Kind         SentKind
	TargetBoard  string
	TargetNode   int `json:",omitempty"` // TargetBoard's roster number when it left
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
	// Paid is what sending it cost each realm that sent it, refunded if the far
	// board turns it back (turnedBack). A bid's escrow is Gold, below.
	Paid goldPaid `json:",omitempty"`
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
	// An interplanetary trade bid's escrow (SentTrade): the gold held while
	// the bid is away, and what it was bidding for, so the lost-packet timer can
	// hand the money back and word the notice.
	Gold  int64  `json:",omitempty"`
	Good  string `json:",omitempty"`
	Qty   int    `json:",omitempty"`
	Price int    `json:",omitempty"`
	// An interplanetary trade deal (SentDeal): the goods shipped and the
	// carriers that took them, given back if no receipt comes home.
	Goods    *TradeBasket `json:",omitempty"`
	Carriers int          `json:",omitempty"`
	// Op is which Special Operation is away (SentSpecial), so a lost-packet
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
		Paid:         goldPaid(nil).add(e, cost),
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
	w.sendOff(InFlightStrike{
		ID:           id,
		Launched:     timeNow(),
		Kind:         SentAttack,
		TargetBoard:  targetBoard,
		TargetEmpire: targetEmpire,
		LaunchedDay:  w.GameDay,
		Contributors: contributors,
		Paid:         goldPaid(nil).add(e, cost),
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
		ga.Paid = ga.Paid.add(e, cost)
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
		w.sendOff(InFlightStrike{
			ID:           ga.ID,
			Launched:     ga.departure(now),
			Slot:         ga.Slot,
			Kind:         SentAttack,
			TargetBoard:  ga.TargetBoard,
			TargetEmpire: ga.TargetEmpire,
			LaunchedDay:  w.GameDay,
			Contributors: ga.Contributors,
			Paid:         ga.Paid,
			Group:        true,
			Whole:        ga.TargetEmpire == "",
		})
	}
	w.GroupAttacks = remaining
}

// Committed is every unit f took with it, all contributors together.
func (f InFlightStrike) Committed() AttackForce { return forceOf(f.Contributors) }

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
