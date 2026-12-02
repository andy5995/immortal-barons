package game

import (
	"slices"
	"time"
)

// ibbs_spy.go — spy reports on other planets, and the global recon that
// gathers them.

// SpyReport is intel on a remote empire, stored in the planet-wide Spy
// Database and readable by every baron here. Filled by the reports terror ops
// bring home and by the Coordinator's Global Recon sweep.
type SpyReport struct {
	Board  string
	Empire string
	Date   string
	// The figures the original's spy record holds (DATA\SPY.BRU, one 31-byte
	// slot per realm): regions, the four unit counts and military morale, 0-100.
	Land     int
	Troopers int
	Jets     int
	Turrets  int
	Tanks    int
	Morale   int
}

// HasMilitary is whether the report carries the unit counts and morale. One
// filed before reports carried them (Protocol 3) holds none, and showing its
// zeros would read as a realm with no army at all.
func (r SpyReport) HasMilitary() bool {
	return r.Troopers != 0 || r.Jets != 0 || r.Turrets != 0 || r.Tanks != 0 || r.Morale != 0
}

// SpyEntry is a SpyReport as filed here. Filed is when it arrived on this
// board: two reports on one realm can carry the same game day, and a before and
// after pair around a strike is only readable if the viewer can tell them
// apart. It lives outside SpyReport so the wire format does not change.
type SpyEntry struct {
	SpyReport
	Filed time.Time `json:",omitzero"`
	// By is the realm that bought a LOCAL Send Spy report, the only one that
	// may read it (SpyReportsFor). Empty for intel from another planet, which
	// the whole board shares, as in BRE. BRE keeps no local spy results at all;
	// storing them is IB's own.
	By string `json:",omitempty"`
}

// SpyReportsFor is the part of the Spy Database viewer may read: every report
// from another planet, and the local ones viewer bought.
func (w *World) SpyReportsFor(viewer *Empire) []SpyEntry {
	var out []SpyEntry
	for _, r := range w.SpyDatabase {
		if r.By == "" || r.By == viewer.Name {
			out = append(out, r)
		}
	}
	return out
}

// fileLocalSpyReport keeps what a local Send Spy that got in saw of d, readable
// only by a.
func (w *World) fileLocalSpyReport(a, d *Empire) {
	now := timeNow()
	w.SpyDatabase = append(w.SpyDatabase, SpyEntry{SpyReport: w.spyReport(d), Filed: now, By: a.Name})
	w.pruneSpyDatabase(now)
}

// forgetLocalSpyReports removes the local reports a deleted realm bought or was
// the subject of. Access is by name, so a later realm taking the name would
// otherwise read what the old one paid for.
func (w *World) forgetLocalSpyReports(name string) {
	w.SpyDatabase = slices.DeleteFunc(w.SpyDatabase, func(r SpyEntry) bool {
		return r.By != "" && (r.By == name || r.Empire == name)
	})
}

// syncRemoteSpyReports brings the shared reports on b's realms in line with
// its roster: a report follows a renamed realm to its new name, and one on a
// realm no longer listed goes, since b lists every living human realm it holds
// and a realm erased or eliminated there would otherwise stay here for good.
func (w *World) syncRemoteSpyReports(b RemoteBoard) {
	listed := map[string]bool{}
	renamed := map[string]string{}
	for _, s := range b.Scores {
		listed[s.Empire] = true
		for _, old := range s.PriorRealmNames() {
			if old != "" {
				renamed[old] = s.Empire
			}
		}
	}
	kept := w.SpyDatabase[:0]
	for _, r := range w.SpyDatabase {
		if r.By == "" && r.Board == b.BoardID && !listed[r.Empire] {
			name, ok := renamed[r.Empire]
			if !ok {
				continue
			}
			r.Empire = name
		}
		kept = append(kept, r)
	}
	w.SpyDatabase = kept
	w.pruneSpyDatabase(timeNow())
}

// spyReport is what this board tells another about one of its realms: the
// figures as they stand right now, which is what separates a spy's word from
// the shared score table.
func (w *World) spyReport(e *Empire) SpyReport {
	return SpyReport{
		Board:    w.Config.BoardID,
		Empire:   e.Name,
		Date:     w.LastMaintDate,
		Land:     e.Land,
		Troopers: e.Troopers,
		Jets:     e.Jets,
		Turrets:  e.Turrets,
		Tanks:    e.Tanks,
		Morale:   e.Morale,
	}
}

// GlobalReconRequest is the Coordinator Ops menu's own scouting sweep (#48):
// one request to every other board in the league, each answered with a report on
// every realm that board holds. The original posts `Recon Requests Created to
// All BBSs` and says no more, so what it charges is not established — IB spends
// ONE agent for the sweep rather than one per board, because the alternative
// prices the Coordinator out of the item as the league grows.
//
// It returns how many boards were asked, so the screen can say so.
func (w *World) GlobalReconRequest(e *Empire) (int, error) {
	if e.Agents < 1 {
		return 0, ErrNoAgents
	}
	var boards []string
	seen := map[string]bool{w.Config.BoardID: true}
	for _, n := range w.LeagueNodes {
		if !seen[n.Name] && !n.Relay {
			seen[n.Name] = true
			boards = append(boards, n.Name)
		}
	}
	for _, b := range w.RemoteBoards {
		if !seen[b.BoardID] && !w.IsRelay(b.BoardID) {
			seen[b.BoardID] = true
			boards = append(boards, b.BoardID)
		}
	}
	if len(boards) == 0 {
		return 0, nil
	}
	e.Agents--
	for _, b := range boards {
		w.NextAttackID++
		req := ReconRequest{ID: w.NextAttackID, FromBoard: w.Config.BoardID, FromOwner: e.Owner}
		pkt := w.outboxFor(b)
		pkt.Recon = append(pkt.Recon, req)
	}
	return len(boards), nil
}
