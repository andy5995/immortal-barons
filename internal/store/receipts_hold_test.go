package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andy5995/immortal-barons/internal/game"
)

// A strike the target board holds for a later league game (#396) goes through
// the whole receipt path: the target lists it under Holding, the attacker keeps
// the force out however long the lost-forces timer has run, and once the target
// reaches that game it applies the strike and the result brings the force home
// (#393, #397).
func TestAStrikeHeldForALaterGameStaysOutUntilItIsApplied(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.MkdirAll("data", 0o755); err != nil {
		t.Fatal(err)
	}
	roster := []game.LeagueNode{
		{Number: 1, Name: "Coord BBS"},
		{Number: 2, Name: "Member BBS"},
		{Number: 3, Name: "Far BBS"},
	}
	target := newBoard(t, filepath.Join(dir, "a"), "Member BBS", roster)
	attacker := newBoard(t, filepath.Join(dir, "b"), "Far BBS", roster)
	target.w.Config.DataDir, attacker.w.Config.DataDir = filepath.Join(dir, "a"), filepath.Join(dir, "b")
	target.w.LeagueGame, attacker.w.LeagueGame = 6, 7 // the attacker has reset, the target not yet
	victim := target.w.Empires[0]
	victim.Protection = 0
	baron := attacker.w.Empires[0]
	baron.Protection = 0
	baron.Troopers, baron.Gold = 1_000_000, 100_000_000
	if _, err := attacker.w.CreateIndividualAttack(baron, "Member BBS", victim.Name, game.NormalAttack, game.AttackForce{Troopers: 500_000}); err != nil {
		t.Fatalf("CreateIndividualAttack: %v", err)
	}
	inFlight := func() []game.InFlightStrike { return attacker.w.InFlight }

	attacker.run(t)
	deliver(t, attacker, target)
	if run := target.run(t); run.HeldGame == 0 {
		t.Fatal("the target did not hold the strike's packet for a later game")
	}
	deliver(t, target, attacker)
	attacker.run(t)
	if len(inFlight()) != 1 || !inFlight()[0].HeldThere {
		t.Fatalf("after the target's receipt: %+v, want the strike in flight and marked held there", inFlight())
	}

	// Past the ordinary lost-forces timer, inside the hold's backstop.
	attacker.w.GameDay = inFlight()[0].LaunchedDay + attacker.w.Config.LostForcesDays + 2
	if attacker.w.Config.LostForcesDays+2 >= attacker.w.Config.LostForcesDays*game.LostForcesHeldBackstop {
		t.Fatal("the chosen day is past the backstop; the test no longer separates the two")
	}
	attacker.run(t)
	if len(inFlight()) != 1 {
		t.Fatalf("the force came home while the target still held the strike: %d in flight", len(inFlight()))
	}

	target.w.LeagueGame = 7 // the target resets into the attacker's game
	if run := target.run(t); run.HeldGame != 0 || run.Released == 0 {
		t.Fatalf("after the reset: %d still held, %d released; want the strike released", run.HeldGame, run.Released)
	}
	if ev := target.w.Empires[0].Events; len(ev) == 0 || !strings.Contains(ev[len(ev)-1].Text, "Invasion From Far BBS") {
		t.Fatalf("the target did not fight the released strike: %+v", ev)
	}
	deliver(t, target, attacker)
	attacker.run(t)
	if len(inFlight()) != 0 {
		t.Fatalf("the result did not bring the force home: %d in flight", len(inFlight()))
	}
	ends := attacker.w.StrikeEnds
	if len(ends) == 0 || ends[len(ends)-1].Timer {
		t.Errorf("strike ends %+v, want the last ended by its result, not the timer", ends)
	}
}
