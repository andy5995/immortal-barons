package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/mod"
)

func cfgIn(dir string) game.Config {
	c := game.DefaultConfig()
	c.DataDir = dir
	return c
}

func TestLoadMissingReturnsErrNoWorld(t *testing.T) {
	cfg := cfgIn(t.TempDir())
	if _, err := Load(cfg); !errors.Is(err, ErrNoWorld) {
		t.Errorf("Load of a missing world: want ErrNoWorld, got %v", err)
	}
}

// Computer barons were retired in v0.2.0: nothing a sysop can set brings one
// back, so a fresh game opens on an empty planet.
func TestNewGameSeedsNoAI(t *testing.T) {
	cfg := cfgIn(t.TempDir())
	w, _ := NewGame(cfg)
	if len(w.Empires) != 0 {
		t.Errorf("NewGame should seed no empires, got %d", len(w.Empires))
	}
}

// A covert agent in the field outlives the door session that sent it. The whole
// point of queuing an operation for daily maintenance is that the sender hangs
// up in between, so a queue held only in memory would lose the fee, the agent
// and the operation together.
// Loading a world saved before v0.2.0 sweeps its computer barons, and the sweep
// is recorded so a baron seeded afterwards (IB_ADD_AI) is not swept in turn.
// Delete with internal/game/retire_ai.go.
func TestLoadRetiresAIBaronsOnce(t *testing.T) {
	cfg := cfgIn(t.TempDir())
	w := game.NewWorldSeed(cfg, 1)
	w.AddHuman("alice", "Alethia")
	w.AddAIEmpires(3)
	w.AIRetired = false // as a world saved before the retirement comes off disk
	if err := Save(w, cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := Load(cfg)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(got.Empires) != 1 {
		t.Fatalf("load left %d empires, want only the caller's realm", len(got.Empires))
	}

	got.AddAIEmpires(2)
	if err := Save(got, cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	again, err := Load(cfg)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if n := len(again.AIEmpires()); n != 2 {
		t.Errorf("a second load swept barons seeded after the migration: %d left, want 2", n)
	}
}

func TestCovertQueueSurvivesTheSession(t *testing.T) {
	cfg := cfgIn(t.TempDir())
	w := game.NewWorldSeed(cfg, 1)
	a := w.AddHuman("khan", "Khan's Realm")
	d := w.AddHuman("rival", "Rivalia")
	a.Gold, a.Agents, a.Protection = 1_000_000_000, 10, 0
	if _, err := w.Bribery(a, d); err != nil {
		t.Fatal(err)
	}

	if err := Save(w, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := Load(cfg)
	if err != nil {
		t.Fatal(err)
	}

	if len(got.CovertQueue) != 1 {
		t.Fatalf("the queue holds %d records after a reload, want 1", len(got.CovertQueue))
	}
	rec := got.CovertQueue[0]
	if rec.Attacker != "Khan's Realm" || rec.Target != "Rivalia" || rec.Op != game.OpBribery {
		t.Errorf("queued record came back as %+v", rec)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	cfg := cfgIn(t.TempDir())
	w := game.NewWorldSeed(cfg, 1)
	e := w.AddHuman("khan", "Khan's Realm")
	e.Gold = 4242
	e.Events = []game.Event{{Text: "hello"}}
	e.Investments = []game.Investment{{Amount: 1000, Return: 1150, MaturesDay: 5}}
	e.InvestDue, e.InvestShare, e.InvestHeld = 3455, 345, 2000
	e.Debt, e.LoanInstallment = 1175, 117
	w.GameDay = 7
	w.LastMaintDate = "2026-07-03"
	w.InvestRate = 42

	if err := Save(w, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got.GameDay != 7 || got.LastMaintDate != "2026-07-03" {
		t.Errorf("world scalars not preserved: day=%d date=%q", got.GameDay, got.LastMaintDate)
	}
	if got.InvestRate != 42 {
		t.Errorf("InvestRate=%d, want 42", got.InvestRate)
	}
	ge := got.FindByOwner("khan")
	if ge == nil || ge.Gold != 4242 || len(ge.Events) != 1 {
		t.Errorf("empire not preserved: %+v", ge)
	}
	if ge != nil {
		if len(ge.Investments) != 1 {
			t.Fatalf("Investments not preserved: %+v", ge.Investments)
		}
		inv := ge.Investments[0]
		if inv.Amount != 1000 || inv.Return != 1150 || inv.MaturesDay != 5 {
			t.Errorf("Investment fields not preserved: %+v", inv)
		}
		// The day's payout and collection run across door sessions.
		if ge.InvestDue != 3455 || ge.InvestShare != 345 || ge.InvestHeld != 2000 ||
			ge.Debt != 1175 || ge.LoanInstallment != 117 {
			t.Errorf("bank day state not preserved: due=%d share=%d held=%d debt=%d installment=%d",
				ge.InvestDue, ge.InvestShare, ge.InvestHeld, ge.Debt, ge.LoanInstallment)
		}
	}
}

func TestLoadMigratesPreRegionTypesSave(t *testing.T) {
	cfg := cfgIn(t.TempDir())
	w := game.NewWorldSeed(cfg, 1)
	e := w.AddHuman("khan", "Khan's Realm")
	e.Regions = game.RegionMix{} // simulate a save written before region types

	if err := Save(w, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ge := got.FindByOwner("khan")
	if ge == nil {
		t.Fatal("empire not found after load")
	}
	if ge.Regions.Total() != ge.Land {
		t.Errorf("Regions.Total()=%d, Land=%d: migration did not run", ge.Regions.Total(), ge.Land)
	}
	if ge.Land != 15 {
		t.Errorf("Land=%d, want 15", ge.Land)
	}
}

// A realm driven to 0 popular support or 0 morale stays there across a save
// and reload. A load-time repair used to read 0 as "saved before the field
// existed" and restore 100 on every reload, undoing the loss almost at once;
// both fields predate the first release, so no save needs that repair.
func TestZeroSupportAndMoraleSurviveReload(t *testing.T) {
	cfg := cfgIn(t.TempDir())
	w := game.NewWorldSeed(cfg, 1)
	e := w.AddHuman("khan", "Khan's Realm")
	e.Support, e.Morale = 0, 0

	if err := Save(w, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ge := got.FindByOwner("khan")
	if ge == nil {
		t.Fatal("empire not found after load")
	}
	if ge.Support != 0 || ge.Morale != 0 {
		t.Errorf("after reload support %d, morale %d; want both still 0", ge.Support, ge.Morale)
	}
}

func TestSaveIsAtomic(t *testing.T) {
	cfg := cfgIn(t.TempDir())
	w := game.NewWorldSeed(cfg, 1)
	if err := Save(w, cfg); err != nil {
		t.Fatal(err)
	}
	// no leftover temp file
	if _, err := os.Stat(filepath.Join(cfg.DataDir, "world.json.tmp")); !os.IsNotExist(err) {
		t.Error("temp file should not remain after save")
	}

	// The atomicity claim itself: block the temp path with a directory so the
	// staging write fails, and demand Save errors while the existing world.json
	// keeps its previous bytes. A Save rewriting world.json in place (no temp
	// file at all) would pass the leftover check above but truncate the world
	// here.
	before, err := os.ReadFile(filepath.Join(cfg.DataDir, "world.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(cfg.DataDir, "world.json.tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	w.GameDay = 99
	if err := Save(w, cfg); err == nil {
		t.Error("Save with a blocked temp path should fail")
	}
	after, err := os.ReadFile(filepath.Join(cfg.DataDir, "world.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Error("a failed Save must leave the previous world.json untouched")
	}
}

// fillValue sets every exported field of a struct (recursively) to a non-zero
// value, so the round-trip test below can detect a field silently dropped from
// serialization — it would come back as its zero value. A type that contains
// itself (game.Msg) is filled one level deep, or the walk would never end.
func fillValue(v reflect.Value) { fillOnPath(v, map[reflect.Type]bool{}) }

func fillOnPath(v reflect.Value, path map[reflect.Type]bool) {
	fillValue := func(v reflect.Value) { fillOnPath(v, path) }
	// Raw JSON has to stay JSON: a byte slice of 7s is not, and the save fails.
	if v.Type() == reflect.TypeOf(json.RawMessage(nil)) {
		v.SetBytes([]byte(`{"x":7}`))
		return
	}
	switch v.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(7)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(7)
	case reflect.Bool:
		v.SetBool(true)
	case reflect.String:
		if v.String() == "" {
			v.SetString("x")
		}
	case reflect.Float32, reflect.Float64:
		v.SetFloat(7)
	case reflect.Slice:
		if v.Len() > 0 { // keep structure the world already has (e.g. Empires)
			for i := 0; i < v.Len(); i++ {
				fillValue(v.Index(i))
			}
			return
		}
		el := reflect.New(v.Type().Elem()).Elem()
		if el.Kind() == reflect.Pointer {
			el.Set(reflect.New(el.Type().Elem()))
		}
		fillValue(el)
		v.Set(reflect.Append(reflect.MakeSlice(v.Type(), 0, 1), el))
	case reflect.Map:
		m := reflect.MakeMap(v.Type())
		mv := reflect.New(v.Type().Elem()).Elem()
		fillValue(mv)
		mk := reflect.New(v.Type().Key()).Elem()
		fillValue(mk)
		m.SetMapIndex(mk, mv)
		v.Set(m)
	case reflect.Array:
		for i := 0; i < v.Len(); i++ {
			fillValue(v.Index(i))
		}
	case reflect.Struct:
		if path[v.Type()] {
			return
		}
		path[v.Type()] = true
		defer delete(path, v.Type())
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				fillValue(v.Field(i))
			}
		}
	case reflect.Pointer:
		// A nil pointer field would round-trip as nil and read as "lost", so
		// allocate one and fill it — that is what actually exercises the save.
		if v.IsNil() {
			v.Set(reflect.New(v.Type().Elem()))
		}
		fillValue(v.Elem())
	}
}

// zeroFields returns the dotted names of exported serialized fields (json:"-"
// excluded) that are zero after a round trip.
func zeroFields(prefix string, v reflect.Value) []string {
	var out []string
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() || strings.HasPrefix(f.Tag.Get("json"), "-") {
			continue
		}
		fv := v.Field(i)
		name := prefix + f.Name
		if fv.Kind() == reflect.Struct {
			out = append(out, zeroFields(name+".", fv)...)
			continue
		}
		if fv.IsZero() {
			out = append(out, name)
		}
	}
	return out
}

// TestSaveLoadRoundTripAllFields fills EVERY serialized World and Empire field
// with a non-zero value, saves, loads, and demands each one comes back
// non-zero. The narrow round-trip test above checks a handful of fields; this
// one catches a load-path or repair/migration step clobbering a persisted
// field, and structure lost from slices and maps. What it CANNOT catch is a
// json tag change — the same tag drives both save and load, so a rename or an
// added "-" round-trips consistently; the frozen fixture in
// TestLoadFrozenV003Fixture is the guard for that.
func TestSaveLoadRoundTripAllFields(t *testing.T) {
	cfg := cfgIn(t.TempDir())
	w := game.NewWorldSeed(cfg, 1)
	e := w.AddHuman("khan", "Khan's Realm")
	fillValue(reflect.ValueOf(e).Elem())
	fillValue(reflect.ValueOf(w).Elem())
	// Load verifies the mods a world records against their folders, so the
	// filled reference has to name a real one.
	writeTestMod(t, cfg.DataDir, "x", "")
	_, refs, err := mod.Resolve(cfg.DataDir, []string{"x"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	w.Mods = refs
	e.Land = e.Regions.Total() // EnsureRegions reconciles the mix against Land on load
	// SDI is likewise derived on load, from SDIFunding — which needs a value big
	// enough to show as at least 1%, or the derived field reads as lost.
	e.SDIFunding = 10_000_000
	e.SDI = game.SDIStrength(e.SDIFunding, e.Land)

	// Legacy fields a migration deliberately nils on load — zero after a round
	// trip is their correct state, not a loss. EnsureTreaties nils the first two,
	// EnsureIncoming the third (into World.Incoming).
	migrated := map[string]bool{
		"World.Alliances":       true,
		"Empire.AllianceOffers": true,
		"World.IncomingOne":     true,
		// Rewritten on load to the shift THIS run is under, which is none in a
		// test — it records the clock the save was written by, not a value that
		// travels with it.
		"World.ClockOffset": true,
	}

	if err := Save(w, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := Load(cfg)
	if err != nil {
		t.Fatal(err)
	}

	if zeros := drop(zeroFields("World.", reflect.ValueOf(got).Elem()), migrated); len(zeros) > 0 {
		t.Errorf("world fields lost in the round trip: %v", zeros)
	}
	ge := got.FindByOwner("khan")
	if ge == nil {
		t.Fatal("empire lost entirely")
	}
	if zeros := drop(zeroFields("Empire.", reflect.ValueOf(ge).Elem()), migrated); len(zeros) > 0 {
		t.Errorf("empire fields lost in the round trip: %v", zeros)
	}
}

// A refused reset order has to survive the save: the packet ledger will not
// deliver it again, so world.json is the only place it waits for the next run.
func TestPendingLeagueResetSurvivesSave(t *testing.T) {
	cfg := cfgIn(t.TempDir())
	w := game.NewWorldSeed(cfg, 1)
	want := &game.LeagueReset{
		OnDate: "2026-10-01", Announced: "A new game",
		Mods: []game.ModRef{{Name: "cheap-tanks", Version: "1.0", Hash: strings.Repeat("a", 64)}},
	}
	w.PendingLeagueReset = want

	if err := Save(w, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.PendingLeagueReset, want) {
		t.Errorf("the pending order came back as %+v, want %+v", got.PendingLeagueReset, want)
	}
}

// drop filters names present in skip.
func drop(names []string, skip map[string]bool) []string {
	var out []string
	for _, n := range names {
		if !skip[n] {
			out = append(out, n)
		}
	}
	return out
}

// TestLoadFrozenV002Fixture pins the shape BEFORE v0.0.3, where mail was a list
// of bare strings. be48fb2 gave the field a struct element type with no way back,
// so a board that had not reset since v0.0.2 could not load its world at all —
// and neither could -reset, which reads the world before wiping it. Same rule as
// the v0.0.3 fixture: fix the loader, never the fixture.
func TestLoadFrozenV002Fixture(t *testing.T) {
	cfg := cfgIn(t.TempDir())
	fixture, err := os.ReadFile("testdata/world-v0.0.2.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg.DataDir, "world.json"), fixture, 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	e := got.FindByOwner("khan")
	if e == nil {
		t.Fatal("empire from the old save not found")
	}
	if len(e.Mail) != 2 {
		t.Fatalf("want 2 messages from the old save, got %d", len(e.Mail))
	}
	if e.Mail[0].Body != "Meet me at the border." || e.Mail[1].Body != "Your realm is next." {
		t.Errorf("legacy string mail must decode as the body, got %+v", e.Mail)
	}
	if e.Mail[0].From != "" || e.Mail[0].When != "" {
		t.Errorf("legacy mail carries no sender or stamp, got %+v", e.Mail[0])
	}
}

// TestLoadFrozenV003Fixture loads a world.json FROZEN at the v0.0.3 shape —
// committed bytes, not one this test wrote — so a JSON key rename breaks it
// even though save and load share the tag and every same-marshaller round trip
// stays green. It pins the load-bearing legacy aliases: the "Bulletin" key
// (NewsToday's tag exists solely for old saves), Events as bare strings
// (pre-timestamp saves), and the owner-handle market keys
// TestOwnerKeyedMarketMigratesToRealmNames reads. Editing the fixture to make
// this pass means breaking every real pre-existing world.json — don't.
func TestLoadFrozenV003Fixture(t *testing.T) {
	cfg := cfgIn(t.TempDir())
	fixture, err := os.ReadFile("testdata/world-v0.0.3.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg.DataDir, "world.json"), fixture, 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	// A key the fixture does not carry must come up with the FRESH GAME's value,
	// not zero: that inheritance is how every save-format migration here works,
	// and Prices is the one where losing it is silent and expensive — curPrice
	// falls back to base when a realm's own walk is unseeded, so a zeroed table
	// hands out free units rather than erroring.
	if got.Prices.Trooper == 0 || got.Prices.Land == 0 {
		t.Errorf("the fixture came back with no prices (%+v); an absent key must inherit the fresh default", got.Prices)
	}
	// The fixture's rate, 12, is in the whole percents that release used; loading
	// converts it to tenths. There is no band to hold it in since the drift was
	// read from the binary.
	if got.GameDay != 7 || got.InvestRate != 120 {
		t.Errorf("world scalars: day=%d rate=%d, want 7 and 120", got.GameDay, got.InvestRate)
	}
	// The fixture carries computer barons, and loading it retires them, which
	// files a line each — so this checks the legacy line is FIRST, not alone.
	// Once internal/game/retire_ai.go goes, the length check can come back.
	if len(got.NewsToday) == 0 || got.NewsToday[0].Text != "A bulletin line from an old save" {
		t.Errorf(`the legacy "Bulletin" key must load into NewsToday, got %v`, got.NewsToday)
	}
	e := got.FindByOwner("khan")
	if e == nil {
		t.Fatal("empire from the old save not found")
	}
	if e.Gold != 4242 || e.Bank != 900 || e.Land != 15 || e.Regions.Mountain != 5 {
		t.Errorf("empire fields: %+v", e)
	}
	if len(e.Events) != 1 || e.Events[0].Text != "A dragon attacked your regions." {
		t.Errorf("legacy string events must decode with their text, got %v", e.Events)
	}
	if !e.Events[0].When.IsZero() {
		t.Errorf("legacy events carry no stamp, got %v", e.Events[0].When)
	}
	if e.Support != 0 {
		t.Errorf("the save's Support 0 must load as 0, got %d", e.Support)
	}
	// The fixture predates permanent slots (#144). Every realm must come back
	// with a distinct one in 1..25, in the saved order — that order is the one
	// its players' letters were drawn from, so it is the one that keeps them.
	seen := map[int]bool{}
	for i, e := range got.Empires {
		if e.Slot != i+1 {
			t.Errorf("realm %q backfilled to slot %d, want %d (its place in the old save)", e.Name, e.Slot, i+1)
		}
		if seen[e.Slot] {
			t.Errorf("slot %d is held by two realms", e.Slot)
		}
		seen[e.Slot] = true
	}
	if got := e.Letter(); got != "A" {
		t.Errorf("the old save's first realm is lettered %q, want A", got)
	}
}

// The frozen v0.0.3 fixture's market is keyed the way every save before the
// realm-name key wrote one — by owner handle. Nothing carries those rows over,
// since no released version's market had been traded on, but they must not
// arrive as ownerless stock either: a row with no realm still loads, and the
// market counts every row whatever it is keyed on, so the goods would be
// purchasable from a seller who does not exist.
func TestPreNameKeyedMarketRowsAreDropped(t *testing.T) {
	cfg := cfgIn(t.TempDir())
	fixture, err := os.ReadFile("testdata/world-v0.0.3.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg.DataDir, "world.json"), fixture, 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := Load(cfg)
	if err != nil {
		t.Fatal(err)
	}

	for _, l := range got.Market {
		if l.Realm == "" {
			t.Errorf("a listing with no realm survived the load: %+v", l)
		}
	}
	for _, good := range []string{"Tank", "Trooper", "Jet"} {
		if n := got.MarketTotalForSale(good); n != 0 {
			t.Errorf("%d %s of the old handle-keyed market are still on the shelf", n, good)
		}
	}
}

// A save that predates per-realm preferences carries them on the world,
// or — like the frozen v0.0.3 fixture — does not carry them at all. Either way
// every realm in it must come out of the load with a usable set, because a zero
// Prefs would silently turn Auto-Pay and Auto-Feed off for players who never
// asked for that.
func TestPreferencesMigrateOntoEveryRealm(t *testing.T) {
	cfg := cfgIn(t.TempDir())
	fixture, err := os.ReadFile("testdata/world-v0.0.3.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg.DataDir, "world.json"), fixture, 0o644); err != nil {
		t.Fatal(err)
	}

	w, err := Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Empires) == 0 {
		t.Fatal("fixture has no empires to migrate")
	}
	for _, e := range w.Empires {
		if got, want := e.Prefs, game.DefaultPrefs(); got != want {
			t.Errorf("%s: prefs = %+v, want the defaults %+v", e.Name, got, want)
		}
	}
}

// The save file decides what the world holds, and a load must not leave behind
// anything it does not mention. Both load paths unmarshal into a world that
// already has content, and encoding/json leaves a field alone when the key is
// absent — so every `omitempty` collection another node emptied would otherwise
// survive, and the next write would persist it back. That is a weapon whose
// siege has ended running again, a stale threat counting down, a battle in the
// world report that nobody fought.
func TestReloadForgetsWhatAnotherNodeRemoved(t *testing.T) {
	cfg := cfgIn(t.TempDir())
	w := game.NewWorld(cfg)
	if err := Save(w, cfg); err != nil {
		t.Fatal(err)
	}
	fs := NewFileStore(w, cfg)

	// This node is holding things the file on disk does not have.
	w.Incoming = []*game.Annihilator{{Creator: "xbit", Launched: true, DaysLeft: 3}}
	w.AnnihilatorDone = map[string]string{"xbit": "stale"}
	w.Threats = []game.Threat{{FromBoard: "xbit"}}
	w.Battles = []game.BattleLogEntry{{}}

	if err := fs.reload(); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		n    int
	}{
		{"Incoming", len(w.Incoming)},
		{"AnnihilatorDone", len(w.AnnihilatorDone)},
		{"Threats", len(w.Threats)},
		{"Battles", len(w.Battles)},
	} {
		if c.n != 0 {
			t.Errorf("reload kept %d stale %s the save does not mention", c.n, c.name)
		}
	}
}
