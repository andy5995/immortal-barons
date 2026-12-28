package play

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/store"
)

// startedOn is the start date the tests below give their games, so the header
// line they look for names a date nothing else on the screen does.
const startedOn = "2026-06-01"

// setStarted stamps the saved world with startedOn.
func setStarted(t *testing.T, cfg game.Config) {
	t.Helper()
	editWorld(t, cfg, func(w *game.World) { w.StartedDate = startedOn })
}

// assertHeaderBefore checks that a caller turned away was shown the opening
// menu's header, the build and the start date, once and ahead of the reason.
func assertHeaderBefore(t *testing.T, out, reason string) {
	t.Helper()
	plain := stripANSI(out)
	at := strings.Index(plain, reason)
	if at < 0 {
		t.Fatalf("the refusal %q never appeared:\n%s", reason, plain)
	}
	version := strings.Index(plain, game.NameVersion())
	started := strings.Index(plain, "Game started on "+startedOn)
	switch {
	case version < 0 || started < 0:
		t.Errorf("the header is missing (version at %d, start date at %d):\n%s", version, started, plain)
	case version > started || started > at:
		t.Errorf("want version(%d), then start date(%d), then the refusal(%d):\n%s", version, started, at, plain)
	}
	if n := strings.Count(plain, game.NameVersion()); n != 1 {
		t.Errorf("the version is shown %d times, want once:\n%s", n, plain)
	}
}

// The realm is open on another node.
func TestBusyRefusalShowsTheHeader(t *testing.T) {
	cfg := cfgIn(t.TempDir())
	setStarted(t, cfg)
	held, err := lockRealm(cfg, Identity{Handle: "Khan"})
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	f := &fakeSession{keys: []rune(" ")}
	if reason, err := Run(f, Identity{Handle: "Khan"}, cfg, "2026-07-03"); err != nil || reason != "busy" {
		t.Fatalf("reason %q, err %v; want busy", reason, err)
	}
	assertHeaderBefore(t, f.out.String(), "already being played elsewhere")
}

// The Coordinator has frozen the league.
func TestFrozenRefusalShowsTheHeader(t *testing.T) {
	cfg := cfgIn(t.TempDir())
	editWorld(t, cfg, func(w *game.World) {
		w.StartedDate = startedOn
		w.Frozen = true
	})
	f := &fakeSession{keys: []rune("  ")}
	if reason, err := Run(f, Identity{Handle: "Khan"}, cfg, "2026-07-03"); err != nil || reason != "frozen" {
		t.Fatalf("reason %q, err %v; want frozen", reason, err)
	}
	assertHeaderBefore(t, f.out.String(), "The league is paused")
}

// The league's duplicate check has locked the caller's realm.
func TestDupeLockRefusalShowsTheHeader(t *testing.T) {
	cfg := leagueCfgIn(t)
	if _, err := Run(&fakeSession{keys: onboardKeys("Khanate")}, Identity{Handle: "Khan"}, cfg, "2026-07-03"); err != nil {
		t.Fatal(err)
	}
	editWorld(t, cfg, func(w *game.World) {
		lockToBravo(w)
		w.StartedDate = startedOn
	})
	f := &fakeSession{keys: []rune{' ', 'n', ' '}}
	if reason, err := Run(f, Identity{Handle: "Khan"}, cfg, "2026-07-03"); err != nil || reason != "dupe" {
		t.Fatalf("reason %q, err %v; want dupe", reason, err)
	}
	assertHeaderBefore(t, f.out.String(), "You are also playing on Bravo")
}

// The caller's realm fell today.
func TestDeadTodayRefusalShowsTheHeader(t *testing.T) {
	cfg := cfgIn(t.TempDir())
	if _, err := Run(&fakeSession{keys: onboardKeys("Khanate")}, Identity{Handle: "Khan"}, cfg, "2026-07-03"); err != nil {
		t.Fatal(err)
	}
	markDead(t, cfg, "khan", 5, 5)
	setStarted(t, cfg)
	f := &fakeSession{keys: []rune(" 0")}
	if reason, err := Run(f, Identity{Handle: "Khan"}, cfg, "2026-07-03"); err != nil || reason != "dead" {
		t.Fatalf("reason %q, err %v; want dead", reason, err)
	}
	assertHeaderBefore(t, f.out.String(), "Return on a later day")
}

// The join cutoff has passed.
func TestJoinCutoffRefusalShowsTheHeader(t *testing.T) {
	cfg := cfgIn(t.TempDir())
	cfg.JoinDate = "2026-07-01"
	setStarted(t, cfg)
	f := &fakeSession{keys: []rune("  ")}
	if reason, err := Run(f, Identity{Handle: "Late"}, cfg, "2026-07-03"); err != nil || reason != "closed" {
		t.Fatalf("reason %q, err %v; want closed", reason, err)
	}
	assertHeaderBefore(t, f.out.String(), "closed to new barons")
}

// Another board in the league already lists the caller.
func TestDupeElsewhereRefusalShowsTheHeader(t *testing.T) {
	cfg := leagueCfgIn(t)
	editWorld(t, cfg, func(w *game.World) {
		w.ImportBoard(game.RemoteBoard{BoardID: "Bravo", Scores: bravoScores(cfg)})
		w.StartedDate = startedOn
	})
	f := &fakeSession{keys: onboardKeys("Khanate")}
	if reason, err := Run(f, Identity{Handle: "Khan"}, cfg, "2026-07-03"); err != nil || reason != "closed" {
		t.Fatalf("reason %q, err %v; want closed", reason, err)
	}
	assertHeaderBefore(t, f.out.String(), "already playing on Bravo")
}

// fillPlanet gives every slot on the planet a realm.
func fillPlanet(t *testing.T, w *game.World) {
	t.Helper()
	for i := 0; i < 25; i++ {
		if e := w.AddHuman(string(rune('a'+i)), "Realm"+string(rune('A'+i))); e == nil {
			t.Fatalf("realm %d of 25 was refused a slot", i+1)
		}
	}
}

// The planet is full when the caller arrives.
func TestFullPlanetRefusalShowsTheHeader(t *testing.T) {
	cfg := cfgIn(t.TempDir())
	editWorld(t, cfg, func(w *game.World) {
		fillPlanet(t, w)
		w.StartedDate = startedOn
	})
	f := &fakeSession{keys: onboardKeys("Surplusia")}
	if reason, err := Run(f, Identity{Handle: "Surplus"}, cfg, "2026-07-03"); err != nil || reason != "closed" {
		t.Fatalf("reason %q, err %v; want closed", reason, err)
	}
	assertHeaderBefore(t, f.out.String(), "All 25 realms of this planet are held")
}

// hookSession is fakeSession calling hook once, just before it hands over the
// key at index at.
type hookSession struct {
	fakeSession
	at   int
	hook func()
}

func (h *hookSession) ReadKey() (rune, error) {
	if h.pos == h.at && h.hook != nil {
		h.hook()
		h.hook = nil
	}
	return h.fakeSession.ReadKey()
}

// The planet fills while the caller is naming a realm: the check made under
// the lock that would found it turns them away.
func TestPlanetFillingDuringNamingShowsTheHeader(t *testing.T) {
	cfg := cfgIn(t.TempDir())
	setStarted(t, cfg)
	keys := onboardKeys("Surplusia")
	f := &hookSession{fakeSession: fakeSession{keys: keys}, at: len(keys) - 2} // as the name is confirmed
	f.hook = func() { editWorld(t, cfg, func(w *game.World) { fillPlanet(t, w) }) }
	if reason, err := Run(f, Identity{Handle: "Surplus"}, cfg, "2026-07-03"); err != nil || reason != "closed" {
		t.Fatalf("reason %q, err %v; want closed\n%s", reason, err, stripANSI(f.out.String()))
	}
	if !strings.Contains(f.out.String(), "Name your Realm") {
		t.Fatalf("never reached the naming prompt:\n%s", stripANSI(f.out.String()))
	}
	assertHeaderBefore(t, f.out.String(), "All 25 realms of this planet are held")
}

// A session lock that cannot be taken for a reason other than another node
// holding it ends the login with an error, after the header.
func TestLockFailureShowsTheHeader(t *testing.T) {
	cfg := cfgIn(t.TempDir())
	setStarted(t, cfg)
	if err := os.WriteFile(filepath.Join(cfg.DataDir, "sessions"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	f := &fakeSession{keys: []rune(" ")}
	if _, err := Run(f, Identity{Handle: "Khan"}, cfg, "2026-07-03"); err == nil {
		t.Fatal("a session lock that cannot be made did not end the login with an error")
	}
	plain := stripANSI(f.out.String())
	if strings.Count(plain, game.NameVersion()) != 1 || !strings.Contains(plain, "Game started on "+startedOn) {
		t.Errorf("want the header once, with the start date:\n%s", plain)
	}
}

// A world that cannot be read still shows which build is running, and no
// start date, since there is none to read.
func TestUnreadableWorldShowsTheVersion(t *testing.T) {
	cfg := cfgIn(t.TempDir())
	matches, _ := filepath.Glob(filepath.Join(cfg.DataDir, "world*.json"))
	if len(matches) == 0 {
		t.Fatal("no world file to spoil")
	}
	for _, m := range matches {
		if err := os.WriteFile(m, []byte("{not json"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f := &fakeSession{keys: []rune(" ")}
	if _, err := Run(f, Identity{Handle: "Khan"}, cfg, "2026-07-03"); err == nil {
		t.Fatal("an unreadable world did not end the login with an error")
	}
	plain := stripANSI(f.out.String())
	if strings.Count(plain, game.NameVersion()) != 1 {
		t.Errorf("want the version once:\n%s", plain)
	}
	if strings.Contains(plain, "Game started on") {
		t.Errorf("a start date was shown for a world that could not be read:\n%s", plain)
	}
	if _, err := store.Load(cfg); err == nil {
		t.Fatal("the world was readable after all")
	}
}

// A caller who gets in sees the header once, on the opening menu, and not a
// second time ahead of it.
func TestEnteringShowsTheHeaderOnce(t *testing.T) {
	cfg := cfgIn(t.TempDir())
	if _, err := Run(&fakeSession{keys: onboardKeys("Khanate")}, Identity{Handle: "Khan"}, cfg, "2026-07-03"); err != nil {
		t.Fatal(err)
	}
	setStarted(t, cfg)
	f := &fakeSession{keys: []rune(" 0")}
	if reason, err := Run(f, Identity{Handle: "Khan"}, cfg, "2026-07-03"); err != nil || reason != "quit" {
		t.Fatalf("reason %q, err %v; want quit", reason, err)
	}
	plain := stripANSI(f.out.String())
	if !strings.Contains(plain, "Today's News") {
		t.Fatalf("never reached the opening menu:\n%s", plain)
	}
	if n := strings.Count(plain, game.NameVersion()); n != 1 {
		t.Errorf("the version is shown %d times on the way in, want once:\n%s", n, plain)
	}
	if n := strings.Count(plain, "Game started on "+startedOn); n != 1 {
		t.Errorf("the start date is shown %d times, want once:\n%s", n, plain)
	}
}
