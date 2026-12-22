package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/mod"
	"github.com/andy5995/immortal-barons/internal/store"
)

// moddedCoordinator is a two-board league's Coordinator whose config.json lists
// one mod, cheap-tanks.
func moddedCoordinator(t *testing.T) game.Config {
	t.Helper()
	cfg := leagueBoard(t)
	cfg.Mods = []string{"cheap-tanks"}
	writeTankMod(t, cfg, "250")
	if _, err := store.GenerateCoordKey(cfg.DataDir); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteNodeList(filepath.Join(cfg.DataDir, store.NodeListFile), []game.LeagueNode{
		{Number: 1, Name: cfg.BoardID, Address: "1:1/1", City: "Here", State: "ST", Country: "USA"},
		{Number: 2, Name: "Other Board", Address: "1:1/2", City: "There", State: "ST", Country: "USA"},
	}); err != nil {
		t.Fatal(err)
	}
	return cfg
}

// writeTankMod writes the cheap-tanks mod folder, with cost as what a tank
// costs to build.
func writeTankMod(t *testing.T, cfg game.Config, cost string) {
	t.Helper()
	dir := filepath.Join(cfg.DataDir, mod.Dir, "cheap-tanks")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		mod.ManifestFile: "name = \"cheap-tanks\"\nversion = \"1.0\"\nmod_api = 1\nlicense = \"CC0-1.0\"\n",
		mod.ValuesFile:   "[units.tank]\nbuild_cost = " + cost + "\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// A Coordinator that plays mods and holds no order carrying them cannot give
// them to a board that joins, and -league-check is where it learns that.
func TestLeagueCheckFlagsModsNoOrderCarries(t *testing.T) {
	cfg := moddedCoordinator(t)
	var err error
	captureStdout(t, func() { err = runLeagueReset(cfg, "2026-10-01") })
	if err != nil {
		t.Fatal(err)
	}
	if got := modChecks(cfg); len(got) != 0 {
		t.Errorf("a Coordinator holding its reset order reported %+v", got)
	}
	w, err := store.Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	w.LeagueResetOrder = nil
	if err := store.Save(w, cfg); err != nil {
		t.Fatal(err)
	}
	if got := modChecks(cfg); len(got) != 1 || got[0].OK {
		t.Errorf("a Coordinator with no order reported %+v, want one failure", got)
	}
	captureStdout(t, func() { err = runLeagueMods(cfg) }) // the remedy it names
	if err != nil {
		t.Fatal(err)
	}
	if got := modChecks(cfg); len(got) != 0 {
		t.Errorf("after -league-mods it still reported %+v", got)
	}
}

// -league-mods reads the Coordinator's mod folder as it is now, puts it into
// the game in progress and says what that changed.
func TestLeagueModsUpdatesTheGameInProgress(t *testing.T) {
	cfg := moddedCoordinator(t)
	var err error
	captureStdout(t, func() { err = runLeagueReset(cfg, "2026-10-01") })
	if err != nil {
		t.Fatal(err)
	}
	w, err := store.Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	w.AddHuman("bob", "Bobland")
	if err := store.Save(w, cfg); err != nil {
		t.Fatal(err)
	}
	writeTankMod(t, cfg, "300")
	out := captureStdout(t, func() { err = runLeagueMods(cfg) })
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "AcceptLeagueScripts") {
		t.Errorf("a mod with no scripts drew the scripts warning: %q", out)
	}
	if !strings.Contains(out, "cheap-tanks") || !strings.Contains(out, "tank.build_cost: 250 -> 300") {
		t.Errorf("the command did not report the change: %q", out)
	}
	if w, err = store.Load(cfg); err != nil {
		t.Fatal(err)
	}
	if w.Rules.Units[game.Tank].Cost != 300 || len(w.Empires) != 1 || w.LeagueModsSerial == 0 {
		t.Errorf("tank cost %d, %d realms, mods serial %d; want 300, 1 and a number",
			w.Rules.Units[game.Tank].Cost, len(w.Empires), w.LeagueModsSerial)
	}

	// A script a board may refuse to run is named to the Coordinator.
	script := filepath.Join(cfg.DataDir, mod.Dir, "cheap-tanks", mod.PiratesFile)
	if err := os.WriteFile(script, []byte("def raid(realm, factions):\n    return []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out = captureStdout(t, func() { err = runLeagueMods(cfg) })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Mods with scripts: cheap-tanks") {
		t.Errorf("the scripts warning is missing: %q", out)
	}
}

// -league-reset reads the Coordinator's mods and puts them in the signed order.
// A member board then plays them without having the mod folder itself.
func TestLeagueResetCarriesTheCoordinatorsMods(t *testing.T) {
	cfg := moddedCoordinator(t)
	var err error
	out := captureStdout(t, func() { err = runLeagueReset(cfg, "2026-10-01") })
	if err != nil {
		t.Fatalf("runLeagueReset: %v", err)
	}
	if !strings.Contains(out, "cheap-tanks") {
		t.Errorf("the success message does not name the mod it carries: %q", out)
	}
	got, err := store.Load(cfg)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(got.Mods) != 1 || got.Mods[0].Name != "cheap-tanks" || got.Mods[0].Hash == "" {
		t.Fatalf("the reset did not record the mod: %+v", got.Mods)
	}
	if got.Rules == nil || got.Rules.Units[game.Tank].Cost != 250 {
		t.Errorf("the Coordinator does not play the mod's rules: %+v", got.Rules)
	}
	files, err := filepath.Glob(filepath.Join(cfg.Outbound(), "*.brp"))
	if err != nil || len(files) == 0 {
		t.Fatalf("outbound packets = %v (%v), want the signed order", files, err)
	}
	var reset *game.LeagueReset
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var p game.Packet
		if err := json.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		if p.Reset != nil {
			reset = p.Reset
			break
		}
	}
	if reset == nil || len(reset.Mods) != 1 || reset.Mods[0].Name != "cheap-tanks" ||
		reset.Mods[0].Hash != got.Mods[0].Hash {
		t.Errorf("the order did not carry the mod: %+v", reset)
	}
}

// #228: the run that met a failure is long gone by the time a sysop asks why a
// board has gone quiet, so -league-check reads the spool journals rather than
// relying on anyone having kept that output.
func TestSpoolChecksReportTheBacklogAndItsReason(t *testing.T) {
	cfg := game.DefaultConfig()
	cfg.DataDir = t.TempDir()

	// A board with no transport spool has nothing to say.
	if checks := spoolChecks(cfg); len(checks) != 0 {
		t.Fatalf("a board with no spool reported %+v", checks)
	}

	batch := filepath.Join(cfg.DataDir, "ftn-spool", "out", "0001")
	if err := os.MkdirAll(batch, 0o755); err != nil {
		t.Fatal(err)
	}
	plan := map[string]any{
		"id": "0001",
		"targets": []map[string]any{{
			"node": 1, "name": "Alpha BBS", "done": false,
			"last_error": "peer BSO queue is busy",
		}},
	}
	body, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(batch, "batch.json"), body, 0o644); err != nil {
		t.Fatal(err)
	}

	checks := spoolChecks(cfg)
	if len(checks) != 1 {
		t.Fatalf("checks = %+v, want one waiting peer", checks)
	}
	if !checks[0].OK {
		t.Error("a peer that is merely offline was reported as a setup fault")
	}
	for _, want := range []string{"Alpha BBS", "peer BSO queue is busy", "without progress"} {
		if !strings.Contains(checks[0].Detail, want) {
			t.Errorf("the report does not mention %q: %q", want, checks[0].Detail)
		}
	}
}

// A journal nothing can read is the one spool state that IS a fault: it is
// neither retry state nor deliberate quarantine, so nothing else mentions it.
func TestSpoolChecksFailOnAnUnreadableJournal(t *testing.T) {
	cfg := game.DefaultConfig()
	cfg.DataDir = t.TempDir()
	dir := filepath.Join(cfg.DataDir, "ftn-spool", "in", "deadbeef")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "receipt.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	checks := spoolChecks(cfg)
	if len(checks) != 1 || checks[0].OK {
		t.Fatalf("checks = %+v, want one failure", checks)
	}
	if !strings.Contains(checks[0].Detail, "deadbeef") {
		t.Errorf("the failure does not name the directory: %q", checks[0].Detail)
	}
}

// The one-skip case printed its count twice ("skipped 1: 1: ...") because a
// singular branch spelled the prefix that the format string then repeated. It
// survived because every other count reads correctly, and only a run that skips
// exactly one packet shows it.
func TestSkipSummaryCountsOnce(t *testing.T) {
	for _, tc := range []struct {
		run  store.PlanetaryRun
		want string
	}{
		{store.PlanetaryRun{Held: 1}, "skipped 1: 1 held for a protocol this build does not read"},
		{store.PlanetaryRun{Held: 2}, "skipped 2: 2 held for a protocol this build does not read"},
		{store.PlanetaryRun{Held: 1, AlreadySeen: 1}, "skipped 2: 1 held for a protocol this build does not read, 1 already seen"},
	} {
		if got := skipSummary(tc.run); got != tc.want {
			t.Errorf("skipSummary = %q, want %q", got, tc.want)
		}
	}
}

// An unquoted message is refused, not cut to its first word. The flag package
// stops at the first stray word, so everything after it — -data included — was
// ignored, and the Coordinator's board froze the league with a one-word message
// from whatever ./data happened to be.
func TestLeagueFreezeRefusesAnUnquotedMessage(t *testing.T) {
	if os.Getenv("IB_FREEZE_ARGS_CHILD") == "1" {
		os.Args = []string{"immortal-barons", "-league-freeze", "Updating", "please", "-data", os.Getenv("IB_FREEZE_DATADIR")}
		main()
		return
	}
	cwd := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestLeagueFreezeRefusesAnUnquotedMessage$")
	cmd.Dir = cwd
	cmd.Env = append(os.Environ(), "IB_FREEZE_ARGS_CHILD=1", "IB_FREEZE_DATADIR="+t.TempDir())
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), `unknown argument "please"`) {
		t.Errorf("an unquoted freeze message was not refused (err %v):\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(cwd, "data")); err == nil {
		t.Error("the refused command still created ./data")
	}
}
