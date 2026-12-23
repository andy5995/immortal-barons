package play

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andy5995/immortal-barons/internal/bulletin"
)

// TestAnUnreadableBulletinDoesNotEndTheLogin: a bad file in a folder the sysop
// manages used to turn every caller away (#341). A dangling link stands in for a
// file with bad permissions, which root reads anyway.
func TestAnUnreadableBulletinDoesNotEndTheLogin(t *testing.T) {
	cfg := cfgIn(t.TempDir())
	dir := bulletin.Dir(cfg.DataDir, bulletin.Local)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("missing", filepath.Join(dir, "bad.txt")); err != nil {
		t.Skip("cannot make a symbolic link here:", err)
	}
	f := &fakeSession{keys: []rune(" \r1Testrealm\ry")}
	_, err := Run(f, Identity{Handle: "Khan"}, cfg, "2026-07-03")
	if out := f.out.String(); !strings.Contains(out, "Game Bulletins") {
		t.Fatalf("the caller did not reach the opening menu (%v):\n%s", err, out)
	}
}
