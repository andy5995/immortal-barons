package game

import (
	"fmt"
	"io"
	"strings"
)

// ai_trace.go — a plain-text record of what each computer baron decided, for
// debugging a test run. A multi-day run that goes wrong otherwise leaves only
// the world it ended in, and working back from that to the turn a realm
// starved or stopped growing is guesswork.
//
// Off unless something sets AITrace; cmd/immortal-barons sets it from
// IB_AI_TRACE. English only and not for players: it is a developer's log, like
// the barons themselves.

// AITrace receives one line per AI decision when it is not nil.
var AITrace io.Writer

// aiLog writes one trace line for e: the game day, the realm, the turn it is
// playing, then the message.
func (w *World) aiLog(e *Empire, format string, a ...any) {
	w.aiLogTurn(e, e.TurnsPlayed+1, format, a...)
}

// aiLogTurn is aiLog with the turn given, for a line written after the turn
// has already been counted.
func (w *World) aiLogTurn(e *Empire, turn int, format string, a ...any) {
	if AITrace == nil {
		return
	}
	// The realm name is printed, not used as format: a name may hold a '%'.
	fmt.Fprintf(AITrace, "day %d  %s  turn %d: %s\n", w.GameDay, e.Name, turn, fmt.Sprintf(format, a...))
}

// aiTraced is one figure aiStep compares across a step.
type aiTraced struct {
	label string
	get   func(*Empire) int64
}

// aiTracedFigures is what aiStep watches: the treasury, food, people, the
// realm's mood, every unit and region type, and what it holds at the bank.
var aiTracedFigures = func() []aiTraced {
	f := []aiTraced{
		{"gold", func(e *Empire) int64 { return e.Gold }},
		{"food", func(e *Empire) int64 { return int64(e.Food) }},
		{"people", func(e *Empire) int64 { return int64(e.People) }},
		{"morale", func(e *Empire) int64 { return int64(e.Morale) }},
		{"support", func(e *Empire) int64 { return int64(e.Support) }},
		{"tax", func(e *Empire) int64 { return int64(e.Tax) }},
		{"bank", func(e *Empire) int64 { return e.Bank }},
		{"debt", func(e *Empire) int64 { return e.Debt }},
		{"invested", func(e *Empire) int64 {
			var n int64
			for _, i := range e.Investments {
				n += i.Amount
			}
			return n
		}},
		{"loans", func(e *Empire) int64 {
			var n int64
			for _, l := range e.Loans {
				n += l.Owed
			}
			return n
		}},
		{"agents", func(e *Empire) int64 { return int64(e.Agents) }},
		{"waste", func(e *Empire) int64 { return int64(e.Regions.Waste) }},
	}
	for _, g := range MilitaryGoods {
		f = append(f, aiTraced{g.Plural, func(e *Empire) int64 { return int64(*g.Count(e)) }})
	}
	for _, r := range BuyableRegions {
		f = append(f, aiTraced{r.Name, func(e *Empire) int64 { return int64(*r.Count(&e.Regions)) }})
	}
	return f
}()

// aiStep runs one step of an AI turn and, when tracing, logs every figure the
// step changed. Watching the realm rather than logging inside each step means a
// new step is traced as soon as it is wrapped, and nothing it does can be left
// out of the log by a missed line.
func (w *World) aiStep(e *Empire, name string, step func()) {
	if AITrace == nil {
		step()
		return
	}
	turn := e.TurnsPlayed + 1
	before := make([]int64, len(aiTracedFigures))
	for i, f := range aiTracedFigures {
		before[i] = f.get(e)
	}
	step()
	var changes []string
	for i, f := range aiTracedFigures {
		if d := f.get(e) - before[i]; d != 0 {
			changes = append(changes, fmt.Sprintf("%s %+d", f.label, d))
		}
	}
	if len(changes) > 0 {
		w.aiLogTurn(e, turn, "%s: %s", name, strings.Join(changes, ", "))
	}
}

// aiCovert logs a covert operation's outcome: what was run against whom, and
// the result line or the refusal. It returns a function so it can take the
// operation's two results directly.
func (w *World) aiCovert(e *Empire, op string, target *Empire) func(Msg, error) {
	return func(m Msg, err error) {
		if err != nil {
			w.aiLog(e, "%s against %s refused: %v", op, target.Name, err)
			return
		}
		w.aiLog(e, "%s against %s: %s", op, target.Name, m.English())
	}
}
