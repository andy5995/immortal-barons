package game

import "slices"

// ibbs_late.go — a result that arrives after the lost-forces timer gave its
// item up (#392). The target board has already acted on the strike, so the
// board it left keeps a record of each item given up, and a late result is
// applied from that record, once: the captured land, the report and whatever
// else an answer in time would have brought. The forces are home in full by
// then, so nothing is credited to them a second time and nothing is taken back
// for the units that died. IB's own choice; the original deletes a late return
// (docs/mechanics-reference.md).

// late reports whether f's result, if it is being applied now, comes after the
// lost-forces timer gave f up.
func (f InFlightStrike) late() bool { return f.GivenUpDay > 0 }

// noteGivenUp keeps f, given up today, for a late result. A trade bid is not
// kept: its gold is back, and a late fill pays nothing.
func (w *World) noteGivenUp(f InFlightStrike) {
	if f.Kind == "trade" {
		return
	}
	f.GivenUpDay = w.GameDay
	w.GivenUp = append(w.GivenUp, f)
	if over := len(w.GivenUp) - MaxGivenUp; over > 0 {
		w.GivenUp = slices.Delete(w.GivenUp, 0, over)
	}
}

// expireGivenUp forgets the items given up more than LateResultDays ago.
func (w *World) expireGivenUp() {
	w.GivenUp = slices.DeleteFunc(w.GivenUp, func(f InFlightStrike) bool {
		return w.GameDay-f.GivenUpDay > LateResultDays
	})
}

// takeAnswered removes the item this answer is for and returns it: one still in
// flight, or one given up whose answer is late. ok is false for an answer that
// matches neither: a second copy, or one later than the record is kept.
func (w *World) takeAnswered(id int) (f InFlightStrike, ok bool) {
	if f, ok = w.takeInFlight(id); ok {
		return f, true
	}
	i := findStrike(w.GivenUp, id)
	if i < 0 {
		return InFlightStrike{}, false
	}
	f = w.GivenUp[i]
	w.GivenUp = slices.Delete(w.GivenUp, i, i+1)
	return f, true
}

// awaited is the item with this id that an answer would be applied to, without
// removing it.
func (w *World) awaited(id int) (InFlightStrike, bool) {
	for _, list := range [][]InFlightStrike{w.InFlight, w.GivenUp} {
		if i := findStrike(list, id); i >= 0 {
			return list[i], true
		}
	}
	return InFlightStrike{}, false
}

func findStrike(list []InFlightStrike, id int) int {
	return slices.IndexFunc(list, func(f InFlightStrike) bool { return f.ID == id })
}
