package game

import (
	"fmt"
	"time"
)

// ibbs_holds.go — what the sysop is told about a packet that was refused or set
// aside, once per run.

// noteSysop records a transport fault for whoever runs the game. See
// World.SysopNotices for why these do not go to the planet's news.
func (w *World) noteSysop(format string, a ...any) {
	line := fmt.Sprintf(format, a...)
	// One fault, one line. A run can meet the same fault on several packets —
	// a board whose traffic is held sends a batch, and every file in it bounces
	// the same notice back — and repeating it once per file buries whatever else
	// the run has to say. Seen on the test rig: three identical held-ruleset
	// notices in one run.
	for _, have := range w.SysopNotices {
		if have == line {
			return
		}
	}
	w.SysopNotices = append(w.SysopNotices, line)
}

// BeginRun clears the once-per-run bookkeeping the hold notices keep. On a door
// the world is loaded fresh for every planetary run, so this was implicit and
// invisible — until two runs shared one World in a test and the second reported
// nothing, which is also what a caller doing two runs in one process would get.
// Per-run state that depends on being reloaded is per-process state.
func (w *World) BeginRun() {
	w.heldNoted = nil
	// Held packets are read again on every run, so the run rebuilds this.
	w.Holding = nil
}

// NoteRulesetHold records that a board's packets are being set aside because
// the rules it says it is playing by are not the league's (#264). Once per
// board per run, for the reason NoteProtocolHold gives.
//
// The notice says which side has to move, because the two cases recover
// differently. A board sending packets that state rules the league never agreed
// has THOSE files expire at Config.HeldMaxAge; what unblocks its traffic is that board
// taking the Coordinator's ruleset, which goes out on every planetary run. The
// reverse case — this board being the one behind after a ruleset change, so
// boards that adopted first look divergent — clears itself, because held packets
// are re-checked on every run.
//
// p is the held packet. When only its mods differ, the notice points at them
// instead of the ruleset (ModsDiffer).
// Returns whether this is the first hold from that board this run, which is
// what decides whether a bounce goes back to it (see World.BounceRuleset).
func (w *World) NoteRulesetHold(p Packet) bool {
	board := p.FromBoard
	// Keyed by REASON as well as board: heldNoted is shared with
	// NoteProtocolHold, and a bare board key would have whichever hold fired
	// first silence the other for the rest of the run.
	key := "ruleset:" + board
	if w.heldNoted == nil {
		w.heldNoted = map[string]bool{}
	}
	if w.heldNoted[key] {
		return false
	}
	w.heldNoted[key] = true
	if w.ModsDiffer(p) {
		w.noteSysop("Packets from %s are being held: it has the league's settings, but the mods it is playing are not the league's. The League Coordinator sends the league's mods to a board whose packets it holds. If that board refused them, its own planetary.log says why; mods with scripts need AcceptLeagueScripts Yes in its bbs.cfg. The packets already held expire on the ordinary held-packet timer.", board)
		return true
	}
	w.noteSysop("Packets from %s are being held: the rules it is playing by are not the league's. Its traffic flows again once it takes the Coordinator's ruleset, which goes out on every planetary run; the packets already held expire on the ordinary held-packet timer.", board)
	return true
}

// NoteProtocolHold records that a board's packets are being set aside because
// this build cannot read their format, once per board per run rather than once
// per packet — a mismatch affects every packet that board sends, and repeating
// it per file buries the one line that matters.
func (w *World) NoteProtocolHold(board string, protocol int) {
	// Stamped on every hold, before the notice is deduplicated: this is what
	// ProtocolHeldBoards measures a hold's currency by.
	if w.ProtocolHeldAt == nil {
		w.ProtocolHeldAt = map[string]string{}
	}
	w.ProtocolHeldAt[board] = Recorded(time.Now()) // the clock LastPacketFrom is on
	key := "protocol:" + board                     // see NoteRulesetHold: one keyspace, several reasons
	if w.heldNoted == nil {
		w.heldNoted = map[string]bool{}
	}
	if w.heldNoted[key] {
		return
	}
	w.heldNoted[key] = true
	// Which way the mismatch runs decides whether waiting fixes it, and the
	// sysop's next move differs completely: upgrading this board releases a
	// newer board's packets, while an older board's are held by a format this
	// build has already moved past and no upgrade of theirs brings back. Saying
	// "when both boards run the same release" for both was true only of the
	// first (#228 review).
	if protocol > Protocol {
		w.noteSysop("Packets from %s are being held: they speak protocol %d and this board speaks %d. Upgrading this board applies them.",
			board, protocol, Protocol)
		return
	}
	w.noteSysop("Packets from %s are being held: they speak protocol %d, which this board (protocol %d) has moved past. They will NOT be applied on their own, even once that board upgrades — ask them to resend anything that mattered.",
		board, protocol, Protocol)
}

// ProtocolHoldCurrent reports whether a board with packets in the held
// directory is still stalled: its latest packet was held rather than accepted.
// A held file outlives the fault that held it — one from a board that has since
// moved past our protocol, or come level with it, waits out Config.HeldMaxAge beside
// that board's newer traffic, which applies normally — so the file alone does
// not say the link is stalled. The same-second case counts as held, since a run
// that holds one packet and applies another cannot order them by the stamp.
//
// arrived is when the held file reached this board (its modification time). It
// stands in for the hold's stamp when there is none: a hold kept by a build that
// did not record one, or a stamp written before stamps carried a zone. Without
// it such a hold counted as current until the file expired, so a board that had
// upgraded and was sending normally still paused the lost-forces timer for the
// strikes sent to it, for up to Config.HeldMaxAge. A zero arrived, with no stamp either,
// still counts as held.
//
// The modification time is only an approximation of arrival: FTN delivery can
// keep the SENDER's time, so a file can read as older than it is and a hold be
// judged over too soon. Only holds left by builds before v0.2.0 lack a stamp,
// and the lost-forces backstop still bounds what that costs.
func (w *World) ProtocolHoldCurrent(board string, arrived time.Time) bool {
	heldAt, ok := ParseStamp(w.ProtocolHeldAt[board])
	if !ok {
		if arrived.IsZero() {
			return true
		}
		heldAt = arrived
	}
	applied, ok := ParseStamp(w.LastPacketFrom[board])
	return !ok || !heldAt.Before(applied)
}
