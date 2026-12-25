package game

import (
	"fmt"
	"slices"
	"sort"
)

// ibbs_lost.go — a strike that no answer comes back for: the lost-forces timer,
// what pauses it, and the record of how each strike ended.

// StrikeEnd is how one strike, bid or deal that left this board ended: by its
// result coming home, or by the lost-forces timer when none did. Kept so a
// check of inter-BBS delivery (the integration rig, a sysop's question) reads
// a fact rather than the wording of the realm's event.
type StrikeEnd struct {
	ID          int
	Kind        SentKind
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
// Config.LostForcesDays, and reports how many items it recovered. This is what
// stops a lost packet — a board that stops running transfers, a sysop who drops
// out — from costing a player their army for good (#96).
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
		if w.LostForcesDaysLeft(f) > 0 || w.awaitingAnswer(f, timeNow()) {
			waiting = append(waiting, f)
			continue
		}
		recovered++
		w.noteStrikeEnded(f, true)
		w.noteGivenUp(f)
		f.Kind.row().giveUp(w, f)
	}
	w.InFlight = waiting
	return recovered
}

// LostForcesDaysLeft is how many more game days f waits for an answer before
// the planetary step gives it up and returns what it committed; 0 or less means
// the next run does. Every kind of item waits the same Config.LostForcesDays
// (#391). While f's board is held the countdown is the backstop alone, counted
// from launch, since the ordinary wait is paused.
//
// The launch day does not count: an item sent minutes before the day rolls over
// would otherwise have a wait of 1 spent before any answer could make the round
// trip, and come home while the far board still delivers it.
func (w *World) LostForcesDaysLeft(f InFlightStrike) int {
	days := w.Config.LostForcesDays
	age := w.GameDay - f.LaunchedDay - 1
	left := days*LostForcesHeldBackstop - age
	if !f.Held {
		left = min(left, days-(age-f.HeldDays))
	}
	return left
}

// LostForcesDaysInForce reads a LostForcesDays under the minimum as the default:
// a config or league ruleset from before the minimum could hold 0, for never,
// and the minimum itself would give a league that wanted the longest wait the
// shortest. Applied where the value enters a config, so every reader sees the
// figure in force.
func LostForcesDaysInForce(days int) int {
	if days < MinLostForcesDays {
		return DefaultLostForcesDays
	}
	return days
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
		if f.Held && !seen[f.TargetBoard] {
			seen[f.TargetBoard] = true
			boards = append(boards, f.TargetBoard)
		}
	}
	sort.Strings(boards)
	return boards
}
