package game

import (
	"reflect"
	"slices"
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
	w.awaitReceipt(answer("C", 40))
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

// answer is packet seq from A to board carrying a result, the kind sent again
// when lost.
func answer(board string, seq uint64) Packet {
	return Packet{FromBoard: "A", ToBoard: board, Seq: seq, Results: []AttackResult{{}}}
}

// awaiting makes a board that sent answers seqs to B and is waiting on them.
func awaiting(seqs ...uint64) *World {
	cfg := DefaultConfig()
	cfg.BoardID = "A"
	w := NewWorldSeed(cfg, 1)
	for _, s := range seqs {
		w.awaitReceipt(answer("B", s))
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
	w.awaitReceipt(answer("B", 13))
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
		w.awaitReceipt(answer("B", next))
		w.OutSeq = next
		w.noteReceipts(receipt(next), false)
		next++
		resend, giveUp := w.PlanResends(now)
		if !reflect.DeepEqual(resend, map[string][]uint64{"B": {10}}) || giveUp != nil {
			t.Fatalf("round %d: resend %v, give up %v, want packet 10 sent again", i+1, resend, giveUp)
		}
		w.NoteResent("B", 10)
	}
	w.awaitReceipt(answer("B", next))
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

// Only a packet carrying in-flight items or answers is waited on, and only an
// answer is sent again. A lost strike is let go so the lost-forces timer can
// bring it home; one confirmed arrived holds its force for ReceiptAge, while
// the far board may still be resending its result (#393).
func TestOnlyAnswersAreSentAgain(t *testing.T) {
	w := awaiting(10)
	w.awaitReceipt(Packet{FromBoard: "A", ToBoard: "B", Seq: 11, IPMessages: []IPMessage{{}}})
	w.InFlight = []InFlightStrike{{ID: 1, Kind: "attack", TargetBoard: "B"}, {ID: 2, Kind: "attack", TargetBoard: "B"}}
	w.awaitReceipt(Packet{FromBoard: "A", ToBoard: "B", Seq: 12, Attacks: []RemoteAttack{{ID: 1}}})
	w.awaitReceipt(Packet{FromBoard: "A", ToBoard: "B", Seq: 13, Attacks: []RemoteAttack{{ID: 2}}})
	w.OutSeq = 14
	if _, ok := w.Awaiting["B"][11]; ok {
		t.Error("a packet of mail is waited on")
	}
	now := time.Now()
	w.awaitReceipt(answer("B", 14))
	w.noteReceipts(receipt(13, 14), false)
	resend, _ := w.PlanResends(now)
	if !reflect.DeepEqual(resend, map[string][]uint64{"B": {10}}) {
		t.Errorf("resend = %v, want only the answer, 10", resend)
	}
	if w.awaitingAnswer(w.InFlight[0], now) {
		t.Error("strike 1's packet was lost, but the timer still waits on it")
	}
	if !w.awaitingAnswer(w.InFlight[1], now) {
		t.Error("strike 2 arrived, but the timer may return it before its result can be resent")
	}
	if w.awaitingAnswer(w.InFlight[1], now.Add(ReceiptAge+time.Hour)) {
		t.Error("strike 2 is still held after ReceiptAge")
	}
}

// A sender whose receipts stop coming back keeps asking about its oldest
// maxAsks packets while thousands more arrive. The receiver's record is capped,
// but never drops a number still asked about, so none of them looks lost when
// answers flow again (#393).
func TestTheArrivalRecordKeepsWhatIsAsked(t *testing.T) {
	for _, total := range []uint64{2*maxAsks + 1, 1000, 5000} {
		cfg := DefaultConfig()
		cfg.BoardID = "A"
		w := NewWorldSeed(cfg, 1)
		var asked []uint64
		for s := uint64(1); s <= total; s++ {
			w.NoteArrival(Packet{FromBoard: "B", Seq: s, Waiting: map[string][]uint64{"A": asked}})
			if len(asked) < maxAsks {
				asked = append(asked, s)
			}
		}
		got := w.Arrived["B"]
		if len(got) > 2*maxAsks {
			t.Errorf("%d packets: the record holds %d numbers, over the cap of %d", total, len(got), 2*maxAsks)
		}
		for _, s := range asked {
			if !slices.Contains(got, s) {
				t.Errorf("%d packets: asked-about packet %d was dropped from the record", total, s)
				break
			}
		}
		if !slices.Contains(got, total) {
			t.Errorf("%d packets: the newest arrival is missing", total)
		}
	}
}

// A packet the far board holds for its ruleset is listed apart from the ones
// it applied, and its sender keeps the strike out while it is held: the far
// board may still apply it. The hold ends the pause when a receipt shows the
// packet gone, and the backstop ends it if no receipt ever does (#397).
func TestAStrikeHeldForItsRulesetStaysOut(t *testing.T) {
	// The far board's side: a held packet is in Holding, not Received.
	cfg := DefaultConfig()
	cfg.BoardID = "faraway"
	far := NewWorldSeed(cfg, 1)
	far.LeagueNodes = []LeagueNode{{Number: 1, Name: "faraway"}, {Number: 2, Name: "home"}}
	far.NoteHeld(Packet{FromBoard: "home", Seq: 5})
	p := Packet{ToBoard: "home"}
	far.stampReceipts(&p)
	if !reflect.DeepEqual(p.Holding, map[string][]uint64{"home": {5}}) || len(p.Received["home"]) != 0 {
		t.Fatalf("Holding %v Received %v, want 5 held and nothing received", p.Holding, p.Received)
	}

	start := func() *World {
		w, _ := launchedStrike(t, 3)
		w.Config.BoardID = "home"
		w.awaitReceipt(Packet{FromBoard: "home", ToBoard: "faraway", Seq: 5, Attacks: []RemoteAttack{{ID: w.InFlight[0].ID}}})
		w.OutSeq = 5
		w.noteReceipts(Packet{FromBoard: "faraway", Holding: map[string][]uint64{"home": {5}}}, false)
		return w
	}
	recovered := func(w *World, from, to int) int {
		base := w.InFlight[0].LaunchedDay
		for d := from; d <= to; d++ {
			w.GameDay = base + d
			if w.ReturnLostForces(nil) > 0 {
				return d
			}
		}
		return -1
	}

	w := start()
	if !w.InFlight[0].HeldThere {
		t.Fatal("the receipt listing the packet as held did not mark the strike")
	}
	if d := recovered(w, 0, 10); d != -1 {
		t.Fatalf("recovered on day %d while the far board held its packet", d)
	}
	// The far board let it go: a later packet arrived, this one is in neither list.
	w.awaitReceipt(Packet{FromBoard: "home", ToBoard: "faraway", Seq: 6, Attacks: []RemoteAttack{{ID: 99}}})
	w.OutSeq = 6
	w.noteReceipts(Packet{FromBoard: "faraway", Received: map[string][]uint64{"home": {6}}}, false)
	if w.InFlight[0].HeldThere {
		t.Fatal("still marked held after a receipt showed the packet gone")
	}
	if d := recovered(w, 11, 20); d == -1 {
		t.Error("never recovered once the hold ended")
	}

	// Held for good: the backstop still brings it home.
	w = start()
	if d := recovered(w, 0, 40); d == -1 || d < 10 {
		t.Errorf("recovered on day %d, want the backstop, well after the 3-day wait", d)
	}
}

// A packet that arrived behind a later one from its board was written before
// that one, so it says nothing about whether the board is still sending. Its
// answer is older but still true (#393).
func TestALatePacketsAnswerCountsButNotItsTiming(t *testing.T) {
	w := awaiting(10, 11)
	w.noteReceipts(receipt(10), true)
	if _, ok := w.Awaiting["B"][10]; ok {
		t.Error("a late packet's answer did not confirm packet 10")
	}
	if a := w.Awaiting["B"][11]; a.Heard || a.Lost {
		t.Errorf("packet 11 after a late packet: %+v, want neither heard nor lost", a)
	}
	// Unconfirmed past ReceiptAge, with nothing but the late packet heard: the
	// silent-link notice covers it, so no notice of its own.
	w.PlanResends(time.Now().Add(ReceiptAge + time.Hour))
	if len(w.Awaiting) != 0 || len(w.SysopNotices) != 0 {
		t.Errorf("Awaiting %v, notices %q; want packet 11 let go without a notice", w.Awaiting, w.SysopNotices)
	}
}

// An answer longer than any board writes is not read. Read, it could confirm
// or condemn packets wholesale, and one naming a number past this board's own
// would restart its packet counts (noteRestored).
func TestAnOversizedAnswerIsNotRead(t *testing.T) {
	numbers := func(n int) []uint64 {
		s := make([]uint64, n)
		for i := range s {
			s[i] = uint64(i + 1)
		}
		return s
	}
	w := awaiting(10, 11)
	old := Recorded(time.Now().Add(-time.Hour))
	a := w.Awaiting["B"][10]
	a.Sent = old
	w.Awaiting["B"][10] = a
	big := numbers(2*maxAsks + 1) // names 10, 11, and numbers past OutSeq
	w.noteReceipts(receipt(big...), false)
	w.noteReceipts(Packet{FromBoard: "B", ToBoard: "A", Holding: map[string][]uint64{"A": big}}, false)
	if len(w.Awaiting["B"]) != 2 || w.Awaiting["B"][10].Sent != old {
		t.Errorf("an oversized answer was read: Awaiting %v", w.Awaiting["B"])
	}
	if w.OutSeq != 11 || w.LedgerRestart != "" {
		t.Errorf("an oversized answer restarted the counts: OutSeq %d, %q", w.OutSeq, w.LedgerRestart)
	}
	// The longest answer a board writes is still read.
	w.OutSeq = 2 * maxAsks
	w.noteReceipts(receipt(numbers(2*maxAsks)...), false)
	if len(w.Awaiting["B"]) != 0 {
		t.Errorf("an answer of %d numbers was not read: Awaiting %v", 2*maxAsks, w.Awaiting["B"])
	}
}
