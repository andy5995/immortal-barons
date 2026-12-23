package game

import (
	"fmt"
)

// The canonical table of what a realm sends to another planet and waits on
// (#441), after the pattern of units.go. Everything in World.InFlight is one of
// these kinds, and what differs between them is in its row, so a new kind is a
// constant and a row rather than a branch in each place that handles one.

// SentKind says what an InFlightStrike is. The values are in save files, so they
// never change.
type SentKind string

const (
	SentAttack  SentKind = "attack"  // an individual or a group attack
	SentTerror  SentKind = "terror"  // a terrorist op
	SentSpecial SentKind = "special" // a Special Operation
	SentTrade   SentKind = "trade"   // a bid on another planet's market
	SentDeal    SentKind = "deal"    // a trade deal shipped to a realm
)

// sentRow is one kind's rules.
type sentRow struct {
	// giveUp brings home what the item committed when no answer came in time,
	// and tells whoever sent it.
	giveUp func(w *World, f InFlightStrike)
	// result applies the AttackResult that answers it. Nil for a kind answered
	// by something else: a bid by its IPTradeFill (applyTradeFill), a deal by its
	// IPTradeReceipt (applyTradeReceipt).
	//
	// A late answer counts for every kind, and each of these reads sent.late()
	// for what it leaves out, since giveUp has already run (ibbs_late.go).
	result func(w *World, sent InFlightStrike, res AttackResult, spy *SpyReport)
	// op names which operation it is, for a kind that has several. Nil otherwise.
	op func(f InFlightStrike) string
	// summary says what it is in English, for the sysop panel.
	summary func(f InFlightStrike) string
}

// sentKinds has a row for every SentKind. It is filled by init because the
// handlers it names send things themselves, which the compiler would otherwise
// refuse as an initialization cycle.
var sentKinds map[SentKind]*sentRow

func init() {
	sentKinds = map[SentKind]*sentRow{
		SentAttack: {
			giveUp: giveUpAttack,
			result: func(w *World, sent InFlightStrike, res AttackResult, _ *SpyReport) { w.applyStrikeResult(sent, res) },
			summary: func(f InFlightStrike) string {
				kind := "attack"
				if f.Group {
					kind = "group attack"
				}
				return kind + ": " + f.Committed().Summary()
			},
		},
		SentTerror: {
			giveUp: giveUpTerror,
			result: (*World).applyTerrorResult,
			op:     func(f InFlightStrike) string { return f.TerrorOp.String() },
			summary: func(f InFlightStrike) string {
				word := "agents"
				if f.Agents == 1 {
					word = "agent"
				}
				return fmt.Sprintf("%s (%d %s)", f.TerrorOp, f.Agents, word)
			},
		},
		SentSpecial: {
			giveUp:  giveUpSpecial,
			result:  func(w *World, sent InFlightStrike, res AttackResult, _ *SpyReport) { w.applySpecialOpResult(sent, res) },
			op:      func(f InFlightStrike) string { return SpecialOpLabel(f.Op) },
			summary: func(f InFlightStrike) string { return SpecialOpLabel(f.Op) },
		},
		SentTrade: {
			giveUp: giveUpTrade,
			summary: func(f InFlightStrike) string {
				return fmt.Sprintf("bid: %d %s at %d", f.Qty, f.Good, f.Price)
			},
		},
		SentDeal: {
			giveUp: giveUpDeal,
			summary: func(f InFlightStrike) string {
				if f.Goods != nil {
					return "trade deal: " + f.Goods.Summary()
				}
				return "trade deal"
			},
		},
	}
}

// row is k's row. A kind with none, which only a damaged save could hold, is
// handled as an attack.
func (k SentKind) row() *sentRow {
	if r := sentKinds[k]; r != nil {
		return r
	}
	return sentKinds[SentAttack]
}

// OpName names which operation f is, or "" for a kind that has only one.
func (f InFlightStrike) OpName() string {
	if op := f.Kind.row().op; op != nil {
		return op(f)
	}
	return ""
}

// Summary says what f is in English, for the sysop panel.
func (f InFlightStrike) Summary() string { return f.Kind.row().summary(f) }

// sendOff puts f in flight. A kind with no row is a mistake in the code that
// sent it, so a test stops there.
func (w *World) sendOff(f InFlightStrike) {
	if sentKinds[f.Kind] == nil && UnderTest() {
		panic(fmt.Sprintf("sendOff: no row in sentKinds for kind %q", f.Kind))
	}
	f.TargetNode = w.NodeNumber(f.TargetBoard)
	w.InFlight = append(w.InFlight, f)
}

func giveUpTrade(w *World, f InFlightStrike) {
	if e := w.homeFor(f.Owner, f.Realm); e != nil {
		w.creditGold(e, f.Gold, say("a bid that never came home"))
		e.addEvent(say("No word came back from {board}. Your bid for {goods} was abandoned and the gold returned.",
			"board", f.TargetBoard, "goods", CountedGood(f.Good, f.Qty)))
	}
}

func giveUpDeal(w *World, f InFlightStrike) {
	if e := w.homeFor(f.Owner, f.Realm); e != nil && f.Goods != nil {
		w.addBasket(e, *f.Goods)
		e.Carriers += f.Carriers
		e.addEvent(say("No word came back from {board}. Your trade deal to {who} has come home: {goods}.",
			"board", f.TargetBoard, "who", f.TargetEmpire, "goods", describeBasket(*f.Goods)))
	}
}

func giveUpTerror(w *World, f InFlightStrike) {
	if e := w.homeFor(f.Owner, f.Realm); e != nil {
		e.Agents += f.Agents
		e.addEvent(sayN("No word came back from {board}. Your {op} against {target} has come home: {n} agent.",
			"No word came back from {board}. Your {op} against {target} has come home: {n} agents.", "n",
			"board", f.TargetBoard, "op", say(f.TerrorOp.String()), "target", strikeAim(f), "n", f.Agents))
	}
}

// giveUpSpecial hands nothing back. A Special Operation commits no agents, and
// what it does spend — the gold and the 500 Bombers that carry the payload —
// went with the launch, as the original spends them. The baron is told the
// strike was never heard of again rather than left waiting on a report that is
// not coming.
func giveUpSpecial(w *World, f InFlightStrike) {
	if e := w.homeFor(f.Owner, f.Realm); e != nil {
		e.addEvent(say("No word came back from {board}. Your {op} against {target} is presumed lost.",
			"board", f.TargetBoard, "op", say(SpecialOpLabel(f.Op)), "target", strikeAim(f)))
	}
}

func giveUpAttack(w *World, f InFlightStrike) {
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
		return
	}
	w.postNews(lostForceNews(w, f))
}
