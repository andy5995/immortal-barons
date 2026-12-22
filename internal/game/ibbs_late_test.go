package game

import (
	"math"
	"slices"
	"strings"
	"testing"
)

// giveUp lets the lost-forces timer take back everything w has out.
func giveUp(t *testing.T, w *World) {
	t.Helper()
	w.GameDay += 10
	if n := w.ReturnLostForces(nil); n == 0 || len(w.InFlight) != 0 {
		t.Fatalf("the timer gave up %d items, %d still out", n, len(w.InFlight))
	}
}

func lastEvent(t *testing.T, e *Empire) string {
	t.Helper()
	if len(e.Events) == 0 {
		t.Fatalf("%s was told nothing", e.Name)
	}
	return e.Events[len(e.Events)-1].Text
}

// A strike's result that arrives after its forces came home brings the land and
// the report. The survivors are not credited again and the dead are not taken
// back, and a second copy of the result does nothing (#392).
func TestALateResultBringsTheLandOnce(t *testing.T) {
	w, alice := identityWorld(t)
	bob := equipped(w.AddHuman("bob", "Bobland"))
	g, err := w.CreateGroupAttack(alice, "far", "Rome", GroupAttackHoursMin, AttackForce{Troopers: 3000})
	must(t, err)
	must(t, w.JoinGroupAttack(bob, g.ID, AttackForce{Troopers: 1000}))
	w.LaunchDueGroupAttacksAt(afterDeparture())
	sent := w.InFlight[0]
	giveUp(t, w)

	home := slices.Clone(sent.Contributors)
	home[0].Troopers, home[1].Troopers = 2700, 900
	late := strikeAnswer(sent.ID, home)
	late.Results[0].Kind = "Group Attack"
	w.receive(late)
	for _, c := range []struct {
		e    *Empire
		land int
	}{{alice, 45}, {bob, 15}} {
		if c.e.Troopers != 100_000 {
			t.Errorf("%s holds %d troopers, want the 100000 it started with", c.e.Name, c.e.Troopers)
		}
		if c.e.PendingRegions != c.land {
			t.Errorf("%s has %d regions to place, want %d", c.e.Name, c.e.PendingRegions, c.land)
		}
		if ev := lastEvent(t, c.e); !strings.Contains(ev, "Result: SUCCESS") || !strings.Contains(ev, "This result came late.") {
			t.Errorf("%s read:\n%s", c.e.Name, ev)
		}
	}

	before := realmJSON(t, alice)
	w.receive(late)
	if got := realmJSON(t, alice); got != before {
		t.Errorf("a second copy changed the realm:\n%s\nwas\n%s", got, before)
	}
}

// What a mod's attacker table costs is taken by a late result too, so the report
// names it after the sentence that says the battle's losses were not.
func TestALateReportTellsTheModsCostApart(t *testing.T) {
	w, alice := identityWorld(t)
	moddedIP(w, EffectIPAttackWon, func(fx *AttackEffects) { fx.Attacker.Kill[KillIndex(Trooper)] = Roll{Pct: 10} })
	_, err := w.CreateIndividualAttack(alice, "far", "Rome", NormalAttack, AttackForce{Troopers: 1000})
	must(t, err)
	sent := w.InFlight[0]
	giveUp(t, w)
	w.receive(strikeAnswer(sent.ID, sent.Contributors))
	if alice.Troopers != 90_000 {
		t.Errorf("the realm holds %d troopers, want 90000 after the table's 10%%", alice.Troopers)
	}
	ev := lastEvent(t, alice)
	late, cost := strings.Index(ev, "the losses above are not taken"), strings.Index(ev, "Your own losses: 10,000 Troopers")
	if late < 0 || cost < late {
		t.Errorf("the cost must come after the late sentence:\n%s", ev)
	}
}

// Late answers to the other items: a terror op's report with its agents kept, a
// missile's report and score, a trade deal's notice.
func TestLateAnswersToOtherItems(t *testing.T) {
	for _, c := range awayCases[2:] {
		if c.name == "trade bid" {
			continue // its gold is back, and a late fill pays nothing
		}
		t.Run(c.name, func(t *testing.T) {
			w, e := identityWorld(t)
			c.send(t, w, e)
			sent := w.InFlight[0]
			giveUp(t, w)
			score, troopers, events := e.Score, e.Troopers, len(e.Events)
			answer := c.answer(sent.ID, nil)
			for i := range answer.TradeReceipts {
				answer.TradeReceipts[i].Delivered = true
			}
			w.receive(answer)
			w.receive(answer)
			if len(e.Events) != events+1 {
				t.Errorf("%d events for two copies of a late answer, want 1", len(e.Events)-events)
			}
			wantScore := score
			if c.name == "missile" {
				wantScore += 40
			}
			if e.Score != wantScore || e.Agents != 50 || e.Troopers != troopers {
				t.Errorf("score %d, agents %d, troopers %d; want %d, 50, %d", e.Score, e.Agents, e.Troopers, wantScore, troopers)
			}
		})
	}
}

// A late spy's figures still reach the spy's sender, and only them.
func TestALateSpyReportsToItsSender(t *testing.T) {
	w, e := identityWorld(t)
	must(t, second(w.SendTerror(e, "far", "Rome", 1, TerrorOpSpy)))
	id := w.InFlight[0].ID
	giveUp(t, w)
	news := len(w.NewsToday)
	w.receive(Packet{FromBoard: "far",
		Results:      []AttackResult{{ID: id, TargetBoard: "far", TargetEmpire: "Rome", Kind: "terror", Won: true, Outcome: OutcomeWon}},
		ReconReports: []SpyReport{{Board: "far", Empire: "Rome", Land: 777}}})
	if ev := lastEvent(t, e); !strings.Contains(ev, "Regions 777") {
		t.Errorf("the sender read:\n%s", ev)
	}
	if len(w.NewsToday) != news {
		t.Errorf("the planet read of it: %q", w.NewsToday[news:])
	}
}

// The land of a late result is lost with the realm that sent the strike, and
// the record of what was given up stays bounded.
func TestGivenUpRecord(t *testing.T) {
	w, old := identityWorld(t)
	awayCases[0].send(t, w, old)
	sent := w.InFlight[0]
	giveUp(t, w)
	w.RemoveEmpire(old)
	heir := equipped(w.AddHuman("alice", "Alethia"))
	w.receive(strikeAnswer(sent.ID, sent.Contributors))
	if heir.PendingRegions != 0 || heir.Troopers != 100_000 {
		t.Errorf("the new realm got %d regions and holds %d troopers", heir.PendingRegions, heir.Troopers)
	}

	for i := range 505 {
		w.noteGivenUp(InFlightStrike{ID: 1000 + i, Kind: "attack"})
	}
	if len(w.GivenUp) != 500 || w.GivenUp[0].ID != 1005 {
		t.Fatalf("%d items kept from ID %d, want 500 from 1005", len(w.GivenUp), w.GivenUp[0].ID)
	}
	w.GameDay += 30
	w.ReturnLostForces(nil)
	if len(w.GivenUp) != 500 {
		t.Errorf("%d items kept after 30 days, want all 500", len(w.GivenUp))
	}
	w.GameDay++
	w.ReturnLostForces(nil)
	if len(w.GivenUp) != 0 {
		t.Errorf("%d items kept after 31 days, want none", len(w.GivenUp))
	}
}

// applyResultHome applies res as if the board it names had sent it.
func (w *World) applyResultHome(res AttackResult, spy *SpyReport) {
	w.applyAttackResult(answerer{board: res.TargetBoard}, res, spy)
}

// Only the board something was sent to can answer for it, with an answer of the
// right kind. Another board's changes nothing, and the real one still applies,
// whether the item is in flight or already given up.
func TestOnlyTheTargetBoardCanAnswer(t *testing.T) {
	for _, c := range awayCases {
		for _, late := range []bool{false, true} {
			if late && c.name == "trade bid" {
				continue // not kept once its gold is back
			}
			w, e := identityWorld(t)
			w.LeagueNodes = []LeagueNode{{Number: 1, Name: "home"}, {Number: 2, Name: "far"}, {Number: 3, Name: "third"}}
			c.send(t, w, e)
			sent := w.InFlight[0]
			if late {
				giveUp(t, w)
			}
			answer := func(board string, node int) {
				p := c.answer(sent.ID, slices.Clone(sent.Contributors))
				p.FromBoard, p.FromNode = board, node
				for i := range p.TradeReceipts {
					p.TradeReceipts[i].Delivered = true
				}
				w.receive(p)
			}
			before := realmJSON(t, e)
			answer("third", 3)
			// The right board, with an answer to something else.
			wrong := Packet{FromBoard: "far", FromNode: 2, TradeReceipts: []IPTradeReceipt{{ID: sent.ID, Delivered: true}}}
			if sent.Kind == "deal" {
				wrong = strikeAnswer(sent.ID, nil)
			}
			w.receive(wrong)
			if got := realmJSON(t, e); got != before || len(w.InFlight)+len(w.GivenUp) != 1 {
				t.Errorf("%s late %v: an answer not its own was applied:\n%s\nwas\n%s", c.name, late, got, before)
			}
			if len(w.SysopNotices) != 2 {
				t.Errorf("%s late %v: the sysop was told %q, want 2 notices", c.name, late, w.SysopNotices)
			}
			// The target board was renamed meanwhile; its number is the same.
			w.LeagueNodes[1].Name = "far away"
			answer("far away", 2)
			if len(w.InFlight)+len(w.GivenUp) != 0 || realmJSON(t, e) == before {
				t.Errorf("%s late %v: the real answer was not applied", c.name, late)
			}
		}
	}
}

// A figure no battle could give cannot wrap a realm's count of regions.
func TestAnOversizedCaptureDoesNotWrap(t *testing.T) {
	for _, c := range []struct{ taken, want int }{{math.MaxInt, 2_147_483_647}, {math.MinInt, 40}} {
		w, e := identityWorld(t)
		e.PendingRegions = 40
		awayCases[0].send(t, w, e)
		answer := strikeAnswer(w.InFlight[0].ID, w.InFlight[0].Contributors)
		answer.Results[0].LandTaken = c.taken
		w.receive(answer)
		if e.PendingRegions != c.want {
			t.Errorf("%d regions taken left %d to place, want %d", c.taken, e.PendingRegions, c.want)
		}
	}
}
