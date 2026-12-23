package menu

import (
	"slices"

	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/session"
)

// attacksaway.go — the Attacks Away view: every attack this planet has sent
// that has not yet been answered (#379).
//
// IB's own screen. Join Group Attack lists a party only until it departs, and
// after that nothing showed it until the result came home, so a baron could not
// tell a strike still in flight from one that was lost. This lists them in the
// same table, group parties and individual strikes alike, for every baron on
// the planet, the way the Join table already shows every forming party.

// showAttacksAway draws the list.
func showAttacksAway(s session.Session, w *ctx) Result {
	rows := awayRows(s, w)
	if len(rows) == 0 {
		ok(s, "No attacks are away right now.")
		return Stay
	}
	printAttackTable(s, w.Term, rows, true)
	pause(s)
	return Stay
}

// awayRows gathers the strikes in flight under the lock, so every elapsed time
// on the screen is measured from one moment.
func awayRows(s session.Session, w *ctx) []gaRow {
	var rows []gaRow
	now := game.Now()
	w.Read(func() {
		for _, f := range awayStrikes(w) {
			r := forceRow(s, w, f.TargetBoard, f.TargetEmpire, f.Contributors)
			r.id, r.indiv = f.Slot, !f.Group
			r.left = -1
			if !f.Launched.IsZero() {
				r.left = max(now.Sub(f.Launched), 0)
			}
			rows = append(rows, r)
		}
	})
	return rows
}

// awayCount is the number the Attacks Away item carries. It runs under the
// menu's draw lock, so it reads the world directly.
func awayCount(w *ctx) int { return len(awayStrikes(w)) }

// awayStrikes is the military strikes in flight, oldest first: InFlight also
// holds terror ops, special ops and trade, which carry no army. InFlight's own
// order is not departure order -- a group party is stamped with its scheduled
// hour but appended only when the planetary run launches it -- so it is
// sorted, with a strike saved before departures were recorded last. Must run
// under the world lock.
func awayStrikes(w *ctx) []game.InFlightStrike {
	var out []game.InFlightStrike
	for _, f := range w.InFlight {
		if f.Kind == game.SentAttack {
			out = append(out, f)
		}
	}
	slices.SortStableFunc(out, func(a, b game.InFlightStrike) int {
		if az, bz := a.Launched.IsZero(), b.Launched.IsZero(); az || bz {
			switch {
			case az && !bz:
				return 1
			case bz && !az:
				return -1
			}
			return 0
		}
		return a.Launched.Compare(b.Launched)
	})
	return out
}
