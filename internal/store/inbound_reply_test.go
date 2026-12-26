package store

import (
	"fmt"
	"testing"

	"github.com/andy5995/immortal-barons/internal/game"
)

// A board back from downtime finds a probe from every run another board made
// while it was away. It answers them in one packet, not one packet each: a
// board in a live league once wrote more than 650 packets to one board in a
// single run this way. A packet with more than echoes in it still gets a reply
// of its own.
func TestReadInboundAnswersWaitingProbesInOnePacket(t *testing.T) {
	inbound := t.TempDir()
	for seq := 1; seq <= 5; seq++ {
		writePacket(t, inbound, fmt.Sprintf("probe-%d", seq), game.Packet{
			FromBoard: "Origin BBS", FromNode: 5, ToBoard: "Receiver BBS", Seq: uint64(seq),
			TimeChecks: []game.TimeCheck{{From: "Origin BBS", To: "Receiver BBS", Sent: fmt.Sprintf("2026-12-20T%02d:00:00Z", seq)}},
		})
	}
	writePacket(t, inbound, "probe-6", game.Packet{
		FromBoard: "Origin BBS", FromNode: 5, ToBoard: "Receiver BBS", Seq: 6,
		Recon:      []game.ReconRequest{{TargetEmpire: ""}},
		TimeChecks: []game.TimeCheck{{From: "Origin BBS", To: "Receiver BBS", Sent: "2026-12-20T06:00:00Z"}},
	})

	cfg := game.DefaultConfig()
	cfg.BoardID = "Receiver BBS"
	w := game.NewWorldSeed(cfg, 1)
	w.LeagueNodes = []game.LeagueNode{{Number: 5, Name: "Origin BBS"}, {Number: 9, Name: "Receiver BBS"}}
	w.AddHuman("alice", "Alethia") // something for the recon request to report

	result, err := readInboundAndRemove(w, inbound, false)
	if err != nil {
		t.Fatalf("ReadInbound: %v", err)
	}
	if result.Applied != 6 {
		t.Fatalf("Applied = %d, want 6", result.Applied)
	}
	if len(w.Outbox) != 2 {
		t.Fatalf("six probes were answered in %d packets, want 2: %+v", len(w.Outbox), w.Outbox)
	}
	echoes, recon := w.Outbox[0], w.Outbox[1]
	if echoes.ToBoard != "Origin BBS" || echoes.ToNode != 5 || len(echoes.TimeChecks) != 5 {
		t.Errorf("first reply is %+v, want the five echo-only probes for Origin BBS, node 5", echoes)
	}
	for i, tc := range echoes.TimeChecks {
		if want := fmt.Sprintf("2026-12-20T%02d:00:00Z", i+1); tc.Sent != want {
			t.Errorf("echo %d was sent %s, want %s: echoes leave in the order applied", i, tc.Sent, want)
		}
	}
	if len(recon.TimeChecks) != 1 || len(recon.ReconReports) == 0 {
		t.Errorf("the probe that came with a recon request was answered as %+v, want its own reply", recon)
	}
}
