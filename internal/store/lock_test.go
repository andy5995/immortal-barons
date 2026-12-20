package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLockIsExclusive(t *testing.T) {
	cfg := cfgIn(t.TempDir())
	l1, err := Lock(cfg, false)
	if err != nil {
		t.Fatalf("first lock should succeed: %v", err)
	}
	if _, err := Lock(cfg, false); !errors.Is(err, ErrBusy) {
		t.Errorf("second non-blocking lock should be ErrBusy, got %v", err)
	}
	if err := l1.Release(); err != nil {
		t.Fatalf("release: %v", err)
	}
	l2, err := Lock(cfg, false)
	if err != nil {
		t.Fatalf("lock after release should succeed: %v", err)
	}
	l2.Release()
}

// A command pointed at a directory with no game must leave no trace there: no
// game.lock in a folder that exists, and no folder where none did (#431).
func TestLockGameCreatesNothingWithoutAWorld(t *testing.T) {
	empty := t.TempDir()
	missing := filepath.Join(t.TempDir(), "missing")
	for _, dir := range []string{empty, missing} {
		if _, err := LockGame(cfgIn(dir), true); !errors.Is(err, ErrNoWorld) {
			t.Errorf("%s: want ErrNoWorld, got %v", dir, err)
		}
	}
	if _, err := os.Stat(filepath.Join(empty, "game.lock")); !os.IsNotExist(err) {
		t.Errorf("game.lock was created in a directory with no game (stat: %v)", err)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Errorf("a missing data directory was created (stat: %v)", err)
	}
}
