package game

import (
	"fmt"
	"math"
	"slices"
	"testing"
	"time"
)

// noLimit is a packet size no test reply comes near.
const noLimit = 1 << 30

func echoTo(board string, node int, sent ...string) Packet {
	p := Packet{FromBoard: "The Eclipse", ToBoard: board, ToNode: node, Date: "2026-08-06"}
	for _, s := range sent {
		p.TimeChecks = append(p.TimeChecks, TimeCheck{From: board, To: "The Eclipse", Sent: s})
	}
	return p
}

// A board back from downtime answers every probe that waited for it. Each
// echoed probe used to leave in a packet of its own; they now share one, and
// the board that sent them still measures every round trip on its own send
// time.
func TestEchoedProbesFromOneBoardShareOneReply(t *testing.T) {
	base := time.Date(2026, 8, 6, 12, 0, 0, 0, time.UTC)
	advance := holdClock(t, base)
	here := travelWorld("Nova Hub")
	here.LeagueNodes = []LeagueNode{{Number: 1, Name: "Nova Hub"}, {Number: 2, Name: "The Eclipse"}}
	there := travelWorld("The Eclipse")
	there.LeagueNodes = here.LeagueNodes

	// Three runs a day apart, while The Eclipse is down.
	var probes []Packet
	for range 3 {
		here.Outbox = nil
		here.PingTravelTimes()
		p := here.Outbox[0]
		p.FromNode = 1
		probes = append(probes, p)
		advance(24 * time.Hour)
	}
	// It comes back half a day after the last probe and applies all three.
	advance(-12 * time.Hour)
	for _, p := range probes {
		there.QueueReply(there.receive(p), noLimit)
	}
	if len(there.Outbox) != 1 {
		t.Fatalf("three echoes went out in %d packets, want 1: %+v", len(there.Outbox), there.Outbox)
	}
	reply := there.Outbox[0]
	if len(reply.TimeChecks) != 3 || reply.ToBoard != "Nova Hub" || reply.ToNode != 1 {
		t.Fatalf("the reply is %+v, want three echoes for Nova Hub, node 1", reply)
	}
	for i, tc := range reply.TimeChecks {
		if tc.Sent != probes[i].TimeChecks[0].Sent {
			t.Errorf("echo %d carries %q, want probe %d's %q, in the order they arrived", i, tc.Sent, i, probes[i].TimeChecks[0].Sent)
		}
	}

	here.receive(reply)
	// Elapsed 2.5, 1.5 and 0.5 days, folded as avg = (avg + 2*new)/3:
	// 5/3, then 14/9, then 23/27 — the same as three separate echoes.
	if got, want := here.TravelTimes["The Eclipse"], 23.0/27.0; math.Abs(got-want) > 1e-9 {
		t.Errorf("average after the merged echoes = %v days, want %v", got, want)
	}
}

// Anything but an echo goes in a packet of its own and ends the run of echoes
// before it, so replies keep the order their packets were applied in. That
// keeps answers this board resends by number (a strike result, a trade fill)
// out of any merge, and recon reports too: the far board pairs a spy's intel
// with its result by position in the packet, so a spy's answer and a sweep's
// on the same realm must not share one.
func TestOnlyEchoesAreMergedAndInArrivalOrder(t *testing.T) {
	w := travelWorld("The Eclipse")
	result := Packet{FromBoard: "The Eclipse", ToBoard: "Nova Hub", ToNode: 1, Results: []AttackResult{{ID: 7}}}
	fill := Packet{FromBoard: "The Eclipse", ToBoard: "Nova Hub", ToNode: 1, TradeFills: []IPTradeFill{{ID: 3}}}
	spy := Packet{FromBoard: "The Eclipse", ToBoard: "Nova Hub", ToNode: 1,
		Results: []AttackResult{{ID: 8}}, ReconReports: []SpyReport{{Empire: "Ur", Land: 10}}}
	sweep := Packet{FromBoard: "The Eclipse", ToBoard: "Nova Hub", ToNode: 1, ReconReports: []SpyReport{{Empire: "Ur", Land: 99}}}

	for _, r := range []Packet{
		echoTo("Nova Hub", 1, "a"),
		echoTo("Nova Hub", 1, "b"),
		result,
		echoTo("Nova Hub", 1, "c"),
		fill,
		spy,
		sweep,
		echoTo("Nova Hub", 1, "d"),
		echoTo("Nova Hub", 1, "e"),
	} {
		w.QueueReply(r, noLimit)
	}
	want := []string{"echoes a b", "result 7", "echoes c", "fill 3", "spy 10", "sweep 99", "echoes d e"}
	describe := func(p Packet) string {
		switch {
		case len(p.TimeChecks) > 0:
			s := "echoes"
			for _, tc := range p.TimeChecks {
				s += " " + tc.Sent
			}
			return s
		case len(p.TradeFills) == 1:
			return fmt.Sprintf("fill %d", p.TradeFills[0].ID)
		case len(p.Results) == 1 && len(p.ReconReports) == 1:
			return fmt.Sprintf("spy %d", p.ReconReports[0].Land)
		case len(p.Results) == 1:
			return fmt.Sprintf("result %d", p.Results[0].ID)
		case len(p.ReconReports) == 1:
			return fmt.Sprintf("sweep %d", p.ReconReports[0].Land)
		}
		return p.Contents()
	}
	var got []string
	for _, p := range w.Outbox {
		got = append(got, describe(p))
	}
	if !slices.Equal(got, want) {
		t.Errorf("queued %q, want %q", got, want)
	}
	for i, p := range w.Outbox {
		if p.CarriesAnswers() && len(p.TimeChecks) > 0 {
			t.Errorf("packet %d carries answers and echoes together: %+v", i, p)
		}
	}
}

// An echo is never added to a packet the far board would read only part of,
// or to one already numbered.
func TestEchoesSkipBouncesAndNumberedPackets(t *testing.T) {
	w := travelWorld("The Eclipse")
	w.Outbox = []Packet{{FromBoard: "The Eclipse", ToBoard: "Nova Hub", ToNode: 1, Notice: "upgrade"}}
	w.QueueReply(echoTo("Nova Hub", 1, "a"), noLimit)
	if len(w.Outbox) != 2 || len(w.Outbox[0].TimeChecks) != 0 {
		t.Fatalf("an echo joined a bounce: %+v", w.Outbox)
	}

	w.Outbox = []Packet{echoTo("Nova Hub", 1, "a")}
	w.Outbox[0].Seq = 41
	w.QueueReply(echoTo("Nova Hub", 1, "b"), noLimit)
	if len(w.Outbox) != 2 || len(w.Outbox[0].TimeChecks) != 1 {
		t.Fatalf("an echo joined a packet already numbered: %+v", w.Outbox)
	}
}

// A reply goes to the node named in the packet it answers, which is how one
// reaches a board renamed since or not yet on this roster. Two replies naming
// the same board under different nodes stay apart, and a board the roster
// cannot place still gets its answer.
func TestEchoesKeepTheirNode(t *testing.T) {
	w := travelWorld("The Eclipse")
	w.LeagueNodes = []LeagueNode{{Number: 2, Name: "The Eclipse"}}
	w.QueueReply(echoTo("Old Name", 4, "a"), noLimit)
	w.QueueReply(echoTo("Old Name", 5, "b"), noLimit)
	w.QueueReply(echoTo("Old Name", 5, "c"), noLimit)
	if len(w.Outbox) != 2 {
		t.Fatalf("%d packets queued, want 2 (one per node): %+v", len(w.Outbox), w.Outbox)
	}
	if w.Outbox[0].ToNode != 4 || len(w.Outbox[0].TimeChecks) != 1 ||
		w.Outbox[1].ToNode != 5 || len(w.Outbox[1].TimeChecks) != 2 {
		t.Errorf("replies are %+v, want node 4 with one echo and node 5 with two", w.Outbox)
	}
	if len(w.SysopNotices) != 0 {
		t.Errorf("a reply to a board off the roster was refused: %v", w.SysopNotices)
	}
}

// A merged reply stays under the packet limit by starting another packet,
// rather than growing until the size check before sending throws the whole
// run of echoes away. The size kept as echoes are added matches the packet as
// encoded.
func TestMergedEchoesSplitAtTheSizeLimit(t *testing.T) {
	w := travelWorld("The Eclipse")
	one := encodedSize(echoTo("Nova Hub", 1, "2026-08-06T12:00:00Z"))
	limit := one + 2*echoSize(TimeCheck{From: "Nova Hub", To: "The Eclipse", Sent: "2026-08-06T12:00:00Z"})
	for range 7 {
		w.QueueReply(echoTo("Nova Hub", 1, "2026-08-06T12:00:00Z"), limit)
	}
	if len(w.Outbox) != 3 {
		t.Fatalf("seven echoes at three a packet went out in %d packets, want 3", len(w.Outbox))
	}
	total := 0
	for i, p := range w.Outbox {
		total += len(p.TimeChecks)
		if n := encodedSize(p); n > limit {
			t.Errorf("packet %d is %d bytes, over the %d limit", i, n, limit)
		}
	}
	if total != 7 {
		t.Errorf("%d echoes queued, want all 7", total)
	}
	if got, want := w.replySize.bytes, encodedSize(w.Outbox[2]); got != want {
		t.Errorf("kept size %d, but the packet encodes to %d", got, want)
	}

	// One reply carrying more echoes than fit splits as well.
	w.Outbox = nil
	w.QueueReply(echoTo("Nova Hub", 1, "2026-08-06T12:00:00Z"), limit)
	w.QueueReply(echoTo("Nova Hub", 1, "2026-08-06T12:00:00Z", "2026-08-06T12:00:00Z", "2026-08-06T12:00:00Z",
		"2026-08-06T12:00:00Z", "2026-08-06T12:00:00Z"), limit)
	if len(w.Outbox) != 2 || len(w.Outbox[0].TimeChecks) != 3 || len(w.Outbox[1].TimeChecks) != 3 {
		t.Errorf("six echoes split as %+v, want three and three", w.Outbox)
	}
}

// A merged batch is closed to whatever the run adds afterward. It may already
// be at the packet limit, and the size check before sending would discard the
// whole batch, and the probe or strike added to it, rather than send it. A
// reply holding a single echo still takes the run's own probe, as it always
// has.
func TestMergedEchoesTakeNothingElse(t *testing.T) {
	w := travelWorld("The Eclipse")
	w.LeagueNodes = []LeagueNode{{Number: 1, Name: "Nova Hub"}, {Number: 2, Name: "The Eclipse"}}
	sent := "2026-08-06T12:00:00Z"
	limit := encodedSize(echoTo("Nova Hub", 1, sent, sent))
	w.QueueReply(echoTo("Nova Hub", 1, sent), limit)
	w.QueueReply(echoTo("Nova Hub", 1, sent), limit)
	if len(w.Outbox) != 1 || encodedSize(w.Outbox[0]) != limit {
		t.Fatalf("two echoes did not fill one packet to the limit: %+v", w.Outbox)
	}
	w.PingTravelTimes()
	if len(w.Outbox) != 2 || len(w.Outbox[0].TimeChecks) != 2 || len(w.Outbox[1].TimeChecks) != 1 {
		t.Fatalf("the run's probe went to %+v, want a packet of its own beside the full batch", w.Outbox)
	}
	for i, p := range w.Outbox {
		if n := encodedSize(p); n > limit {
			t.Errorf("packet %d is %d bytes, over the %d limit", i, n, limit)
		}
	}

	w.Outbox = nil
	w.QueueReply(echoTo("Nova Hub", 1, sent), noLimit)
	w.PingTravelTimes()
	if len(w.Outbox) != 1 || len(w.Outbox[0].TimeChecks) != 2 {
		t.Errorf("a one-echo reply and the run's probe went out as %+v, want one packet", w.Outbox)
	}
}

// A reply with nothing in it is not queued, as before.
func TestAnEmptyReplyIsNotQueued(t *testing.T) {
	w := travelWorld("The Eclipse")
	w.QueueReply(Packet{FromBoard: "The Eclipse", ToBoard: "Nova Hub"}, noLimit)
	if len(w.Outbox) != 0 {
		t.Errorf("an empty reply was queued: %+v", w.Outbox)
	}
}
