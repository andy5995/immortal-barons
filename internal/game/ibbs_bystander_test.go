package game

import (
	"fmt"
	"strings"
	"testing"
)

func eventText(e *Empire) string {
	var b strings.Builder
	for _, ev := range e.Events {
		b.WriteString(ev.Text + "\n")
	}
	return b.String()
}

// Every realm on a board learns how an individual interplanetary strike went,
// whichever side of it the board was on: the target's planet when it lands, the
// sender's when it comes home. A realm in the battle reads its own report and
// not this one (#384).
func TestBystandersReadAnIndividualStrikesResult(t *testing.T) {
	for _, sz := range []struct{ defense, force int }{{50, 10}, {2_000, 1_500}, {40_000, 4_000_000}} {
		wA, wB, cs := ipBoards(1, sz.defense, sz.force)
		atk, sent := ipStrike(7, "Victim", false, NormalAttack, cs)
		res := wB.resolveRemoteAttack(atk)
		if o := res.outcome(); o != OutcomeWon && o != OutcomeRepelled {
			t.Fatalf("%v: outcome %v, want a battle", sz, o)
		}
		for _, name := range []string{"Second", "Shielded"} {
			got := eventText(wB.FindByName(name))
			if !strings.Contains(got, "Invasion of Victim From boardA by Alice") || !strings.Contains(got, "The defenders lost") {
				t.Errorf("%v: %s was not told of the strike on Victim:\n%s", sz, name, got)
			}
		}
		if got := eventText(wB.FindByName("Victim")); strings.Contains(got, "Invasion of Victim") {
			t.Errorf("%v: the target was given the bystanders' report too:\n%s", sz, got)
		}
		if res.Won != strings.Contains(eventText(wB.FindByName("Second")), "Victim's forces lost the battle.") {
			t.Errorf("%v: the bystanders' verdict does not match the result (won %v)", sz, res.Won)
		}

		wA.InFlight = []InFlightStrike{sent}
		wA.applyAttackResult(res, nil)
		for _, name := range []string{"Bob", "Carol"} {
			got := eventText(wA.FindByName(name))
			if !strings.Contains(got, "by Alice against Victim of boardB") || !strings.Contains(got, "The attackers lost") {
				t.Errorf("%v: %s was not told how Alice's strike went:\n%s", sz, name, got)
			}
		}
		if got := eventText(wA.FindByName("Alice")); strings.Contains(got, "by Alice against") {
			t.Errorf("%v: the sender was given the bystanders' report too:\n%s", sz, got)
		}
	}
}

// A group strike is the planet's own doing, and its contributors already read
// a report; nobody else is sent this one.
func TestBystandersAreNotToldOfAGroupStrike(t *testing.T) {
	wA, wB, cs := ipBoards(1, 2_000, 1_500)
	atk, sent := ipStrike(7, "Victim", true, NormalAttack, cs[:1])
	res := wB.resolveRemoteAttack(atk)
	if got := eventText(wB.FindByName("Second")); got != "" {
		t.Errorf("a bystander was told of a group strike:\n%s", got)
	}
	wA.InFlight = []InFlightStrike{sent}
	wA.applyAttackResult(res, nil)
	if got := eventText(wA.FindByName("Bob")); got != "" {
		t.Errorf("a non-contributor was told of a group strike:\n%s", got)
	}
}

// A realm that never plays keeps only the newest MaxEvents events: every other
// realm's interplanetary results reach it (#384).
func TestEventsAreBounded(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	e := w.AddHuman("reader", "Reader")
	e.Events = nil
	for i := 0; i < MaxEvents+5; i++ {
		e.addEvent(say("event {n}", "n", i))
	}
	if len(e.Events) != MaxEvents || e.Events[0].Text != "event 5" {
		t.Errorf("%d events, the oldest %q; want %d from event 5", len(e.Events), e.Events[0].Text, MaxEvents)
	}
}

// A terror op is told to the rest of both planets apart from the events, for
// the System menu's Terrorist Ops item; the realms in it read their own report
// and not this one (#384). The target's neighbors learn the sender only when
// agents were caught, which is all the target learns.
func TestBystandersReadATerrorOpApartFromTheirEvents(t *testing.T) {
	unnamed := 0
	for i := int64(0); i < 12; i++ {
		seed, security := i%6+1, 1_000
		if i >= 6 {
			security = 0 // nothing to catch an agent with
		}
		cfgA := DefaultConfig()
		cfgA.BoardID = "boardA"
		wA := NewWorldSeed(cfgA, seed)
		sender := wA.AddHuman("att", "Attacker")
		sender.Agents = 50
		friend := wA.AddHuman("friend", "Friend")

		cfgB := DefaultConfig()
		cfgB.BoardID = "boardB"
		wB := NewWorldSeed(cfgB, seed)
		target := wB.AddHuman("victim", "Victim")
		target.Protection, target.Morale, target.Agents = 0, 100, security
		neighbor := wB.AddHuman("neighbor", "Neighbor")

		if _, err := wA.SendTerror(sender, "boardB", "Victim", 6, TerrorOpDemoralize); err != nil {
			t.Fatalf("SendTerror: %v", err)
		}
		friendEvents, neighborEvents := len(friend.Events), len(neighbor.Events)
		reply := wB.receive(wA.Outbox[0])
		wA.receive(reply)
		res := reply.Results[0]
		if res.Caught == 0 {
			unnamed++
		}

		if len(target.TerrorReports) != 0 || len(sender.TerrorReports) != 0 {
			t.Errorf("seed %d: a realm in the op was given the bystanders' report", seed)
		}
		if len(friend.Events) != friendEvents || len(neighbor.Events) != neighborEvents {
			t.Errorf("seed %d: the bystanders' report went into the event log", seed)
		}
		if len(neighbor.TerrorReports) != 1 || len(friend.TerrorReports) != 1 {
			t.Fatalf("seed %d: neighbor has %d reports, friend %d; want 1 each",
				seed, len(neighbor.TerrorReports), len(friend.TerrorReports))
		}
		there := neighbor.TerrorReports[0].Text
		if !strings.Contains(there, "against Victim") || strings.Contains(there, "Attacker") != (res.Caught > 0) {
			t.Errorf("seed %d (caught %d): the target's neighbor read %q", seed, res.Caught, there)
		}
		home := friend.TerrorReports[0].Text
		want := fmt.Sprintf("%d agents got through.", res.Hit)
		if res.Hit == 1 {
			want = "1 agent got through."
		}
		if !strings.Contains(home, "by Attacker against Victim of boardB") || !strings.Contains(home, want) {
			t.Errorf("seed %d: the sender's planet read %q, want it to say %q", seed, home, want)
		}
	}
	if unnamed == 0 {
		t.Error("no op went uncaught, so the unnamed sender was never checked")
	}
}

// A realm that never reads its reports keeps only the newest MaxTerrorReports.
func TestTerrorReportsAreBounded(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	e := w.AddHuman("reader", "Reader")
	for i := 0; i < MaxTerrorReports+5; i++ {
		w.tellTerrorBystanders(say("report {n}", "n", i), func(*Empire) bool { return false })
	}
	if len(e.TerrorReports) != MaxTerrorReports || e.TerrorReports[0].Text != "report 5" {
		t.Errorf("%d reports, the oldest %q; want %d from report 5", len(e.TerrorReports), e.TerrorReports[0].Text, MaxTerrorReports)
	}
}
