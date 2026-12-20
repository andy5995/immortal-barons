package store

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/andy5995/immortal-barons/internal/game"
)

// ErrBusy means another session holds the game lock.
var ErrBusy = errors.New("game is busy")

type FileLock struct{ f *os.File }

// Lock takes the exclusive game lock. With block=false it returns ErrBusy
// immediately if the lock is held; with block=true it waits. The actual
// locking primitive is platform-specific (flock on Unix, LockFileEx on
// Windows) — see lock_unix.go and lock_windows.go.
//
// SCOPE: this guards several nodes of ONE BBS, on ONE host, against a LOCAL
// filesystem. It is not a general distributed lock, and the docs say so (#135).
//
// Do not "improve" multi-node reach by pointing DataDir at a network share.
// Two things break there, and neither announces itself:
//
//   - The two primitives are unrelated. flock is advisory and whole-file;
//     LockFileEx is mandatory and byte-range, with its own bookkeeping. A
//     Windows node and a Unix node on one directory are not expected to exclude
//     each other at all — both would take "the lock" and proceed. (Reasoned
//     from the two APIs; not reproduced. #135 names the experiment.)
//   - flock over NFS is emulated and depends on the server's configuration, and
//     over SMB the semantics do not map cleanly.
//
// The failure is silent. Save is atomic, so each node writes a complete,
// well-formed world and the last writer wins: no error, no corruption, just a
// turn that is gone. That is why this is a comment and not a runtime check —
// there is nothing here that could detect it.
func Lock(cfg game.Config, block bool) (*FileLock, error) {
	return LockPath(filepath.Join(cfg.DataDir, "game.lock"), block)
}

// LockGame is Lock for a command that works on an existing game. It returns
// ErrNoWorld, creating nothing, when DataDir holds no world.json: Lock creates
// the directory and game.lock, and a mistyped -data (a mod folder, say) would
// otherwise be left holding both after the load failed (#431). -reset, which
// creates the game, the door, which locks only after a load found it, and the
// FTN transport, which never loads it, take Lock directly.
func LockGame(cfg game.Config, block bool) (*FileLock, error) {
	// Any other Stat error is left to Load, which retries the sharing
	// violations a Windows node's save can cause (retryShared).
	if _, err := os.Stat(worldPath(cfg)); os.IsNotExist(err) {
		return nil, ErrNoWorld
	}
	return Lock(cfg, block)
}

// LockPath takes an exclusive lock through the named local lock file. It uses
// the same platform-specific primitives and has the same local-filesystem scope
// as Lock, but lets a subsystem serialize itself without blocking the game.
func LockPath(path string, block bool) (*FileLock, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	locked, err := LockFile(f, block)
	if err != nil {
		f.Close()
		return nil, err
	}
	return locked, nil
}

// LockFile takes an exclusive lock on an already-open file. On success the
// returned lock owns f and Release closes it; on failure the caller still owns
// f. This lets an O_EXCL protocol lock the exact file it created.
func LockFile(f *os.File, block bool) (*FileLock, error) {
	if err := lockFile(f, block); err != nil {
		return nil, err
	}
	return &FileLock{f: f}, nil
}

func (l *FileLock) Release() error {
	unlockFile(l.f)
	return l.f.Close()
}
