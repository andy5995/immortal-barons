package store

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"slices"
	"testing"

	"github.com/andy5995/immortal-barons/internal/game"
)

// A packet that fails its board's signature check is not recorded as arrived,
// so a forger cannot name a lost answer and stop its resend (#393). One from a
// board with no key on the roster cannot be checked and counts as before.
func TestAForgedPacketIsNotCountedAsArrived(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cfg := game.DefaultConfig()
	cfg.BoardID = "Receiver BBS"
	cfg.DataDir = t.TempDir()
	w := game.NewWorldSeed(cfg, 1)
	w.LeagueNodes = []game.LeagueNode{
		{Number: 1, Name: "Keyed BBS", PublicKey: hex.EncodeToString(pub)},
		{Number: 2, Name: "Unkeyed BBS"},
		{Number: 3, Name: "Receiver BBS"},
	}
	inbound := t.TempDir()
	writePacket(t, inbound, "forged", game.Packet{FromBoard: "Keyed BBS", FromNode: 1, ToBoard: "Receiver BBS", ToNode: 3, Seq: 5})
	writePacket(t, inbound, "unkeyed", game.Packet{FromBoard: "Unkeyed BBS", FromNode: 2, ToBoard: "Receiver BBS", ToNode: 3, Seq: 7})
	result, err := readInboundAndRemove(w, inbound, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Refused != 1 {
		t.Fatalf("refused %d packets, want the forged one", result.Refused)
	}
	if slices.Contains(w.Arrived["Keyed BBS"], 5) {
		t.Error("the forged packet was recorded as arrived")
	}
	if !slices.Contains(w.Arrived["Unkeyed BBS"], 7) {
		t.Errorf("Arrived = %v, want the unkeyed board's packet counted", w.Arrived)
	}
}
