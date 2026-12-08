package store

import (
	"testing"

	"github.com/andy5995/immortal-barons/internal/game"
)

// A packet from a league game this board has not begun is held, and applied
// on the first run after this board takes that game (#396).
func TestAPacketFromALaterLeagueGameIsHeldUntilTheReset(t *testing.T) {
	inbound, outbound := t.TempDir(), t.TempDir()
	cfg := game.DefaultConfig()
	cfg.IBBS, cfg.BoardID, cfg.DataDir = true, "Member BBS", t.TempDir()
	w := game.NewWorldSeed(cfg, 1)
	w.LeagueNodes = []game.LeagueNode{{Number: 1, Name: "Coord BBS"}, {Number: 2, Name: "Member BBS"}, {Number: 3, Name: "Far BBS"}}
	w.HighSeq = map[string]uint64{"Coord BBS": 4} // heard from the Coordinator before
	writePacket(t, inbound, "far-1", game.Packet{FromBoard: "Far BBS", ToBoard: "Member BBS", Seq: 1, Game: 7,
		Protocol: game.Protocol, Ruleset: w.RulesetFingerprint(), Scores: []game.RemoteScore{{Empire: "Rome", NetWorth: 9}}})
	run, err := RunPlanetary(w, inbound, outbound, false, noSave)
	if err != nil {
		t.Fatalf("RunPlanetary: %v", err)
	}
	if run.HeldGame != 1 || len(w.RemoteBoards) != 0 {
		t.Fatalf("held %d for a later game, %d boards imported; want it held and nothing applied", run.HeldGame, len(w.RemoteBoards))
	}
	w.LeagueGame = 7 // this board has reset into that game
	if run, err = RunPlanetary(w, inbound, outbound, false, noSave); err != nil {
		t.Fatalf("RunPlanetary: %v", err)
	}
	if run.HeldGame != 0 || len(w.RemoteBoards) != 1 {
		t.Errorf("after the reset: held %d, %d boards imported; want the packet applied", run.HeldGame, len(w.RemoteBoards))
	}
}
