package game

import "slices"

// ibbs_late.go — a result that arrives after the lost-forces timer gave its
// item up (#392). The target board has already acted on the strike, so the
// board it left keeps a record of each item given up, and a late result is
// applied from that record, once: the captured land, the report and whatever
// else an answer in time would have brought. The forces are home in full by
// then, so nothing is credited to them a second time and nothing is taken back
// for the units that died. A trade bid's gold came home, so the
// buyer is asked to pay for a late fill (holdLateFill). IB's own choice; the
// original deletes a late return (docs/mechanics-reference.md).

// late reports whether f's result, if it is being applied now, comes after the
// lost-forces timer gave f up.
func (f InFlightStrike) late() bool { return f.GivenUpDay > 0 }

// noteGivenUp keeps f, given up today, for a late result.
func (w *World) noteGivenUp(f InFlightStrike) {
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

// answerer is the board an answer came from, as its packet names it.
type answerer struct {
	board string
	node  int
}

func (p Packet) answerer() answerer { return answerer{p.FromBoard, p.FromNode} }

// answers reports whether from is the board f was sent to. Only that board may
// answer for it: IDs are sequential, so any board could name one. The name is
// matched exactly, as everywhere in the league, and the roster number covers a
// board renamed while f was away. An item saved before TargetNode has its name
// looked up now.
func (w *World) answers(from answerer, f InFlightStrike) bool {
	if from.board == f.TargetBoard {
		return true
	}
	node := f.TargetNode
	if node == 0 {
		node = w.NodeNumber(f.TargetBoard)
	}
	return node != 0 && from.node == node
}

// answerKind is the kind of item a result answers.
func (r AttackResult) answerKind() SentKind {
	if r.Kind == string(SentTerror) {
		return SentTerror
	}
	switch SpecialOp(r.Kind) {
	case OpBombFood, OpBombMarket, OpBombRoutes, OpUndermine, OpNuclear, OpChemical, OpSabre:
		return SentSpecial
	}
	return SentAttack
}

// awaited is the item an answer of this kind from this board is for, without
// removing it: one still in flight, or one given up whose answer is late. ok is
// false for an answer that matches neither, which is a second copy or one later
// than the record is kept, and for one the item is not waiting on.
func (w *World) awaited(from answerer, id int, kind SentKind) (f InFlightStrike, ok bool) {
	i := findStrike(w.InFlight, id)
	if i >= 0 {
		f = w.InFlight[i]
	} else if i = findStrike(w.GivenUp, id); i >= 0 {
		f = w.GivenUp[i]
	} else {
		return InFlightStrike{}, false
	}
	return f, f.Kind == kind && w.answers(from, f)
}

// takeAnswered is awaited, and removes the item. A refused answer leaves the
// item in place for the real one, and the sysop is told.
func (w *World) takeAnswered(from answerer, id int, kind SentKind) (InFlightStrike, bool) {
	f, ok := w.awaited(from, id, kind)
	switch {
	case ok:
		if !f.late() {
			w.noteStrikeEnded(f, false)
		}
		gone := func(g InFlightStrike) bool { return g.ID == id }
		w.InFlight = slices.DeleteFunc(w.InFlight, gone)
		w.GivenUp = slices.DeleteFunc(w.GivenUp, gone)
	case f.ID == 0:
		w.noteSysop("An answer from %s matched nothing this board is still waiting for, and was ignored.", from.board)
	case !w.answers(from, f):
		w.noteSysop("An answer from %s was for something this board sent to %s, and was ignored.", from.board, f.TargetBoard)
	default:
		w.noteSysop("An answer from %s did not fit what this board sent there, and was ignored.", from.board)
	}
	return f, ok
}

func findStrike(list []InFlightStrike, id int) int {
	return slices.IndexFunc(list, func(f InFlightStrike) bool { return f.ID == id })
}
