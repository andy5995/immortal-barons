package main

import (
	"strings"
	"testing"

	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/store"
)

// The command names a planet by number or name and splits a realm name that
// holds a colon in the right places. A realm on this board is settled at once;
// for another board the order goes out.
func TestLeagueProtectCommand(t *testing.T) {
	cfg := moddedCoordinator(t)
	cfg.Mods = nil
	w, err := store.Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	w.AddHuman("alice", "Keep: The Last").Protection = 0
	if err := store.Save(w, cfg); err != nil {
		t.Fatal(err)
	}
	days := func() int {
		w, err := store.Load(cfg)
		if err != nil {
			t.Fatal(err)
		}
		return w.FindByOwner("alice").LeagueProtection
	}
	run := func(f func(game.Config, string) error, arg string) (string, error) {
		var err error
		out := captureStdout(t, func() { err = f(cfg, arg) })
		return out, err
	}

	out, err := run(runLeagueProtect, "1:Keep: The Last:3")
	if err != nil || days() != 3 || !strings.Contains(out, "Keep: The Last of "+cfg.BoardID+" is under your protection for 3 game days.") {
		t.Errorf("err %v, %d days, printed:\n%s", err, days(), out)
	}
	out, err = run(runLeagueUnprotect, cfg.BoardID+":Keep: The Last")
	if err != nil || days() != 0 || !strings.Contains(out, "no longer under your protection") {
		t.Errorf("err %v, %d days, printed:\n%s", err, days(), out)
	}
	out, err = run(runLeagueProtect, "Other Board:Far Realm:2")
	if err != nil || !strings.Contains(out, "on its way to Other Board") || !strings.Contains(out, "Wrote") {
		t.Errorf("err %v, printed:\n%s", err, out)
	}
	for _, bad := range []string{"1:Keep", "1:Keep:0", "1:Keep:soon", "Nowhere:Keep:3", "Keep"} {
		if _, err := run(runLeagueProtect, bad); err == nil {
			t.Errorf("-league-protect took %q", bad)
		}
	}
}
