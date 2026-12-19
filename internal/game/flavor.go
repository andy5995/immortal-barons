package game

import "strings"

// flavor.go — the failure lines: how a misfired missile, a driven-off bombing
// run and a caught agent are reported. The missile and agent lines come in
// halves, the target's and the firer's, both filled on the board where the
// strike lands. A bombing run files no firer event, so it has the target
// planet's line alone. The firer's own planet news is written from the returned
// outcome alone, with one plain line per outcome.
//
// The placeholders are named: {missile}, {target}, {board}, {from}, {who}. The
// lines a realm reads go through say, so they translate at display (#297); the
// bombing line is planet news and is still filled to English text by fill.

// An interplanetary missile failing on its own: the firer's report ({missile},
// {target}, {board}) and the target's event ({missile}, {from}).
var (
	misfireYours  = msgid("Your {missile} failed and never reached {target} of {board}.")
	misfireTheirs = msgid("A {missile} from {from} failed before it reached you.")
	// The firer's line for a missile fired on this planet, which has no board
	// to name. The target reads misfireTheirs.
	localMisfireYours = msgid("Your {missile} failed and never reached {target}.")
)

// bomberDrivenOff is the target planet's news line for a bombing run that never
// reached what it was sent at: {from}, {target}.
const bomberDrivenOff = "Bombers from {from} were driven off before they reached the planet's {target}."

// A caught agent, shared by interplanetary Terrorist Ops and the local covert
// ops. Every line is a whole sentence, so each translates on its own (#297).
var (
	// agentExecutedLone is the sender's line when the one agent sent was
	// caught. agentExecuted is any other count caught, {who} the realm that
	// caught them; agentExecutedAll is a Terrorist Ops batch caught to the last
	// agent, the only line its report then carries, so it names the board too;
	// agentExecutedOther follows a spy's report, whose batch stopped at the
	// first agent in. Each plural form carries {n}, since a language whose
	// singular also covers 21 or 31 needs the figure in it.
	agentExecutedLone    = msgid("{who} caught and publicly executed your agent.")
	agentExecutedLoneAll = msgid("{who} of {board} caught and publicly executed your agent.")
	agentExecuted        = msgidN("{who} caught and publicly executed {n} of your agents.",
		"{who} caught and publicly executed {n} of your agents.")
	agentExecutedAll = msgidN("{who} of {board} caught and publicly executed all {n} of your agents.",
		"{who} of {board} caught and publicly executed all {n} of your agents.")
	agentExecutedOther = msgidN("{who} caught and publicly executed {n} of your other agents.",
		"{who} caught and publicly executed {n} of your other agents.")
	// agentCaughtTheirs is the target's event. {who} is "3 agents sent by X of
	// B" for Terrorist Ops, "2 agents in X's pay" for the local covert ops.
	agentCaughtTheirs = msgid("Your security caught {who}.")
)

// fill replaces each {key} in tmpl with its value; kv alternates key, value.
func fill(tmpl string, kv ...string) string {
	pairs := make([]string, 0, len(kv))
	for i := 0; i+1 < len(kv); i += 2 {
		pairs = append(pairs, "{"+kv[i]+"}", kv[i+1])
	}
	return strings.NewReplacer(pairs...).Replace(tmpl)
}
