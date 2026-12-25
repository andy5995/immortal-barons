package game

import (
	"errors"
	"fmt"
	"strings"
)

// ibbs_protect.go — the League Coordinator placing one realm under protection
// for a number of game days, and taking it off again (#450).
//
// It is the protection a new realm has, both ways: the realm cannot be attacked
// and cannot attack, trade or run covert operations. What differs is how it
// ends. New Realm Protection counts the realm's own turns down and its player
// may waive it; this counts game days and only the Coordinator can end it early,
// so the two are kept apart (Empire.Protection, Empire.LeagueProtection) and
// asked about together (Empire.Protected).
//
// The order goes to one board in a packet of its own, signed like every
// Coordinator order. The board answers with what it did, since the Coordinator
// cannot see whether the realm was there or already protected.

// Protected reports whether e is under either protection.
func (e *Empire) Protected() bool { return e.Protection > 0 || e.LeagueProtection > 0 }

// ProtectOrder is the Coordinator's order for one realm on one board. Node is
// the board's roster number, so that a signed order cannot be passed off on
// another board. Its serial is the Seq of the packet that carries it.
type ProtectOrder struct {
	Node  int
	Realm string
	Days  int `json:",omitempty"` // 0 takes the protection off
}

// ProtectAnswer is the board's answer to a ProtectOrder.
type ProtectAnswer struct {
	Realm  string
	Days   int `json:",omitempty"`
	Result ProtectResult
}

// ProtectResult is what became of a ProtectOrder. The numbers are on the wire.
type ProtectResult int

const (
	ProtectDone       ProtectResult = iota + 1
	ProtectNewRealm                 // under New Realm Protection: nothing changed
	ProtectNone                     // nothing to take off
	ProtectNoRealm                  // no living realm of that name
	ProtectSuperseded               // a later order for the realm came first
)

// Summary tells the Coordinator what board did with the order.
func (a ProtectAnswer) Summary(board string) string {
	realm := fmt.Sprintf("%s of %s", a.Realm, board)
	switch a.Result {
	case ProtectDone:
		if a.Days == 0 {
			return realm + " is no longer under your protection."
		}
		return fmt.Sprintf("%s is under your protection for %s.", realm, gameDays(a.Days))
	case ProtectNewRealm:
		if a.Days == 0 {
			return realm + " is under New Realm Protection, which only its player can end early. Nothing was changed."
		}
		return realm + " is already under New Realm Protection. Nothing was changed."
	case ProtectNone:
		return realm + " is not under your protection. Nothing was changed."
	case ProtectNoRealm:
		return fmt.Sprintf("%s has no living realm called %s. Nothing was changed.", board, a.Realm)
	case ProtectSuperseded:
		return fmt.Sprintf("An order for %s arrived after a later one and was ignored.", realm)
	}
	return fmt.Sprintf("%s gave an answer this board cannot read to your order for %s.", board, a.Realm)
}

func gameDays(n int) string {
	if n == 1 {
		return "1 game day"
	}
	return fmt.Sprintf("%d game days", n)
}

var (
	ErrNoSuchBoard      = errors.New("no board with that number or name is on the league roster")
	ErrProtectDays      = fmt.Errorf("protection lasts from 1 to %d game days", MaxLeagueProtectionDays)
	ErrProtectNoRealm   = errors.New("the order must name a realm")
	ErrProtectWhenFroze = errors.New("the league is frozen, and nobody can play; thaw it first")
)

// DeclareProtection is the Coordinator placing a realm on the board with this
// roster number under protection for days game days, or taking protection off it
// with days 0. realm is a name or the realm's letter. It returns the outcome for
// a realm on the Coordinator's own board; for any other it returns nil, and the
// answer comes back in a packet (noteProtectAnswer).
func (w *World) DeclareProtection(node int, realm string, days int) (*ProtectAnswer, error) {
	switch {
	case !w.IsLeagueCoordinator():
		return nil, ErrNotCoordinator
	case len(w.CoordKey) == 0:
		return nil, ErrNoCoordKey
	case w.Frozen:
		return nil, ErrProtectWhenFroze
	case days < 0 || days > MaxLeagueProtectionDays:
		return nil, ErrProtectDays
	}
	board := w.NodeName(node)
	if board == "" {
		return nil, ErrNoSuchBoard
	}
	realm, err := w.realmByLetter(board, strings.TrimSpace(realm))
	if err != nil {
		return nil, err
	}
	o := ProtectOrder{Node: node, Realm: realm, Days: days}
	// Numbered and signed now, like the other orders, so it goes out ahead of
	// what the board's players queued earlier (StageInbound).
	p := Packet{FromBoard: w.Config.BoardID, ToBoard: board, Date: w.LastMaintDate,
		Seq: w.NextSeq(), Sent: Recorded(timeNow()), Game: w.LeagueGame, Protect: &o}
	if board == w.Config.BoardID {
		a := w.applyProtectOrder(p)
		return &a, nil
	}
	if err := w.SignAsCoordinator(&p); err != nil {
		return nil, err
	}
	w.Outbox = append(w.Outbox, p)
	return nil, nil
}

// realmByLetter is the name behind a realm's letter on board, from the last
// scores that board sent. A longer string is a name already, since a realm name
// has at least RealmNameMinChars characters; the far board matches it.
func (w *World) realmByLetter(board, realm string) (string, error) {
	if realm == "" {
		return "", ErrProtectNoRealm
	}
	if len(realm) > 1 {
		return realm, nil
	}
	if board == w.Config.BoardID {
		for _, e := range w.Empires {
			if e.Alive && strings.EqualFold(e.Letter(), realm) {
				return e.Name, nil
			}
		}
	}
	for _, b := range w.RemoteBoards {
		if b.BoardID != board {
			continue
		}
		for _, s := range b.LetteredScores() {
			if strings.EqualFold(s.Letter, realm) {
				return s.Empire, nil
			}
		}
	}
	return "", fmt.Errorf("no realm with the letter %s is known on %s", strings.ToUpper(realm), board)
}

// applyProtectOrder carries out the order in p on this board.
func (w *World) applyProtectOrder(p Packet) ProtectAnswer {
	o := *p.Protect
	o.Days = min(max(o.Days, 0), MaxLeagueProtectionDays)
	a := ProtectAnswer{Realm: o.Realm, Days: o.Days}
	e := w.protectTarget(o.Realm)
	if e == nil {
		a.Result = ProtectNoRealm
		return a
	}
	a.Realm = e.Name
	// Only against an order from the same board: packet numbers are each
	// board's own, and a new Coordinator's may be lower.
	if e.ProtectOrderFrom == p.FromBoard && p.Seq < e.ProtectOrderSeq {
		a.Result = ProtectSuperseded
		return a
	}
	e.ProtectOrderFrom, e.ProtectOrderSeq = p.FromBoard, p.Seq
	switch {
	case e.Protection > 0:
		a.Result = ProtectNewRealm
	case o.Days > 0:
		w.placeProtection(e, o.Days)
		a.Result = ProtectDone
	case e.LeagueProtection == 0:
		a.Result = ProtectNone
	default:
		w.endLeagueProtection(e)
		a.Result = ProtectDone
	}
	return a
}

// protectTarget is the living realm of this name, whatever its case: the
// Coordinator types it by hand.
func (w *World) protectTarget(name string) *Empire {
	if name == "" {
		return nil // remoteTarget reads no name as the strongest realm
	}
	if e := w.remoteTarget(name); e != nil {
		return e
	}
	for _, e := range w.Empires {
		if e.Alive && strings.EqualFold(e.Name, name) {
			return e
		}
	}
	return nil
}

// placeProtection puts e under the Coordinator's protection, replacing the days
// it had left, and sends home the trade offers waiting on it. Covert agents and
// whatever is on its way from another planet are turned back as they arrive.
func (w *World) placeProtection(e *Empire, days int) {
	e.LeagueProtection = days
	e.addEvent(sayN(
		"The League Coordinator has placed your realm under protection for {n} day. Until it ends, you cannot be attacked, and you cannot attack, trade or run covert operations.",
		"The League Coordinator has placed your realm under protection for {n} days. Until it ends, you cannot be attacked, and you cannot attack, trade or run covert operations.",
		"n", "n", days))
	w.postNews(fmt.Sprintf("The League Coordinator has placed %s under protection for %s.", e.Name, gameDays(days)))
	w.returnPendingDeals(e, msgid("{who} is now under the League Coordinator's protection. Your trade fleet has brought the goods home."))
}

// endLeagueProtection takes the Coordinator's protection off e.
func (w *World) endLeagueProtection(e *Empire) {
	e.LeagueProtection = 0
	e.addEvent(say("The League Coordinator's protection of your realm has ended."))
	w.postNews(fmt.Sprintf("%s is no longer under the League Coordinator's protection.", e.Name))
}

// countLeagueProtection takes a game day off every realm the Coordinator has
// protected. Daily maintenance calls it once the day's covert agents have
// arrived, so an agent sent on the last day is still turned back.
func (w *World) countLeagueProtection() {
	for _, e := range w.Empires {
		switch {
		case e.LeagueProtection > 1:
			e.LeagueProtection--
		case e.LeagueProtection == 1:
			w.endLeagueProtection(e)
		}
	}
}

// noteProtectAnswer tells the Coordinator's sysop what a board did with an
// order. It is a report and raises no alarm.
func (w *World) noteProtectAnswer(board string, a ProtectAnswer) {
	if w.IsLeagueCoordinator() {
		w.SysopReports = append(w.SysopReports, a.Summary(board))
	}
}
