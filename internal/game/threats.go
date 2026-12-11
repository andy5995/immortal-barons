package game

import (
	"fmt"
	"time"
)

// threats.go — what other planets have aimed at this one, kept as records
// rather than only as sentences (#268).
//
// A watcher's warning has always arrived as planet news, which is what the
// original's NEWS_DATA record makes it, and news is FROZEN: "leaves in 12 hours"
// means twelve hours from whenever that line was written, and says nothing an
// hour later. The line stays exactly as it is — a log entry that changed
// meaning as it was read would be a worse log entry — and a record rides beside
// it so the Incoming view can count the same threat down live.
//
// Nothing here is a new source of knowledge. A record is written only where a
// report was already being sent, so a planet with no watcher out still learns
// nothing, and the watched planet is still never told it is being watched.

// The kinds of threat a planet can be told about. Strings rather than an
// integer: they cross the wire, and a packet is read by hand often enough that
// "gooie" beats 2.
const (
	ThreatAttack = "attack" // a group attack assembling against us
	ThreatGooie  = "gooie"  // a Gooie Kablooie being built for us
)

// Threat is one thing another planet has aimed at this one.
type Threat struct {
	FromBoard string
	Kind      string
	// ID is the sending board's own id for the thing — a GroupAttack.ID, or 0
	// for the Gooie, of which a planet builds one at a time. It is what makes a
	// later report REPLACE an earlier one instead of listing the same strike
	// twice: a watcher who arrives after the party was formed is answered with
	// everything already standing, which is the same party again.
	ID int
	// Target names the baron aimed at, or is empty for the whole planet.
	Target string
	// At is when it leaves (a group attack) or launches (a Gooie): RFC 3339 in
	// UTC, a string for the reason TimeCheck.Sent is one — a time.Time on the
	// wire drags the runtime's own Location and zone structs into the frozen
	// packet shape, where a Go release could move them. Empty where the far
	// board could not say: a Gooie still being funded has no launch date yet.
	At string `json:",omitempty"`
	// Gone marks a threat called off: the weapon dismantled. It travels as a
	// record of its own so the reader's list can drop the row rather than
	// counting down to something that is not coming.
	Gone bool `json:",omitempty"`
}

// When is the instant At names, or the zero time when it names none.
func (t Threat) When() time.Time {
	if t.At == "" {
		return time.Time{}
	}
	at, err := time.Parse(time.RFC3339, t.At)
	if err != nil {
		return time.Time{}
	}
	return at
}

// ThreatAt renders an instant for the wire.
func ThreatAt(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return at.UTC().Format(time.RFC3339)
}

// Same reports whether two records are about the same thing.
func (t Threat) Same(o Threat) bool {
	return t.FromBoard == o.FromBoard && t.Kind == o.Kind && t.ID == o.ID
}

// noteThreat files a record arriving from another planet, replacing any earlier
// one about the same thing and dropping it when it is called off.
func (w *World) noteThreat(t Threat) {
	if t.FromBoard == "" || t.Kind == "" {
		return
	}
	defer w.noteHeard(t)
	for i, have := range w.Threats {
		if !have.Same(t) {
			continue
		}
		if t.Gone {
			w.Threats = append(w.Threats[:i], w.Threats[i+1:]...)
			return
		}
		w.Threats[i] = t
		return
	}
	if !t.Gone {
		w.Threats = append(w.Threats, t)
	}
}

// reportThreat sends a record to a planet watching this one, on the same terms
// reportToSpy sends the sentence: no watcher, no report.
func (w *World) reportThreat(board string, t Threat) {
	if !w.watching(board) {
		return
	}
	t.FromBoard = w.Config.BoardID
	p := w.outboxFor(board)
	p.Threats = append(p.Threats, t)
}

// ThreatMemoryHours is how long a threat stays on the list after its hour has
// come and gone. The force has left by then and its arrival is the planetary
// run's business, but a row that vanished the moment it departed would take the
// warning off the screen at the one moment it matters most.
const ThreatMemoryHours = 24

// expireThreats drops what is long past, and a report naming no hour that no
// SpyGuy of ours is left to correct (unwatchedTooLong). Run once a game day.
func (w *World) expireThreats() {
	cutoff := timeNow().Add(-ThreatMemoryHours * time.Hour)
	kept := w.Threats[:0]
	for _, t := range w.Threats {
		if at := t.When(); !at.IsZero() && at.Before(cutoff) && !w.gooieInFlight(t) {
			continue
		}
		if w.unwatchedTooLong(t) {
			continue
		}
		kept = append(kept, t)
	}
	w.Threats = kept
	live := make(map[string]bool, len(kept))
	for _, t := range kept {
		live[threatKey(t)] = true
	}
	for k := range w.ThreatHeard {
		if !live[k] {
			delete(w.ThreatHeard, k)
		}
	}
}

// unwatchedTooLong reports whether t names no hour, no SpyGuy of ours is left
// to correct it, and it was filed more than UnwatchedThreatMaxAgeDays ago (or
// before filing dates were kept).
func (w *World) unwatchedTooLong(t Threat) bool {
	if !t.When().IsZero() || w.WatchDays(t.FromBoard) > 0 {
		return false
	}
	heard := w.HeardAt(t)
	return heard.IsZero() || timeNow().Sub(heard) > UnwatchedThreatMaxAgeDays*24*time.Hour
}

// gooieInFlight reports whether t is about a Gooie that has launched and not
// yet landed. Such a record outlives the usual memory: a watcher who left before
// the launch report never moved it on from the launch hour, and dropping it a
// day after that would take the warning away a day before the weapon lands.
func (w *World) gooieInFlight(t Threat) bool {
	if t.Kind != ThreatGooie {
		return false
	}
	d := w.IncomingFrom(t.FromBoard)
	return d != nil && d.Launched && d.DaysLeft == 0
}

// IncomingThreats is everything aimed at this planet, soonest first, for the
// Incoming view. A threat whose hour has not been named sorts last: it is real,
// but nothing can be said about when.
func (w *World) IncomingThreats() []Threat {
	out := append([]Threat(nil), w.Threats...)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && threatSoonerThan(out[j], out[j-1]); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func threatSoonerThan(a, b Threat) bool {
	x, y := a.When(), b.When()
	switch {
	case x.IsZero():
		return false
	case y.IsZero():
		return true
	}
	return x.Before(y)
}

// WatchDays is how many more game days a SpyGuy of ours (SpyGuysSent, not the
// watchers posted here) stays on that board's planet, 0 when none does. It is
// what tells a reader whether an old report could still be corrected by a
// newer one.
func (w *World) WatchDays(board string) int { return w.SpyGuysSent[board].Days }

// dropSpentGooieThreats removes the standing reports about a weapon that has
// landed or ended: the target sees that happen itself, so unlike a dismantling
// on the builder's planet it needs no spy to learn of it. A report filed after
// the weapon's arrival is about the builder's NEXT weapon and stays.
func (w *World) dropSpentGooieThreats(d *Annihilator) {
	w.dropThreats(func(t Threat) bool {
		return t.Kind == ThreatGooie && t.FromBoard == d.Creator && w.threatAbout(t, d)
	})
}

// dropThreats removes every report for which gone is true, along with its
// received date: the one place Threats and ThreatHeard are kept in step.
func (w *World) dropThreats(gone func(Threat) bool) {
	kept := w.Threats[:0]
	for _, t := range w.Threats {
		if gone(t) {
			delete(w.ThreatHeard, threatKey(t))
			continue
		}
		kept = append(kept, t)
	}
	w.Threats = kept
}

// threatAbout reports whether the Gooie report t describes weapon d rather than
// a later one from the same board.
func (w *World) threatAbout(t Threat, d *Annihilator) bool {
	if at := t.When(); !at.IsZero() {
		return !at.After(d.ArrivesAt)
	}
	heard := w.HeardAt(t)
	return heard.IsZero() || heard.Before(d.ArrivesAt)
}

// threatKey names a report for the local record of when it was filed. That
// record is deliberately NOT a field of Threat: Threat crosses the wire inside
// a signed packet, and the age of a report is this planet's own knowledge.
func threatKey(t Threat) string {
	return fmt.Sprintf("%s|%s|%d", t.FromBoard, t.Kind, t.ID)
}

// noteHeard stamps the moment a report was filed, or forgets it when called off.
func (w *World) noteHeard(t Threat) {
	if t.Gone {
		delete(w.ThreatHeard, threatKey(t))
		return
	}
	if w.ThreatHeard == nil {
		w.ThreatHeard = map[string]string{}
	}
	w.ThreatHeard[threatKey(t)] = ThreatAt(timeNow())
}

// HeardAt is when this planet filed the report, or the zero time for one saved
// before it was recorded.
func (w *World) HeardAt(t Threat) time.Time {
	at, err := time.Parse(time.RFC3339, w.ThreatHeard[threatKey(t)])
	if err != nil {
		return time.Time{}
	}
	return at
}

// dropThreatsFrom forgets every report held from a board, ahead of a complete
// list from it replacing them.
func (w *World) dropThreatsFrom(board string) {
	w.dropThreats(func(t Threat) bool { return t.FromBoard == board })
}

// ExportThreatSnapshots sends every planet that has a watcher posted here the
// whole of what this planet has aimed at it, nothing included. A watcher's
// reports are otherwise events, so what happened while his stay lapsed (a
// weapon launched, landed or scrapped) never reached him and his planet's list
// kept a row for it; a snapshot corrects that on the next run, and its arrival
// is also what refreshes the date each row shows (#405). Called once a
// planetary run, after the day's events have been reported.
func (w *World) ExportThreatSnapshots() {
	for board, days := range w.SpyGuys {
		if days < 1 {
			continue
		}
		p := w.outboxFor(board)
		p.ThreatsFull = true
		// The list replaces the events filed earlier this run, but a called-off
		// record rides on with it: a reader with no SpyGuy of ours left (the two
		// planets count his stay a day apart) files the list as events, and
		// the weapon's absence from it would otherwise never reach him.
		var gone []Threat
		for _, e := range p.Threats {
			if e.Gone {
				gone = append(gone, e)
			}
		}
		p.Threats = append(w.standingThreats(board), gone...)
	}
}

// standingThreats is what this planet has aimed at board right now, as records.
func (w *World) standingThreats(board string) []Threat {
	var out []Threat
	for _, g := range w.GroupAttacks {
		if g.TargetBoard == board {
			t := groupAttackThreat(g)
			t.FromBoard = w.Config.BoardID
			out = append(out, t)
		}
	}
	// A party that has left is no longer in GroupAttacks, but its row stays on
	// the target's list for ThreatMemoryHours as "away"; a snapshot that left it
	// out would clear that row at the moment the warning matters most.
	cutoff := timeNow().Add(-ThreatMemoryHours * time.Hour)
	for _, s := range w.InFlight {
		if s.Group && s.Kind == "attack" && s.TargetBoard == board && s.Launched.After(cutoff) {
			out = append(out, Threat{FromBoard: w.Config.BoardID, Kind: ThreatAttack,
				ID: s.ID, Target: s.TargetEmpire, At: ThreatAt(s.Launched)})
		}
	}
	if d := w.gooieAimedAt(board); d != nil {
		t := annihilatorThreat(d)
		t.FromBoard = w.Config.BoardID
		out = append(out, t)
	}
	return out
}
