package store

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"testing"

	"github.com/andy5995/immortal-barons/internal/game"
)

// When a packet's name or node belongs to a keyed board, both must be that
// board. Naming a keyed board with an unkeyed, unlisted or other keyed node
// used to pick that node's key or none, so the packet was applied as the named
// board unsigned or signed by the wrong board; and a keyed board giving its own
// node could sign under any other name.
func TestANamedBoardsKeyCannotBeSidestepped(t *testing.T) {
	pubA, secA, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB, secB, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	roster := []game.LeagueNode{
		{Number: 1, Name: "Keyed BBS", PublicKey: hex.EncodeToString(pubA)},
		{Number: 2, Name: "Other Keyed BBS", PublicKey: hex.EncodeToString(pubB)},
		{Number: 3, Name: "Unkeyed BBS"},
		{Number: 4, Name: "Receiver BBS"},
		{Number: 5, Name: "Garbled BBS", PublicKey: hex.EncodeToString(pubA)[:40]},
	}
	for _, tc := range []struct {
		name    string
		from    string
		node    int
		signA   bool // signed with board 1's key
		signB   bool // signed with board 2's key
		applied bool
	}{
		{"unsigned, own node", "Keyed BBS", 1, false, false, false},
		{"unsigned, no node", "Keyed BBS", 0, false, false, false},
		{"unsigned, unkeyed board's node", "Keyed BBS", 3, false, false, false},
		{"unsigned, unlisted node", "Keyed BBS", 9, false, false, false},
		{"signed by another keyed board, its node", "Keyed BBS", 2, false, true, false},
		{"keyed board, signing as an unkeyed one", "Unkeyed BBS", 2, false, true, false},
		{"keyed board, signing as an unlisted one", "Nowhere BBS", 2, false, true, false},
		{"keyed board, as itself", "Keyed BBS", 1, true, false, true},
		{"another keyed board, as itself", "Other Keyed BBS", 2, false, true, true},
		{"unkeyed board, as itself", "Unkeyed BBS", 3, false, false, true},
		{"a board whose roster key does not decode", "Garbled BBS", 5, false, false, false},
		{"a board whose roster key does not decode, no node", "Garbled BBS", 0, false, false, false},
	} {
		cfg := game.DefaultConfig()
		cfg.BoardID = "Receiver BBS"
		cfg.DataDir = t.TempDir()
		w := game.NewWorldSeed(cfg, 1)
		w.LeagueNodes = roster
		p := game.Packet{FromBoard: tc.from, FromNode: tc.node, ToBoard: "Receiver BBS", ToNode: 4, Seq: 5,
			Protocol: game.Protocol, News: []string{"HELLO"}}
		if tc.signA || tc.signB {
			signer := game.NewWorldSeed(game.DefaultConfig(), 1)
			signer.BoardKey = secB
			if tc.signA {
				signer.BoardKey = secA
			}
			if err := signer.SignAsBoard(&p); err != nil {
				t.Fatal(err)
			}
		}
		in := t.TempDir()
		writePacket(t, in, "p", p)
		r, err := readInboundAndRemove(w, in, false)
		if err != nil {
			t.Fatal(err)
		}
		if got := r.Applied == 1; got != tc.applied || (!tc.applied && r.Refused != 1) {
			t.Errorf("%s: applied=%d refused=%d, want applied %v", tc.name, r.Applied, r.Refused, tc.applied)
		}
	}
}
