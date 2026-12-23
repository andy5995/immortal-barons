package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/andy5995/immortal-barons/internal/game"
)

func TestLoadConfig_MissingFile_ReturnsDefaults(t *testing.T) {
	dir := t.TempDir()

	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}

	want := game.DefaultConfig()
	want.DataDir = dir
	if !reflect.DeepEqual(cfg, want) {
		t.Errorf("LoadConfig(%q) = %+v, want %+v", dir, cfg, want)
	}
}

func TestSaveConfig_LoadConfig_RoundTrip(t *testing.T) {
	dir := t.TempDir()

	// Fill EVERY field non-default (same helper as the world round trip), so a
	// Config field that stops serializing cannot hide by round-tripping as the
	// default the test happened not to change.
	cfg := game.DefaultConfig()
	fillValue(reflect.ValueOf(&cfg).Elem())
	cfg.DataDir = dir
	cfg.TurnsPerDay = 15
	cfg.GameLength = 30
	cfg.StartingRegions = 1000 // LoadConfig clamps it, and fillValue's 7 is below the floor

	if err := SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	got, err := LoadConfig(dir)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	// One field must NOT survive, and this is where that is proved: the
	// -dupe-check testing switch is kept off disk by `json:"-"`, so a run using
	// it cannot leave the league's Dupe Checking rule changed behind it. Every
	// other field is still held to the round trip below.
	if got.DupeCheckOverride != nil {
		t.Error("DupeCheckOverride reached config.json; a -dupe-check run would change the saved rule")
	}
	cfg.DupeCheckOverride = nil
	// Nor do the settings that name this board: they belong to bbs.cfg, which
	// SaveConfig must leave alone (#152). Their round trip is
	// TestBoardConfigRoundTrip's.
	cfg.BoardID, cfg.InboundDir, cfg.OutboundDir = got.BoardID, got.InboundDir, got.OutboundDir
	cfg.LeagueNumber, cfg.OutboundDirs = got.LeagueNumber, got.OutboundDirs
	cfg.BulletinDir, cfg.BBSName = got.BulletinDir, got.BBSName
	cfg.BoardURL, cfg.BulletinURL = got.BoardURL, got.BulletinURL
	cfg.OnFault, cfg.HeldPacketDays = got.OnFault, got.HeldPacketDays
	cfg.AcceptLeagueScripts = got.AcceptLeagueScripts
	if !reflect.DeepEqual(got, cfg) {
		t.Errorf("round trip = %+v, want %+v", got, cfg)
	}
	if got.DataDir != dir {
		t.Errorf("DataDir = %q, want %q", got.DataDir, dir)
	}
}

func TestLoadConfig_PartialFile_KeepsDefaultsForMissingFields(t *testing.T) {
	dir := t.TempDir()

	partial, err := json.Marshal(map[string]int{"TurnsPerDay": 20})
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), partial, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	got, err := LoadConfig(dir)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}

	want := game.DefaultConfig()
	want.DataDir = dir
	want.TurnsPerDay = 20

	if !reflect.DeepEqual(got, want) {
		t.Errorf("LoadConfig(partial) = %+v, want %+v", got, want)
	}
}

// A 0 saved when it meant never becomes the default wait (#390).
func TestLoadConfigReadsZeroLostForcesDaysAsTheDefault(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(configPath(dir), []byte(`{"LostForcesDays": 0}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.LostForcesDays != 3 {
		t.Errorf("LostForcesDays = %d, want 3", cfg.LostForcesDays)
	}
}

// A config written before the packet directories became data-relative still
// points at the right place: the old default is migrated, a custom path is not.
func TestLoadConfigMigratesOldPacketDirDefaults(t *testing.T) {
	dir := t.TempDir()
	body := `{"InboundDir":"./data/inbound","OutboundDir":"/var/spool/out"}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.InboundDir != "inbound" {
		t.Errorf("InboundDir = %q, want the new default %q", cfg.InboundDir, "inbound")
	}
	if cfg.OutboundDir != "/var/spool/out" {
		t.Errorf("a custom OutboundDir should be left alone, got %q", cfg.OutboundDir)
	}
}

// The three league-policy switches added after v0.0.4 default ON (Local Attack
// Scoring off, as BRE ships it). A bool absent from an older config.json must
// keep that default, not decode as false — a plain zero value here would
// silently disable local combat on every board that upgrades.
func TestLoadConfig_OlderFileKeepsTheLeaguePolicyDefaults(t *testing.T) {
	dir := t.TempDir()
	// A config.json written before the fields existed: real keys, none of them.
	older := `{"TurnsPerDay":10,"ProtectionTurns":15,"MaxPlayers":25,"BombingOps":true}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(older), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	got, err := LoadConfig(dir)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if !got.LocalAttacks {
		t.Error("LocalAttacks decoded false from a config that never named it")
	}
	if !got.DupeChecking {
		t.Error("DupeChecking decoded false from a config that never named it")
	}
	if got.LocalAttackScoring {
		t.Error("LocalAttackScoring should default off, as BRE ships it")
	}
}

// A config.json written before the S3-Sabre setting took the original's
// encoding carries the old key, whose 0 meant User Select and now means
// None/Disabled. Reading it under the new numbering would have switched the
// weapon off on every upgraded board, so the loader maps it across.
func TestLegacySabreHandlingIsMigrated(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.json"),
		[]byte(`{"SlappenheimerHandling":0}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SabreHandling != game.SabreUserSelect {
		t.Errorf("legacy 0 loaded as %v, want User Select", cfg.SabreHandling)
	}
}

// A file carrying the new key is current, so a stale legacy key beside it is
// ignored rather than allowed to overwrite the real setting.
func TestNewSabreKeyWinsOverTheLegacyOne(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.json"),
		[]byte(`{"SabreHandling":3,"SabreConstantDial":4,"SlappenheimerHandling":0}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SabreHandling != game.SabreConstant || cfg.SabreConstantDial != 4 {
		t.Errorf("SabreHandling = %v dial %d, want Constant dial 4", cfg.SabreHandling, cfg.SabreConstantDial)
	}
}
