package game

import "encoding/json"

// QueueReply puts the packet that answers an inbound one on the outbox.
//
// A board back from downtime finds one probe in its inbound folder for every
// planetary run each other board made while it was away, and answering each in
// a packet of its own once sent more than 650 packets to one board in one run.
// So a reply that is nothing but echoed probes joins the previous reply to the
// same board when that one is nothing but echoed probes too: the echoes go home
// together, one packet per run of them. A TimeCheck carries its own From, To and
// Sent, so the far board measures each echo correctly whatever packet it rides
// in, and receipts are stamped on whatever goes to a board rather than on a
// reply to one packet.
//
// Any other reply goes out in a packet of its own, as before, and ends the run
// of echoes before it, so replies leave in the order their packets were
// applied. That keeps out of a merge everything that cares which packet it is
// in: answers this board tracks and resends by packet number (CarriesAnswers),
// a bounce, whose notice makes the far board read nothing else, and recon
// reports, which the far board pairs with the results beside them by position
// (spyIntelIndex).
//
// Replies are queued here rather than through outboxFor, which refuses a board
// the roster cannot place: an answer to a board renamed since still goes out,
// addressed by the node number copied from the packet it answers. Two replies
// are merged only when they name the same board AND the same node.
//
// limit is the most bytes one packet may encode to. An echo that would take
// the merged packet past it starts a new packet, so the size check before
// sending never discards a whole run of echoes.
func (w *World) QueueReply(r Packet, limit int) {
	if !r.HasPayload() {
		return
	}
	if echoOnly(r) {
		if i := w.lastPacketTo(r.ToBoard, r.ToNode); i >= 0 && w.Outbox[i].Seq == 0 && echoOnly(w.Outbox[i]) {
			w.mergeEchoes(i, r.TimeChecks, limit)
			return
		}
	}
	w.Outbox = append(w.Outbox, r)
	if echoOnly(r) {
		w.replySize = echoRun{index: len(w.Outbox) - 1, checks: len(r.TimeChecks), bytes: encodedSize(r)}
	}
}

// echoRun remembers the encoded size of the reply echoes are being merged
// into, so a merge adds the size of what it adds instead of encoding the whole
// packet again. index and checks identify the packet it describes; a packet
// that has changed since is measured afresh.
type echoRun struct {
	index, checks, bytes int
}

// mergeEchoes appends echoes to the reply at w.Outbox[i] while it stays under
// limit. An echo that does not fit starts a new packet to the same board, which
// the rest then join.
func (w *World) mergeEchoes(i int, echoes []TimeCheck, limit int) {
	size := w.replySize.bytes
	if w.replySize.index != i || w.replySize.checks != len(w.Outbox[i].TimeChecks) {
		size = encodedSize(w.Outbox[i])
	}
	for _, tc := range echoes {
		add := echoSize(tc)
		if size+add > limit {
			next := w.Outbox[i]
			next.TimeChecks = []TimeCheck{tc}
			w.Outbox = append(w.Outbox, next)
			i = len(w.Outbox) - 1
			size = encodedSize(next)
			continue
		}
		w.Outbox[i].TimeChecks = append(w.Outbox[i].TimeChecks, tc)
		size += add
	}
	w.replySize = echoRun{index: i, checks: len(w.Outbox[i].TimeChecks), bytes: size}
}

// lastPacketTo is the index of the last packet on the outbox addressed to
// board and node, or -1. Only the last one may be merged into: an earlier one
// would put an echo ahead of a reply that was applied before it.
func (w *World) lastPacketTo(board string, node int) int {
	for i := len(w.Outbox) - 1; i >= 0; i-- {
		if w.Outbox[i].ToBoard == board {
			if w.Outbox[i].ToNode != node {
				return -1
			}
			return i
		}
	}
	return -1
}

// echoOnly says whether p carries echoed probes and nothing else.
func echoOnly(p Packet) bool {
	if len(p.TimeChecks) == 0 {
		return false
	}
	q := p
	q.TimeChecks = nil
	return !q.HasPayload() && len(q.Battles) == 0 && len(q.Market) == 0 && !q.NoRealms &&
		q.Bulletins == nil && q.Settings == "" && len(q.Received) == 0 && len(q.Waiting) == 0 &&
		len(q.Holding) == 0
}

// encodedSize is how many bytes p takes as the transport writes it.
func encodedSize(p Packet) int {
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return 0
	}
	return len(data)
}

// echoIndent is the indent of one TimeCheck inside an indented packet: the
// object at two levels, its fields at three.
const echoIndent = "    "

// echoSize is what one more echo adds to an indented packet: the record at
// its depth, plus the comma and line break that separate it from the one
// before.
func echoSize(tc TimeCheck) int {
	data, err := json.MarshalIndent(tc, echoIndent, "  ")
	if err != nil {
		return 0
	}
	return len(data) + len(echoIndent) + len(",\n")
}
