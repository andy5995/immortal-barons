package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/andy5995/immortal-barons/internal/bulletin"
	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/mod"
)

// An inbound file over its cap is set aside without being read into memory,
// and the packets beside it are still applied (#340). The file is sparse, so
// the test costs no disk, and a read of it would take the full size in memory.
func TestReadInboundSetsAsideAnOversizedFile(t *testing.T) {
	inbound := t.TempDir()
	writePacket(t, inbound, "a-good-one", game.Packet{FromBoard: "Origin BBS", FromNode: 5, Seq: 1})
	huge := filepath.Join(inbound, "b-huge.brp")
	f, err := os.Create(huge)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(MaxInboundFile + 1); err != nil {
		t.Fatal(err)
	}
	f.Close()
	old := time.Now().Add(-2 * quarantineGrace)
	if err := os.Chtimes(huge, old, old); err != nil {
		t.Fatal(err)
	}
	cfg := game.DefaultConfig()
	cfg.BoardID = "Receiver BBS"
	cfg.DataDir = t.TempDir()
	w := game.NewWorldSeed(cfg, 1)
	result, err := readInboundAndRemove(w, inbound, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Applied != 1 || result.Quarantined != 1 {
		t.Fatalf("applied %d, set aside %d; want 1 and 1", result.Applied, result.Quarantined)
	}
	if !strings.Contains(strings.Join(w.SysopNotices, "\n"), "size limit") {
		t.Errorf("the notice does not name the size: %v", w.SysopNotices)
	}
}

// ReadCapped takes a file of exactly the limit and refuses one byte more.
func TestReadCappedRefusesPastTheLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x")
	if err := os.WriteFile(path, []byte("12345"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadCapped(path, 4); !errors.Is(err, ErrTooLarge) {
		t.Errorf("5 bytes against a limit of 4: %v", err)
	}
	if data, err := ReadCapped(path, 5); err != nil || string(data) != "12345" {
		t.Errorf("5 bytes against a limit of 5: %q, %v", data, err)
	}
}

// The largest packets a board writes still fit under MaxPacketSize: a reset
// carrying the largest mod set a game may list, even if JSON writes every byte
// of it as a six-byte escape, and the whole league bulletin set as base64. A
// megabyte is left for the rest of each packet.
func TestTheLargestPacketsFitTheLimit(t *testing.T) {
	if worst := 6*mod.MaxModSetSize + 1<<20; worst > MaxPacketSize {
		t.Errorf("a reset's mods can take %d bytes, over MaxPacketSize %d", worst, MaxPacketSize)
	}
	if worst := (bulletin.MaxSetSize+2)/3*4 + 1<<20; worst > MaxPacketSize {
		t.Errorf("the league bulletins can take %d bytes, over MaxPacketSize %d", worst, MaxPacketSize)
	}
}

// A packet past MaxPacketSize is taken out before it is numbered, so it costs
// no sequence number, and the sysop is told; the packets beside it still go.
func TestAnOversizedPacketIsNotNumbered(t *testing.T) {
	cfg := game.DefaultConfig()
	cfg.BoardID = "Sender BBS"
	cfg.DataDir = t.TempDir()
	w := game.NewWorldSeed(cfg, 1)
	w.Outbox = []game.Packet{
		{FromBoard: "Sender BBS", ToBoard: "Far BBS", Bulletins: &game.BulletinSet{Files: []game.BulletinFile{{Name: "big.txt", Data: make([]byte, MaxPacketSize)}}}},
		{FromBoard: "Sender BBS", ToBoard: "Far BBS"},
	}
	dropOversized(w)
	if len(w.Outbox) != 1 || w.Outbox[0].Bulletins != nil {
		t.Fatalf("outbox after the check: %d packets", len(w.Outbox))
	}
	if !strings.Contains(strings.Join(w.SysopNotices, "\n"), "was not sent") {
		t.Errorf("no notice: %v", w.SysopNotices)
	}
	w.StampOutbox()
	if w.Outbox[0].Seq != 1 {
		t.Errorf("the packet that went has seq %d, want 1: the refused one took a number", w.Outbox[0].Seq)
	}
}
