package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/andy5995/immortal-barons/internal/game"
)

func writeHeldTestPacket(t *testing.T, dir, name string, p game.Packet) string {
	t.Helper()
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// A packet this build cannot read is set aside, not refused: it may carry a
// roster update, mail, or a returning strike that is perfectly good once the
// boards are level, and the sender has no way to know to send it again.
func TestAPacketForAnotherProtocolIsHeldAndLaterReleased(t *testing.T) {
	data, inbound := t.TempDir(), t.TempDir()
	future := game.Packet{FromBoard: "Alpha BBS", Protocol: game.Protocol + 1}
	path := writeHeldTestPacket(t, inbound, "future"+PacketExt, future)

	if err := holdPacket(data, path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("the packet was left in inbound, so it would be re-read every run")
	}
	held := filepath.Join(data, HeldDir, "future"+PacketExt)
	if _, err := os.Stat(held); err != nil {
		t.Fatalf("the packet was not preserved: %v", err)
	}

	// Still unreadable: it stays put rather than being applied.
	moved, _, err := releaseHeld(data, inbound, game.DefaultConfig().HeldMaxAge())
	if err != nil {
		t.Fatal(err)
	}
	if moved != 0 {
		t.Errorf("released %d packets this build still cannot read", moved)
	}

	// Rewrite it as something this build speaks -- standing in for the upgrade.
	writeHeldTestPacket(t, filepath.Join(data, HeldDir), "future"+PacketExt,
		game.Packet{FromBoard: "Alpha BBS", Protocol: game.Protocol})
	moved, _, err = releaseHeld(data, inbound, game.DefaultConfig().HeldMaxAge())
	if err != nil {
		t.Fatal(err)
	}
	if moved != 1 {
		t.Fatalf("released %d packets, want 1", moved)
	}
	// Back to INBOUND, not applied directly: it must go through the league,
	// duplicate, addressing and signature checks like any other packet.
	if _, err := os.Stat(filepath.Join(inbound, "future"+PacketExt)); err != nil {
		t.Errorf("the released packet did not return to inbound: %v", err)
	}
}

// A packet stating no protocol comes from a build older than v0.0.7 and is held
// like any other format this one cannot read. v0.0.7 accepted them so that
// introducing the field did not strand a league; v0.0.8 closes that.
func TestAPacketWithNoProtocolIsHeld(t *testing.T) {
	data, inbound := t.TempDir(), t.TempDir()
	writeHeldTestPacket(t, inbound, "legacy"+PacketExt, game.Packet{FromBoard: "Alpha BBS"})
	if game.SpeaksOurProtocol(0) {
		t.Fatal("a packet stating no protocol must not be readable")
	}
	if moved, _, _ := releaseHeld(data, inbound, game.DefaultConfig().HeldMaxAge()); moved != 0 {
		t.Errorf("releaseHeld touched %d files with no held directory", moved)
	}
}

func TestReleaseHeldIsQuietWithNoHeldDirectory(t *testing.T) {
	moved, _, err := releaseHeld(t.TempDir(), t.TempDir(), game.DefaultConfig().HeldMaxAge())
	if err != nil || moved != 0 {
		t.Errorf("got (%d, %v), want (0, nil)", moved, err)
	}
}

// The asymmetry a three-board rig surfaced, and the reason #229 exists: release
// asks whether THIS build speaks the packet's protocol, so upgrading recovers a
// backlog from a NEWER board and never one from an older board. The board that
// upgrades first is the one that pays, which is the opposite of the assumption
// the guide used to encourage.
func TestOnlyANewerBoardsBacklogIsEverReleased(t *testing.T) {
	for _, tc := range []struct {
		name     string
		protocol int
		want     int
	}{
		{"a newer board's packet, once this build catches up", game.Protocol, 1},
		{"a newer board's packet, before this build catches up", game.Protocol + 1, 0},
		{"an older board's packet, which this build has moved past", game.Protocol - 1, 0},
		{"a packet stating no protocol at all", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, inbound := t.TempDir(), t.TempDir()
			if err := os.MkdirAll(filepath.Join(data, HeldDir), 0o755); err != nil {
				t.Fatal(err)
			}
			writeHeldTestPacket(t, filepath.Join(data, HeldDir), "p"+PacketExt,
				game.Packet{FromBoard: "Alpha BBS", Protocol: tc.protocol})
			moved, _, err := releaseHeld(data, inbound, game.DefaultConfig().HeldMaxAge())
			if err != nil {
				t.Fatal(err)
			}
			if moved != tc.want {
				t.Errorf("released %d, want %d — nothing else ever brings this packet back", moved, tc.want)
			}
		})
	}
}

// A held packet's age is what expires it, so a move must not restart the clock
// — the copy fallback (inbound is often the mailer's own mount) once did (#264).
func TestMoveFileKeepsTheModificationTime(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "a.brp")
	if err := os.WriteFile(src, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-20 * 24 * time.Hour)
	if err := os.Chtimes(src, old, old); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "b.brp")
	if err := copyThenRemove(src, dst); err != nil {
		t.Fatal(err)
	}
	// The source must be GONE: this is a move. Windows refuses to delete a file
	// that is still open, which is how a deferred close in the copy path showed
	// up as a packet delivered twice there and nowhere else.
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Errorf("the source survived the move (stat err = %v)", err)
	}
	info, err := os.Stat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.ModTime(); got.Sub(old).Abs() > time.Second {
		t.Errorf("the copy is stamped %v, want the source's %v", got, old)
	}
}
