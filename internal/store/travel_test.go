package store

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/andy5995/immortal-barons/internal/game"
)

// travelBoards is a two-board league with a minimum travel time of two hours,
// so each packet waits one (#110).
// It also undoes any change to the clock.
func travelBoards(t *testing.T) (sender, receiver *board) {
	t.Helper()
	t.Cleanup(func() { game.SetClockOffset(0) })
	dir := t.TempDir()
	roster := []game.LeagueNode{{Number: 1, Name: "Near BBS"}, {Number: 2, Name: "Far BBS"}}
	sender = newBoard(t, filepath.Join(dir, "a"), "Near BBS", roster)
	receiver = newBoard(t, filepath.Join(dir, "b"), "Far BBS", roster)
	for i, b := range []*board{sender, receiver} {
		b.w.Config.DataDir = filepath.Join(dir, string(rune('a'+i)))
		b.w.Config.MinTravelMinutes = 120
	}
	return sender, receiver
}

func (b *board) write(t *testing.T, to, body string) {
	t.Helper()
	b.w.SendIPMessage(b.w.Empires[0], []string{to}, false, body)
	b.run(t)
}

func (b *board) mail() (bodies []string) {
	for _, m := range b.w.Empires[0].Mail {
		bodies = append(bodies, m.Body)
	}
	return bodies
}

// A sender whose clock is ahead must not have its packets wait until that clock
// comes true. They wait from their arrival instead, whether the mailer stamped
// the file with its arrival or kept the sender's wrong time.
func TestAPacketFromAFastClockWaitsFromItsArrival(t *testing.T) {
	for _, tc := range []struct {
		name      string
		keepsTime bool
	}{{"the file has its arrival time", false}, {"the file has the sender's time", true}} {
		t.Run(tc.name, func(t *testing.T) {
			sender, receiver := travelBoards(t)
			const ahead = 100 * 24 * time.Hour
			game.SetClockOffset(ahead)
			sender.write(t, "Far BBS", "hello")
			game.SetClockOffset(0)
			if deliver(t, sender, receiver) == 0 {
				t.Fatal("nothing was sent")
			}
			if tc.keepsTime {
				files, _ := filepath.Glob(filepath.Join(receiver.inbound, "*"))
				for _, f := range files {
					if err := os.Chtimes(f, time.Now().Add(ahead), time.Now().Add(ahead)); err != nil {
						t.Fatal(err)
					}
				}
			}
			if run := receiver.run(t); run.Traveling == 0 || len(receiver.mail()) != 0 {
				t.Fatalf("on arrival: %d waiting, mail %q; want the packet waiting", run.Traveling, receiver.mail())
			}
			game.SetClockOffset(61 * time.Minute)
			if run := receiver.run(t); run.Traveling != 0 || len(receiver.mail()) != 1 {
				t.Errorf("an hour later: %d waiting, mail %q; want the message", run.Traveling, receiver.mail())
			}
		})
	}
}

// A sender's packets are applied in the order it sent them. Its clock is put
// right between two, so the second is stamped earlier than the first and its
// own hour is up sooner; it still waits behind the first, or the receipts would
// call the first one lost.
func TestALaterPacketWaitsBehindAnEarlierOne(t *testing.T) {
	sender, receiver := travelBoards(t)
	game.SetClockOffset(50 * time.Minute)
	sender.write(t, "Far BBS", "first")
	game.SetClockOffset(0)
	sender.write(t, "Far BBS", "second")
	deliver(t, sender, receiver)
	game.SetClockOffset(70 * time.Minute)
	receiver.run(t)
	if got := receiver.mail(); len(got) != 0 {
		t.Fatalf("mail after 70 minutes is %q, want none: the first packet is due at 110", got)
	}
	game.SetClockOffset(111 * time.Minute)
	receiver.run(t)
	if got := receiver.mail(); len(got) != 2 || got[0] != "first" || got[1] != "second" {
		t.Errorf("mail is %q, want both in the order they were sent", got)
	}
}

// A forged packet goes to the held directory as usual. If it waited, the real
// sender's packets, sent earlier and already due, would wait behind it.
func TestAForgedPacketDelaysNobody(t *testing.T) {
	sender, receiver := travelBoards(t)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sender.w.BoardKey = priv
	receiver.w.LeagueNodes = []game.LeagueNode{
		{Number: 1, Name: "Near BBS", PublicKey: hex.EncodeToString(pub)}, {Number: 2, Name: "Far BBS"}}
	sender.w.OutSeq = 10
	sender.write(t, "Far BBS", "real")
	deliver(t, sender, receiver)

	game.SetClockOffset(61 * time.Minute)
	forged, err := json.Marshal(game.Packet{
		FromBoard: "Near BBS", FromNode: 1, ToBoard: "Far BBS", ToNode: 2,
		Protocol: game.Protocol, Seq: 5, Sent: game.Recorded(game.Now()),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(receiver.inbound, "L000-1-5-2.brp"), forged, 0o644); err != nil {
		t.Fatal(err)
	}
	run := receiver.run(t)
	if run.Refused != 1 {
		t.Fatalf("%d packets refused, want the forged one", run.Refused)
	}
	if got := receiver.mail(); run.Traveling != 0 || len(got) != 1 {
		t.Errorf("%d waiting and mail %q, want the real packets applied", run.Traveling, got)
	}
}
