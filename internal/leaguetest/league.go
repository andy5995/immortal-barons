// Package leaguetest builds a multi-board inter-BBS league inside a test.
//
// Every board gets its own data directory under t.TempDir(), a config with
// IBBS on, a shared roster (ibnodes.dat) with signing keys, and is driven
// through the real store: Load, DailyMaintenance, store.RunPlanetary, Save.
// The packet ledger (packet-ledger.json) is therefore exercised exactly as a
// door exercises it. Nothing about the boards is committed.
//
// The only fake part is the mailer between boards (mailer.go): a plain file
// drop that moves each packet from the sender's outbound directory to the
// receiver's inbound one, with knobs to lose, delay, reorder or misroute
// packets. The FTN transport is not involved.
//
// Time is explicit. A board's clock is the date string handed to
// DailyMaintenance, so Day() advances every board one game day and the test
// never waits. Packets sent during one run are read by the receiver on the
// NEXT run, as with a real mailer, so a strike needs a run to reach the far
// board and another for the answer to come home.
package leaguetest

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/store"
)

// LeagueNumber is the league every harness board belongs to.
const LeagueNumber = 777

// startDate is the game date every board's clock begins on. The first Day()
// runs maintenance for the day after it.
const startDate = "2026-08-06"

// Board is one BBS in the league.
type Board struct {
	l *League
	// Name is the BoardID and the roster name ("Board A", ...).
	Name string
	// Node is the roster number; node 1 is the Coordinator.
	Node int
	// Cfg is the config the board loads its world with.
	Cfg game.Config
	// LastRun is the report from this board's most recent planetary run.
	LastRun store.PlanetaryRun
}

// League is a set of boards joined by a fake mailer.
type League struct {
	t      *testing.T
	boards []*Board
	routed bool
	signed bool
	seed   int64
	tune   []func(*game.Config)
	date   time.Time
	run    int
	rules  []rule
	held   []heldMail
	seen   map[string][]delivery
	events []Event
}

// Option configures New.
type Option func(*League)

// Routed makes the league a star: node 1 HOSTs every other board, so a packet
// between two members goes through node 1, which relays it. The default is an
// unrouted mesh where every board sends straight to its destination.
func Routed() Option { return func(l *League) { l.routed = true } }

// Unsigned leaves the boards without signing keys, so packets are applied on
// the strength of FromBoard alone (the state of a league before its
// Coordinator publishes keys).
func Unsigned() Option { return func(l *League) { l.signed = false } }

// Configure adjusts every board's config before its first world is saved, for
// a test that depends on a setting rather than on whatever the default is.
func Configure(fn func(*game.Config)) Option {
	return func(l *League) { l.tune = append(l.tune, fn) }
}

// Seed sets the base world seed; board i uses seed+i. The default is 1.
func Seed(seed int64) Option { return func(l *League) { l.seed = seed } }

// New builds an n-board league and saves each board's first world. Boards are
// named "Board A", "Board B", ... with node numbers 1..n.
func New(t *testing.T, n int, opts ...Option) *League {
	t.Helper()
	if n < 1 || n > 26 {
		t.Fatalf("leaguetest: %d boards, want 1 to 26", n)
	}
	l := &League{t: t, signed: true, seed: 1, seen: map[string][]delivery{}}
	for _, o := range opts {
		o(l)
	}
	l.date, _ = time.Parse("2006-01-02", startDate)
	root := t.TempDir()

	roster := make([]game.LeagueNode, n)
	for i := range roster {
		roster[i] = game.LeagueNode{
			Number:  i + 1,
			Name:    "Board " + string(rune('A'+i)),
			Address: fmt.Sprintf("1:%d/%d", 100+i, i+1),
			City:    "City" + string(rune('A'+i)),
			State:   "State",
			Country: "Country",
		}
	}
	if l.routed {
		for i := 1; i < n; i++ {
			roster[0].Hosts = append(roster[0].Hosts, i+1)
		}
	}

	for i := range roster {
		cfg := game.DefaultConfig()
		cfg.IBBS = true
		cfg.BoardID = roster[i].Name
		cfg.LeagueNumber = LeagueNumber
		cfg.DataDir = filepath.Join(root, fmt.Sprintf("board-%c", 'a'+i), "data")
		for _, fn := range l.tune {
			fn(&cfg)
		}
		if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
			t.Fatal(err)
		}
		b := &Board{l: l, Name: roster[i].Name, Node: i + 1, Cfg: cfg}
		l.boards = append(l.boards, b)
		if l.signed {
			pub, err := store.GenerateBoardKey(cfg.DataDir)
			if err != nil {
				t.Fatal(err)
			}
			roster[i].PublicKey = pub
		}
	}
	if l.signed {
		coordPub, err := store.GenerateCoordKey(l.boards[0].Cfg.DataDir)
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range l.boards[1:] {
			if err := store.InstallCoordPub(b.Cfg.DataDir, coordPub); err != nil {
				t.Fatal(err)
			}
		}
	}
	for i, b := range l.boards {
		if err := store.WriteNodeList(filepath.Join(b.Cfg.DataDir, store.NodeListFile), roster); err != nil {
			t.Fatal(err)
		}
		for _, d := range []string{b.Inbound(), b.Outbound()} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		w := game.NewWorldSeed(b.Cfg, l.seed+int64(i))
		w.LastMaintDate = startDate
		w.StartedDate = startDate
		w.LeagueNodes = roster
		if err := store.Save(w, b.Cfg); err != nil {
			t.Fatal(err)
		}
	}
	return l
}

// Board returns board i (0-based: 0 is "Board A", the Coordinator).
func (l *League) Board(i int) *Board { return l.boards[i] }

// Boards returns every board in node order.
func (l *League) Boards() []*Board { return l.boards }

// ByName finds a board by its name, or nil.
func (l *League) ByName(name string) *Board {
	for _, b := range l.boards {
		if b.Name == name {
			return b
		}
	}
	return nil
}

// Date is the league's current game date, "YYYY-MM-DD".
func (l *League) Date() string { return l.date.Format("2006-01-02") }

// Runs is how many planetary runs the league has made.
func (l *League) Runs() int { return l.run }

// Inbound and Outbound are the board's packet directories.
func (b *Board) Inbound() string  { return b.Cfg.Inbound() }
func (b *Board) Outbound() string { return b.Cfg.Outbound() }

// With loads the board's world through the real store, runs fn, and saves it.
// Use it to change state between days: add a realm, launch an attack through
// the real World methods, edit a unit count.
func (b *Board) With(fn func(w *game.World)) {
	b.l.t.Helper()
	w, err := store.Load(b.Cfg)
	if err != nil {
		b.l.t.Fatalf("%s: load: %v", b.Name, err)
	}
	fn(w)
	if err := store.Save(w, b.Cfg); err != nil {
		b.l.t.Fatalf("%s: save: %v", b.Name, err)
	}
}

// Read loads the board's world and runs fn without saving. A change fn makes is
// discarded, which is what makes it safe for assertions.
func (b *Board) Read(fn func(w *game.World)) {
	b.l.t.Helper()
	w, err := store.Load(b.Cfg)
	if err != nil {
		b.l.t.Fatalf("%s: load: %v", b.Name, err)
	}
	fn(w)
}

// AddHuman founds a realm for a handle, out of new-realm protection and marked
// as played today so maintenance does not reap it, and lets fn adjust it
// (units, gold, land) before the world is saved. fn may be nil.
func (b *Board) AddHuman(handle, realm string, fn func(e *game.Empire)) {
	b.l.t.Helper()
	b.With(func(w *game.World) {
		e := w.AddHuman(handle, realm)
		if e == nil {
			b.l.t.Fatalf("%s: AddHuman(%q, %q) refused", b.Name, handle, realm)
		}
		e.Protection = 0
		e.LastPlayed = b.l.Date()
		if fn != nil {
			fn(e)
		}
	})
}

// Run makes one planetary run on every board, in node order, then lets the
// mailer move what they wrote. The date does not change. Packets written now
// are read by the receiving board on the next Run.
func (l *League) Run() {
	l.t.Helper()
	l.run++
	for _, b := range l.boards {
		l.planetary(b, false)
	}
	l.deliver()
}

// Day advances the league one game day: every board runs daily maintenance for
// the new date and then its planetary step, and the mailer delivers.
func (l *League) Day() {
	l.t.Helper()
	l.date = l.date.AddDate(0, 0, 1)
	l.run++
	for _, b := range l.boards {
		// A day that did not advance (game not started, league frozen) would
		// leave every later assertion counting days that never happened.
		if r := l.planetary(b, true); r.Days != 1 {
			l.t.Fatalf("%s: maintenance for %s advanced %d days, want 1 (%+v)", b.Name, l.Date(), r.Days, r)
		}
	}
	l.deliver()
}

// Days calls Day n times.
func (l *League) Days(n int) {
	l.t.Helper()
	for range n {
		l.Day()
	}
}

// planetary is what a board's -maint (maintenance true) or -planetary pass
// does, minus the FTN transport and the locks. It returns the maintenance
// report, zero when maintenance did not run.
func (l *League) planetary(b *Board, maintenance bool) game.MaintReport {
	l.t.Helper()
	w, err := store.Load(b.Cfg)
	if err != nil {
		l.t.Fatalf("%s: load: %v", b.Name, err)
	}
	var report game.MaintReport
	if maintenance {
		report = w.DailyMaintenance(l.Date())
	}
	run, err := store.RunPlanetary(w, b.Inbound(), b.Outbound(), false, func() error {
		return store.Save(w, b.Cfg)
	})
	if err != nil {
		l.t.Fatalf("%s: RunPlanetary: %v", b.Name, err)
	}
	b.LastRun = run
	return report
}
