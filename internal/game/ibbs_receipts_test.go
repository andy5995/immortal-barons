package game

import (
	"reflect"
	"testing"
	"time"
)

// A board answers what the far board asks about, however many packets that
// board sent before an answer got back, and forgets what it no longer asks
// about (#393).
func TestAnswersFollowTheQuestion(t *testing.T) {
	cfg := DefaultConfig()
	cfg.BoardID = "A"
	w := NewWorldSeed(cfg, 1)
	w.LeagueNodes = []LeagueNode{{Number: 1, Name: "A"}, {Number: 2, Name: "B"}, {Number: 3, Name: "C"}}
	// B sends 300 packets before any answer reaches it, so each asks about
	// every earlier one, cut at maxAsks.
	var asked []uint64
	for s := uint64(1); s <= 300; s++ {
		w.NoteArrival(Packet{FromBoard: "B", Seq: s, Waiting: map[string][]uint64{"A": asked[:min(len(asked), maxAsks)]}})
		asked = append(asked, s)
	}
	p := Packet{ToBoard: "B"}
	w.stampReceipts(&p)
	if got := p.Received["B"]; len(got) != 300 || got[0] != 1 || got[299] != 300 {
		t.Fatalf("answer to B lists %d numbers (%v...), want all 300", len(got), got[:min(len(got), 5)])
	}
	// Answered, B asks about nothing older than its next packet.
	w.NoteArrival(Packet{FromBoard: "B", Seq: 301})
	w.NoteArrival(Packet{FromBoard: "C", Seq: 7})
	w.awaitReceipt(Packet{FromBoard: "A", ToBoard: "C", Seq: 40})
	p = Packet{}
	w.stampReceipts(&p)
	want := map[string][]uint64{"B": {301}, "C": {7}}
	if !reflect.DeepEqual(p.Received, want) || !reflect.DeepEqual(p.Waiting, map[string][]uint64{"C": {40}}) {
		t.Errorf("broadcast: Received %v Waiting %v, want %v and C asked about 40", p.Received, p.Waiting, want)
	}
}

// After a reset, a packet from the old game is dropped as seen, so a resend of
// one cannot reach the new game.
func TestAResetDropsOldGamePackets(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	w.SeenPacket(Packet{FromBoard: "B", Seq: 510})
	w.Reset()
	if !w.IsPacketSeen(Packet{FromBoard: "B", Seq: 500}) {
		t.Error("packet 500, written before 510 in the old game, would apply to the new one")
	}
	if w.IsPacketSeen(Packet{FromBoard: "B", Seq: 511}) {
		t.Error("packet 511 counts as seen after the reset")
	}
}

// awaiting makes a board that sent packets seqs to B and is waiting on them.
func awaiting(seqs ...uint64) *World {
	cfg := DefaultConfig()
	cfg.BoardID = "A"
	w := NewWorldSeed(cfg, 1)
	for _, s := range seqs {
		w.awaitReceipt(Packet{FromBoard: "A", ToBoard: "B", Seq: s})
		w.OutSeq = s
	}
	return w
}

func receipt(seqs ...uint64) Packet {
	return Packet{FromBoard: "B", ToBoard: "A", Received: map[string][]uint64{"A": seqs}}
}

// A receipt naming a packet confirms it; one leaving a packet out while naming
// a later one shows it was lost; a lost packet a later receipt names after all
// was only overtaken, and is confirmed.
func TestNoteReceiptsFindsLostPackets(t *testing.T) {
	w := awaiting(10, 11, 12)
	w.noteReceipts(receipt(10, 12), false)
	if _, ok := w.Awaiting["B"][10]; ok {
		t.Error("packet 10 is still awaited after a receipt named it")
	}
	if !w.Awaiting["B"][11].Lost {
		t.Error("packet 11 is not lost, though a receipt names 12 and not 11")
	}
	w.noteReceipts(receipt(11, 12), false)
	if len(w.Awaiting["B"]) != 0 {
		t.Errorf("Awaiting = %v, want nothing once 11 turned up", w.Awaiting)
	}
}

// A copy sent again is judged only by a receipt naming a packet numbered
// after it went out, so a receipt written before the resend arrived cannot
// call the resend lost.
func TestAResendIsJudgedByLaterReceipts(t *testing.T) {
	w := awaiting(10, 11)
	w.noteReceipts(receipt(11), false)
	w.NoteResent("B", 10)
	w.noteReceipts(receipt(11), false)
	if w.Awaiting["B"][10].Lost {
		t.Error("the resend of 10 counts as lost on a receipt that names nothing sent after it")
	}
	w.awaitReceipt(Packet{FromBoard: "A", ToBoard: "B", Seq: 13})
	w.noteReceipts(receipt(11, 13), false)
	if !w.Awaiting["B"][10].Lost {
		t.Error("the resend of 10 is not lost, though a receipt names 13, sent after it")
	}
}

// A packet no receipt confirmed within ReceiptAge is let go with a notice,
// unless its board has sent nothing since, which the silent-link notice covers.
func TestUnconfirmedPacketsExpireWithANotice(t *testing.T) {
	sent := time.Now()
	later := sent.Add(ReceiptAge + time.Hour)
	for _, tc := range []struct {
		name  string
		heard bool
		want  int
	}{
		{"still sending", true, 1},
		{"silent", false, 0},
	} {
		w := awaiting(10)
		a := w.Awaiting["B"][10]
		a.Sent = Recorded(sent)
		w.Awaiting["B"][10] = a
		if tc.heard {
			w.noteReceipts(Packet{FromBoard: "B", ToBoard: "A"}, false) // no receipt at all
		}
		w.PlanResends(later)
		if len(w.Awaiting) != 0 || len(w.SysopNotices) != tc.want {
			t.Errorf("%s: Awaiting %v, notices %q, want nothing awaited and %d notice(s)", tc.name, w.Awaiting, w.SysopNotices, tc.want)
		}
	}
}

// A lost packet is sent again MaxResends times, then given up on with one
// notice.
func TestPlanResendsCapsAPacket(t *testing.T) {
	w := awaiting(10)
	now := time.Now()
	next := uint64(20)
	for i := range MaxResends {
		w.awaitReceipt(Packet{FromBoard: "A", ToBoard: "B", Seq: next})
		w.OutSeq = next
		w.noteReceipts(receipt(next), false)
		next++
		resend, giveUp := w.PlanResends(now)
		if !reflect.DeepEqual(resend, map[string][]uint64{"B": {10}}) || giveUp != nil {
			t.Fatalf("round %d: resend %v, give up %v, want packet 10 sent again", i+1, resend, giveUp)
		}
		w.NoteResent("B", 10)
	}
	w.awaitReceipt(Packet{FromBoard: "A", ToBoard: "B", Seq: next})
	w.noteReceipts(receipt(next), false)
	resend, giveUp := w.PlanResends(now)
	if resend != nil || !reflect.DeepEqual(giveUp, map[string][]uint64{"B": {10}}) {
		t.Fatalf("after %d resends: resend %v, give up %v, want packet 10 given up", MaxResends, resend, giveUp)
	}
	w.NoteGivenUp("B", giveUp["B"], false)
	if r, g := w.PlanResends(now); r != nil || g != nil {
		t.Errorf("after giving up: resend %v, give up %v, want nothing", r, g)
	}
	if len(w.SysopNotices) != 1 {
		t.Errorf("notices = %q, want one", w.SysopNotices)
	}
}
