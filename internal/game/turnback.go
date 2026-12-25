package game

// turnback.go — what a realm sent coming back unused (#450): the target was
// under protection, no such realm was found, or the far board has the weapon
// switched off. Whatever the item was, its sender gets back everything it
// committed and the gold it cost. On the realm's own planet that covers a trade
// deal (returnPendingDeals) and a covert agent (covertTurnedBack).
//
// DELIBERATE DIVERGENCE: the original refunds none of these
// (docs/mechanics-reference.md, "Turned back"). An item with no answer at all is
// the lost-forces timer's (ibbs_sent.go), which refunds no gold, since the far
// board may have acted before its answer was lost.

// turnedBack reports whether o means the item did nothing where it landed.
func (o AttackOutcome) turnedBack() bool {
	switch o {
	case OutcomeNotFound, OutcomeProtected, OutcomeRefused:
		return true
	}
	return false
}

// goldPaid is what each realm paid to send an item, by Empire.RealmID: a group
// attack has several. It stays on this board and never goes in a packet.
type goldPaid map[int]int64

// add records n more gold paid by e and returns the record, which it makes if
// there is none yet.
func (p goldPaid) add(e *Empire, n int64) goldPaid {
	if n <= 0 {
		return p
	}
	if p == nil {
		p = goldPaid{}
	}
	p[e.RealmID] += n
	return p
}

// turnedBack gives e back what it committed to f and the gold it paid, and
// returns the lines saying so. An attack's force is returned by
// applyStrikeResult, contributor by contributor, so here it gets the gold alone.
// For a late answer the timer has brought the units home already.
func (w *World) turnedBack(e *Empire, f InFlightStrike) Msg {
	var units Msg
	if r := f.Kind.row(); r.home != nil && (!f.late() || r.unitsSpent) {
		if l := r.home(w, e, f); len(l) > 0 {
			units = say("{units} returned.", "units", l)
		}
	}
	return lines(units, w.refund(e, f.Paid[e.RealmID]))
}

// refund pays e back what sending something cost, and returns the line saying
// so: none for an item sent before its cost was recorded.
func (w *World) refund(e *Empire, paid int64) Msg {
	if paid <= 0 {
		return Msg{}
	}
	w.creditGold(e, paid, say("a refund"))
	return say("The {gold} gold it cost has been refunded.", "gold", comma(paid))
}

// covertTurnedBack brings a's agent and its fee home from an operation that
// never took place, and tells a why.
func (w *World) covertTurnedBack(a *Empire, rec QueuedCovertOp, why Msg) {
	covertReturned(a)
	a.addEvent(lines(why, say("Your agent has come home."), w.refund(a, rec.Paid)))
}
