package game

import (
	"strings"
	"testing"
	"time"
)

// holdings is everything an item sent to another planet can take from a realm.
type holdings struct {
	gold  int64
	units AttackForce
	agent int
}

func holdingsOf(e *Empire) holdings {
	return holdings{e.Gold, AttackForce{Troopers: e.Troopers, Jets: e.Jets, Tanks: e.Tanks, Bombers: e.Bombers, Carriers: e.Carriers}, e.Agents}
}

// turnBackBoards is twoBoards with an attacker able to send every kind of item,
// and scores for the target, which prices a missile.
func turnBackBoards(t *testing.T) (wA, wB *World, attacker, victim *Empire) {
	t.Helper()
	wA, wB, attacker, victim = twoBoards(t)
	for _, w := range []*World{wA, wB} {
		w.Config.IBBS, w.Config.MissileOps = true, true
	}
	attacker.Gold = 1_000_000_000
	attacker.Jets, attacker.Carriers, attacker.Bombers, attacker.Agents = 5_000, 200, 2_000, 50
	wA.ImportBoard(RemoteBoard{BoardID: "boardB", Scores: []RemoteScore{{Empire: "Victim", Land: victim.Land}}})
	return wA, wB, attacker, victim
}

// Whatever was sent, an answer saying nothing happened there brings all of it
// home with the gold it cost, whether the answer is in time or late (#450).
func TestWhatIsTurnedBackCostsNothing(t *testing.T) {
	force := AttackForce{Troopers: 1_000, Jets: 500, Tanks: 100, Bombers: 50}
	sends := []struct {
		name string
		send func(w *World, e *Empire) error
	}{
		{"individual attack", func(w *World, e *Empire) error {
			_, err := w.CreateIndividualAttack(e, "boardB", "Victim", NormalAttack, force)
			return err
		}},
		{"group attack", func(w *World, e *Empire) error {
			g, err := w.CreateGroupAttack(e, "boardB", "Victim", 12, force)
			if err != nil {
				return err
			}
			if err := w.JoinGroupAttack(e, g.ID, force); err != nil {
				return err
			}
			w.LaunchDueGroupAttacksAt(timeNow().Add(13 * time.Hour))
			return nil
		}},
		{"terrorist op", func(w *World, e *Empire) error {
			_, err := w.SendTerror(e, "boardB", "Victim", 3, TerrorOpDemoralize)
			return err
		}},
		{"missile", func(w *World, e *Empire) error {
			return w.SendSpecialOp(e, "boardB", "Victim", OpNuclear, 0)
		}},
	}
	reasons := []struct {
		name string
		do   func(victim *Empire)
		want AttackOutcome
	}{
		{"protected", func(v *Empire) { v.Protection = 5 }, OutcomeProtected},
		{"protected by the Coordinator", func(v *Empire) { v.LeagueProtection = 5 }, OutcomeProtected},
		{"gone", func(v *Empire) { v.Alive = false }, OutcomeNotFound},
	}
	for _, s := range sends {
		for _, r := range reasons {
			for _, late := range []bool{false, true} {
				name := s.name + "/" + r.name
				if late {
					name += "/late"
				}
				t.Run(name, func(t *testing.T) {
					wA, wB, attacker, victim := turnBackBoards(t)
					before := holdingsOf(attacker)
					if err := s.send(wA, attacker); err != nil {
						t.Fatal(err)
					}
					if holdingsOf(attacker) == before {
						t.Fatal("sending cost nothing, so the test proves nothing")
					}
					r.do(victim)
					answer := wB.receive(wA.Outbox[0])
					if len(answer.Results) != 1 || answer.Results[0].Outcome != r.want {
						t.Fatalf("answer %+v, want one %q", answer.Results, r.want)
					}
					if late {
						wA.GameDay += 30
						if n := wA.ReturnLostForces(nil); n != 1 {
							t.Fatalf("the timer gave up %d items, want 1", n)
						}
						if attacker.Gold == before.gold {
							t.Fatal("the timer refunded the gold; only an answer does")
						}
					}
					wA.receive(answer)
					if got := holdingsOf(attacker); got != before {
						t.Errorf("sender holds %+v, want %+v", got, before)
					}
					if last := attacker.Events[len(attacker.Events)-1].Text; !strings.Contains(last, "has been refunded") {
						t.Errorf("the sender is not told of the refund:\n%s", last)
					}
				})
			}
		}
	}
}

// Each baron in a group attack gets back their own force and their own gold.
func TestAGroupAttackTurnedBackRefundsEachBaron(t *testing.T) {
	wA, wB, alice, victim := turnBackBoards(t)
	bob := wA.AddHuman("bob", "Bobland")
	bob.Protection, bob.Troopers, bob.Gold = 0, 50_000, 5_000_000
	a, b := holdingsOf(alice), holdingsOf(bob)
	g, err := wA.CreateGroupAttack(alice, "boardB", "", 12, AttackForce{Troopers: 100_000})
	if err != nil {
		t.Fatal(err)
	}
	if err := wA.JoinGroupAttack(bob, g.ID, AttackForce{Troopers: 50_000}); err != nil {
		t.Fatal(err)
	}
	wA.LaunchDueGroupAttacksAt(timeNow().Add(13 * time.Hour))
	victim.Protection = 5 // the only realm there, so the whole planet is shielded
	wA.receive(wB.receive(wA.Outbox[0]))
	if holdingsOf(alice) != a || holdingsOf(bob) != b {
		t.Errorf("got %+v and %+v, want %+v and %+v", holdingsOf(alice), holdingsOf(bob), a, b)
	}
}

// A strike that is beaten off was fought, so its gold stays spent.
func TestABeatenStrikeIsNotRefunded(t *testing.T) {
	wA, wB, attacker, victim := turnBackBoards(t)
	victim.Turrets = 100_000_000
	if _, err := wA.CreateIndividualAttack(attacker, "boardB", "Victim", NormalAttack, AttackForce{Troopers: 1_000}); err != nil {
		t.Fatal(err)
	}
	gold := attacker.Gold
	wA.receive(wB.receive(wA.Outbox[0]))
	if attacker.Gold != gold {
		t.Errorf("gold went from %d to %d", gold, attacker.Gold)
	}
}
