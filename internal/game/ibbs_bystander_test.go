package game

import (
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
