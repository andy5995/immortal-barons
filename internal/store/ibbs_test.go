package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/andy5995/immortal-barons/internal/game"
)

func TestPacketFileRoundTrip(t *testing.T) {
	exchange := t.TempDir() // stands in for the transport that moves files between boards

	cfgA := game.DefaultConfig()
	cfgA.DataDir = t.TempDir()
	cfgA.BoardID = "boardA"
	wA := game.NewWorldSeed(cfgA, 1)
	leader := wA.AddHuman("leader", "Alpha")
	leader.Troopers = 1_000_000 // troops to commit

	cfgB := game.DefaultConfig()
	cfgB.DataDir = t.TempDir()
	cfgB.BoardID = "boardB"
	wB := game.NewWorldSeed(cfgB, 1)
	target := wB.AddHuman("victim", "Victim")
	target.Regions = game.RegionMix{Coastal: 100}
	target.EnsureRegions()
	target.Troopers, target.Turrets, target.Tanks = 0, 0, 0
	target.Protection = 0 // else the strike is turned away and never fights

	// Board A launches a group attack and writes its outbox to the exchange.
	leader.Gold = 10_000_000 // the strike is charged for (#252)
	ga, cErr := wA.CreateGroupAttack(leader, "boardB", "Victim", game.GroupAttackHoursMin, game.AttackForce{Troopers: 100_000})
	if cErr != nil {
		t.Fatalf("create: %v", cErr)
	}
	wA.LaunchDueGroupAttacksAt(time.Now().Add((game.GroupAttackHoursMin + 1) * time.Hour))
	wA.StampOutbox()
	if _, err := SendOutbox(wA, exchange, false, noSave); err != nil {
		t.Fatalf("SendOutbox A: %v", err)
	}

	// Board B reads the exchange, applies the attack, and queues its result.
	result, err := readInboundAndRemove(wB, exchange, false)
	if err != nil || result.Applied != 1 {
		t.Fatalf("ReadInbound B: applied=%d err=%v", result.Applied, err)
	}
	if target.Land >= 100 {
		t.Errorf("target should have lost land, has %d", target.Land)
	}
	wB.StampOutbox()
	if _, err := SendOutbox(wB, exchange, false, noSave); err != nil {
		t.Fatalf("SendOutbox B: %v", err)
	}

	// The launch must have debited the committed force from the leader.
	if leader.Troopers != 900_000 {
		t.Errorf("leader should hold 900,000 troopers after committing 100,000, got %d", leader.Troopers)
	}

	// Board A reads the result back; its bulletin records the outcome, and the
	// survivors come home. Content, not just presence: a result packet that
	// lost its outcome fields would still land "a bulletin line".
	if _, err := readInboundAndRemove(wA, exchange, false); err != nil {
		t.Fatalf("ReadInbound A: %v", err)
	}
	if len(wA.NewsToday) == 0 {
		t.Fatalf("board A should have a bulletin entry for the strike outcome")
	}
	if news := wA.NewsToday[0].Text; !strings.Contains(news, "Victim") || !strings.Contains(news, "boardB") {
		t.Errorf("bulletin should name the target and board, got %q", news)
	}
	// The target had nothing standing, so the force is barely touched and the
	// whole 100,000 comes home to the 900,000 left behind.
	if leader.Troopers != 1_000_000 {
		t.Errorf("leader should hold 1,000,000 troopers after the survivors return, got %d", leader.Troopers)
	}
	_ = ga
}

func TestRunPlanetaryExportsScores(t *testing.T) {
	in, out := t.TempDir(), t.TempDir()
	cfg := game.DefaultConfig()
	cfg.DataDir = t.TempDir()
	cfg.BoardID = "boardA"
	w := game.NewWorldSeed(cfg, 1)
	w.AddHuman("p", "Player")

	if _, err := RunPlanetary(w, in, out, false, noSave); err != nil {
		t.Fatalf("RunPlanetary: %v", err)
	}
	// A broadcast score packet should have been written to the outbound dir —
	// and it must CARRY the scores: an empty or corrupt packet also makes the
	// dir non-empty, so unmarshal and check the content.
	entries, _ := os.ReadDir(out)
	if len(entries) == 0 {
		t.Fatal("RunPlanetary should have written a score packet")
	}
	var found bool
	for _, ent := range entries {
		b, err := os.ReadFile(filepath.Join(out, ent.Name()))
		if err != nil {
			t.Fatal(err)
		}
		var pkt game.Packet
		if err := json.Unmarshal(b, &pkt); err != nil {
			t.Fatalf("outbound %s is not a packet: %v", ent.Name(), err)
		}
		if pkt.FromBoard != "boardA" {
			t.Errorf("packet FromBoard = %q, want boardA", pkt.FromBoard)
		}
		for _, sc := range pkt.Scores {
			if sc.Empire == "Player" {
				found = true
			}
		}
	}
	if !found {
		t.Error(`no outbound packet scored the "Player" empire`)
	}
}

// The retry hook belongs to the planetary run, not just to the game package:
// a board that refused an order and then allowed its scripts starts the new
// game at the beginning of its next run, without another league-wide reset.
func TestRunPlanetaryRetriesPendingLeagueReset(t *testing.T) {
	in, out := t.TempDir(), t.TempDir()
	cfg := game.DefaultConfig()
	cfg.DataDir = t.TempDir()
	cfg.BoardID = "boardA"
	w := game.NewWorldSeed(cfg, 1)
	w.AddHuman("p", "Player")
	refs := []game.ModRef{{Name: "cheap-tanks", Version: "1.0", Hash: strings.Repeat("a", 64)}}
	w.PendingLeagueReset = &game.LeagueReset{Game: 1, OnDate: "2026-10-01", Mods: refs}
	w.Config.AcceptLeagueScripts = true
	old := game.LoadLeagueMods
	game.LoadLeagueMods = func(got []game.ModRef, scripts bool) (*game.Rules, error) {
		if !reflect.DeepEqual(got, refs) || !scripts {
			t.Errorf("the loader got %+v, scripts=%v; want the pending order and true", got, scripts)
		}
		return game.BaseRules(), nil
	}
	t.Cleanup(func() { game.LoadLeagueMods = old })

	if _, err := RunPlanetary(w, in, out, false, noSave); err != nil {
		t.Fatalf("RunPlanetary: %v", err)
	}
	if w.PendingLeagueReset != nil {
		t.Errorf("the applied retry left an order pending: %+v", w.PendingLeagueReset)
	}
	if len(w.Empires) != 0 || w.StartedDate != "2026-10-01" {
		t.Errorf("the retry kept its old game: %d realms, started %q", len(w.Empires), w.StartedDate)
	}
}
