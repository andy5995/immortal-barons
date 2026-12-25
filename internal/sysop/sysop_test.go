package sysop

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/mod"
	"github.com/andy5995/immortal-barons/internal/store"
)

// A child run of this test binary prints its arguments and exits, so Start is
// tested against a real process without the game binary being built.
func TestMain(m *testing.M) {
	if os.Getenv("IB_SYSOP_HELPER") == "1" {
		fmt.Println("args:", strings.Join(os.Args[1:], " "))
		fmt.Fprintln(os.Stderr, "to stderr")
		os.Exit(3)
	}
	os.Exit(m.Run())
}

func leagueBoard(t *testing.T) game.Config {
	t.Helper()
	cfg := game.DefaultConfig()
	cfg.DataDir = t.TempDir()
	cfg.IBBS = true
	cfg.BoardID = "Home BBS"
	cfg.LeagueNumber = 900
	cfg.LostForcesDays = 3
	w, _ := store.NewGame(cfg)
	w.LeagueNodes = []game.LeagueNode{
		{Number: 1, Name: "Home BBS", Address: "1:1/1", City: "A", State: "B", Country: "C"},
		{Number: 4, Name: "Far BBS", Address: "1:1/4", City: "A", State: "B", Country: "C"},
	}
	w.GameDay = 10
	e := w.AddHuman("alice", "Alethia")
	e.CreatedDay = 1
	w.InFlight = []game.InFlightStrike{{ID: 7, Kind: "terror", TargetBoard: "Far BBS",
		TargetEmpire: "Rome", Owner: e.Owner, Agents: 5, LaunchedDay: 9, TerrorOp: game.TerrorOpSpy}}
	w.LastPacketFrom = map[string]string{"Far BBS": game.StoredStamp(time.Now().Add(-49 * time.Hour))}
	w.BoardVersion = map[string]string{"Far BBS": "0.2.0"}
	w.TravelTimes = map[string]float64{"Far BBS": 1.5}
	if err := store.Save(w, cfg); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteNodeList(filepath.Join(cfg.DataDir, store.NodeListFile), w.LeagueNodes); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg.DataDir, store.BoardConfigFile), []byte(store.BoardConfigText(cfg)), 0o644); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestReadGathersTheBoard(t *testing.T) {
	cfg := leagueBoard(t)
	before, err := os.ReadFile(filepath.Join(cfg.DataDir, "world.json"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := Read(cfg.DataDir, time.Now())
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if !s.League || !s.Coordinator || s.BoardID != "Home BBS" || s.GameDay != 10 {
		t.Errorf("snapshot header wrong: %+v", s)
	}
	if len(s.Boards) != 1 {
		t.Fatalf("boards = %+v, want Far BBS alone", s.Boards)
	}
	b := s.Boards[0]
	if b.Number != 4 || b.Name != "Far BBS" || b.Version != "0.2.0" || b.SilentDays != 2 || b.LastHeard.IsZero() || b.RoundTrip != 1.5 || b.Status() != "ok" {
		t.Errorf("board row wrong: %+v (status %q)", b, b.Status())
	}
	if len(s.InFlight) != 1 {
		t.Fatalf("in flight = %+v", s.InFlight)
	}
	f := s.InFlight[0]
	if f.Owner != "Alethia" || f.What != "Send Spy (5 agents)" || f.Waiting != 0 || f.DaysLeft != 3 {
		t.Errorf("in-flight row wrong: %+v", f)
	}
	after, err := os.ReadFile(filepath.Join(cfg.DataDir, "world.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Error("Read rewrote world.json")
	}
}

// Opening a mistyped path must not create it, which taking the lock would.
func TestOpenRefusesAndCreatesNothing(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "typo")
	if _, err := Read(missing, time.Now()); !errors.Is(err, ErrNoWorld) {
		t.Errorf("Read of a missing directory returned %v, want ErrNoWorld", err)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Errorf("Read created %s", missing)
	}
	if _, err := Open(t.TempDir()); !errors.Is(err, ErrNoWorld) {
		t.Errorf("Open of an empty directory returned %v, want ErrNoWorld", err)
	}
}

// A door's folder opens its data directory.
func TestOpenFindsTheDataDirectoryUnderADoorFolder(t *testing.T) {
	door := t.TempDir()
	data := filepath.Join(door, "data")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(data, "world.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := Open(door); err != nil || got != data {
		t.Errorf("Open(door) = %q, %v; want %q", got, err, data)
	}
}

func TestBoardStatusIsWords(t *testing.T) {
	b := Board{BBSInfoRow: game.BBSInfoRow{BelowMin: true, OtherRules: true}, Held: true}
	if got := b.Status(); got != "never heard, below min, other rules, held" {
		t.Errorf("Status = %q", got)
	}
}

func command(flag string) Command {
	for _, c := range Commands {
		if c.Flag == flag {
			return c
		}
	}
	panic(flag)
}

func TestArgs(t *testing.T) {
	got, err := command("-maint").Args("/d", true, "")
	if err != nil || strings.Join(got, " ") != "-data /d -maint -detailed" {
		t.Errorf("-maint detailed = %v, %v", got, err)
	}
	got, _ = command("-ftn-status").Args("/d", true, "")
	if strings.Join(got, " ") != "-data /d -ftn-status" {
		t.Errorf("-detailed rode a mode that ignores it: %v", got)
	}
	if _, err := command("-league-reset").Args("/d", false, "next week"); err == nil {
		t.Error("-league-reset took a value that is not a date")
	}
	if _, err := command("-league-freeze").Args("/d", false, "  "); err == nil {
		t.Error("-league-freeze ran with no message")
	}
	got, _ = command("-league-reset").Args("/d", false, "2026-10-01")
	if strings.Join(got, " ") != "-data /d -league-reset 2026-10-01" {
		t.Errorf("-league-reset = %v", got)
	}
	for flag, args := range map[string]map[string]bool{
		"-league-protect":   {"2:Asgard:3": true, "Bravo BBS:The: Realm:14": true, "2:Asgard": false, "2:Asgard:0": false, "Asgard": false},
		"-league-unprotect": {"2:Asgard": true, "Asgard": false},
	} {
		for arg, ok := range args {
			if _, err := command(flag).Args("/d", false, arg); (err == nil) != ok {
				t.Errorf("%s %q: err %v, want accepted %v", flag, arg, err, ok)
			}
		}
	}
	for _, c := range Commands {
		if c.Flag == "-reset" {
			t.Error("-reset is interactive and must not be offered")
		}
		if c.Confirm != "" && !c.Coordinator {
			t.Errorf("%s asks for confirmation but is not a Coordinator command", c.Flag)
		}
	}
}

func TestStartStreamsOutputAndStatus(t *testing.T) {
	if runtime.GOOS == "js" {
		t.Skip("no processes")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("IB_SYSOP_HELPER", "1")
	var lines []string
	r, err := Start(self, t.TempDir(), []string{"-data", "x", "-maint"}, func(l string) { lines = append(lines, l) })
	if err != nil {
		t.Fatal(err)
	}
	err = r.Err()
	var exit interface{ ExitCode() int }
	if !errors.As(err, &exit) || exit.ExitCode() != 3 {
		t.Errorf("exit status = %v, want 3", err)
	}
	out := strings.Join(lines, "\n")
	if !strings.Contains(out, "args: -data x -maint") || !strings.Contains(out, "to stderr") {
		t.Errorf("output not delivered:\n%s", out)
	}
}

// One agent reads as one agent, not "1 agents".
func TestInFlightTerrorNamesOneAgent(t *testing.T) {
	f := game.InFlightStrike{Kind: "terror", TerrorOp: game.TerrorOpSpy, Agents: 1}
	if got, want := f.Summary(), "Send Spy (1 agent)"; got != want {
		t.Errorf("Summary = %q, want %q", got, want)
	}
}

// A board counts as held only while its latest packet was held rather than
// applied — the rule that pauses the lost-forces timer — and the row says when
// the hold began, or that it was never recorded.
func TestBoardHeldFollowsTheCurrentHold(t *testing.T) {
	cfg := leagueBoard(t)
	pkt, err := json.Marshal(game.Packet{FromBoard: "Far BBS", Protocol: game.Protocol - 1})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(cfg.DataDir, store.HeldDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "old"+store.PacketExt), pkt, 0o644); err != nil {
		t.Fatal(err)
	}
	setHeldAt := func(at string) {
		t.Helper()
		w, err := store.Load(cfg)
		if err != nil {
			t.Fatal(err)
		}
		w.ProtocolHeldAt = map[string]string{}
		if at != "" {
			w.ProtocolHeldAt["Far BBS"] = at
		}
		if err := store.Save(w, cfg); err != nil {
			t.Fatal(err)
		}
	}
	board := func() Board {
		t.Helper()
		s, err := Read(cfg.DataDir, time.Now())
		if err != nil || len(s.Boards) != 1 {
			t.Fatalf("Read: %v, %+v", err, s.Boards)
		}
		return s.Boards[0]
	}

	// The last packet from Far BBS applied 49 hours ago (leagueBoard).
	setHeldAt("")
	// Unstamped, the file (written just now) arrived after that packet: held,
	// dated by its arrival.
	if b := board(); !b.Held || b.HeldSince.IsZero() || !b.HeldByArrival || b.Status() != "held" {
		t.Errorf("unstamped hold: held %v since %v by arrival %v (%q), want held, dated by arrival",
			b.Held, b.HeldSince, b.HeldByArrival, b.Status())
	}
	setHeldAt(game.StoredStamp(time.Now().Add(-72 * time.Hour)))
	if b := board(); b.Held || b.Status() != "ok" {
		t.Errorf("hold older than the last applied packet: held %v (%q), want not held", b.Held, b.Status())
	}
	setHeldAt(game.StoredStamp(time.Now().Add(-1 * time.Hour)))
	if b := board(); !b.Held || b.HeldSince.IsZero() {
		t.Errorf("current hold: held %v since %v, want held with a time", b.Held, b.HeldSince)
	}
}

// Held days include a hold still in progress: a strike paused since launch
// shows the days it has been held, not 0.
func TestInFlightHeldDaysCountTheOpenHold(t *testing.T) {
	cfg := leagueBoard(t)
	w, err := store.Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	// Launched day 9, held from day 9 after an earlier 2-day hold; today is 10.
	w.InFlight[0].Held, w.InFlight[0].HeldSince, w.InFlight[0].HeldDays = true, 9, 2
	if err := store.Save(w, cfg); err != nil {
		t.Fatal(err)
	}
	s, err := Read(cfg.DataDir, time.Now())
	if err != nil || len(s.InFlight) != 1 {
		t.Fatalf("Read: %v, %+v", err, s.InFlight)
	}
	if f := s.InFlight[0]; !f.Held || f.HeldDays != 3 {
		t.Errorf("held %v for %d days, want held for 3 (2 ended + 1 open)", f.Held, f.HeldDays)
	}
}

// The Mods view: what the game was reset with, from the world, and what the
// mods folder holds now, a folder that does not load included. A league board
// cannot play mods yet, so this one stands alone.
func TestReadGathersMods(t *testing.T) {
	cfg := game.DefaultConfig()
	cfg.DataDir = t.TempDir()
	if err := store.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	write := func(name, manifest string) string {
		dir := filepath.Join(cfg.DataDir, mod.Dir, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, mod.ManifestFile), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	tanks := write("cheap-tanks", "name = \"cheap-tanks\"\nversion = \"1.2\"\nlabel = \"Cheap Tanks\"\nmod_api = 1\nlicense = \"CC0-1.0\"\n")
	write("broken", "name = \"other\"\nversion = \"1\"\nmod_api = 1\nlicense = \"CC0-1.0\"\n")
	write("plain", "name = \"plain\"\nversion = \"0.1\"\nmod_api = 1\nlicense = \"CC0-1.0\"\n")
	m, err := mod.Read(tanks)
	if err != nil {
		t.Fatal(err)
	}
	w, _ := store.NewGame(cfg)
	w.Mods = []game.ModRef{m.Ref()}
	if err := store.Save(w, cfg); err != nil {
		t.Fatal(err)
	}

	s, err := Read(cfg.DataDir, time.Now())
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(s.Playing) != 1 || s.Playing[0] != (Mod{Name: "cheap-tanks", Display: "Cheap Tanks", Version: "1.2"}) {
		t.Errorf("Playing = %+v", s.Playing)
	}
	if s.FoundErr != nil || len(s.Found) != 3 {
		t.Fatalf("Found = %+v, %v; want three folders", s.Found, s.FoundErr)
	}
	b, c, p := s.Found[0], s.Found[1], s.Found[2]
	if b.Name != "broken" || b.Err == nil || b.Version != "" {
		t.Errorf("broken folder = %+v, want its load error", b)
	}
	if c != (Mod{Name: "cheap-tanks", Display: "Cheap Tanks", Version: "1.2"}) {
		t.Errorf("cheap-tanks = %+v", c)
	}
	if p != (Mod{Name: "plain", Display: "plain", Version: "0.1"}) {
		t.Errorf("plain = %+v", p)
	}
}

// A board with no mods folder and no mods is not an error.
func TestReadWithNoMods(t *testing.T) {
	s, err := Read(leagueBoard(t).DataDir, time.Now())
	if err != nil || len(s.Playing) != 0 || len(s.Found) != 0 || s.FoundErr != nil {
		t.Errorf("no mods: %+v, %+v, %v, %v", s.Playing, s.Found, s.FoundErr, err)
	}
}

func TestCheckModArgs(t *testing.T) {
	got, err := CheckMod.Args("/d", true, "cheap-tanks")
	if err != nil || strings.Join(got, " ") != "-data /d -check-mod cheap-tanks" {
		t.Errorf("-check-mod = %v, %v", got, err)
	}
	if _, err := CheckMod.Args("/d", false, ""); err == nil {
		t.Error("-check-mod ran with no mod named")
	}
}
