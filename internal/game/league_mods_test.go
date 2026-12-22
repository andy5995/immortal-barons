package game

import (
	"crypto/ed25519"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// stubLeagueMods stands in for internal/mod's reader, which the engine cannot
// import, and puts the real loader back when the test ends.
func stubLeagueMods(t *testing.T, fn func([]ModRef, bool) (*Rules, error)) {
	t.Helper()
	old := LoadLeagueMods
	LoadLeagueMods = fn
	t.Cleanup(func() { LoadLeagueMods = old })
}

func leagueResetOrder(t *testing.T, lc *World, board string, rules *Rules, mods []ModRef) Packet {
	t.Helper()
	if err := lc.DeclareLeagueReset("2026-10-01", "", rules, mods); err != nil {
		t.Fatal(err)
	}
	lc.StampOutbox()
	for _, p := range lc.Outbox {
		if p.Reset != nil && (p.ToBoard == "" || p.ToBoard == board) {
			return p
		}
	}
	t.Fatalf("no reset order for %s in the Coordinator's outbox", board)
	return Packet{}
}

// A member applying the Coordinator's order gets the rules and the mod copies
// the order carries, and the reset still clears its old game.
func TestLeagueResetInstallsTheCoordinatorsMods(t *testing.T) {
	lc, m := freezePair(t)
	m.Config.AcceptLeagueScripts = true
	refs := []ModRef{{Name: "cheap-tanks", Version: "1.0", Hash: strings.Repeat("a", 64),
		Files:   map[string]string{"values.toml": "[units.tank]\nbuild_cost = 250\n"},
		Options: map[string]int64{"tank_cost": 250}}}
	called := false
	stubLeagueMods(t, func(got []ModRef, scripts bool) (*Rules, error) {
		called = true
		if !reflect.DeepEqual(got, refs) {
			t.Errorf("the loader got %+v, want the order's %+v", got, refs)
		}
		if !scripts {
			t.Error("the member's AcceptLeagueScripts setting was not passed to the loader")
		}
		r := BaseRules()
		unit := r.Units[Tank]
		unit.Cost = 250
		r.Units[Tank] = unit
		return r, nil
	})
	m.AddHuman("bob", "Bobland")

	m.receive(leagueResetOrder(t, lc, m.Config.BoardID, BaseRules(), refs))

	if !called {
		t.Fatal("the member never asked for the order's mods to be loaded")
	}
	if !reflect.DeepEqual(m.Mods, refs) {
		t.Errorf("the member recorded %+v, want %+v", m.Mods, refs)
	}
	if m.Rules == nil || m.Rules.Units[Tank].Cost != 250 {
		t.Errorf("the member did not play the loaded rules: %+v", m.Rules)
	}
	if len(m.Empires) != 0 || m.StartedDate != "2026-10-01" {
		t.Errorf("the member kept its old game: %d realms, started %q", len(m.Empires), m.StartedDate)
	}
}

// A board that cannot load the order's mods keeps its old game: a reset under
// rules it cannot play would feed a different game into the league.
func TestUnplayableLeagueModsLeaveTheMemberUnreset(t *testing.T) {
	lc, m := freezePair(t)
	refs := []ModRef{{Name: "scarce-tanks", Version: "1.0", Hash: strings.Repeat("b", 64),
		Files: map[string]string{"values.toml": "[units.tank]\nbuild_cost = 900\n"}}}
	stubLeagueMods(t, func([]ModRef, bool) (*Rules, error) {
		return nil, errors.New("this board does not accept scripts")
	})
	m.AddHuman("bob", "Bobland")
	started := m.StartedDate
	m.PendingLeagueReset = &LeagueReset{OnDate: "2026-09-01"} // an older order

	m.receive(leagueResetOrder(t, lc, m.Config.BoardID, BaseRules(), refs))

	if len(m.Empires) != 1 || m.StartedDate != started || len(m.Mods) != 0 {
		t.Errorf("a refused reset changed the member: %d realms, started %q, mods %+v",
			len(m.Empires), m.StartedDate, m.Mods)
	}
	joined := strings.Join(m.SysopNotices, "\n")
	if !strings.Contains(joined, "did not reset") || !strings.Contains(joined, "this board does not accept scripts") {
		t.Errorf("the sysop was not told why the reset was refused: %q", joined)
	}
	if !strings.Contains(joined, "resets on the first planetary run after it can play them") {
		t.Errorf("the sysop was not told the order will be retried: %q", joined)
	}
	if pending := m.PendingLeagueReset; pending == nil || pending.OnDate != "2026-10-01" ||
		!reflect.DeepEqual(pending.Mods, refs) {
		t.Errorf("the refused order was not kept in place of the older one: %+v", pending)
	}
}

// A sysop who makes the mods playable gets the refused order carried out on the
// next planetary run, with the order's rules, mods and date — not a fresh order.
func TestPendingLeagueResetAppliesOnRetry(t *testing.T) {
	lc, m := freezePair(t)
	refs := []ModRef{{Name: "cheap-tanks", Version: "1.0", Hash: strings.Repeat("a", 64),
		Files: map[string]string{"values.toml": "[units.tank]\nbuild_cost = 250\n"}}}
	allowed := false
	called := 0
	stubLeagueMods(t, func(got []ModRef, scripts bool) (*Rules, error) {
		called++
		if !reflect.DeepEqual(got, refs) {
			t.Errorf("the loader got %+v, want the order's %+v", got, refs)
		}
		if scripts != allowed {
			t.Errorf("the loader got scripts=%v, want %v", scripts, allowed)
		}
		if !allowed {
			return nil, errors.New("this board does not accept scripts")
		}
		r := BaseRules()
		unit := r.Units[Tank]
		unit.Cost = 250
		r.Units[Tank] = unit
		return r, nil
	})
	m.AddHuman("bob", "Bobland")

	m.receive(leagueResetOrder(t, lc, m.Config.BoardID, BaseRules(), refs))
	if m.PendingLeagueReset == nil {
		t.Fatal("the refused order was not kept")
	}
	m.Config.AcceptLeagueScripts = true
	allowed = true
	m.SysopNotices = nil // the refusal belongs to the earlier run

	m.RetryPendingLeagueReset()

	if called != 2 {
		t.Errorf("the loader was called %d times, want a refusal and a retry", called)
	}
	if m.PendingLeagueReset != nil {
		t.Errorf("the applied retry left an order pending: %+v", m.PendingLeagueReset)
	}
	if !reflect.DeepEqual(m.Mods, refs) || m.Rules == nil || m.Rules.Units[Tank].Cost != 250 {
		t.Errorf("the retry did not install the order's mods: mods %+v, rules %+v", m.Mods, m.Rules)
	}
	if len(m.Empires) != 0 || m.StartedDate != "2026-10-01" {
		t.Errorf("the retry kept its old game: %d realms, started %q", len(m.Empires), m.StartedDate)
	}
	if len(m.SysopNotices) != 0 {
		t.Errorf("a successful retry reported a fault: %q", m.SysopNotices)
	}
}

// A later order that can be played clears the one that was refused.
func TestAppliedLeagueResetClearsThePendingOrder(t *testing.T) {
	lc, m := freezePair(t)
	m.PendingLeagueReset = &LeagueReset{OnDate: "2026-09-01"}
	stubLeagueMods(t, func([]ModRef, bool) (*Rules, error) { return BaseRules(), nil })

	m.receive(leagueResetOrder(t, lc, m.Config.BoardID, BaseRules(), nil))

	if m.PendingLeagueReset != nil {
		t.Errorf("an applied reset left the older order pending: %+v", m.PendingLeagueReset)
	}
	if m.StartedDate != "2026-10-01" {
		t.Errorf("the new order did not start the game: started %q", m.StartedDate)
	}
}

// A game that ends on its timer starts a fresh one, and the refused order
// still waits for the board to be able to play it.
func TestTimedGameEndKeepsThePendingLeagueReset(t *testing.T) {
	m := NewWorldSeed(DefaultConfig(), 1)
	want := &LeagueReset{OnDate: "2026-10-01"}
	m.PendingLeagueReset = want

	m.endGame()

	if m.PendingLeagueReset != want {
		t.Errorf("the pending order after a game end is %+v, want %+v", m.PendingLeagueReset, want)
	}
}

// A board with no mods still stamps packets with the settings' fingerprint, so
// adding mods to a league does not move the ruleset of a game without them.
func TestWorldFingerprintIncludesMods(t *testing.T) {
	cfg := DefaultConfig()
	cfg.TurnsPerDay = 5
	w := NewWorldSeed(cfg, 1)
	want := w.Config.RulesetFingerprint()
	if got := w.RulesetFingerprint(); got != want {
		t.Errorf("no mods: fingerprint %q, want the config's %q", got, want)
	}
	w.Mods = []ModRef{{Name: "cheap-tanks", Hash: strings.Repeat("a", 64),
		Files: map[string]string{"values.toml": "[units.tank]\nbuild_cost = 250\n"}}}
	if got := w.RulesetFingerprint(); got == want {
		t.Error("a modded board kept the settings' fingerprint")
	}
}

// A frozen board keeps its refused order until the thaw: a reset clears every
// saved field, so retrying it would thaw this board alone.
func TestPendingLeagueResetWaitsForTheThaw(t *testing.T) {
	lc, m := freezePair(t)
	refs := []ModRef{{Name: "scripted", Version: "1.0", Hash: strings.Repeat("c", 64),
		Files: map[string]string{"values.toml": ""}}}
	accept := false
	stubLeagueMods(t, func([]ModRef, bool) (*Rules, error) {
		if !accept {
			return nil, errors.New("this board does not accept scripts")
		}
		return BaseRules(), nil
	})
	m.receive(leagueResetOrder(t, lc, m.Config.BoardID, BaseRules(), refs))
	if m.PendingLeagueReset == nil {
		t.Fatal("the refused order was not kept")
	}
	m.Frozen = true
	accept = true
	m.RetryPendingLeagueReset()
	if m.PendingLeagueReset == nil || !m.Frozen || len(m.Mods) != 0 {
		t.Fatalf("a frozen board retried its order: pending %v, frozen %v, mods %v", m.PendingLeagueReset, m.Frozen, m.Mods)
	}
	m.Frozen = false
	m.RetryPendingLeagueReset()
	if m.PendingLeagueReset != nil || len(m.Mods) != 1 {
		t.Errorf("after the thaw: pending %v, mods %v; want the order applied", m.PendingLeagueReset, m.Mods)
	}
}

// An order refused in one league is discarded once the board is in another:
// carried out there, it would reset the board onto a game nobody plays.
func TestPendingLeagueResetFromAnotherLeagueIsDiscarded(t *testing.T) {
	for _, tc := range []struct {
		name string
		move func(m *World)
	}{
		{"new league number", func(m *World) { m.Config.LeagueNumber++ }},
		{"new Coordinator key", func(m *World) {
			pub, _, err := ed25519.GenerateKey(nil)
			if err != nil {
				t.Fatal(err)
			}
			m.CoordPub = pub
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lc, m := freezePair(t)
			refs := []ModRef{{Name: "scripted", Version: "1.0", Hash: strings.Repeat("c", 64),
				Files: map[string]string{"values.toml": ""}}}
			accept := false
			stubLeagueMods(t, func([]ModRef, bool) (*Rules, error) {
				if !accept {
					return nil, errors.New("this board does not accept scripts")
				}
				return BaseRules(), nil
			})
			m.AddHuman("bob", "Bobland")
			m.receive(leagueResetOrder(t, lc, m.Config.BoardID, BaseRules(), refs))
			if m.PendingLeagueReset == nil {
				t.Fatal("the refused order was not kept")
			}
			tc.move(m)
			accept = true
			m.SysopNotices = nil

			m.RetryPendingLeagueReset()

			if m.PendingLeagueReset != nil || len(m.Empires) != 1 || len(m.Mods) != 0 {
				t.Errorf("an order from the old league was applied or kept: pending %v, %d realms, mods %v",
					m.PendingLeagueReset, len(m.Empires), m.Mods)
			}
			if !strings.Contains(strings.Join(m.SysopNotices, "\n"), "no longer in") {
				t.Errorf("the sysop was not told the order was discarded: %q", m.SysopNotices)
			}
		})
	}
}

// A mod option is part of what a board plays: changing its value gives the
// world a different fingerprint, so a league cannot quietly disagree on it.
func TestModOptionsChangeTheFingerprint(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	w.Mods = []ModRef{{Name: "m", Hash: "h", Options: map[string]int64{"tank_cost": 400}}}
	one := w.RulesetFingerprint()
	w.Mods[0].Options["tank_cost"] = 450
	two := w.RulesetFingerprint()
	if one == two {
		t.Errorf("changing tank_cost left the fingerprint at %s", one)
	}
	w.Mods[0].Options = nil
	if missing := w.RulesetFingerprint(); missing == one || missing == two {
		t.Errorf("a missing option matched a played value: %s", missing)
	}
}

// A board that joined after a modded reset gets the league's mods from the
// order the Coordinator sends when it holds that board's packets, and keeps its
// realms (#402). A league without mods sends nothing that way.
func TestALateBoardInstallsTheLeaguesMods(t *testing.T) {
	lc, m := freezePair(t)
	refs := []ModRef{{Name: "cheap-tanks", Version: "1.0", Hash: strings.Repeat("a", 64),
		Files: map[string]string{"values.toml": "[units.tank]\nbuild_cost = 250\n"}}}
	stubLeagueMods(t, func([]ModRef, bool) (*Rules, error) {
		r := BaseRules()
		unit := r.Units[Tank]
		unit.Cost = 250
		r.Units[Tank] = unit
		return r, nil
	})
	leagueResetOrder(t, lc, m.Config.BoardID, BaseRules(), refs) // never delivered
	lc.Outbox = nil
	lc.ExportLeagueConfig() // joins: takes the game number from the settings broadcast
	lc.StampOutbox()
	m.receive(lc.Outbox[0])
	lc.Outbox = nil
	m.AddHuman("bob", "Bobland")
	if m.LeagueGame != lc.LeagueGame || len(m.Mods) != 0 {
		t.Fatalf("after joining: game %d (want %d), mods %+v", m.LeagueGame, lc.LeagueGame, m.Mods)
	}

	lc.OfferLeagueMods(m.Config.BoardID)
	lc.OfferLeagueMods(m.Config.BoardID) // a second hold in the run: one copy
	if len(lc.Outbox) != 1 || lc.Outbox[0].Reset == nil {
		t.Fatalf("the Coordinator queued %+v; want the reset order once", lc.Outbox)
	}
	lc.StampOutbox()
	m.receive(lc.Outbox[0])

	if !reflect.DeepEqual(m.Mods, refs) || m.Rules == nil || m.Rules.Units[Tank].Cost != 250 {
		t.Errorf("the late board did not take the league's mods: %+v, rules %+v", m.Mods, m.Rules)
	}
	if len(m.Empires) != 1 {
		t.Errorf("installing the mods reset the board: %d realms", len(m.Empires))
	}
	if m.RulesetFingerprint() != lc.RulesetFingerprint() {
		t.Errorf("fingerprints still differ: member %s, Coordinator %s", m.RulesetFingerprint(), lc.RulesetFingerprint())
	}

	plain, _ := freezePair(t)
	leagueResetOrder(t, plain, "BravoBBS", nil, nil)
	plain.Outbox = nil
	plain.OfferLeagueMods("BravoBBS")
	if len(plain.Outbox) != 0 {
		t.Errorf("a league without mods sent %d packets", len(plain.Outbox))
	}
}

// modsOrder has the Coordinator change the league's mods in the game in
// progress and returns the order it queued, as board receives it.
func modsOrder(t *testing.T, lc *World, board string, mods []ModRef) Packet {
	t.Helper()
	lc.Outbox = nil
	if err := lc.DeclareLeagueMods(BaseRules(), mods); err != nil {
		t.Fatal(err)
	}
	lc.StampOutbox()
	for _, p := range lc.Outbox {
		if p.Reset != nil && (p.ToBoard == "" || p.ToBoard == board) {
			return p
		}
	}
	t.Fatalf("no mods order for %s in the Coordinator's outbox", board)
	return Packet{}
}

// refsOf is one mod of the given name, for a test that stubs the reader.
func refsOf(name string) []ModRef {
	return []ModRef{{Name: name, Version: "1.0", Hash: name, Files: map[string]string{"values.toml": ""}}}
}

// modOf names the one mod w plays, "" for none.
func modOf(w *World) string {
	if len(w.Mods) == 0 {
		return ""
	}
	return w.Mods[0].Name
}

// Orders that arrive out of turn leave a board with the newest mods, and one
// game: neither an older change nor the reset that began the game puts back
// what a newer change replaced.
func TestAnOlderLeagueModsOrderNeverUndoesANewerOne(t *testing.T) {
	stubLeagueMods(t, func([]ModRef, bool) (*Rules, error) { return BaseRules(), nil })
	lc, m := freezePair(t)
	reset := leagueResetOrder(t, lc, "BravoBBS", BaseRules(), refsOf("one"))
	two := modsOrder(t, lc, "BravoBBS", refsOf("two"))
	again := modsOrder(t, lc, "BravoBBS", refsOf("one")) // the mods the reset had

	m.receive(reset)
	m.AddHuman("bob", "Bobland")
	m.receive(again)
	m.receive(two)
	if modOf(m) != "one" || len(m.Empires) != 1 {
		t.Errorf("after a late older change: mod %q, %d realms; want one, 1", modOf(m), len(m.Empires))
	}

	_, behind := freezePair(t)
	behind.CoordPub = lc.CoordPub
	hello(lc, behind)
	behind.AddHuman("bob", "Bobland")
	off := modsOrder(t, lc, "BravoBBS", nil)
	behind.receive(off) // missed the reset: carries it out, without its mods
	if modOf(behind) != "" || len(behind.Empires) != 0 || behind.LeagueGame != lc.LeagueGame {
		t.Fatalf("a board behind: mod %q, %d realms, game %d; want none, 0, %d",
			modOf(behind), len(behind.Empires), behind.LeagueGame, lc.LeagueGame)
	}
	behind.AddHuman("ann", "Annland")
	behind.receive(reset)
	if modOf(behind) != "" || len(behind.Empires) != 1 {
		t.Errorf("the reset arriving after it: mod %q, %d realms; want none, 1", modOf(behind), len(behind.Empires))
	}
}

// A board that cannot play a change of the mods keeps its game and its mods,
// ignores an older change it could play, and takes the refused one on its own
// next run once it can.
func TestARefusedLeagueModsOrderIsTriedAgain(t *testing.T) {
	accept := false
	stubLeagueMods(t, func(refs []ModRef, _ bool) (*Rules, error) {
		if refs[0].Name == "scripted" && !accept {
			return nil, errors.New("this board does not accept scripts")
		}
		return BaseRules(), nil
	})
	lc, m := freezePair(t)
	m.receive(leagueResetOrder(t, lc, "BravoBBS", BaseRules(), refsOf("one")))
	m.AddHuman("bob", "Bobland")
	older := modsOrder(t, lc, "BravoBBS", refsOf("two"))
	m.receive(modsOrder(t, lc, "BravoBBS", refsOf("scripted")))
	m.receive(older)
	if modOf(m) != "one" || len(m.Empires) != 1 {
		t.Fatalf("after a refusal: mod %q, %d realms; want one, 1", modOf(m), len(m.Empires))
	}
	if got := strings.Join(m.SysopNotices, "\n"); !strings.Contains(got, "does not accept scripts") {
		t.Errorf("the sysop was not told why: %q", got)
	}
	accept = true
	m.RetryPendingLeagueReset()
	if modOf(m) != "scripted" || len(m.Empires) != 1 || m.PendingLeagueReset != nil {
		t.Errorf("after the retry: mod %q, %d realms, pending %+v; want scripted, 1, none", modOf(m), len(m.Empires), m.PendingLeagueReset)
	}
}

// What the Coordinator sends a board it holds follows a change of the mods,
// turning them all off included, and outlives its own board's end of game.
func TestALateBoardGetsTheLeaguesMods(t *testing.T) {
	stubLeagueMods(t, func([]ModRef, bool) (*Rules, error) { return BaseRules(), nil })
	for _, tc := range []struct {
		name string
		mods []ModRef
	}{{"changed", refsOf("two")}, {"off", nil}} {
		t.Run(tc.name, func(t *testing.T) {
			lc, m := freezePair(t)
			reset := leagueResetOrder(t, lc, "BravoBBS", BaseRules(), refsOf("one"))
			m.receive(reset)
			modsOrder(t, lc, "BravoBBS", tc.mods) // never delivered
			lc.endGame()
			lc.Outbox = nil
			lc.OfferLeagueMods("BravoBBS")
			lc.StampOutbox()
			if len(lc.Outbox) != 1 {
				t.Fatalf("the Coordinator queued %d packets, want its order", len(lc.Outbox))
			}
			m.receive(lc.Outbox[0])
			if modOf(m) != modOf(lc) || m.RulesetFingerprint() != lc.RulesetFingerprint() {
				t.Errorf("the member plays %q, the league %q", modOf(m), modOf(lc))
			}
		})
	}
}

// A board that takes over as Coordinator numbers its first change of the mods
// above the last one, though its own packet numbers are lower.
func TestANewCoordinatorCanChangeTheMods(t *testing.T) {
	stubLeagueMods(t, func([]ModRef, bool) (*Rules, error) { return BaseRules(), nil })
	old, next := freezePair(t)
	old.OutSeq = 900
	reset := leagueResetOrder(t, old, "BravoBBS", BaseRules(), refsOf("one"))
	change := modsOrder(t, old, "BravoBBS", refsOf("two"))
	member := NewWorldSeed(next.Config, 1)
	member.Config.BoardID = "CharlieBBS"
	member.LeagueNodes, member.CoordPub = next.LeagueNodes, next.CoordPub
	for _, w := range []*World{next, member} {
		w.receive(reset)
		w.receive(change)
	}
	next.LeagueNodes = []LeagueNode{{Number: 1, Name: "BravoBBS"}, {Number: 3, Name: "CharlieBBS"}}
	member.LeagueNodes, next.CoordKey = next.LeagueNodes, old.CoordKey
	member.receive(modsOrder(t, next, "CharlieBBS", refsOf("three")))
	if modOf(member) != "three" {
		t.Errorf("the member plays %q after the new Coordinator's change, want three", modOf(member))
	}
}

// A board that takes over as Coordinator can freeze, thaw and reset the league,
// though its own packet numbers are lower than the orders of the one before it.
func TestANewCoordinatorsOrdersAreTaken(t *testing.T) {
	old, next := freezePair(t)
	old.OutSeq = 900
	member := NewWorldSeed(next.Config, 1)
	member.Config.BoardID = "CharlieBBS"
	member.LeagueNodes, member.CoordPub = next.LeagueNodes, next.CoordPub
	for _, p := range []Packet{
		leagueResetOrder(t, old, "BravoBBS", nil, nil),
		declare(t, old, true, "hold", "BravoBBS"),
	} {
		next.receive(p)
		member.receive(p)
	}
	next.LeagueNodes = []LeagueNode{{Number: 1, Name: "BravoBBS"}, {Number: 3, Name: "CharlieBBS"}}
	member.LeagueNodes, next.CoordKey = next.LeagueNodes, old.CoordKey

	thaw := declare(t, next, false, "", "CharlieBBS")
	member.receive(thaw)
	if member.Frozen {
		t.Fatal("the member stayed frozen after the new Coordinator's thaw")
	}
	was := member.LeagueGame
	reset := leagueResetOrder(t, next, "CharlieBBS", nil, nil)
	member.AddHuman("alice", "Alethia")
	member.receive(reset)
	if member.LeagueGame <= was || member.LeagueGame != next.LeagueGame || len(member.Empires) != 0 {
		t.Errorf("after the new Coordinator's reset the member plays game %d with %d realms; want game %d, above %d, with none",
			member.LeagueGame, len(member.Empires), next.LeagueGame, was)
	}
	// A board that has just joined resets for the order's first packet only,
	// which it knows by its number.
	if reset.Seq != reset.Reset.Game {
		t.Errorf("the reset order went out in packet %d for game %d, want one number", reset.Seq, reset.Reset.Game)
	}
}

func TestLeagueModsAreRefusedWhileFrozen(t *testing.T) {
	lc, _ := freezePair(t)
	declare(t, lc, true, "hold", "BravoBBS")
	if err := lc.DeclareLeagueMods(nil, nil); err != ErrLeagueFrozen {
		t.Errorf("err = %v, want ErrLeagueFrozen", err)
	}
}
