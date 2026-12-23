package game

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// A misfire tells both sides: the target's event and the report the firer gets
// home.
func TestMissileMisfireTellsBothSides(t *testing.T) {
	seen := false
	for seed := int64(1); seed <= 400; seed++ {
		w, d := specialNewsBoard(seed)
		d.SDIFunding, d.Turrets = 0, 0
		res := w.resolveRemoteSpecialOp(RemoteSpecialOp{
			ID: 1, FromBoard: "Home", FromEmpire: "Selby", TargetEmpire: "Victim", Op: OpNuclear,
		})
		if res.Outcome != OutcomeMisfire {
			continue
		}
		seen = true
		if want := fill(misfireYours, "missile", "nuclear missile", "target", "Victim", "board", "Far"); text(res.Report) != want {
			t.Errorf("seed %d: firer read %q, want %q", seed, text(res.Report), want)
		}
		if want := fill(misfireTheirs, "missile", "nuclear missile", "from", "Selby of Home"); d.Events[len(d.Events)-1].Text != want {
			t.Errorf("seed %d: target read %q, want %q", seed, d.Events[len(d.Events)-1].Text, want)
		}
	}
	if !seen {
		t.Fatal("no seed misfired; the test proves nothing")
	}
}

// A caught agent tells both sides, on both paths that catch one: an
// interplanetary Terrorist Ops send and a local covert op.
func TestAgentCaughtTellsBothSides(t *testing.T) {
	terror, local := false, false
	for seed := int64(1); seed <= 200; seed++ {
		w, d := specialNewsBoard(seed)
		d.Agents = 5_000
		res := w.resolveRemoteTerror(RemoteTerror{
			ID: 1, FromBoard: "Home", FromEmpire: "Selby", TargetEmpire: "Victim",
			Agents: 6, Op: TerrorOpBombAirBases, Strength: 3_000,
		})
		caught := 0
		for _, e := range d.Events {
			if !strings.Contains(e.Text, "sent by Selby of Home") {
				continue
			}
			caught++
			terror = true
			n := caughtInReport(text(res.Report), 6)
			if want := caughtEvent(n, "Selby of Home"); e.Text != want {
				t.Errorf("seed %d: target read %q, want %q (report %q)", seed, e.Text, want, text(res.Report))
			}
		}
		if caught > 1 {
			t.Errorf("seed %d: %d caught lines for one send", seed, caught)
		}
	}

	// Three agents against one realm come back as one report for the sender: a
	// line for the ones that got through and a line for the ones caught. The
	// target reads the caught line, which names the sender, apart from what got
	// through, which names nobody, so the one cannot attribute the other.
	for seed := int64(1); seed <= 200; seed++ {
		w := NewWorldSeed(DefaultConfig(), seed)
		a := w.AddHuman("a", "Attacker")
		d := w.AddHuman("d", "Defendia")
		a.Agents, d.Agents = 1, 1_000_000
		for range 3 {
			w.CovertQueue = append(w.CovertQueue, QueuedCovertOp{Attacker: a.Name, Target: d.Name, Op: OpStirRevolts})
		}
		w.resolveCovertQueue()
		landed := a.Agents - 1 // each agent that gets through comes home
		if landed != 1 && landed != 2 {
			continue
		}
		local = true
		yours := map[int]string{
			1: "Your agitators stirred revolts in Defendia 1 time.\nDefendia caught and publicly executed 2 of your agents.",
			2: "Your agitators stirred revolts in Defendia 2 times.\nDefendia caught and publicly executed 1 of your agents.",
		}[landed]
		theirs := []string{
			map[int]string{1: "Your security caught 2 agents in Attacker's pay.",
				2: "Your security caught 1 agent in Attacker's pay."}[landed],
			map[int]string{1: "Agitators stirred revolts in your realm 1 time.",
				2: "Agitators stirred revolts in your realm 2 times."}[landed],
		}
		if len(a.Events) != 1 || a.Events[0].Text != yours {
			t.Errorf("seed %d: attacker read %v, want %q", seed, a.Events, yours)
		}
		var got []string
		for _, e := range d.Events {
			got = append(got, e.Text)
		}
		if !slices.Equal(got, theirs) {
			t.Errorf("seed %d: target read %q, want %q", seed, got, theirs)
		}
	}

	// Two senders' successes against one target are one anonymous line.
	both := false
	for seed := int64(1); seed <= 200; seed++ {
		w := NewWorldSeed(DefaultConfig(), seed)
		a := w.AddHuman("a", "Attacker")
		b := w.AddHuman("b", "Brigand")
		d := w.AddHuman("d", "Defendia")
		a.Agents, b.Agents = 1, 1
		w.CovertQueue = []QueuedCovertOp{
			{Attacker: a.Name, Target: d.Name, Op: OpStirRevolts},
			{Attacker: b.Name, Target: d.Name, Op: OpStirRevolts},
		}
		w.resolveCovertQueue()
		if a.Agents != 2 || b.Agents != 2 {
			continue // not both got through
		}
		if len(d.Events) != 1 || d.Events[0].Text != "Agitators stirred revolts in your realm 2 times." {
			t.Errorf("seed %d: target read %v, want one line for both senders", seed, d.Events)
		}
		both = true
		break
	}
	if !both {
		t.Fatal("no seed got both senders' agents through")
	}
	if !terror || !local {
		t.Fatalf("caught an agent on Terrorist Ops %v, locally %v; want both", terror, local)
	}
}

// drivenOffNews reports whether news is the driven-off line for a run from from
// sent at object.
func drivenOffNews(news, from, object string) bool {
	return news == fill(bomberDrivenOff, "from", from, "target", object)
}

// caughtEvent is the target's line for n agents sent by from.
func caughtEvent(n int, from string) string {
	who := fmt.Sprintf("%d agents sent by %s", n, from)
	if n == 1 {
		who = "1 agent sent by " + from
	}
	return fill(agentCaughtTheirs, "who", who)
}

// caughtInReport is the number of agents a Terrorist Ops report says were
// caught, out of sent.
func caughtInReport(report string, sent int) int {
	if strings.Contains(report, "caught and publicly executed all ") {
		return sent
	}
	if strings.Contains(report, "caught and publicly executed your agent") ||
		strings.Contains(report, "caught and publicly executed one of your other agents") {
		return 1
	}
	if m := regexp.MustCompile(`publicly executed (\d+) of your `).FindStringSubmatch(report); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	return 0
}
