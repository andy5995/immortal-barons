package store

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andy5995/immortal-barons/internal/game"
)

// board is one side of a two-planet league, with real packet directories on
// disk.
type board struct {
	w        *game.World
	inbound  string
	outbound string
}

func newBoard(t *testing.T, dir, name string, roster []game.LeagueNode) *board {
	t.Helper()
	cfg := game.DefaultConfig()
	cfg.BoardID = name
	cfg.InboundDir = filepath.Join(dir, "inbound")
	cfg.OutboundDir = filepath.Join(dir, "outbound")
	for _, d := range []string{cfg.InboundDir, cfg.OutboundDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	w := game.NewWorldSeed(cfg, 1)
	w.LastMaintDate = "2026-08-06"
	w.LeagueNodes = roster
	w.AddHuman("baron-"+name, "Realm of "+name)
	return &board{w, cfg.InboundDir, cfg.OutboundDir}
}

func (b *board) run(t *testing.T) PlanetaryRun {
	t.Helper()
	run, err := RunPlanetary(b.w, b.inbound, b.outbound, false, noSave)
	if err != nil {
		t.Fatal(err)
	}
	return run
}

// deliver hands every packet waiting in one board's outbound directory to a
// single peer — the two-board case of broadcast, which is what a league with
// one link looks like.
func deliver(t *testing.T, from, to *board) int {
	t.Helper()
	return broadcast(t, from, to)
}

// TestTwoBoardsExchangeMessagesAndTravelTimes runs the whole inter-BBS loop over
// real directories: a message written on one planet is read on the other, and
// the probes that ride along measure a round trip that shows on Travel Times.
// Nothing here is stubbed — it is the same RunPlanetary the sysop's cron runs.
func TestTwoBoardsExchangeMessagesAndTravelTimes(t *testing.T) {
	dir := t.TempDir()
	roster := []game.LeagueNode{
		{Number: 1, Name: "Nova Hub", City: "Brisbane"},
		{Number: 2, Name: "The Eclipse", City: "Sydney"},
	}
	// SaveConfig writes config.json relative to the data dir, so keep the whole
	// run inside the temp dir.
	t.Chdir(dir)
	if err := os.MkdirAll("data", 0o755); err != nil {
		t.Fatal(err)
	}
	a := newBoard(t, filepath.Join(dir, "a"), "Nova Hub", roster)
	b := newBoard(t, filepath.Join(dir, "b"), "The Eclipse", roster)

	// A baron on Nova Hub writes to the whole of The Eclipse.
	a.w.SendIPMessage(a.w.Empires[0], []string{"The Eclipse"}, false, "We claim the outer belt.")

	a.run(t)
	if n := deliver(t, a, b); n == 0 {
		t.Fatal("Nova Hub wrote no packets")
	}
	b.run(t)

	got := b.w.Empires[0].Mail
	if len(got) != 1 {
		t.Fatalf("The Eclipse received %d messages, want 1", len(got))
	}
	if got[0].Body != "We claim the outer belt." || got[0].FromBoard != "Nova Hub" {
		t.Errorf("delivered message is %+v", got[0])
	}

	// The Eclipse's reply run carries the echoed probe home.
	if n := deliver(t, b, a); n == 0 {
		t.Fatal("The Eclipse wrote no packets back")
	}
	a.run(t)
	if _, ok := a.w.TravelTimes["The Eclipse"]; !ok {
		t.Errorf("no round trip was measured; TravelTimes is %v", a.w.TravelTimes)
	}
	if _, ok := b.w.TravelTimes["Nova Hub"]; ok {
		t.Errorf("The Eclipse recorded a trip it never sent: %v", b.w.TravelTimes)
	}
}

// broadcast hands every packet waiting in one board's outbound directory to each
// of the boards named, then clears the outbound — the sysop's transport, done by
// hand. A mesh league needs the same packet to reach several peers, which is why
// this takes a list; deliver is the one-peer case.
func broadcast(t *testing.T, from *board, to ...*board) int {
	t.Helper()
	entries, err := os.ReadDir(from.outbound)
	if err != nil {
		t.Fatal(err)
	}
	moved := 0
	for _, e := range entries {
		src := filepath.Join(from.outbound, e.Name())
		data, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		for _, dst := range to {
			if err := os.WriteFile(filepath.Join(dst.inbound, e.Name()), data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Remove(src); err != nil {
			t.Fatal(err)
		}
		moved++
	}
	return moved
}

// broadcastToOthers is broadcast to every board in all but the sender: a mesh
// league's transport.
func broadcastToOthers(t *testing.T, from *board, all []*board) int {
	t.Helper()
	var peers []*board
	for _, b := range all {
		if b != from {
			peers = append(peers, b)
		}
	}
	return broadcast(t, from, peers...)
}

// TestThreeBoardsLearnEachOthersScores runs a three-planet league through the
// real transport until every board holds both other boards' score tables.
//
// It replaces a test that drove the removed -export/-import flags, which had
// their own packet format: that pair round-tripped with each other and with
// nothing else, so the test went green while never touching the packets a
// league actually exchanges. The assertion it was making is worth keeping, so
// it is made here against RunPlanetary instead.
func TestThreeBoardsLearnEachOthersScores(t *testing.T) {
	dir := t.TempDir()
	roster := []game.LeagueNode{
		{Number: 1, Name: "Nova Hub", City: "Brisbane"},
		{Number: 2, Name: "The Eclipse", City: "Sydney"},
		{Number: 3, Name: "Red Shift", City: "Perth"},
	}
	t.Chdir(dir)
	if err := os.MkdirAll("data", 0o755); err != nil {
		t.Fatal(err)
	}

	boards := map[string]*board{}
	var all []*board
	for i, n := range roster {
		b := newBoard(t, filepath.Join(dir, string(rune('a'+i))), n.Name, roster)
		// newBoard seeds one baron; ExportScores carries only realms with an
		// owner, so give each board three humans rather than AI empires.
		b.w.AddHuman("second-"+n.Name, "Second of "+n.Name)
		b.w.AddHuman("third-"+n.Name, "Third of "+n.Name)
		boards[n.Name] = b
		all = append(all, b)
	}

	// Every board exports, the transport carries each broadcast to both peers,
	// and every board reads what arrived.
	for _, b := range all {
		b.run(t)
	}
	for _, src := range all {
		if n := broadcastToOthers(t, src, all); n == 0 {
			t.Fatalf("%s wrote no packets", src.w.Config.BoardID)
		}
	}
	for _, b := range all {
		b.run(t)
	}

	for _, n := range roster {
		me := boards[n.Name]
		if len(me.w.RemoteBoards) != len(roster)-1 {
			t.Errorf("%s knows %d other boards, want %d", n.Name, len(me.w.RemoteBoards), len(roster)-1)
		}
		for _, other := range roster {
			if other.Name == n.Name {
				continue
			}
			rb := findRemoteBoard(me.w.RemoteBoards, other.Name)
			if rb == nil {
				t.Errorf("%s is missing remote board %q", n.Name, other.Name)
				continue
			}
			if len(rb.Scores) != 3 {
				t.Errorf("%s holds %d scores for %q, want 3", n.Name, len(rb.Scores), other.Name)
				continue
			}
			// Content, not just the count: a blank name or a zeroed net worth
			// would travel undetected on a count alone.
			for _, sc := range rb.Scores {
				if sc.Empire == "" || sc.NetWorth == 0 {
					t.Errorf("%s holds a degraded score for %q: %+v", n.Name, other.Name, sc)
				}
			}
		}
	}
}

func findRemoteBoard(boards []game.RemoteBoard, id string) *game.RemoteBoard {
	for i := range boards {
		if boards[i].BoardID == id {
			return &boards[i]
		}
	}
	return nil
}

// TestPlanetaryRunRebroadcastsTheRuleset covers the healing case in #264: the
// Coordinator's ruleset rides every planetary run, so a member that missed the
// one-shot -league-config broadcast still ends up playing the league's rules.
func TestPlanetaryRunRebroadcastsTheRuleset(t *testing.T) {
	dir := t.TempDir()
	roster := []game.LeagueNode{
		{Number: 1, Name: "Nova Hub"},
		{Number: 2, Name: "The Eclipse"},
	}
	t.Chdir(dir)
	if err := os.MkdirAll("data", 0o755); err != nil {
		t.Fatal(err)
	}
	pub, sec, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	a := newBoard(t, filepath.Join(dir, "a"), "Nova Hub", roster)
	b := newBoard(t, filepath.Join(dir, "b"), "The Eclipse", roster)
	a.w.Config.DataDir, b.w.Config.DataDir = filepath.Join(dir, "a"), filepath.Join(dir, "b")
	a.w.CoordKey, a.w.CoordPub = sec, pub
	b.w.CoordPub = pub
	a.w.Config.TurnsPerDay = 12
	b.w.Config.TurnsPerDay = 10

	a.run(t)
	if n := deliver(t, a, b); n == 0 {
		t.Fatal("the Coordinator wrote no packets")
	}
	b.run(t)
	if got := b.w.Config.TurnsPerDay; got != 12 {
		t.Errorf("member plays %d turns a day, want the Coordinator's 12", got)
	}

	// A member never dictates back: its own run must not queue a ruleset.
	b.w.Config.TurnsPerDay = 10
	b.run(t)
	if n := deliver(t, b, a); n > 0 {
		a.run(t)
	}
	if got := a.w.Config.TurnsPerDay; got != 12 {
		t.Errorf("Coordinator adopted a member's ruleset: %d turns a day", got)
	}
}

// TestPacketsFromADivergentBoardAreHeld is the enforcement half of #264. A
// board playing by rules the Coordinator never sent would otherwise feed its
// scores, strikes and trades into everyone else's game.
func TestPacketsFromADivergentBoardAreHeld(t *testing.T) {
	dir := t.TempDir()
	roster := []game.LeagueNode{
		{Number: 1, Name: "Nova Hub"},
		{Number: 2, Name: "The Eclipse"},
	}
	t.Chdir(dir)
	if err := os.MkdirAll("data", 0o755); err != nil {
		t.Fatal(err)
	}
	pub, sec, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	a := newBoard(t, filepath.Join(dir, "a"), "Nova Hub", roster)
	b := newBoard(t, filepath.Join(dir, "b"), "The Eclipse", roster)
	a.w.Config.DataDir, b.w.Config.DataDir = filepath.Join(dir, "a"), filepath.Join(dir, "b")
	a.w.CoordKey, a.w.CoordPub = sec, pub
	b.w.CoordPub = pub

	// The Eclipse plays 12 turns a day; the league plays 10.
	b.w.Config.TurnsPerDay = 12
	b.w.SendIPMessage(b.w.Empires[0], []string{"Nova Hub"}, false, "We claim the outer belt.")
	b.run(t)
	if n := deliver(t, b, a); n == 0 {
		t.Fatal("The Eclipse wrote no packets")
	}
	run, err := RunPlanetary(a.w, a.inbound, a.outbound, false, noSave)
	if err != nil {
		t.Fatal(err)
	}
	if run.HeldRules == 0 {
		t.Error("a packet from a board playing its own rules was not held")
	}
	if run.Held != 0 {
		t.Errorf("a ruleset hold was counted as a protocol hold (%d), which names the wrong fault", run.Held)
	}
	if got := len(a.w.Empires[0].Mail); got != 0 {
		t.Errorf("the Coordinator applied %d messages from a divergent board", got)
	}

	// The board comes into line — but the packet it already sent states the
	// rules it was written under, so releasing it must not apply it.
	b.w.Config.TurnsPerDay = 10
	if _, err := RunPlanetary(a.w, a.inbound, a.outbound, false, noSave); err != nil {
		t.Fatal(err)
	}
	if got := len(a.w.Empires[0].Mail); got != 0 {
		t.Errorf("a packet written under the wrong rules was applied after release: %d messages", got)
	}

	// What it sends AFTERWARDS is the league's game, and goes through.
	b.w.SendIPMessage(b.w.Empires[0], []string{"Nova Hub"}, false, "Terms accepted.")
	b.run(t)
	deliver(t, b, a)
	sentBefore, err := filepath.Glob(filepath.Join(a.outbound, "*"))
	if err != nil {
		t.Fatal(err)
	}
	run, err = RunPlanetary(a.w, a.inbound, a.outbound, false, noSave)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(a.w.Empires[0].Mail); got != 1 {
		t.Errorf("the Coordinator holds %d messages from a board back in step, want 1", got)
	}

	// The old packet is still held and re-checked on every run, but the board
	// has taken the rules: telling it to take them again, or marking it
	// divergent on BBSINFO, would be the stale fault the e2e rig kept reporting.
	for i := range 2 {
		if run.HeldRules == 0 {
			t.Fatalf("run %d: the packet written under the wrong rules is no longer held", i)
		}
		for _, n := range run.Notices {
			if strings.Contains(n, "being held") {
				t.Errorf("run %d: a board back in step is still reported held: %s", i, n)
			}
		}
		if got := a.w.BoardRuleset["The Eclipse"]; got != a.w.Config.RulesetFingerprint() {
			t.Errorf("run %d: BBSINFO records %q for a board back in step, want the league's", i, got)
		}
		if run, err = RunPlanetary(a.w, a.inbound, a.outbound, false, noSave); err != nil {
			t.Fatal(err)
		}
	}
	bounces, err := filepath.Glob(filepath.Join(a.outbound, "*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range bounces {
		if slices.Contains(sentBefore, f) {
			continue // the bounces it earned while it really was out of step
		}
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "your packets are being held") {
			t.Errorf("%s tells a board back in step its packets are held", filepath.Base(f))
		}
	}

	// And the board is named on BBSINFO throughout, which is the report #264 was
	// filed against: a board whose packets are only ever held has no APPLIED
	// packet to record a fingerprint from, and read "unknown" before the hold
	// recorded one too.
	if got := a.w.BoardRuleset["The Eclipse"]; got == "" {
		t.Error("a divergent board's rules were never recorded, so BBSINFO cannot mark it")
	}
}

// The Coordinator of a modded game sends the reset order, which carries the
// mods, to a board whose packets it holds for their rules: a board that joined
// after the reset has no other way to get them (#402).
func TestACoordinatorHoldingABoardSendsItTheLeaguesMods(t *testing.T) {
	dir := t.TempDir()
	roster := []game.LeagueNode{
		{Number: 1, Name: "Nova Hub"},
		{Number: 2, Name: "The Eclipse"},
	}
	t.Chdir(dir)
	if err := os.MkdirAll("data", 0o755); err != nil {
		t.Fatal(err)
	}
	pub, sec, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	a := newBoard(t, filepath.Join(dir, "a"), "Nova Hub", roster)
	b := newBoard(t, filepath.Join(dir, "b"), "The Eclipse", roster)
	a.w.Config.DataDir, b.w.Config.DataDir = filepath.Join(dir, "a"), filepath.Join(dir, "b")
	a.w.CoordKey, a.w.CoordPub = sec, pub
	b.w.CoordPub = pub
	mods := []game.ModRef{{Name: "cheap-tanks", Version: "1.0", Hash: strings.Repeat("a", 64)}}
	a.w.Mods = mods
	a.w.LeagueResetOrder = &game.LeagueReset{OnDate: "2026-10-01", Mods: mods}

	b.w.SendIPMessage(b.w.Empires[0], []string{"Nova Hub"}, false, "Hello from a new board.")
	b.run(t)
	deliver(t, b, a)
	run, err := RunPlanetary(a.w, a.inbound, a.outbound, false, noSave)
	if err != nil {
		t.Fatal(err)
	}
	if run.HeldRules == 0 {
		t.Fatal("the new board's packet was not held for its rules")
	}
	sent, err := filepath.Glob(filepath.Join(a.outbound, "*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range sent {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), `"cheap-tanks"`) {
			return
		}
	}
	t.Errorf("none of the Coordinator's %d outbound files carries the league's mods", len(sent))
}

// Two members that join together each hold the other's first packets, and from
// then on the only traffic between them is their bounces to each other. Those
// bounces state the rules the sender now plays, so once both have taken the
// Coordinator's ruleset the holds must stop being reported (#319).
func TestMembersThatJoinedTogetherStopReportingHolds(t *testing.T) {
	dir := t.TempDir()
	roster := []game.LeagueNode{
		{Number: 1, Name: "Nova Hub"},
		{Number: 2, Name: "The Eclipse"},
		{Number: 3, Name: "Red Shift"},
	}
	t.Chdir(dir)
	if err := os.MkdirAll("data", 0o755); err != nil {
		t.Fatal(err)
	}
	pub, sec, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var all []*board
	for i, n := range roster {
		d := filepath.Join(dir, string(rune('a'+i)))
		b := newBoard(t, d, n.Name, roster)
		b.w.Config.DataDir = d
		b.w.CoordPub = pub
		all = append(all, b)
	}
	hub, two, three := all[0], all[1], all[2]
	hub.w.CoordKey = sec
	hub.w.Config.TurnsPerDay += 2

	relay := func(src *board) { broadcastToOthers(t, src, all) }

	// Both members run before either has the Coordinator's ruleset.
	two.run(t)
	three.run(t)
	relay(two)
	relay(three)
	hub.run(t)
	relay(hub)

	for round := 1; round <= 4; round++ {
		r2 := two.run(t)
		relay(two)
		h1 := hub.run(t)
		relay(hub)
		r3 := three.run(t)
		relay(three)
		h2 := hub.run(t)
		relay(hub)

		if round == 1 {
			if r2.HeldRules == 0 || r3.HeldRules == 0 {
				t.Fatalf("the members did not hold each other's first packets (%d, %d)", r2.HeldRules, r3.HeldRules)
			}
			continue
		}
		for _, r := range []PlanetaryRun{r2, r3, h1, h2} {
			for _, n := range r.Notices {
				if strings.Contains(n, "being held") {
					t.Errorf("round %d: a hold is still reported: %s", round, n)
				}
			}
		}
		league := hub.w.Config.RulesetFingerprint()
		if got := two.w.BoardRuleset["Red Shift"]; got != league {
			t.Errorf("round %d: The Eclipse records %q for Red Shift, want the league's %q", round, got, league)
		}
		if got := three.w.BoardRuleset["The Eclipse"]; got != league {
			t.Errorf("round %d: Red Shift records %q for The Eclipse, want the league's %q", round, got, league)
		}
	}
}

// A board cut off from the Coordinator through a rules change holds what the
// boards that took it send, and bounces them. Its bounce states the old rules,
// and once the change is past its grace that fingerprint is divergent too, but
// a bounce carries no game: holding it would hide the notice from the one sysop
// who can act on it.
func TestABounceFromABoardBehindAChangeIsNotHeld(t *testing.T) {
	dir := t.TempDir()
	roster := []game.LeagueNode{
		{Number: 1, Name: "Nova Hub"},
		{Number: 2, Name: "The Eclipse"},
		{Number: 3, Name: "Red Shift"},
	}
	t.Chdir(dir)
	if err := os.MkdirAll("data", 0o755); err != nil {
		t.Fatal(err)
	}
	pub, sec, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var all []*board
	for i, n := range roster {
		d := filepath.Join(dir, string(rune('a'+i)))
		b := newBoard(t, d, n.Name, roster)
		b.w.Config.DataDir = d
		b.w.CoordPub = pub
		all = append(all, b)
	}
	hub, two, three := all[0], all[1], all[2]
	hub.w.CoordKey = sec
	for range 2 {
		for _, b := range all {
			b.run(t)
			broadcastToOthers(t, b, all)
		}
	}

	// The Coordinator changes the rules, and only The Eclipse hears of it.
	hub.w.Config.TurnsPerDay += 2
	hub.run(t)
	broadcast(t, hub, two)
	two.run(t)
	broadcastToOthers(t, two, all)
	two.run(t) // takes the new fingerprint as the league's
	broadcastToOthers(t, two, all)
	// A week on, the old rules are no longer in their grace.
	for fp := range two.w.PastRulesets {
		two.w.PastRulesets[fp] = game.Recorded(time.Now().Add(-(game.RulesetGraceDays + 1) * 24 * time.Hour))
	}

	three.run(t) // holds The Eclipse's packets and bounces them
	broadcastToOthers(t, three, all)
	run := two.run(t)

	got := false
	for _, n := range run.Notices {
		if strings.Contains(n, "Red Shift refused our packet") {
			got = true
		}
	}
	if !got {
		t.Errorf("The Eclipse was not shown Red Shift's bounce; notices: %v", run.Notices)
	}
	held, err := HeldPackets(two.w)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range held {
		data, err := os.ReadFile(filepath.Join(heldPath(two.w.Config.DataDir), h.File))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), `"Notice"`) {
			t.Errorf("The Eclipse holds a bounce: %s", h.File)
		}
	}
}

// A rules change must not destroy the traffic already in flight when it lands:
// those packets state the rules they were written under, and that fingerprint
// never becomes current again (#264, RulesetGraceDays).
func TestARulesChangeDoesNotDestroyPacketsInFlight(t *testing.T) {
	dir := t.TempDir()
	roster := []game.LeagueNode{
		{Number: 1, Name: "Nova Hub"},
		{Number: 2, Name: "The Eclipse"},
	}
	t.Chdir(dir)
	if err := os.MkdirAll("data", 0o755); err != nil {
		t.Fatal(err)
	}
	pub, sec, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	a := newBoard(t, filepath.Join(dir, "a"), "Nova Hub", roster)
	b := newBoard(t, filepath.Join(dir, "b"), "The Eclipse", roster)
	a.w.Config.DataDir, b.w.Config.DataDir = filepath.Join(dir, "a"), filepath.Join(dir, "b")
	a.w.CoordKey, a.w.CoordPub = sec, pub
	b.w.CoordPub = pub

	// Both boards in step, and the Coordinator has recorded the league's rules.
	a.run(t)
	deliver(t, a, b)
	b.run(t)

	// The Eclipse writes under the rules it has, and the Coordinator changes them
	// while that packet is on the wire.
	b.w.SendIPMessage(b.w.Empires[0], []string{"Nova Hub"}, false, "We claim the outer belt.")
	b.run(t)
	deliver(t, b, a)
	a.w.Config.TurnsPerDay = 12

	run, err := RunPlanetary(a.w, a.inbound, a.outbound, false, noSave)
	if err != nil {
		t.Fatal(err)
	}
	if run.HeldRules != 0 {
		t.Errorf("a rules change held %d packets that were already in flight", run.HeldRules)
	}
	if got := len(a.w.Empires[0].Mail); got != 1 {
		t.Errorf("the Coordinator received %d messages across its own rules change, want 1", got)
	}
}

// #187: the alarm fires on a fault the sysop has not been told about, and stays
// quiet while the same fault persists. A run that fails its scheduler's unit
// every fifteen minutes for a week is a unit nobody looks at.
func TestOnlyANewFaultRaisesTheAlarm(t *testing.T) {
	dir := t.TempDir()
	roster := []game.LeagueNode{
		{Number: 1, Name: "Nova Hub"},
		{Number: 2, Name: "The Eclipse"},
	}
	t.Chdir(dir)
	if err := os.MkdirAll("data", 0o755); err != nil {
		t.Fatal(err)
	}
	pub, sec, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	a := newBoard(t, filepath.Join(dir, "a"), "Nova Hub", roster)
	b := newBoard(t, filepath.Join(dir, "b"), "The Eclipse", roster)
	a.w.Config.DataDir, b.w.Config.DataDir = filepath.Join(dir, "a"), filepath.Join(dir, "b")
	a.w.CoordKey, a.w.CoordPub = sec, pub
	b.w.CoordPub = pub
	b.w.Config.TurnsPerDay = 12

	// First offense: the fault is new, so the run reports it as one.
	b.run(t)
	deliver(t, b, a)
	run, err := RunPlanetary(a.w, a.inbound, a.outbound, false, noSave)
	if err != nil {
		t.Fatal(err)
	}
	if len(run.NewFaults) == 0 {
		t.Fatal("the first run to meet a fault raised no alarm")
	}

	// The same board, still out of step: reported in the run's notices as before,
	// but no longer new.
	b.run(t)
	deliver(t, b, a)
	run, err = RunPlanetary(a.w, a.inbound, a.outbound, false, noSave)
	if err != nil {
		t.Fatal(err)
	}
	if len(run.Notices) == 0 {
		t.Error("a fault that persists stopped being reported")
	}
	if len(run.NewFaults) != 0 {
		t.Errorf("an unchanged fault raised the alarm again: %v", run.NewFaults)
	}
}

// A board that has simply stopped sending reaches the sysop through the run's
// own output, counted once rather than once per run. Nothing else catches this:
// a transport fault is a packet that ARRIVED and could not be read, so a board
// sending nothing at all produces none and silence reads as health.
func TestASilentBoardReachesTheSysopThroughTheRun(t *testing.T) {
	dir := t.TempDir()
	roster := []game.LeagueNode{
		{Number: 1, Name: "Nova Hub"},
		{Number: 2, Name: "The Eclipse"},
	}
	t.Chdir(dir)
	if err := os.MkdirAll("data", 0o755); err != nil {
		t.Fatal(err)
	}
	a := newBoard(t, filepath.Join(dir, "a"), "Nova Hub", roster)
	b := newBoard(t, filepath.Join(dir, "b"), "The Eclipse", roster)
	a.w.Config.DataDir, b.w.Config.DataDir = filepath.Join(dir, "a"), filepath.Join(dir, "b")

	// They talk once, so the link is known to have worked — a board never heard
	// from is new rather than quiet and is deliberately not reported.
	b.run(t)
	deliver(t, b, a)
	if _, err := RunPlanetary(a.w, a.inbound, a.outbound, false, noSave); err != nil {
		t.Fatal(err)
	}
	if a.w.LinkSilentDays("The Eclipse", time.Now()) != 0 {
		t.Fatal("the two boards did not actually exchange a packet")
	}

	// The Eclipse goes quiet. Backdate what Nova Hub last heard, which is what a
	// week of its mailer not running looks like from here.
	a.w.LastPacketFrom["The Eclipse"] = game.Recorded(time.Now().Add(-(game.LinkSilentAlarmDays + 1) * 24 * time.Hour))

	run, err := RunPlanetary(a.w, a.inbound, a.outbound, false, noSave)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(run.Notices, func(n string) bool { return strings.Contains(n, "The Eclipse") }) {
		t.Fatalf("the silent board was not reported to the sysop: %v", run.Notices)
	}
	if len(run.NewFaults) == 0 {
		t.Error("the first run to notice the silence raised no alarm")
	}

	// Still quiet on the next run: still reported, no longer new — the count is a
	// measure of how much is wrong, not of how often the step runs.
	run, err = RunPlanetary(a.w, a.inbound, a.outbound, false, noSave)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(run.Notices, func(n string) bool { return strings.Contains(n, "The Eclipse") }) {
		t.Error("a silence that persists stopped being reported")
	}
	if len(run.NewFaults) != 0 {
		t.Errorf("the same silence raised the alarm again: %v", run.NewFaults)
	}
}

// The Gooie Kablooie, driven across two real boards through real packet
// directories — the path no test covered, and the one where a live weapon went
// missing between two test boards. The boards' GameDay counters are deliberately
// far apart, because that is the condition that broke it: the counter is each
// board's own count from its own first maintenance, so the sender's day numbers
// mean nothing here.
func TestAGooieKablooieCrossesBetweenBoardsAndLands(t *testing.T) {
	dir := t.TempDir()
	roster := []game.LeagueNode{
		{Number: 1, Name: "xbit"},
		{Number: 2, Name: "unix bit"},
	}
	t.Chdir(dir)
	if err := os.MkdirAll("data", 0o755); err != nil {
		t.Fatal(err)
	}
	a := newBoard(t, filepath.Join(dir, "a"), "xbit", roster)
	b := newBoard(t, filepath.Join(dir, "b"), "unix bit", roster)
	a.w.Config.DataDir, b.w.Config.DataDir = filepath.Join(dir, "a"), filepath.Join(dir, "b")
	// Out of step, as real boards are.
	a.w.GameDay, b.w.GameDay = 4, 61

	builder := a.w.FindByOwner("baron-xbit")
	if builder == nil {
		t.Fatal("the building board has no baron")
	}
	builder.Land = 5000
	a.w.ImportBoard(game.RemoteBoard{BoardID: "unix bit"})
	victim := b.w.FindByOwner("baron-unix bit")
	victim.Land, victim.Protection = 8000, 0
	victim.EnsureRegions()

	if err := a.w.StartAnnihilator(builder, "unix bit"); err != nil {
		t.Fatalf("StartAnnihilator: %v", err)
	}
	cost := a.w.Annihilator.CostMillion
	builder.Gold = int64(cost) * game.AnnihilatorMillion
	if _, err := a.w.FundAnnihilator(builder, cost); err != nil {
		t.Fatalf("FundAnnihilator: %v", err)
	}
	if !a.w.Annihilator.Funded {
		t.Fatal("the weapon did not report itself funded")
	}

	// Time passes on the builder's board and it launches itself.
	a.w.GameDay += game.AnnihilatorBuildDays
	a.w.LaunchDueAnnihilatorAt(time.Now().Add(game.AnnihilatorBuildDays * 24 * time.Hour))
	if !a.w.Annihilator.Launched {
		t.Fatal("a fully funded weapon never launched")
	}

	// The status rides a real packet to the target.
	a.run(t)
	deliver(t, a, b)
	if _, err := RunPlanetary(b.w, b.inbound, b.outbound, false, noSave); err != nil {
		t.Fatal(err)
	}
	if len(b.w.Incoming) == 0 {
		t.Fatal("the weapon vanished in transit: the target has no record of it and was told nothing")
	}
	if !b.w.Incoming[0].Launched {
		t.Error("the target does not know the weapon is in the air")
	}

	// It lands when the TARGET's own clock reaches the arrival, and besieges.
	b.w.GameDay = b.w.Incoming[0].ArrivesDay
	b.w.ArriveAnnihilator()
	if b.w.Incoming[0].DaysLeft == 0 {
		t.Fatalf("the weapon reached the planet and did not land: %+v", b.w.Incoming)
	}
	before := victim.Land
	b.w.TickAnnihilator()
	if victim.Land >= before {
		t.Errorf("the siege did no damage: land %d, was %d", victim.Land, before)
	}
}
