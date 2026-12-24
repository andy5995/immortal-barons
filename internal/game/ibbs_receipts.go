package game

import (
	"fmt"
	"maps"
	"slices"
	"time"
)

// ibbs_receipts.go — telling a sender which of its packets arrived, and
// sending a lost answer again (#393). It is ask and answer. Every packet a
// board writes asks each board it is addressed to about the packets it still
// waits on from it (Packet.Waiting, from Awaiting), and answers that board's
// own last question: which of the packets it asked about, and the packet that
// asked, arrived here (Packet.Received, from World.Arrived). An answer that
// names a later packet to the same board but not this one means this one was
// lost. What a board keeps for each other board is what that board still asks
// about, so the record stays small however much traffic passes.
//
// Only two kinds of packet are waited on. One carrying an in-flight item (a
// strike, bid or deal) is never sent again: if it was lost the far board never
// acted on it, and the lost-forces timer brings it home with both boards in
// agreement. Its receipt only tells the sender that an answer is coming. One
// carrying answers (CarriesAnswers) is sent again when lost, because the board
// that wrote it has already acted: a lost answer otherwise leaves the target
// hit and the attacker's forces home in full (#392). A resent answer that was
// only overtaken on the way costs a duplicate the receiver drops as seen.

// maxAsks is how many packet numbers one packet asks about for one board, the
// oldest first. A board waits on more than that only when the far board has
// stopped answering; the rest are asked about once the oldest are settled.
// An answer longer than twice this is not read.
const maxAsks = 256

// ReceiptAge is how long a sender waits for a receipt for a packet, and keeps
// a copy of an answer to send again, before it stops waiting. Boards that
// exchange once a day take two days to judge each copy, one each way, so seven
// days covers a first send and MaxResends resends with a day to spare.
const ReceiptAge = 7 * 24 * time.Hour

// MaxResends is how many times a lost answer is sent again before the sender
// gives up on it and tells its sysop.
const MaxResends = 2

// Await is a packet this board sent that no receipt has confirmed yet.
type Await struct {
	Sent string `json:",omitempty"` // Recorded stamp of when it was sent
	// After is the highest packet number this board had used when this copy
	// went out. A receipt naming a packet to the same board numbered above it,
	// and not this one, says this copy was lost.
	After uint64 `json:",omitempty"`
	Lost  bool   `json:",omitempty"`
	// Heard says a packet from the board has arrived since this one went out,
	// so the board is still sending and a packet it never confirms was lost
	// rather than gone quiet with it.
	Heard bool `json:",omitempty"`
	// Strikes are the in-flight items (InFlightStrike.ID) the packet carries,
	// stamped Delivered when a receipt confirms it.
	Strikes []int `json:",omitempty"`
	// Answers says the packet carries answers and is sent again when lost.
	Answers bool `json:",omitempty"`
	Resends int  `json:",omitempty"` // how many times it has been sent again
}

// CarriesAnswers says whether p answers in-flight items from another board:
// strike results, trade fills or trade receipts, or the Coordinator's protection
// order. Those are the only packets sent again when lost, since the board that
// wrote them has already acted.
func (p Packet) CarriesAnswers() bool {
	return len(p.Results) > 0 || len(p.TradeFills) > 0 || len(p.TradeReceipts) > 0 ||
		p.ProtectAnswer != nil
}

// destinations are the boards packet p goes to: its addressee, or for an
// unaddressed broadcast every other board this one knows of.
func (w *World) destinations(p Packet) []string {
	if p.ToBoard != "" {
		return []string{p.ToBoard}
	}
	return w.KnownBoards()
}

// receiptsFor is the answer to board's last question, sorted: the numbers of
// its packets that arrived here and that it may still be asking about.
func (w *World) receiptsFor(board string) []uint64 {
	seqs := slices.Clone(w.Arrived[board])
	slices.Sort(seqs)
	return seqs
}

// asksFor is the packets to board this board still waits on, the oldest
// maxAsks of them.
func (w *World) asksFor(board string) []uint64 {
	seqs := slices.Sorted(maps.Keys(w.Awaiting[board]))
	return seqs[:min(len(seqs), maxAsks)]
}

// NoteArrival records that packet p, addressed here, arrived, whatever then
// happens to it: applied, refused, or a copy already seen. One held for its
// ruleset or league game goes to NoteHeld instead. A packet this board refuses
// has still arrived, and resending it would
// not help, so the sender is told so; the refusal has its own notice here.
// Called once p's origin has been checked, so no other board can name a lost
// answer as arrived; a packet held for its protocol, which cannot be checked,
// is not counted until it is read again.
//
// p's question also says what to forget: a number below p that it does not
// ask about is no longer waited on, since a board stops waiting on a packet
// for good. Numbers above p are kept, because they were written after it.
// When the question was cut at maxAsks, only the numbers it reached are
// settled.
func (w *World) NoteArrival(p Packet) {
	if p.Seq == 0 || p.FromBoard == "" {
		return
	}
	asked := p.Waiting[w.Config.BoardID]
	asked = asked[:min(len(asked), maxAsks)]
	settled := p.Seq
	if len(asked) == maxAsks {
		settled = min(settled, slices.Max(asked))
	}
	got := slices.DeleteFunc(slices.Clone(w.Arrived[p.FromBoard]), func(s uint64) bool {
		return s == p.Seq || (s <= settled && !slices.Contains(asked, s))
	})
	got = append(got, p.Seq)
	// Past the cap only when the question was cut at maxAsks and many more
	// packets arrived above it, as when this board's answers stop reaching the
	// sender. The oldest unasked numbers go first; one still asked about is
	// never dropped, or the sender would think it lost.
	if over := len(got) - 2*maxAsks; over > 0 {
		slices.Sort(got)
		got = slices.DeleteFunc(got, func(s uint64) bool {
			if over > 0 && !slices.Contains(asked, s) {
				over--
				return true
			}
			return false
		})
	}
	if w.Arrived == nil {
		w.Arrived = map[string][]uint64{}
	}
	w.Arrived[p.FromBoard] = got
}

// NoteHeld records that packet p, addressed here and from a board whose
// origin was checked, is held for its ruleset (#397) or its league game
// (#396). Receipts list it under
// Holding rather than Received, so its sender keeps the items it carries out.
func (w *World) NoteHeld(p Packet) {
	if p.Seq == 0 || p.FromBoard == "" || slices.Contains(w.Holding[p.FromBoard], p.Seq) {
		return
	}
	if w.Holding == nil {
		w.Holding = map[string][]uint64{}
	}
	w.Holding[p.FromBoard] = append(w.Holding[p.FromBoard], p.Seq)
}

// stampReceipts puts on p, for each of its destinations, the answer to that
// board's last question and this board's own question to it. Called from StampOutbox before p is signed.
func (w *World) stampReceipts(p *Packet) {
	if p.Received != nil {
		return
	}
	for _, d := range w.destinations(*p) {
		if seqs := w.receiptsFor(d); len(seqs) > 0 {
			if p.Received == nil {
				p.Received = map[string][]uint64{}
			}
			p.Received[d] = seqs
		}
		if seqs := slices.Sorted(slices.Values(w.Holding[d])); len(seqs) > 0 {
			if p.Holding == nil {
				p.Holding = map[string][]uint64{}
			}
			p.Holding[d] = seqs[:min(len(seqs), 2*maxAsks)]
		}
		if seqs := w.asksFor(d); len(seqs) > 0 {
			if p.Waiting == nil {
				p.Waiting = map[string][]uint64{}
			}
			p.Waiting[d] = seqs
		}
	}
}

// awaitReceipt records packet p, just numbered, as waiting for a receipt from
// each of its destinations, if it carries in-flight items or answers.
func (w *World) awaitReceipt(p Packet) {
	strikes := strikesIn(p)
	if p.Seq == 0 || (len(strikes) == 0 && !p.CarriesAnswers()) {
		return
	}
	for _, d := range w.destinations(p) {
		if _, ok := w.Awaiting[d][p.Seq]; ok {
			continue
		}
		if w.Awaiting == nil {
			w.Awaiting = map[string]map[uint64]Await{}
		}
		if w.Awaiting[d] == nil {
			w.Awaiting[d] = map[uint64]Await{}
		}
		w.Awaiting[d][p.Seq] = Await{Sent: Recorded(timeNow()), After: p.Seq, Strikes: strikes, Answers: p.CarriesAnswers()}
	}
}

// strikesIn lists the in-flight items packet p carries, by their IDs.
func strikesIn(p Packet) []int {
	var ids []int
	for _, a := range p.Attacks {
		ids = append(ids, a.ID)
	}
	for _, t := range p.Terrors {
		ids = append(ids, t.ID)
	}
	for _, s := range p.SpecialOps {
		ids = append(ids, s.ID)
	}
	for _, b := range p.TradeBids {
		ids = append(ids, b.ID)
	}
	for _, d := range p.TradeDeals {
		ids = append(ids, d.ID)
	}
	return ids
}

// awaitingAnswer says whether the lost-forces timer must still leave in-flight
// item f alone: a receipt confirmed its packet arrived less than ReceiptAge
// ago, so the far board has answered it and may still be resending that
// answer. An unconfirmed item is not held, so a dead link costs no more than
// the timer: if its receipt is still on the way when the timer runs out, a
// resent answer arriving later is applied late (ibbs_late.go). A packet that arrived
// and was refused gets no answer, so its item waits the extra ReceiptAge for
// nothing; that is the price of never bringing home forces the far board has
// already fought with.
func (w *World) awaitingAnswer(f InFlightStrike, now time.Time) bool {
	at, ok := ParseStamp(f.Delivered)
	return ok && now.Sub(at) <= ReceiptAge
}

// noteDelivered stamps the in-flight items in ids as confirmed arrived.
func (w *World) noteDelivered(ids []int, now time.Time) {
	for i := range w.InFlight {
		if !slices.Contains(ids, w.InFlight[i].ID) {
			continue
		}
		w.InFlight[i].HeldThere = false
		if w.InFlight[i].Delivered == "" {
			w.InFlight[i].Delivered = Recorded(now)
		}
	}
}

// NoteAnswersWaiting stamps the in-flight items that p answers as confirmed
// arrived. p waits in inbound for the league's minimum travel time (#110), and
// the lost-forces timer must not bring home what it is about to settle. Every
// run stamps them anew, unlike noteDelivered: a wait counted from the first run
// could pass ReceiptAge while p is still held.
func (w *World) NoteAnswersWaiting(p Packet) {
	var ids []int
	for _, r := range p.Results {
		ids = append(ids, r.ID)
	}
	for _, f := range p.TradeFills {
		ids = append(ids, f.ID)
	}
	for _, r := range p.TradeReceipts {
		ids = append(ids, r.ID)
	}
	for i, f := range w.InFlight {
		if slices.Contains(ids, f.ID) && w.answers(p.answerer(), f) {
			w.InFlight[i].Delivered = Recorded(timeNow())
		}
	}
}

// noteHeldThere marks the in-flight items in ids as held, or no longer held, by
// their target board for their ruleset (#397).
func (w *World) noteHeldThere(ids []int, held bool) {
	for i := range w.InFlight {
		if slices.Contains(ids, w.InFlight[i].ID) {
			w.InFlight[i].HeldThere = held
		}
	}
}

// noteReceipts reads the answer on p, a packet just applied: each packet of
// this board's that it names has arrived, and one it leaves out while naming a
// later one was lost. A lost answer is marked for PlanResends; a lost packet
// carrying in-flight items is no longer waited on, and the lost-forces timer
// brings them home. A late packet's answer is older but still true, and a
// copy sent after it was written is judged only by an answer naming a packet
// sent later still. A late packet was written before others already here, so
// it says nothing about whether the board is still sending.
func (w *World) noteReceipts(p Packet, late bool) {
	got := p.Received[w.Config.BoardID]
	held := p.Holding[w.Config.BoardID]
	if len(held) > 2*maxAsks {
		held = nil
	}
	w.noteRestored(p.FromBoard, got)
	waiting := w.Awaiting[p.FromBoard]
	if !late {
		for seq, a := range waiting {
			a.Heard = true
			waiting[seq] = a
		}
	}
	if len(got) > 2*maxAsks || (len(got) == 0 && len(held) == 0) || len(waiting) == 0 {
		return
	}
	var highest uint64
	if len(got) > 0 {
		highest = slices.Max(got)
	}
	for seq, a := range waiting {
		switch {
		case slices.Contains(got, seq):
			w.noteDelivered(a.Strikes, timeNow())
			delete(waiting, seq)
		case slices.Contains(held, seq):
			// Still waited on, and asked about again, so the receipt that
			// finally says applied or lost reaches it. The wait restarts here:
			// a hold can outlast ReceiptAge.
			w.noteHeldThere(a.Strikes, true)
			a.Sent = Recorded(timeNow())
			waiting[seq] = a
		case highest > a.After && !a.Answers:
			w.noteHeldThere(a.Strikes, false)
			delete(waiting, seq)
		case highest > a.After:
			w.noteHeldThere(a.Strikes, false)
			a.Lost = true
			waiting[seq] = a
		}
	}
	if len(waiting) == 0 {
		delete(w.Awaiting, p.FromBoard)
	}
}

// noteRestored restarts this board's counts when from confirms a packet of
// ours numbered past any this board has sent: the board was put back from a
// backup, world and ledger together, so it is numbering packets the others
// have already applied. Those are still applied by their send time
// (Packet.Sent); restarting stops the reuse instead of relying on that.
func (w *World) noteRestored(from string, got []uint64) {
	if len(got) == 0 || len(got) > 2*maxAsks || slices.Max(got) <= w.OutSeq {
		return
	}
	was, high := w.OutSeq, slices.Max(got)
	clock := w.RestartCounts(Now())
	w.LedgerRestart = fmt.Sprintf("%s confirmed packet %d from this board, but this board's packet ledger had only reached %d, "+
		"so it was put back from a backup; its packet numbers restart from %d, taken from the clock. "+
		"A packet from another board applied here since the backup was taken may be applied again if it is delivered again.",
		from, high, was, w.OutSeq) + clock
}

// expireAwaiting stops waiting for receipts older than ReceiptAge and tells the
// sysop which packets were never confirmed. A board heard from nothing since a
// packet went out is silent rather than losing packets, which NoteSilentLinks
// reports, so its packets expire without a notice of their own. It also forgets
// the arrivals of boards no longer in the league.
func (w *World) expireAwaiting(now time.Time) {
	for _, board := range slices.Sorted(maps.Keys(w.Awaiting)) {
		waiting := w.Awaiting[board]
		var unconfirmed []uint64
		for seq, a := range waiting {
			sent, ok := ParseStamp(a.Sent)
			if ok && now.Sub(sent) <= ReceiptAge {
				continue
			}
			delete(waiting, seq)
			if a.Heard {
				unconfirmed = append(unconfirmed, seq)
			}
		}
		if len(waiting) == 0 {
			delete(w.Awaiting, board)
		}
		if len(unconfirmed) > 0 {
			slices.Sort(unconfirmed)
			w.noteSysop("%d packet(s) to %s were never confirmed as arrived within %d days (numbers %s), though packets from that board have arrived since.",
				len(unconfirmed), board, int(ReceiptAge/(24*time.Hour)), seqList(unconfirmed))
		}
	}
	known := w.KnownBoards()
	for board := range w.Arrived {
		if !slices.Contains(known, board) {
			delete(w.Arrived, board)
		}
	}
}

// PlanResends decides which of this board's lost answers to send again now and
// which to give up on, having sent them MaxResends times already. It changes
// nothing about them: the caller records what it did with NoteResent and
// NoteGivenUp.
func (w *World) PlanResends(now time.Time) (resend, giveUp map[string][]uint64) {
	w.expireAwaiting(now)
	add := func(m *map[string][]uint64, board string, seq uint64) {
		if *m == nil {
			*m = map[string][]uint64{}
		}
		(*m)[board] = append((*m)[board], seq)
	}
	for _, board := range slices.Sorted(maps.Keys(w.Awaiting)) {
		for _, seq := range slices.Sorted(maps.Keys(w.Awaiting[board])) {
			switch a := w.Awaiting[board][seq]; {
			case !a.Lost:
			case a.Resends < MaxResends:
				add(&resend, board, seq)
			default:
				add(&giveUp, board, seq)
			}
		}
	}
	return resend, giveUp
}

// NoteResent records that packet seq was sent again to board. The new copy is
// judged only by receipts naming a packet numbered after it went out.
func (w *World) NoteResent(board string, seq uint64) {
	a, ok := w.Awaiting[board][seq]
	if !ok {
		return
	}
	a.Resends++
	a.Lost, a.Heard = false, false
	a.After = w.OutSeq
	w.Awaiting[board][seq] = a
}

// NoteGivenUp stops waiting for the packets in seqs to board and tells the
// sysop once. missingCopy says they could not be sent again at all, because
// no copy was kept.
func (w *World) NoteGivenUp(board string, seqs []uint64, missingCopy bool) {
	if len(seqs) == 0 {
		return
	}
	for _, seq := range seqs {
		delete(w.Awaiting[board], seq)
	}
	if len(w.Awaiting[board]) == 0 {
		delete(w.Awaiting, board)
	}
	slices.Sort(seqs)
	if missingCopy {
		w.noteSysop("%d packet(s) to %s never arrived (numbers %s), and no copy is kept to send again.", len(seqs), board, seqList(seqs))
		return
	}
	w.noteSysop("%d packet(s) to %s never arrived, even sent %d more times (numbers %s). A mailer or route between the two boards is losing them.", len(seqs), board, MaxResends, seqList(seqs))
}

// seqListed is how many packet numbers a notice lists by number.
const seqListed = 5

// seqList words packet numbers for a sysop notice: the first seqListed of
// them, then how many more.
func seqList(seqs []uint64) string {
	list := fmt.Sprint(seqs[0])
	for _, s := range seqs[1:min(len(seqs), seqListed)] {
		list += fmt.Sprintf(", %d", s)
	}
	if more := len(seqs) - seqListed; more > 0 {
		list += fmt.Sprintf(" and %d more", more)
	}
	return list
}
