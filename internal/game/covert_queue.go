package game

// QueuedCovertOp is one covert agent in the field: an operation the menu has
// accepted and paid for, waiting on the next daily maintenance to resolve.
//
// BINARY-VERIFIED. BRE's local Covert Operations menu does not resolve an effect
// operation at all. `commit_agent` (BRE.OVR 0x01793C) sets the once-per-turn
// byte, decrements the attacker's agents, fills a 19-byte record and hands it to
// the queue writer at `BRE.OVR 0x04CA06`, which copies 0x13 bytes and appends it
// to the game's typed record list as type 7. `run_daily_maintenance` then calls
// `run_ai_covert_operations` (BRE.OVR 0x04BE9F) — a misnomer: it walks that list,
// takes every type-7 record and is the only resolver the local menu reaches. The
// list lives in the game data file (its helpers share a unit with
// `open_and_validate_game_data`), which it must: BRE's maintenance is a separate
// program run, so the record has to survive the door session that made it.
//
// BRE's own manual says as much from the other side — it singles Send Spy out
// with "This operation takes place immediately", which the five other effect
// operations are not told.
//
// The fields mirror the 19 bytes the original writes: Attacker and Target are
// record +0x0C and +0x0D (the realm letters), Partner is the second court Set Up
// needs, and Op is the menu digit at +0x0F. The realm IDs stand for the two
// 32-bit player IDs it uses to re-identify realms across a slot being reused:
// here a name can be taken by a new realm before the agent arrives.
type QueuedCovertOp struct {
	Attacker string
	Target   string
	// Partner is Set Up's second court, chosen when the operation is queued.
	// Empty for every other operation.
	Partner string `json:",omitempty"`
	// The RealmID behind each name, 0 in a record saved before they were kept.
	AttackerRealm int `json:",omitempty"`
	TargetRealm   int `json:",omitempty"`
	PartnerRealm  int `json:",omitempty"`
	Op            CovertOp
	// Day is the game day the agent set out, kept for the recap line.
	Day int
	// Paid is the fee, refunded if the operation never takes place.
	Paid int64 `json:",omitempty"`
}

// queueCovertOp puts an agent in the field. The fee, the agent and the
// once-per-turn slot have already been taken by covertCost; nothing else happens
// until resolveCovertQueue runs.
func (w *World) queueCovertOp(a, d *Empire, op CovertOp, partner string, paid int64) {
	rec := QueuedCovertOp{
		Attacker: a.Name, Target: d.Name, Partner: partner, Op: op, Day: w.GameDay, Paid: paid,
		AttackerRealm: a.RealmID, TargetRealm: d.RealmID,
	}
	if p := w.FindByName(partner); p != nil {
		rec.PartnerRealm = p.RealmID
	}
	w.CovertQueue = append(w.CovertQueue, rec)
}

// covertSent is what the attacker is told at the menu, in place of a result: the
// agent has gone, and the outcome arrives on the recap after maintenance. The
// original's own wording, which names no target — the agent leaving is the whole
// of what it reports.
func covertSent(d *Empire) Msg {
	return say("Covert Agent Sent out")
}

// resolveCovertQueue drains every agent in the field, as BRE's daily maintenance
// does. The queue is taken whole and emptied first, so an operation that files
// events cannot re-enter the list it is being read from.
//
// Results are reported together rather than a line per agent: the sender reads
// one report per target, a counted line per kind of result ("3 times") and one
// for the agents caught. The target reads what got through added up across
// every sender, and each sender's caught agents as a separate event. IB's own;
// the original files a line per record.
//
// A record whose attacker is gone is discarded silently — there is nobody left
// to report to. A record whose TARGET is gone is turned back, with its agent and
// fee (covertTurnedBack). That is IB's own: BRE re-checks the target's stored
// player ID against the realm sitting in that slot and abandons the operation when they differ (BRE.OVR
// 0x04BF3D-0x04BF6A, which jumps clear of the whole resolution), and it refunds
// nothing. IB checks the RealmID the same way, and that the realm is still
// alive. An agent whose target the Coordinator has protected since is turned
// back too.
func (w *World) resolveCovertQueue() {
	queue := w.CovertQueue
	w.CovertQueue = nil
	var tallies []*covertTally
	tallyFor := func(a, d *Empire) *covertTally {
		for _, t := range tallies {
			if t.a == a && t.d == d {
				return t
			}
		}
		t := &covertTally{a: a, d: d}
		tallies = append(tallies, t)
		return t
	}
	for _, rec := range queue {
		a := w.realmNamed(rec.Attacker, rec.AttackerRealm)
		if a == nil || !a.Alive {
			continue
		}
		d := w.realmNamed(rec.Target, rec.TargetRealm)
		if d == nil || !d.Alive {
			w.covertTurnedBack(a, rec, say("Your agent reached {who} to find the realm gone; the {op} was abandoned.",
				"who", rec.Target, "op", say(string(rec.Op))))
			continue
		}
		if d.LeagueProtection > 0 {
			w.covertTurnedBack(a, rec, say("Your agent found {who} under the League Coordinator's protection; the {op} was abandoned.",
				"who", d.Name, "op", say(string(rec.Op))))
			continue
		}
		e := w.resolveCovertOp(a, d, rec)
		tallyFor(a, d).add(rec.Op, e)
		if !e.caught {
			tallyFor(nil, d).add(rec.Op, e)
		}
	}
	for _, t := range tallies {
		if t.a == nil {
			w.reportCovertHits(t)
		} else {
			w.reportCovertSender(t)
		}
	}
}

// covertEffect is what one queued agent did. yours and theirs are the two
// sides' lines, {who} the target, {n} the amount and {times} the agents that
// did it; theirs is empty when the target is told nothing, and its {who} is
// the Set Up partner, the one realm it names. key tells apart the
// results of one operation that are reported separately (the holding a bombing
// hit, the court a Set Up turned).
type covertEffect struct {
	caught        bool
	key           string
	n             int
	yours, theirs forms
	// partner is the second court a Set Up fooled, which reads partnerReads
	// with {who} the target.
	partner      string
	partnerReads string
}

// covertCaught is an agent the target's security caught. The Expose Enemy Ops
// guard in covertRoll routes here too, so a realm you have exposed hands you the
// attacker's name nine times in ten — which is most of what the shield buys.
var covertCaught = covertEffect{caught: true}

// same is a line that reads alike however many agents it counts.
func same(t string) forms { return forms{one: t} }

// covertTally adds up the agents one realm sent against another, or with a nil
// sender, everything that got through against one target.
type covertTally struct {
	a, d    *Empire
	caught  int
	results []*covertResult
}

type covertResult struct {
	op    CovertOp
	eff   covertEffect
	times int
	n     int
}

func (t *covertTally) add(op CovertOp, e covertEffect) {
	if e.caught {
		t.caught++
		return
	}
	for _, r := range t.results {
		if r.op == op && r.eff.key == e.key {
			r.times++
			r.n += e.n
			return
		}
	}
	t.results = append(t.results, &covertResult{op: op, eff: e, times: 1, n: e.n})
}

// reportCovertSender files the sender's report for one tally: what got through
// and the agents caught. Caught agents also give the sender away to the target,
// in an event of its own; unlike covertFoiled's, it names no operation, since
// one event covers every agent caught.
func (w *World) reportCovertSender(t *covertTally) {
	var yours []Msg
	for _, r := range t.results {
		yours = append(yours, sayIn(r.eff.yours, "times",
			"who", t.d.Name, "n", r.n, "times", r.times, "partner", r.eff.partner))
	}
	if t.caught > 0 {
		if t.caught == 1 && len(t.results) == 0 {
			yours = append(yours, say(agentExecutedLone, "who", t.d.Name))
		} else {
			yours = append(yours, sayIn(agentExecuted, "n", "who", t.d.Name, "n", t.caught))
		}
		t.d.addEvent(say(agentCaughtTheirs, "who",
			sayN("{n} agent in {who}'s pay", "{n} agents in {who}'s pay", "n", "n", t.caught, "who", t.a.Name)))
	}
	if m := lines(yours...); !m.IsZero() {
		t.a.addEvent(m)
	}
}

// reportCovertHits files what got through against one target, added up across
// every sender. A success names nobody, so it is never filed beside a line that
// does: grouped per sender, the caught line would tell the target who carried
// out the rest.
func (w *World) reportCovertHits(t *covertTally) {
	var theirs []Msg
	for _, r := range t.results {
		if r.eff.theirs.one != "" {
			theirs = append(theirs, sayIn(r.eff.theirs, "times", "who", r.eff.partner, "n", r.n, "times", r.times))
		}
		if r.eff.partnerReads != "" {
			if p := w.FindByName(r.eff.partner); p != nil {
				p.addEvent(say(r.eff.partnerReads, "who", t.d.Name))
			}
		}
	}
	if m := lines(theirs...); !m.IsZero() {
		t.d.addEvent(m)
	}
}

// resolveCovertOp runs one queued operation and returns what it did.
// The dispatch is on the operation, as BRE's resolver dispatches on the menu
// digit it stored (BRE.OVR 0x04BFD4 onward).
func (w *World) resolveCovertOp(a, d *Empire, rec QueuedCovertOp) covertEffect {
	switch rec.Op {
	case OpStirRevolts:
		return w.resolveStirRevolts(a, d)
	case OpSetUp:
		return w.resolveSetUp(a, d, w.realmNamed(rec.Partner, rec.PartnerRealm))
	case OpSupportDissensions:
		return w.resolveSupportDissensions(a, d)
	case OpDemoralizeForces:
		return w.resolveDemoralizeForces(a, d)
	case OpBombEnemyTargets:
		return w.resolveBombEnemyTargets(a, d)
	case OpBribery:
		return w.resolveBribery(a, d)
	}
	// An op this build does not know — a queue record written by a version that
	// spelled it differently. The agent is still gone, so the fee is still spent,
	// and a blank line on the recap would leave that unexplained.
	return covertEffect{key: "unknown", yours: same(msgid("Your agent's orders against {who} could not be carried out."))}
}

// covertReturned hands the attacker its agent back, which is what every
// successful branch of BRE's resolver does (`agents += 1` at BRE.OVR 0x04C69D
// and its five siblings). The agent was spent when the operation was queued, so
// over the pair the attacker loses one only when the operation fails.
func covertReturned(a *Empire) {
	a.Agents++
}
