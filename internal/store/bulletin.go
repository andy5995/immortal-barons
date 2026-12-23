package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/andy5995/immortal-barons/internal/bulletin"
	"github.com/andy5995/immortal-barons/internal/game"
)

// Bulletin syncing: the filesystem half of internal/game/bulletin.go.
//
// Two directions meet here. A board's OWN bulletins (bull/local) are read off
// disk and recorded, which is what puts a newly added one in the news. The
// LEAGUE's (bull/league) go the other way on a member board — the Coordinator's
// packet is authoritative and this writes it out — while on the Coordinator's
// own board they are read off disk like the local ones and handed back for
// broadcast.

// SyncBulletins reconciles the bulletin directories with the world. It returns
// the league set to broadcast, which is nil anywhere but the Coordinator's
// board: every other board receives that set rather than authoring it.
//
// A file it cannot read or write is returned as a problem and the rest goes on,
// so a caller has a world worth saving either way. A scope with an unreadable
// file is not recorded, and the Coordinator's is not broadcast: each is a
// complete set, so leaving the file out would withdraw it.
//
// Call it inside whatever transaction owns the world — a login's maintenance
// pass, or a planetary run — since it files news and updates digests.
func SyncBulletins(w *game.World) (*game.BulletinSet, []error) {
	dataDir := w.Config.DataDir
	var problems []error
	// Anything a Coordinator packet just delivered reaches the disk first, so the
	// scan below sees the same files the world already recorded. A file that could
	// not be written is tried again when the Coordinator next sends the set.
	if set := w.PendingBulletins; set != nil {
		w.LeagueBulletinFaults = nil
		for _, err := range writeLeagueBulletins(dataDir, set.Files) {
			w.LeagueBulletinFaults = append(w.LeagueBulletinFaults, err.Error())
		}
		w.PendingBulletins = nil
	} else if !receivesLeagueBulletins(w) {
		w.LeagueBulletinFaults = nil // the folder is this sysop's own now
	}
	for _, f := range w.LeagueBulletinFaults {
		problems = append(problems, errors.New(f))
	}
	local, bad := readBulletins(dataDir, bulletin.Local)
	if len(bad) == 0 {
		w.RecordBulletins(bulletin.Local, local)
	}
	problems = append(problems, bad...)
	// bull/league is read off disk everywhere EXCEPT a member board, where the
	// Coordinator's packet is authoritative and a local edit would be reverted
	// on the next run anyway. A stand-alone board has no Coordinator, so what a
	// sysop puts there is theirs and is recorded like the local ones.
	if receivesLeagueBulletins(w) {
		return nil, problems
	}
	league, bad := readBulletins(dataDir, bulletin.League)
	if len(bad) > 0 {
		return nil, append(problems, bad...)
	}
	w.RecordBulletins(bulletin.League, league)
	if !w.IsLeagueCoordinator() {
		return nil, problems // nothing to broadcast: this board is not in a league
	}
	return &game.BulletinSet{Files: league}, problems
}

// bulletinProblem words a failure for the sysop. Only the cause of a path error
// is kept: a temporary file's random name in it would make the same fault look
// new, and raise the alarm again, on every run.
func bulletinProblem(verb string, u bulletin.Unreadable) error {
	cause := u.Err
	var pe *os.PathError
	var le *os.LinkError
	if errors.As(cause, &pe) {
		cause = pe.Err
	} else if errors.As(cause, &le) {
		cause = le.Err
	}
	return fmt.Errorf("Could not %s %s/%s: %w.", verb, bulletin.Root, u.File(), cause)
}

// receivesLeagueBulletins reports whether this board's bull/league is filled by
// the League Coordinator rather than by its own sysop.
func receivesLeagueBulletins(w *game.World) bool {
	return !w.IsLeagueCoordinator() && w.CoordinatorBoardID() != ""
}

// readBulletins loads one scope's bulletins with their contents. A file past
// bulletin.MaxSize, or one that would take the set past bulletin.MaxSetSize, is
// skipped rather than carried: on the Coordinator's board this set is copied
// into a packet bound for every other board.
func readBulletins(dataDir string, scope bulletin.Scope) ([]game.BulletinFile, []error) {
	listed, bad := bulletin.List(dataDir, scope)
	var problems []error
	for _, u := range bad {
		problems = append(problems, bulletinProblem("read", u))
	}
	var out []game.BulletinFile
	total := 0
	for _, b := range listed {
		data, err := os.ReadFile(b.Path)
		if err != nil {
			if os.IsNotExist(err) {
				continue // removed between the listing and the read
			}
			problems = append(problems, bulletinProblem("read", bulletin.Unreadable{Scope: scope, Name: b.Name, Err: err}))
			continue
		}
		if len(data) > bulletin.MaxSize || total+len(data) > bulletin.MaxSetSize {
			continue
		}
		total += len(data)
		out = append(out, game.BulletinFile{Name: b.Name, Title: b.Title, Data: data})
	}
	return out, problems
}

// writeLeagueBulletins makes bull/league match the Coordinator's set exactly:
// files whose contents differ are rewritten, and ones the league no longer
// carries are removed. Rewriting only what differs keeps a sysop's directory
// timestamps meaningful, and means a run where nothing changed touches nothing. A
// copy that cannot be read counts as differing, so it is replaced.
func writeLeagueBulletins(dataDir string, files []game.BulletinFile) []error {
	var problems []error
	failed := func(verb, name string, err error) {
		problems = append(problems, bulletinProblem(verb, bulletin.Unreadable{Scope: bulletin.League, Name: name, Err: err}))
	}
	keep := make(map[string]bool, len(files))
	for _, f := range files {
		if !bulletin.SafeName(f.Name) {
			continue
		}
		keep[f.Name] = true
		current, err := os.ReadFile(filepath.Join(bulletin.Dir(dataDir, bulletin.League), f.Name))
		if err == nil && bulletin.Digest(current) == bulletin.Digest(f.Data) {
			continue
		}
		if err := bulletin.Write(dataDir, bulletin.League, f.Name, f.Data); err != nil {
			failed("write", f.Name, err)
		}
	}
	existing, bad := bulletin.List(dataDir, bulletin.League)
	var names []string
	for _, b := range existing {
		names = append(names, b.Name)
	}
	for _, u := range bad {
		if u.Name == "" {
			failed("read", "", u.Err)
			continue
		}
		names = append(names, u.Name)
	}
	for _, name := range names {
		if keep[name] {
			continue
		}
		if err := bulletin.Remove(dataDir, bulletin.League, name); err != nil {
			failed("remove", name, err)
		}
	}
	return problems
}
