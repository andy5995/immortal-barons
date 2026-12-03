package leaguetest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"

	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/store"
)

// Mail is one packet file as the mailer sees it, and what a knob's predicate
// is given.
type Mail struct {
	// Run is the league run that wrote the packet.
	Run int
	// From is the board whose outbound directory held it: the writer, or the
	// hub relaying it.
	From string
	// Writer is the board that wrote the packet (its FromBoard). A relay keeps
	// the writer's sequence number, so Seq is in the Writer's numbering.
	Writer string
	// To is the packet's final destination: the board ToBoard names, or the
	// one ToNode numbers when the name is unknown. Empty for a broadcast.
	To string
	// Hop is the board the mailer would hand it to: To in a mesh, the next
	// hop in a routed league. A broadcast has no hop of its own.
	Hop string
	// File is the packet's file name.
	File string
	// Packet is the decoded packet: Seq, Attacks, Results, Scores, and so on.
	Packet game.Packet
}

// Pred picks the packets a knob applies to.
type Pred func(Mail) bool

// Any matches every packet.
func Any(Mail) bool { return true }

// FromBoard matches packets a board handed to the mailer, which for a relayed
// packet is the relay. WrittenBy matches by the board that wrote it.
func FromBoard(name string) Pred { return func(m Mail) bool { return m.From == name } }

// WrittenBy matches packets a board wrote, wherever they are in the route.
func WrittenBy(name string) Pred { return func(m Mail) bool { return m.Writer == name } }

// ToBoard matches packets whose final destination is name.
func ToBoard(name string) Pred { return func(m Mail) bool { return m.To == name } }

// SeqIs matches the packet with this sequence number.
func SeqIs(seq uint64) Pred { return func(m Mail) bool { return m.Packet.Seq == seq } }

// And matches when every predicate does.
func And(ps ...Pred) Pred {
	return func(m Mail) bool {
		for _, p := range ps {
			if !p(m) {
				return false
			}
		}
		return true
	}
}

// Once matches only the first packet p matches, then nothing. Use it to lose
// one strike without losing its successors.
func Once(p Pred) Pred {
	done := false
	return func(m Mail) bool {
		if done || !p(m) {
			return false
		}
		done = true
		return true
	}
}

type ruleKind int

const (
	kLose ruleKind = iota
	kDelay
	kReorder
	kMisroute
)

type rule struct {
	kind  ruleKind
	pred  Pred
	runs  int    // kDelay
	board string // kMisroute
}

// Lose makes matching packets vanish: written by the sender, never delivered.
// The first rule that matches a packet decides its fate, in the order the
// knobs were added.
func (l *League) Lose(p Pred) { l.rules = append(l.rules, rule{kind: kLose, pred: p}) }

// Delay holds matching packets for k extra runs before delivering them. A k of
// 0 or less delivers them as usual.
func (l *League) Delay(k int, p Pred) {
	l.rules = append(l.rules, rule{kind: kDelay, pred: p, runs: k})
}

// Reorder makes a matching packet arrive after a later packet from the same
// writer to the same board. It is held until a packet with a higher sequence
// number from that writer has been delivered to that board on an earlier run,
// then delivered, so the receiver sees the later one first. "Later" means one
// sent on a later run: packets written together carry consecutive numbers and
// travel together. A broadcast is held for each board on its own.
//
// Within one batch the game sorts a sender's packets by sequence number, so
// reordering is only observable across runs. A packet that never gets
// overtaken stays held.
func (l *League) Reorder(p Pred) { l.rules = append(l.rules, rule{kind: kReorder, pred: p}) }

// Misroute delivers matching packets to board `to` instead of where they were
// addressed. The receiving board forwards one that is not its own, as a real
// one would.
func (l *League) Misroute(to string, p Pred) {
	l.rules = append(l.rules, rule{kind: kMisroute, pred: p, board: to})
}

// ClearKnobs removes every Lose, Delay, Reorder and Misroute rule. Packets
// already held stay held.
func (l *League) ClearKnobs() { l.rules = nil }

// Action is what the mailer did with a packet.
type Action string

const (
	Delivered Action = "delivered"
	Dropped   Action = "dropped"
	Held      Action = "held"      // delayed or waiting to be overtaken; a later Delivered follows
	Misrouted Action = "misrouted" // delivered, but to the wrong board
)

// Event is one thing the mailer did, for assertions on traffic.
type Event struct {
	// Run is the league run the mailer acted on.
	Run    int
	Action Action
	Mail   Mail
	// To is the board whose inbound directory received the file; empty for
	// Dropped and Held.
	To string
}

// Events returns every mailer event so far, oldest first.
func (l *League) Events() []Event { return append([]Event(nil), l.events...) }

// Find returns the events whose action is a and whose mail matches p.
func (l *League) Find(a Action, p Pred) []Event {
	var out []Event
	for _, e := range l.events {
		if e.Action == a && p(e.Mail) {
			out = append(out, e)
		}
	}
	return out
}

type delivery struct {
	seq uint64
	run int
}

// heldMail is a packet the mailer is holding for one board.
type heldMail struct {
	mail    Mail
	data    []byte
	dst     string
	release int // run on which to deliver; 0 for a Reorder waiting to be overtaken
}

func pairKey(from, to string) string { return from + ">" + to }

// deliver is the fake mailer: it empties every board's outbound directories,
// the default one and any per-neighbor link (Config.OutboundDirs).
func (l *League) deliver() {
	l.t.Helper()
	// Held mail that is due goes first; it was written on an earlier run.
	var still []heldMail
	for _, h := range l.held {
		due := h.release > 0 && h.release <= l.run
		if h.release == 0 {
			for _, d := range l.seen[pairKey(h.mail.Writer, h.dst)] {
				if d.seq > h.mail.Packet.Seq && d.run > h.mail.Run && d.run < l.run {
					due = true
				}
			}
		}
		if !due {
			still = append(still, h)
			continue
		}
		l.put(h.mail, h.data, []string{h.dst}, Delivered)
	}
	l.held = still

	for _, b := range l.boards {
		// The board's current world, so a roster change the Coordinator sent
		// routes the way the game itself now routes.
		w, err := store.Load(b.Cfg)
		if err != nil {
			l.t.Fatalf("%s: load: %v", b.Name, err)
		}
		dirs := []string{b.Outbound()}
		for node := range b.Cfg.OutboundDirs {
			if dir, ok := b.Cfg.OutboundLink(node); ok {
				dirs = append(dirs, dir)
			}
		}
		for _, dir := range dirs {
			l.drain(b, w, dir)
		}
	}
}

// drain hands every packet file in one of b's outbound directories to route.
func (l *League) drain(b *Board, w *game.World, dir string) {
	l.t.Helper()
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return
	}
	if err != nil {
		l.t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && store.IsPacketFile(e.Name()) {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for _, name := range names {
		path := filepath.Join(dir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			l.t.Fatal(err)
		}
		if err := os.Remove(path); err != nil {
			l.t.Fatal(err)
		}
		var p game.Packet
		if err := json.Unmarshal(data, &p); err != nil {
			l.t.Fatalf("%s wrote %s, which is not a packet: %v", b.Name, name, err)
		}
		m := Mail{Run: l.run, From: b.Name, Writer: p.FromBoard, File: name, Packet: p}
		var dst []string
		switch {
		case p.ToBoard == "" && p.ToNode == 0:
			for _, o := range l.boards {
				if o != b {
					dst = append(dst, o.Name)
				}
			}
		default:
			m.To = l.destination(p)
			if m.To == "" {
				// Addressed to a board no roster here knows: the mailer has
				// nowhere to put it, as a real one would not.
				l.events = append(l.events, Event{Run: l.run, Action: Dropped, Mail: m})
				continue
			}
			m.Hop = w.NextHop(m.To)
			dst = []string{m.Hop}
		}
		l.route(m, data, dst)
	}
}

// destination is the board a packet is addressed to: the one ToBoard names, or
// failing that the one ToNode numbers, or "" when neither is a board here.
func (l *League) destination(p game.Packet) string {
	if b := l.ByName(p.ToBoard); b != nil {
		return b.Name
	}
	for _, b := range l.boards {
		if p.ToNode != 0 && b.Node == p.ToNode {
			return b.Name
		}
	}
	return ""
}

// route applies the first matching knob to one packet, or delivers it.
func (l *League) route(m Mail, data []byte, dst []string) {
	for _, r := range l.rules {
		if !r.pred(m) {
			continue
		}
		switch r.kind {
		case kLose:
			l.events = append(l.events, Event{Run: l.run, Action: Dropped, Mail: m})
		case kDelay:
			if r.runs <= 0 {
				l.put(m, data, dst, Delivered)
				return
			}
			l.events = append(l.events, Event{Run: l.run, Action: Held, Mail: m})
			for _, d := range dst {
				l.held = append(l.held, heldMail{mail: m, data: data, dst: d, release: l.run + r.runs})
			}
		case kReorder:
			l.events = append(l.events, Event{Run: l.run, Action: Held, Mail: m})
			for _, d := range dst {
				l.held = append(l.held, heldMail{mail: m, data: data, dst: d})
			}
		case kMisroute:
			l.put(m, data, []string{r.board}, Misrouted)
		}
		return
	}
	l.put(m, data, dst, Delivered)
}

// put writes the file into each destination's inbound directory and records it.
func (l *League) put(m Mail, data []byte, dst []string, a Action) {
	for _, name := range dst {
		b := l.ByName(name)
		if b == nil {
			l.t.Fatalf("mailer: no board named %q", name)
		}
		if err := os.WriteFile(filepath.Join(b.Inbound(), m.File), data, 0o644); err != nil {
			l.t.Fatal(err)
		}
		l.events = append(l.events, Event{Run: l.run, Action: a, Mail: m, To: name})
		k := pairKey(m.Writer, name)
		l.seen[k] = append(l.seen[k], delivery{m.Packet.Seq, l.run})
	}
}
