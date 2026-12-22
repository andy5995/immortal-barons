package game

import (
	"errors"
	"fmt"
	"time"
)

// Annihilator is the planet's doomsday weapon — one at a time, funded
// by the barons who live here rather than bought by any one of them. It is IB's
// rename of BRE's Gooie Kablooie, and it goes through the original's whole life:
// a planet starts one against a named target, everyone chips in until it is
// paid for, it flies for a couple of days unseen by the planet it is aimed at
// unless that planet has a SpyGuy posted here, and once it lands it besieges the
// planet until it burns out or that planet's jets bring it down.
type Annihilator struct {
	TargetBoard string // the planet it is aimed at
	Creator     string // owner handle of the baron who started it
	CostMillion int    // total funding needed, in millions of gold
	PaidMillion int    // raised so far
	// Realm is the creator's RealmID on the builder's own board, so a realm
	// founded later under the same handle is not named as the creator.
	Realm      int `json:",omitempty"`
	StartedDay int
	// Funded and Launched are explicit rather than inferred from their day
	// fields: day 0 is a real game day, so a zero FundedDay cannot mean "not
	// funded yet".
	Funded    bool
	FundedDay int
	// LaunchAt is the instant the weapon goes. The original stamps a launch
	// DATE-TIME of now + 3.0 days (BRE.OVR 0x27e47, a Real48) and announces the
	// hours off it, so its figure is exact; IB scheduled by whole game day until
	// this, which could only ever say 72, 48, 24 or 0 hours — and said 0 for the
	// whole of launch day, since the launch waits for a run. Same fix, and the
	// same reason, as GroupAttack.DepartAt (#124).
	LaunchAt time.Time
	// LaunchDay is the pre-instant field, kept so a world saved before the change
	// still launches its weapon. Only read when LaunchAt is zero.
	LaunchDay   int `json:",omitempty"`
	Launched    bool
	LaunchedDay int
	ArrivesDay  int
	// ArrivesAt is the arrival instant, stamped at launch. ArrivesDay is this
	// board's own day count and is meaningless to the target, so this is what
	// the status packet carries across.
	// No `omitempty` on either instant: it cannot omit a zero struct, so the tag
	// does nothing but suggest it can.
	ArrivesAt time.Time
	Intact    int // percent of the weapon still standing; jets whittle this down
	// DaysLeft is the siege countdown once it has landed on the target planet:
	// AnnihilatorSiegeDays on arrival, one less after every day's damage, gone at
	// zero. Zero also means "not landed", which is why the flying weapon and the
	// besieging one are never the same record — the target keeps its own.
	DaysLeft int
}

// LaunchDue reports whether the weapon's hour has come. A record saved before
// launches carried an instant has only the game day it was scheduled against.
func (d *Annihilator) LaunchDue(now time.Time, gameDay int) bool {
	if d.LaunchAt.IsZero() {
		return gameDay >= d.LaunchDay
	}
	return !now.Before(d.LaunchAt)
}

// LaunchIn is what is left before the weapon goes, or 0 once its hour has come
// (it then leaves on the next run). A record with no instant falls back to whole
// days, which is all such a record knows.
func (d *Annihilator) LaunchIn(now time.Time, gameDay int) time.Duration {
	var left time.Duration
	if d.LaunchAt.IsZero() {
		left = time.Duration(d.LaunchDay-gameDay) * 24 * time.Hour
	} else {
		left = d.LaunchAt.Sub(now)
	}
	if left < 0 {
		return 0
	}
	return left
}

var (
	ErrAnnihilatorExists   = errors.New("This planet is already building a Gooie Kablooie.")
	ErrNoAnnihilator       = errors.New("This planet has no Gooie Kablooie.")
	ErrAnnihilatorFunded   = errors.New("The Gooie Kablooie is already paid for.")
	ErrAnnihilatorFlying   = errors.New("The Gooie Kablooie has already launched.")
	ErrAnnihilatorAloft    = errors.New("The Gooie Kablooie has not landed yet. Nothing can reach it up there.")
	ErrNoJets              = errors.New("Only jets can attack a Gooie Kablooie, and you have none.")
	ErrAnnihilatorDisabled = errors.New("Gooie Kablooie operations are switched off in this game.")
	ErrNotPlanetCO         = errors.New("Only the elected BBS Coordinator may do that.")
)

// annihilatorCost prices a Gooie Kablooie aimed at targetLand, from a planet holding
// ourLand, in millions of gold. The shape is BRE's (see balance.go).
func annihilatorCost(targetLand, ourLand int) int {
	if targetLand < AnnihilatorMinTargetLand {
		targetLand = AnnihilatorMinTargetLand
	}
	cost := (targetLand*AnnihilatorCostPerLand + AnnihilatorCostPerLandDenom/2) / AnnihilatorCostPerLandDenom
	cost += AnnihilatorCostBase
	if cost > AnnihilatorCostCap {
		cost = AnnihilatorCostCap
	}
	switch {
	case ourLand <= 0:
		// Nothing to compare against; treat the target as overwhelming.
		cost = cost * AnnihilatorSurchargeHugePct / 100
	case targetLand > ourLand*4:
		cost = cost * AnnihilatorSurchargeHugePct / 100
	case targetLand > ourLand*2:
		cost = cost * AnnihilatorSurchargeBigPct / 100
	case targetLand > ourLand:
		cost = cost * AnnihilatorSurchargeAheadPct / 100
	}
	return cost
}

// planetLand totals every living realm's land on this board.
func (w *World) planetLand() int {
	total := 0
	for _, e := range w.Empires {
		if e.Alive {
			total += e.Land
		}
	}
	return total
}

// remoteLand totals what this board knows of another planet's land, from the
// scores it has imported. Zero when the planet is unknown, which prices the
// weapon off the floor rather than refusing to build it.
func (w *World) remoteLand(board string) int {
	total := 0
	for _, b := range w.RemoteBoards {
		if b.BoardID != board {
			continue
		}
		for _, sc := range b.Scores {
			total += sc.Land
		}
	}
	return total
}

// AnnihilatorQuote is what a Gooie Kablooie aimed at board would cost this planet,
// in millions of gold. Shown before anyone commits to starting one.
func (w *World) AnnihilatorQuote(board string) int {
	return annihilatorCost(w.remoteLand(board), w.planetLand())
}

// StartAnnihilator begins construction of the planet's one Gooie Kablooie, aimed at
// board. The Queen Royale puts in her share from the refund pool on the spot
// (AnnihilatorQueenCostDivisor), so a new weapon's PaidMillion is hers; the
// barons fund the rest afterward.
func (w *World) StartAnnihilator(e *Empire, board string) error {
	if !w.Config.GooieKablooie {
		return ErrAnnihilatorDisabled
	}
	if w.Annihilator != nil {
		return ErrAnnihilatorExists
	}
	if board == "" {
		return ErrNoTarget
	}
	w.Annihilator = &Annihilator{
		TargetBoard: board,
		Creator:     e.Owner,
		Realm:       e.RealmID,
		CostMillion: w.AnnihilatorQuote(board),
		StartedDay:  w.GameDay,
		Intact:      100,
	}
	d := w.Annihilator
	queen := min(int64(d.CostMillion/AnnihilatorQueenCostDivisor), w.RefundPool/AnnihilatorQueenPoolPerMil)
	if queen > 0 {
		d.PaidMillion = int(queen)
		w.RefundPool -= queen * AnnihilatorMillion
	}
	w.postNews(fmt.Sprintf("Construction of a Gooie Kablooie aimed at %s has begun.", board))
	w.reportAnnihilator(board, w.Annihilator)
	return nil
}

// FundAnnihilator puts millions of the baron's gold into the weapon, up to whatever
// it still needs, and reports how much was actually taken. Funding it fully
// completes construction; from then on it waits to be launched.
func (w *World) FundAnnihilator(e *Empire, millions int) (int, error) {
	if w.Annihilator == nil {
		return 0, ErrNoAnnihilator
	}
	d := w.Annihilator
	if d.Funded {
		return 0, ErrAnnihilatorFunded
	}
	if millions < 1 {
		return 0, nil
	}
	if left := d.CostMillion - d.PaidMillion; millions > left {
		millions = left
	}
	gold := goldCost(millions, AnnihilatorMillion)
	if e.Gold < gold {
		return 0, ErrCantAfford
	}
	e.Gold -= gold
	d.PaidMillion += millions
	if d.PaidMillion >= d.CostMillion {
		d.Funded = true
		d.FundedDay = w.GameDay
		d.LaunchDay = w.GameDay + AnnihilatorBuildDays
		d.LaunchAt = timeNow().Add(AnnihilatorBuildDays * 24 * time.Hour)
		w.postNews(fmt.Sprintf("The Gooie Kablooie is complete. It launches at %s in %d hours.",
			d.TargetBoard, AnnihilatorBuildDays*24))
		w.reportAnnihilator(d.TargetBoard, d)
	}
	return millions, nil
}

// LaunchDueAnnihilator sends the finished weapon on its way by itself, once
// construction has run its AnnihilatorBuildDays. No baron decides this: the
// original has no launch prompt anywhere, and funding reaching its target is the
// whole trigger (#114). Run once a day from maintenance.
func (w *World) LaunchDueAnnihilator() { w.LaunchDueAnnihilatorAt(timeNow()) }

// LaunchDueAnnihilatorAt is LaunchDueAnnihilator against a given instant, for
// tests and for a caller with a clock of its own.
func (w *World) LaunchDueAnnihilatorAt(now time.Time) {
	d := w.Annihilator
	if d == nil || !d.Funded || d.Launched || !d.LaunchDue(now, w.GameDay) {
		return
	}
	d.Launched = true
	d.LaunchedDay = w.GameDay
	d.ArrivesDay = w.GameDay + AnnihilatorFlightDays
	// The instant as well as the day: the day number is this board's own count
	// and means nothing on the target's, which is what the status packet carries.
	d.ArrivesAt = now.Add(AnnihilatorFlightDays * 24 * time.Hour)
	w.postNews(fmt.Sprintf("The Gooie Kablooie has launched at %s.", d.TargetBoard))
	w.reportAnnihilator(d.TargetBoard, d)
}

// DismantleAnnihilatorByCoordinator stands the weapon down on the elected BBS
// Coordinator's order instead of its builder's. In BRE this is Dismantle Gooie,
// the first item of the Coordinator Ops menu, and it is a diplomatic lever
// rather than a change of mind: a planet that has just made peace calls off the
// weapon still aimed at its new ally, so the office holds the switch (#45).
func (w *World) DismantleAnnihilatorByCoordinator(e *Empire) error {
	if w.BBSCoordinator() != e {
		return ErrNotPlanetCO
	}
	return w.scrapAnnihilator(e)
}

// scrapAnnihilator is the dismantling itself. orderedBy is the baron who called
// it, named in the notice; the office is the only way to order one, so it is
// never nil.
func (w *World) scrapAnnihilator(orderedBy *Empire) error {
	if w.Annihilator == nil {
		return ErrNoAnnihilator
	}
	if w.Annihilator.Launched {
		return ErrAnnihilatorFlying
	}
	board := w.withdrawAnnihilator("The Gooie Kablooie has been dismantled.", "dismantled")
	// Every baron on the planet is told directly, not just in the news. The
	// weapon is funded out of the planet's own pockets and one office holder can
	// scrap it, so the people who paid for it must not have to notice a news
	// line to find out — and a weapon that simply stops being mentioned reads
	// exactly like one that went missing in transit.
	for _, e := range w.Empires {
		if !e.Alive {
			continue
		}
		e.addEvent(say("{who}, the BBS Coordinator, dismantled the Gooie Kablooie aimed at {board}. Nothing was refunded.",
			"who", orderedBy.Name, "board", board))
	}
	return nil
}

// withdrawAnnihilator takes the unlaunched weapon down and tells its target:
// the status packet that stops the target watching for it (#63), and, to a
// SpyGuy posted here, a news line and the Incoming record's removal. how is the
// word that line uses. Returns the planet it was aimed at.
func (w *World) withdrawAnnihilator(news, how string) string {
	board := w.Annihilator.TargetBoard
	w.Annihilator = nil
	w.ExportAnnihilatorGone(board)
	w.postNews(news)
	w.reportToSpy(board, fmt.Sprintf("Our agent on %s reports their Gooie Kablooie has been %s.", w.Config.BoardID, how))
	w.reportThreatGone(board, ThreatGooie, 0)
	return board
}

// abandonOrphanAnnihilator scraps a weapon that has not launched once the
// planet holds no realm at all. Without this a builder purged for inactivity
// left it standing until the next reset: unfunded, with no Coordinator to
// dismantle it, and listed on its target's Incoming view all the while. A paid
// weapon goes too, since no op leaves a planet with no realm on it. A realm
// killed today is still a husk here until the next day's sweep, so a planet
// wiped out in battle keeps its weapon long enough for an owner to rebuild.
func (w *World) abandonOrphanAnnihilator() {
	if d := w.Annihilator; d == nil || d.Launched || len(w.Empires) > 0 {
		return
	}
	w.withdrawAnnihilator("With nobody left on the planet, the Gooie Kablooie has been abandoned.", "abandoned")
}

// AnnihilatorJetsNeeded is how many jets it takes to destroy an arrived weapon
// outright. It scales with the whole planet's land, which is what makes killing
// one need the cooperation the original's instructions describe: one baron's air
// force is never enough on a developed planet.
func (w *World) AnnihilatorJetsNeeded() int64 {
	land := int64(w.planetLand())
	need := land * (land/AnnihilatorJetsLandDivisor + AnnihilatorJetsLandBase)
	if need > AnnihilatorJetsRequiredCap {
		need = AnnihilatorJetsRequiredCap
	}
	if need < 1 {
		need = 1
	}
	return need
}

// EnsureIncoming migrates a save written while this planet tracked a single
// incoming weapon into the list that replaced it.
func (w *World) EnsureIncoming() {
	if w.IncomingOne == nil {
		return
	}
	if w.IncomingFrom(w.IncomingOne.Creator) == nil {
		w.Incoming = append(w.Incoming, w.IncomingOne)
	}
	w.IncomingOne = nil
}

// IncomingFrom is the weapon this planet is tracking from a given board, or nil.
func (w *World) IncomingFrom(board string) *Annihilator {
	for _, d := range w.Incoming {
		if d.Creator == board {
			return d
		}
	}
	return nil
}

// Landed is every weapon that has arrived and is besieging the planet — the set
// the jets can reach. The original's numbered picker lists exactly these.
func (w *World) Landed() []*Annihilator {
	var out []*Annihilator
	for _, d := range w.Incoming {
		if d.DaysLeft > 0 {
			out = append(out, d)
		}
	}
	return out
}

// forgetIncoming removes a weapon this planet has finished with, recording it so
// a late copy of its status cannot raise it again.
func (w *World) forgetIncoming(d *Annihilator) {
	w.markAnnihilatorDone(d)
	w.dropSpentGooieThreats(d)
	for i, x := range w.Incoming {
		if x == d {
			w.Incoming = append(w.Incoming[:i], w.Incoming[i+1:]...)
			return
		}
	}
}

// InterceptAnnihilator sends jets at the weapon from board squatting on this
// planet. Nothing but jets can reach it, and they are spent whether or not they
// knock anything off. Returns the percentage destroyed by this sortie and the
// jets lost doing it.
func (w *World) InterceptAnnihilator(e *Empire, board string, jets int) (int, int, error) {
	d := w.IncomingFrom(board)
	if d == nil {
		return 0, 0, ErrNoAnnihilator
	}
	if d.DaysLeft <= 0 {
		return 0, 0, ErrAnnihilatorAloft
	}
	if e.Jets < 1 {
		return 0, 0, ErrNoJets
	}
	if jets < 1 {
		return 0, 0, nil
	}
	if jets > e.Jets {
		jets = e.Jets
	}
	knocked := int(int64(jets) * 100 / w.AnnihilatorJetsNeeded())
	if knocked > AnnihilatorMaxSortiePct {
		knocked = AnnihilatorMaxSortiePct
	}
	if knocked > d.Intact {
		knocked = d.Intact
	}
	// 33% of the wing does not come home, give or take five points either way.
	lossPct := AnnihilatorJetLossPct + w.rng.Intn(AnnihilatorJetLossSpread) - w.rng.Intn(AnnihilatorJetLossSpread)
	lost := pctOf(jets, lossPct)
	if lost > e.Jets {
		lost = e.Jets
	}
	e.Jets -= lost

	d.Intact -= knocked
	if d.Intact <= 0 {
		w.forgetIncoming(d)
		w.postNews(fmt.Sprintf("%s destroyed the Gooie Kablooie from %s!", e.Name, d.Creator))
		return knocked, lost, nil
	}
	w.postNews(fmt.Sprintf("%s knocked %d%% off the Gooie Kablooie from %s; it is still at %d%% strength.",
		e.Name, knocked, d.Creator, d.Intact))
	return knocked, lost, nil
}

// RetireSpentAnnihilator frees the builder's planet to start another once its
// weapon has reached its target. Without this the planet keeps announcing a
// weapon that has already landed, and the target would keep landing it again.
func (w *World) RetireSpentAnnihilator() {
	d := w.Annihilator
	if d == nil || !d.Launched || w.GameDay <= d.ArrivesDay {
		return
	}
	w.Annihilator = nil
}

// TickAnnihilator is one day of the siege: the weapon takes its share of every
// living realm's regions, its countdown drops by a day, and at zero it
// self-destructs. AnnihilatorFirstDayPct goes the day it lands and
// AnnihilatorLaterDayPct on each of the days after — a fixed share of what the
// realm still holds, so the bite shrinks as the planet does. Neither the SDI nor
// the weapon's own battered strength changes the figure (#111); a realm under
// new-realm protection is passed over.
func (w *World) TickAnnihilator() {
	for _, d := range append([]*Annihilator(nil), w.Incoming...) {
		w.tickOneAnnihilator(d)
	}
}

func (w *World) tickOneAnnihilator(d *Annihilator) {
	if d.DaysLeft <= 0 {
		return
	}
	pct := AnnihilatorLaterDayPct
	first := d.DaysLeft == AnnihilatorSiegeDays
	if first {
		pct = AnnihilatorFirstDayPct
		w.postNews(fmt.Sprintf("A Gooie Kablooie from %s has landed on our planet!", d.Creator))
	}
	total := 0
	for _, e := range w.Empires {
		if !e.Alive || e.Protection > 0 {
			continue
		}
		lost := pctOf(e.Land, pct)
		if lost < 1 {
			continue
		}
		if lost > e.Land {
			lost = e.Land
		}
		e.Regions.remove(lost)
		e.syncLand()
		if e.landless() || e.People <= 0 {
			w.Kill(e)
		}
		total += lost
		if first {
			e.addEvent(say("A Gooie Kablooie landed on the planet — you lost {n} regions.", "n", lost))
		} else {
			e.addEvent(say("The Gooie Kablooie destroyed {n} more regions.", "n", lost))
		}
	}
	if first {
		w.postNews(fmt.Sprintf("The Gooie Kablooie destroyed %d regions!", total))
	} else {
		w.postNews(fmt.Sprintf("The Gooie Kablooie continues its attack and destroyed %d more regions!", total))
	}
	d.DaysLeft--
	if d.DaysLeft <= 0 {
		w.forgetIncoming(d)
		w.postNews(fmt.Sprintf("The Gooie Kablooie from %s has burned itself out.", d.Creator))
	}
}
