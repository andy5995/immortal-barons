package game

import (
	"strings"
	"testing"
	"time"
)

// A watcher's warning now travels twice: as the frozen news line the original
// sends, and as a record the reader's Incoming view counts down (#268).
func TestAWatcherSendsBothTheLineAndTheRecord(t *testing.T) {
	cfg := DefaultConfig()
	cfg.IBBS, cfg.BoardID = true, "boardA"
	w := NewWorldSeed(cfg, 1)
	raider := w.AddHuman("r", "Raider")
	raider.Regions = RegionMix{Desert: 5000}
	raider.Troopers, raider.Gold = 100_000, 10_000_000

	// No watcher: nothing goes out at all.
	if _, err := w.CreateGroupAttack(raider, "Wildside", "Victim", 24, AttackForce{Troopers: 100}); err != nil {
		t.Fatalf("create: %v", err)
	}
	if p := w.outboxFor("Wildside"); len(p.News) != 0 || len(p.Threats) != 0 {
		t.Fatalf("an unwatched planet was told: %+v", p)
	}

	w.receiveSpyGuy(SpyGuyDispatch{FromBoard: "Wildside", Days: 3})
	p := w.outboxFor("Wildside")
	if len(p.News) == 0 {
		t.Fatal("the arriving watcher was told nothing about the party already standing")
	}
	if len(p.Threats) != 1 {
		t.Fatalf("threats = %+v, want the standing party", p.Threats)
	}
	got := p.Threats[0]
	if got.FromBoard != "boardA" || got.Kind != ThreatAttack || got.Target != "Victim" {
		t.Errorf("threat = %+v", got)
	}
	if got.When().IsZero() {
		t.Errorf("the record carries no departure: %+v", got)
	}
}

// The reader files what arrives, replaces a repeat of the same thing rather
// than listing it twice, and drops it when it is called off.
func TestThreatsReplaceAndClear(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	at := time.Now().Add(3 * time.Hour)
	w.noteThreat(Threat{FromBoard: "far", Kind: ThreatAttack, ID: 4, At: ThreatAt(at)})
	w.noteThreat(Threat{FromBoard: "far", Kind: ThreatAttack, ID: 4, Target: "Victim", At: ThreatAt(at)})
	if len(w.Threats) != 1 {
		t.Fatalf("the same party was filed twice: %+v", w.Threats)
	}
	if w.Threats[0].Target != "Victim" {
		t.Errorf("the later report did not replace the earlier: %+v", w.Threats[0])
	}
	// A different party from the same planet is its own row.
	w.noteThreat(Threat{FromBoard: "far", Kind: ThreatAttack, ID: 9, At: ThreatAt(at)})
	if len(w.Threats) != 2 {
		t.Fatalf("a second party was folded into the first: %+v", w.Threats)
	}
	w.noteThreat(Threat{FromBoard: "far", Kind: ThreatAttack, ID: 4, Gone: true})
	if len(w.Threats) != 1 || w.Threats[0].ID != 9 {
		t.Errorf("calling one off took the wrong row: %+v", w.Threats)
	}
	// A call-off for something never heard of files nothing.
	w.noteThreat(Threat{FromBoard: "far", Kind: ThreatGooie, Gone: true})
	if len(w.Threats) != 1 {
		t.Errorf("a call-off created a row: %+v", w.Threats)
	}
}

// A threat long past drops off the list; one still to come, and a fresh one
// whose hour was never named, stay.
func TestThreatsExpire(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	w.Threats = []Threat{
		{FromBoard: "far", Kind: ThreatAttack, ID: 1, At: ThreatAt(time.Now().Add(-(ThreatMemoryHours + 1) * time.Hour))},
		{FromBoard: "far", Kind: ThreatAttack, ID: 2, At: ThreatAt(time.Now().Add(-time.Hour))},
		{FromBoard: "far", Kind: ThreatGooie},
	}
	w.ThreatHeard = map[string]string{threatKey(w.Threats[2]): ThreatAt(time.Now())}
	w.expireThreats()
	if len(w.Threats) != 2 || w.Threats[0].ID != 2 {
		t.Errorf("threats after expiry = %+v", w.Threats)
	}
}

// A launch reaches the target's news and Incoming view only through a watcher,
// and then names the hour it LANDS, not the hour it left.
func TestALaunchIsReportedOnlyToAWatcher(t *testing.T) {
	launch := func(watched bool) *Packet {
		cfg := DefaultConfig()
		cfg.IBBS, cfg.BoardID, cfg.GooieKablooie = true, "boardA", true
		w := NewWorldSeed(cfg, 1)
		if watched {
			w.SpyGuys = map[string]int{"Wildside": 3}
		}
		now := timeNow()
		w.Annihilator = &Annihilator{TargetBoard: "Wildside", Funded: true, LaunchAt: now, Intact: 100}
		w.LaunchDueAnnihilatorAt(now)
		if !w.Annihilator.Launched {
			t.Fatal("the weapon did not launch")
		}
		return w.outboxFor("Wildside")
	}
	if p := launch(false); len(p.News) != 0 || len(p.Threats) != 0 {
		t.Errorf("an unwatched planet was told of the launch: %+v", p)
	}
	p := launch(true)
	if len(p.News) != 1 || len(p.Threats) != 1 {
		t.Fatalf("the watcher sent news %v, threats %+v", p.News, p.Threats)
	}
	if want := "lands here in 48 hours"; !strings.Contains(p.News[0], want) {
		t.Errorf("news %q, want %q", p.News[0], want)
	}
	if left := time.Until(p.Threats[0].When()); left < 47*time.Hour || left > 48*time.Hour {
		t.Errorf("the record names %v from now, want the 48h arrival", left)
	}
}

// A record left at a Gooie's launch hour, because the watcher went home before
// the launch report, stays while the weapon is still in the air, and goes once
// it is down.
func TestAGooieRecordOutlivesItsLaunchHourInFlight(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	launched := timeNow().Add(-(ThreatMemoryHours + 1) * time.Hour)
	w.Threats = []Threat{{FromBoard: "far", Kind: ThreatGooie, At: ThreatAt(launched)}}
	w.Incoming = []*Annihilator{{Creator: "far", Launched: true, Intact: 100,
		ArrivesAt: launched.Add(AnnihilatorFlightDays * 24 * time.Hour)}}
	w.expireThreats()
	if len(w.Threats) != 1 {
		t.Fatal("the warning was dropped while the weapon is still in the air")
	}
	w.Incoming[0].DaysLeft = AnnihilatorSiegeDays
	w.expireThreats()
	if len(w.Threats) != 0 {
		t.Errorf("the record outlived the landing: %+v", w.Threats)
	}
}

// A landed weapon is known to its target without any spy, so its reports go;
// a report filed after the arrival is about the next weapon and stays (#6).
func TestLandingClearsTheSpentGooieReports(t *testing.T) {
	cfg := DefaultConfig()
	cfg.IBBS, cfg.BoardID = true, "boardA"
	w := NewWorldSeed(cfg, 1)
	arrive := timeNow().Add(-time.Hour)
	d := &Annihilator{Creator: "B", Launched: true, ArrivesAt: arrive}
	w.Incoming = []*Annihilator{d}
	w.noteThreat(Threat{FromBoard: "B", Kind: ThreatGooie})
	w.noteThreat(Threat{FromBoard: "C", Kind: ThreatGooie})
	if w.HeardAt(w.Threats[0]).IsZero() {
		t.Fatal("filing a report did not record when")
	}
	w.ThreatHeard[threatKey(Threat{FromBoard: "B", Kind: ThreatGooie})] = ThreatAt(arrive.Add(time.Minute))
	next := w.Threats[0]
	w.dropSpentGooieThreats(d)
	if len(w.Threats) != 2 {
		t.Fatalf("a report heard after the arrival was dropped: %+v", w.Threats)
	}
	w.ThreatHeard[threatKey(next)] = ThreatAt(arrive.Add(-time.Hour))
	w.dropSpentGooieThreats(d)
	if len(w.Threats) != 1 || w.Threats[0].FromBoard != "C" {
		t.Errorf("threats = %+v, want only C's", w.Threats)
	}
}

// A watcher's planet gets the complete list every run, so a row about something
// that ended while he was away is replaced by nothing (#405).
func TestSnapshotReplacesWhatTheWatcherHolds(t *testing.T) {
	cfg := DefaultConfig()
	cfg.IBBS, cfg.BoardID = true, "boardA"
	builder := NewWorldSeed(cfg, 1)
	builder.RemoteBoards = []RemoteBoard{{BoardID: "Wildside"}}
	builder.receiveSpyGuy(SpyGuyDispatch{FromBoard: "Wildside", Days: 3})

	// Nothing aimed there: the snapshot is empty but still sent.
	builder.ExportThreatSnapshots()
	p := builder.outboxFor("Wildside")
	if !p.ThreatsFull || len(p.Threats) != 0 || !p.HasPayload() {
		t.Fatalf("empty snapshot = %+v", p)
	}

	cfg2 := DefaultConfig()
	cfg2.IBBS, cfg2.BoardID = true, "Wildside"
	reader := NewWorldSeed(cfg2, 2)
	reader.noteThreat(Threat{FromBoard: "boardA", Kind: ThreatGooie})
	reader.noteThreat(Threat{FromBoard: "elsewhere", Kind: ThreatGooie})
	reader.dropThreatsFrom("boardA") // what applying a ThreatsFull packet does first
	if len(reader.Threats) != 1 || reader.Threats[0].FromBoard != "elsewhere" {
		t.Errorf("threats = %+v, want only the other board's", reader.Threats)
	}
}

// A board with no watcher posted is sent no snapshot.
func TestNoSnapshotWithoutAWatcher(t *testing.T) {
	cfg := DefaultConfig()
	cfg.IBBS, cfg.BoardID = true, "boardA"
	w := NewWorldSeed(cfg, 1)
	w.RemoteBoards = []RemoteBoard{{BoardID: "Wildside"}}
	w.ExportThreatSnapshots()
	if p := w.outboxFor("Wildside"); p.ThreatsFull {
		t.Errorf("an unwatched planet was sent a snapshot: %+v", p)
	}
}

// A snapshot that arrives behind a newer one is state, and must not put back
// what the newer one took away (#408): the day-1 snapshot lists the weapon, the
// day-2 one says it is gone, and the day-1 packet is delivered last.
func TestALateSnapshotDoesNotRestoreAScrappedWeapon(t *testing.T) {
	cfg := DefaultConfig()
	cfg.IBBS, cfg.BoardID = true, "Wildside"
	r := NewWorldSeed(cfg, 2)
	day1 := Packet{FromBoard: "boardA", Seq: 1, ThreatsFull: true,
		Threats: []Threat{{FromBoard: "boardA", Kind: ThreatGooie}}}
	day2 := Packet{FromBoard: "boardA", Seq: 2, ThreatsFull: true}

	r.receive(day2)
	r.receive(day1) // late
	if len(r.Threats) != 0 {
		t.Errorf("a late snapshot restored %+v", r.Threats)
	}
}

// A group party that has left is no longer pending, but the watcher's row for
// it stays for the memory window as "away"; a snapshot must still list it, or
// applying the snapshot clears the row at the moment it matters most (#408).
func TestSnapshotKeepsADepartedPartyForTheMemoryWindow(t *testing.T) {
	cfg := DefaultConfig()
	cfg.IBBS, cfg.BoardID = true, "boardA"
	w := NewWorldSeed(cfg, 1)
	w.RemoteBoards = []RemoteBoard{{BoardID: "Wildside"}}
	w.receiveSpyGuy(SpyGuyDispatch{FromBoard: "Wildside", Days: 3})
	now := timeNow()
	w.InFlight = []InFlightStrike{
		{ID: 7, Kind: "attack", Group: true, TargetBoard: "Wildside", TargetEmpire: "Dacia", Launched: now.Add(-2 * time.Hour)},
		{ID: 8, Kind: "attack", Group: true, TargetBoard: "Wildside", Launched: now.Add(-30 * time.Hour)}, // long gone
		{ID: 9, Kind: "attack", TargetBoard: "Wildside", Launched: now.Add(-time.Hour)},                   // not a group party
		{ID: 10, Kind: "attack", Group: true, TargetBoard: "Elsewhere", Launched: now.Add(-time.Hour)},    // aimed elsewhere
	}
	got := w.standingThreats("Wildside")
	if len(got) != 1 || got[0].ID != 7 || got[0].Kind != ThreatAttack || got[0].Target != "Dacia" || got[0].When().IsZero() {
		t.Fatalf("snapshot = %+v, want only the party that left two hours ago", got)
	}
}

// Only a board we have a SpyGuy on can have its rows replaced by a complete
// list; from any other it is filed as events and nothing is lost.
func TestASnapshotFromAnUnwatchedBoardKeepsLastKnownRows(t *testing.T) {
	cfg := DefaultConfig()
	cfg.IBBS, cfg.BoardID = true, "Wildside"
	r := NewWorldSeed(cfg, 2)
	r.noteThreat(Threat{FromBoard: "boardA", Kind: ThreatGooie})

	r.receive(Packet{FromBoard: "boardA", ThreatsFull: true}) // empty, but we have no watcher there
	if len(r.Threats) != 1 {
		t.Fatalf("an unwatched board's snapshot cleared the last-known rows: %+v", r.Threats)
	}

	r.SpyGuysSent = map[string]SpyGuyPost{"boardA": {Days: 2}}
	r.receive(Packet{FromBoard: "boardA", ThreatsFull: true})
	if len(r.Threats) != 0 {
		t.Errorf("a watcher's empty snapshot left %+v", r.Threats)
	}
}

// A call-off filed earlier in the run rides along with the snapshot, so a reader
// who has just lost his watcher (and so files the list as events) still hears
// that the weapon is gone.
func TestSnapshotCarriesTheCallOffs(t *testing.T) {
	cfg := DefaultConfig()
	cfg.IBBS, cfg.BoardID = true, "boardA"
	w := NewWorldSeed(cfg, 1)
	w.RemoteBoards = []RemoteBoard{{BoardID: "Wildside"}}
	w.receiveSpyGuy(SpyGuyDispatch{FromBoard: "Wildside", Days: 3})
	w.reportThreatGone("Wildside", ThreatGooie, 0)
	w.ExportThreatSnapshots()
	p := w.outboxFor("Wildside")
	if !p.ThreatsFull || len(p.Threats) != 1 || !p.Threats[0].Gone {
		t.Fatalf("snapshot = %+v, want the call-off carried", p.Threats)
	}
}

// A report that names no hour expires once no SpyGuy of ours is left to correct
// it and it is older than UnwatchedThreatMaxAgeDays, or has no filing date.
func TestAnUnwatchedTimelessReportExpires(t *testing.T) {
	day := 24 * time.Hour
	for _, c := range []struct {
		name    string
		heard   time.Duration // how long ago it was filed; 0 for no date
		timed   bool
		watched bool
		kept    bool
	}{
		{"no filing date", 0, false, false, false},
		{"6 days old", 6 * day, false, false, false},
		{"4 days old", 4 * day, false, false, true},
		{"old but watched", 6 * day, false, true, true},
		{"no date but watched", 0, false, true, true},
		{"names an hour", 6 * day, true, false, true},
	} {
		w := NewWorldSeed(DefaultConfig(), 1)
		th := Threat{FromBoard: "far", Kind: ThreatGooie}
		if c.timed {
			th.At = ThreatAt(timeNow().Add(day))
		}
		w.Threats = []Threat{th}
		if c.heard > 0 {
			w.ThreatHeard = map[string]string{threatKey(th): ThreatAt(timeNow().Add(-c.heard))}
		}
		if c.watched {
			w.SpyGuysSent = map[string]SpyGuyPost{"far": {Days: 2}}
		}
		w.expireThreats()
		if got := len(w.Threats) == 1; got != c.kept {
			t.Errorf("%s: kept = %v, want %v", c.name, got, c.kept)
		}
	}
}
