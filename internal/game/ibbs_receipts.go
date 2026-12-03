package game

import (
	"fmt"
	"maps"
	"slices"
	"time"
)

// ibbs_receipts.go — telling a sender which of its packets arrived, and
// sending the lost ones again (#393). It is ask and answer. Every packet a
// board writes asks each board it is addressed to about the packets it still
// waits on from it (Packet.Waiting, from Awaiting), and answers that board's
// own last question: which of the packets it asked about, and the packet that
// asked, arrived here (Packet.Received, from World.Arrived). An answer that
// names a later packet to the same board but not this one means this one was
// lost, and it is sent again (the store keeps the copies and writes them).
// What a board keeps for each other board is what that board still asks
// about, so the record stays small however much traffic passes. No timer is involved, so a board
// that runs once a day is never written off early. A packet that is merely
// overtaken on the way looks lost too, and costs only a duplicate the receiver
// drops as seen.

// maxAsks is how many packet numbers one packet asks about for one board, the
// oldest first. A board waits on more than that only when the far board has
// stopped answering; the rest are asked about once the oldest are settled.
// An answer longer than twice this is not read.
const maxAsks = 256

// ReceiptAge is how long a sender waits for a receipt for a packet, and keeps
// its copy to send again, before it stops waiting. Four days covers a first send and MaxResends
// resends a day apart, with time to spare for a slow mailer.
const ReceiptAge = 4 * 24 * time.Hour

// MaxResends is how many times a lost packet is sent again before the sender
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
	// Strikes are the in-flight items (InFlightStrike.ID) the packet carries.
	// The lost-forces timer does not give one back while its packet is still
	// waited for, since a resend may yet deliver it.
	Strikes []int `json:",omitempty"`
	Resends int   `json:",omitempty"` // how many times it has been sent again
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
// happens to it: applied, held, refused, or a copy already seen. A packet this
// board refuses has still arrived, and resending it would not help, so the
// sender is told so; the refusal has its own notice here. Called before any of
// those checks, so an unsigned packet can name itself as arrived, which costs
// the sender at most the resends it would have made.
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
	if len(got) > 2*maxAsks { // only a sender writing far out of order gets here
		slices.Sort(got)
		got = got[len(got)-2*maxAsks:]
	}
	if w.Arrived == nil {
		w.Arrived = map[string][]uint64{}
	}
	w.Arrived[p.FromBoard] = got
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
		if seqs := w.asksFor(d); len(seqs) > 0 {
			if p.Waiting == nil {
				p.Waiting = map[string][]uint64{}
			}
			p.Waiting[d] = seqs
		}
	}
}

// awaitReceipt records packet p, just numbered, as waiting for a receipt from
// each of its destinations.
func (w *World) awaitReceipt(p Packet) {
	if p.Seq == 0 {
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
		w.Awaiting[d][p.Seq] = Await{Sent: Recorded(timeNow()), After: p.Seq, Strikes: strikesIn(p)}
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

// strikeAwaited says whether the packet carrying in-flight item id to board is
// still waiting for a receipt.
func (w *World) strikeAwaited(board string, id int) bool {
	for _, a := range w.Awaiting[board] {
		if slices.Contains(a.Strikes, id) {
			return true
		}
	}
	return false
}

// noteReceipts reads the answer on p, a packet just applied: each packet of
// this board's that it names has arrived, and one it leaves out while naming a
// later one was lost. A late packet's answer is older but still true, and a
// copy sent after it was written is judged only by an answer naming a packet
// sent later still. A late packet was written before others already here, so
// it says nothing about whether the board is still sending.
func (w *World) noteReceipts(p Packet, late bool) {
	got := p.Received[w.Config.BoardID]
	waiting := w.Awaiting[p.FromBoard]
	if !late {
		for seq, a := range waiting {
			a.Heard = true
			waiting[seq] = a
		}
	}
	if len(got) == 0 || len(got) > 2*maxAsks || len(waiting) == 0 {
		return
	}
	highest := slices.Max(got)
	for seq, a := range waiting {
		switch {
		case slices.Contains(got, seq):
			delete(waiting, seq)
		case highest > a.After:
			a.Lost = true
			waiting[seq] = a
		}
	}
	if len(waiting) == 0 {
		delete(w.Awaiting, p.FromBoard)
	}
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

// PlanResends decides which of this board's lost packets to send again now and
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
