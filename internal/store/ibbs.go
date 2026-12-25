package store

import (
	"bytes"
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/andy5995/immortal-barons/internal/game"
)

// math.MaxUint64 is "3w5e11264sgsf" in base 36: exactly 13 digits.
const maxUint64Base36Digits = 13

// PacketExt is the file extension for inter-BBS packet files. Exported because
// an inbound directory is usually shared with the BBS's own mail, so anything
// inspecting it has to tell a game packet from a mail bundle.
const PacketExt = ".brp"

// IsPacketFile reports whether a directory entry's name is an inter-BBS packet.
// The extension is matched WITHOUT regard to case (#179): FTN transport hands
// files over in upper case routinely — 8.3-era software and several mailers do
// it, and a league carried over FidoNet can meet one at any hop. An exact match
// against the lowercase name left a ".BRP" sitting in the inbound directory
// unread and unreported, so the only symptom a sysop got was packets that never
// arrived. Every scan of a packet directory goes through here, so the two ends
// cannot drift apart on what counts as a packet.
func IsPacketFile(name string) bool {
	return strings.EqualFold(filepath.Ext(name), PacketExt)
}

// bundleMagic opens every FTN transport bundle: the ZIP local-header signature.
var bundleMagic = []byte("PK\x03\x04")

// IsBundle reports whether a packet file's contents are an FTN transport bundle
// rather than a game packet. A bundle travels under the same .brp name as a
// packet, so only its first bytes tell the two apart (#230).
func IsBundle(data []byte) bool { return bytes.HasPrefix(data, bundleMagic) }

// IsBundleFile is IsBundle for a file on disk, reading only its first bytes.
func IsBundleFile(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, len(bundleMagic))
	if _, err := io.ReadFull(f, head); err != nil {
		return false
	}
	return IsBundle(head)
}

// RunPlanetary is the inter-BBS maintenance step (BRE's "BRE PLANETARY"): it
// reads and applies inbound packets, launches any group attacks whose day has
// come, exports this board's scores to the league, and writes the outbox. Run
// it on a schedule (or on the door's -maint pass) — can run several times a day.
//
// save writes the world. It is called once the batch is applied and the
// outbox numbered, and again after the packet files are written (SendOutbox).
// Inbound files are removed only after the first call succeeds: a run that
// stops earlier used to leave their packets deleted and unapplied, with
// neither board told. One left behind by a run that stopped after the
// save is deleted as already seen on the next.
func RunPlanetary(w *game.World, inboundDir, outboundDir string, verbose bool, save func() error) (run PlanetaryRun, err error) {
	before := w.LeagueNodes
	// Before anything else: a packet held for a protocol this build could not
	// read may be readable now, and it has been waiting since it arrived.
	// Before any packet is judged: what this board takes to be the league's rules
	// now, and what it took them to be before that (#264).
	w.BeginRun()
	w.NoteLeagueRuleset()
	// An order refused on an earlier run for its mods is still pending on this
	// board. The ledger will not deliver it twice, so this is where a sysop who
	// made the mods playable gets the new game, or the new mods, without another
	// order.
	w.RetryPendingLeagueReset()
	pruneSentCopies(w.Config.DataDir, game.Now())
	maxAge := w.Config.HeldMaxAge()
	released, expired, err := releaseHeld(w.Config.DataDir, inboundDir, maxAge)
	if err != nil {
		return run, err
	}
	run.Released = released
	// The files are already gone, so the line naming them reaches the log even
	// when the run stops before the log is written.
	logged := false
	if len(expired) > 0 {
		notice := fmt.Sprintf("Deleted %d held packet(s) that waited more than %d days and were never applied: %s.",
			len(expired), int(maxAge/(24*time.Hour)), strings.Join(expired, ", "))
		w.SysopNotices = append(w.SysopNotices, notice)
		defer func() {
			if !logged {
				AppendPlanetaryLog(w.Config.DataDir, []string{notice}, time.Now())
			}
		}()
	}
	inResult, err := ReadInbound(w, inboundDir, verbose)
	// A batch the run could not save is logged with that said, or its packets
	// would read as applied when the next run applies them again.
	saved := false
	defer func() {
		if !saved && len(inResult.Log) > 0 {
			AppendPacketLog(w.Config.DataDir, append(inResult.Log, PacketLogLine("in",
				"the run stopped before the world was saved (%v): the packets it applied stay in inbound, and the next run applies them", err)), time.Now())
		}
	}()
	if err != nil {
		return run, err
	}
	run.Applied = inResult.Applied
	run.OtherLeague = inResult.OtherLeague
	run.MeshCopy = inResult.MeshCopy
	run.AlreadySeen = inResult.AlreadySeen
	run.Refused = inResult.Refused
	run.Held = inResult.Held
	run.HeldRules = inResult.HeldRules
	run.HeldGame = inResult.HeldGame
	run.Quarantined = inResult.Quarantined
	run.Deferred = inResult.Deferred
	run.Bundles = inResult.Bundles
	// A member board that just adopted the Coordinator's roster has to persist
	// it: the roster is read from ibnodes.dat at startup, not from the world
	// file (#64).
	if !game.SameRoster(before, w.LeagueNodes) {
		if err := WriteNodeList(filepath.Join(w.Config.DataDir, NodeListFile), w.LeagueNodes); err != nil {
			return run, err
		}
		run.RosterUpdated = true
	}
	// After the roster has settled for this run, whether it came over the wire
	// or from a Coordinator's edit to ibnodes.dat.
	w.ReleaseDepartedDupeLocks()
	// An inbound league-config packet may have updated w.Config; persist it so
	// the adopted settings survive the next load (config.json is authoritative).
	if err := SaveConfig(w.Config); err != nil {
		return run, err
	}
	// The bulletin directories are reconciled after the inbound packets, so a
	// set that arrived this run reaches the disk in the same pass.
	// A bulletin file that cannot be read or written is a fault to report, not a
	// reason to stop the league's mail.
	leagueBulletins, problems := SyncBulletins(w)
	for _, p := range problems {
		w.SysopNotices = append(w.SysopNotices, p.Error())
	}
	if leagueBulletins != nil {
		run.Bulletins = len(leagueBulletins.Files)
	}
	// A frozen league applies what arrives and relays what passes through, and
	// starts nothing: no timers, launches, scores, probes or broadcasts, and no
	// alarms about boards that are quiet because they are frozen too. The one
	// thing it adds is its quiet report (game/ibbs_freeze.go).
	if w.Frozen {
		w.ReportQuiet()
		run.Frozen = true
		run.Bulletins = 0 // synced to disk, but nothing is broadcast while frozen
	} else {
		// Before the timer, so a packet given up on this run frees the strike
		// it carries on this run too. Not while frozen: a frozen board sends
		// nothing but its quiet report.
		resendLost(w, outboundDir, game.Now())
		// After the inbound packets, so a result that arrived this run is never
		// overtaken by the recovery timer.
		// A board whose packets are held for a protocol difference is stalled, not
		// gone, so the timer stops for what is waiting on it (#190).
		w.ReturnLostForces(protocolHeldBoards(w))
		run.RecoveryPaused = w.PausedRecovery()
		w.LaunchDueGroupAttacks()
		// The weapon goes on the same step, for the same reason a group attack does:
		// the planetary run happens several times a day, and a launch scheduled to
		// the hour is a lie if only daily maintenance can fire it (#114 built it on
		// maintenance alone). Maintenance still calls it, for a board that runs no
		// planetary step at all.
		w.LaunchDueAnnihilator()
		w.ArriveAnnihilator() // a weapon whose flight is over lands before anything else moves
		w.ExportScores()
		w.ExportNodeList()
		w.ExportLeagueConfig()
		if leagueBulletins != nil {
			w.ExportBulletins(leagueBulletins.Files)
		}
		w.PingTravelTimes()
		// After the inbound packets, so a board that answered on this very run is
		// never reported as quiet.
		w.NoteSilentLinks(time.Now())
		w.NoteUnansweredProbes(time.Now())
		w.ExportAnnihilatorStatus()
		w.ExportThreatSnapshots()
	}
	run.Forwarded = len(w.Transit)
	// Drained, not copied: they belong to this run, and leaving them on the
	// world would repeat them in the next one.
	run.Notices, w.SysopNotices = w.SysopNotices, nil
	run.Reports, w.SysopReports = w.SysopReports, nil
	// Which of them the sysop has not been alarmed about yet (#187). Compared by
	// the notice text, which names the board and the fault, so a fault that
	// changes boards or changes kind is a new one and a fault that persists
	// unchanged is not.
	run.NewFaults = newNotices(run.Notices, w.LastFaultNotices)
	w.LastFaultNotices = append([]string(nil), run.Notices...)
	// The count a sysop is shown in Game Setup (#187). Only the NEW ones are
	// counted, for the reason they are separated at all: a fault that repeats
	// every run for a week is one problem, and counting it once a run would make
	// the figure a measure of how often the step runs rather than of how much is
	// wrong.
	w.CountFaults(len(run.NewFaults))
	// Also to disk: the run report goes to stdout, which a scheduled run throws
	// away, and a scheduler is how the setup guide says to drive this step.
	//
	// inResult.OrderNotice is appended to the LOG here but deliberately
	// left out of run.Notices: runFull's interactive path prints
	// run.Notices to the same stdout an active door session shares with
	// its caller, and the applied-order line is meant for the sysop's
	// planetary log only, not an ordinary player.
	logNotices := run.Notices
	if inResult.OrderNotice != "" {
		logNotices = append(append([]string(nil), run.Notices...), inResult.OrderNotice)
	}
	if len(run.Reports) > 0 {
		logNotices = append(append([]string(nil), logNotices...), run.Reports...)
	}
	// Logged but not counted as a fault: the hold that causes it already was.
	if len(run.RecoveryPaused) > 0 {
		logNotices = append(append([]string(nil), logNotices...), RecoveryPausedNotice(run.RecoveryPaused))
	}
	AppendPlanetaryLog(w.Config.DataDir, logNotices, time.Now())
	logged = true
	run.Sent, err = SendOutbox(w, outboundDir, verbose, func() error {
		if err := save(); err != nil {
			return err
		}
		if !saved {
			// Logged before the files go, so a run killed here still leaves a
			// line for every packet it applied.
			saved = true
			AppendPacketLog(w.Config.DataDir, inResult.Log, time.Now())
			AppendPlanetaryLog(w.Config.DataDir, inResult.removeTaken(), time.Now())
		}
		return nil
	})
	if err != nil && saved {
		// The batch is applied and saved, so this is a fault to report and not
		// a failed run: the caller still has its report, its handoff and its
		// alarm to raise. The packets wait in World.Outgoing.
		notice := fmt.Sprintf("This run's outbound packets could not be written, or could not be recorded as sent, and are written again on the next run: %v", err)
		run.Notices = append(run.Notices, notice)
		run.NewFaults = append(run.NewFaults, notice)
		AppendPlanetaryLog(w.Config.DataDir, []string{notice}, time.Now())
		err = nil
	}
	return run, err
}

// RecoveryPausedNotice words the run report's line for PlanetaryRun.RecoveryPaused,
// so the console and the planetary log say the same thing.
func RecoveryPausedNotice(boards []string) string {
	whose := "that board's"
	if len(boards) > 1 {
		whose = "those boards'"
	}
	return fmt.Sprintf("Lost-forces recovery is paused for what was sent to %s: %s packets are held, so a missing answer may be among them. The wait resumes when the hold clears; anything still out %d times its usual wait after it left comes home regardless.",
		strings.Join(boards, ", "), whose, game.LostForcesHeldBackstop)
}

// PlanetaryRun is what one inter-BBS step did, so the command line can report
// it: a run that says nothing is indistinguishable from one that failed to find
// its directories.
type PlanetaryRun struct {
	Applied       int      // packets read from the inbound directory and applied here
	Frozen        bool     // the league is frozen: nothing of this board's own went out
	Forwarded     int      // packets that arrived for another board and were passed on
	Sent          int      // packet files written, forwarded ones included
	RosterUpdated bool     // the Coordinator's roster replaced this board's copy
	OtherLeague   int      // packets skipped: wrong league number
	MeshCopy      int      // packets skipped: not addressed here, mesh mode
	AlreadySeen   int      // packets skipped: duplicate/replay
	Refused       int      // packets refused: the sender's signature did not match the roster
	NewFaults     []string // notices this run that the previous run did not carry (#187)
	Held          int      // packets set aside: they speak a protocol this build cannot read
	HeldRules     int      // packets set aside: written under rules that are not the league's (#264)
	HeldGame      int      // packets set aside: from a league game this board has not begun (#396)
	Quarantined   int      // packets that could not be parsed at all and were set aside
	Deferred      int      // packets left untouched, too young to trust as a complete write
	Bundles       int      // FTN transport bundles left in inbound for the unwrap to take (#230)
	Released      int      // held packets this build can now read, returned to inbound
	// RecoveryPaused names the boards whose packets are held for a protocol
	// difference while forces, agents or gold still wait on them; the lost-forces
	// timer is stopped for those items (#190).
	RecoveryPaused []string
	Bulletins      int // league bulletins broadcast (Coordinator's board only)
	// Notices are transport faults for the sysop -- an undeliverable packet,
	// orders that failed their check. They are reported here rather than in the
	// planet's news: no player can act on one, and a repeating fault would
	// bury the day's real events.
	Notices []string
	// Reports are for the sysop too, and report no fault (World.SysopReports).
	Reports []string
}

// writeOutbox atomically publishes each packet in World.Outgoing and Transit as
// a JSON file and clears both. SendOutbox is the way in: it numbers, seals and
// saves the packets first. How the files then reach other boards
// (a sync tool, FidoNet, scp, a shared mount) is the operator's concern — this
// is the Option A transport from the design spec.
//
// A packet goes to the link for its NEXT hop, not for its final destination:
// with HOST routing in the roster, everything a leaf board sends lands in the
// one directory its uplink collects from (#106). dir is that directory; a board
// that hosts others configures a separate one per neighbor.
func writeOutbox(w *game.World, dir string, verbose bool) (int, error) {
	type outgoing struct {
		p     game.Packet
		data  []byte
		relay bool // another board's packet, passed on
	}
	var packets []outgoing
	for _, p := range w.Outgoing {
		// Backstop the protocol stamp. StampOutbox sets it on everything this
		// board authored, and every production path calls it — but this is the
		// last point before bytes reach disk, and a packet that goes out stating
		// no protocol is held by every board that receives it, for a reason
		// nobody can see from the packet.
		if p.Protocol == 0 {
			p.Protocol = game.Protocol
		}
		data, err := json.MarshalIndent(p, "", "  ")
		if err != nil {
			return 0, err
		}
		packets = append(packets, outgoing{p: p, data: data})
	}
	// Transit goes out as the bytes it arrived as (see ForwardPacket), keeping
	// the stamp of the board that wrote it and every field this build does not
	// know. It is decoded only to learn where it is going.
	for _, raw := range w.Transit {
		var p game.Packet
		if err := json.Unmarshal(raw, &p); err != nil {
			return 0, err
		}
		var data bytes.Buffer
		if err := json.Indent(&data, raw, "", "  "); err != nil {
			return 0, err
		}
		packets = append(packets, outgoing{p, data.Bytes(), true})
	}
	if len(packets) == 0 {
		return 0, nil
	}
	// Deferred so the packets already written are logged even when a later
	// one fails.
	var log []string
	defer func() { AppendPacketLog(w.Config.DataDir, log, time.Now()) }()
	for _, o := range packets {
		p, data := o.p, o.data
		target, hop := packetTarget(w, p, dir)
		if err := os.MkdirAll(target, 0o755); err != nil {
			return 0, err
		}
		name := packetFilename(p, data)
		if err := writePacketAtomic(filepath.Join(target, name), data); err != nil {
			return 0, err
		}
		if !o.relay && p.CarriesAnswers() {
			saveSentCopy(w.Config.DataDir, p.Seq, data, game.Now())
		}
		to := viaHop(p.ToBoard, hop)
		if o.relay {
			log = append(log, PacketLogLine("pass", "#%d from %s to %s (%s): %s", p.Seq, p.FromBoard, to, p.Contents(), name))
		} else {
			log = append(log, PacketLogLine("out", "#%d to %s (%s): %s", p.Seq, to, p.Contents(), name))
		}
		if verbose {
			board := p.ToBoard
			if board == "" {
				board = "(broadcast)"
			}
			fmt.Printf("  Wrote packet to %s (%s, dated %s)\n", board, p.PacketType(), p.Date)
		}
	}
	w.Outgoing, w.Transit = nil, nil
	return len(packets), nil
}

// packetTarget is the directory a packet for p.ToBoard is written to, and the
// next hop it goes to. A broadcast that got this far has no roster to address
// it from, so there is no next hop to compute: it goes out on the default link
// for the transport to fan out.
func packetTarget(w *game.World, p game.Packet, dir string) (target, hop string) {
	target = dir
	if p.ToBoard != "" {
		hop = w.NextHop(p.ToBoard)
		if link, ok := w.Config.OutboundLink(w.NodeNumber(hop)); ok {
			target = link
		}
	}
	return target, hop
}

// viaHop words a packet's destination for the packet log.
func viaHop(to, hop string) string {
	s := cmp.Or(to, "every board")
	if hop != "" && hop != to {
		s += " via " + hop
	}
	return s
}

// SendOutbox numbers and signs the queued packets, saves the world, writes the
// packet files, and saves again once they are out. The first save is what
// makes a packet's number and contents final before any copy of it leaves; see
// World.SealOutbox. Every path that sends goes through here.
func SendOutbox(w *game.World, dir string, verbose bool, save func() error) (int, error) {
	dropOversized(w)
	w.StampOutbox()
	w.SealOutbox()
	if err := save(); err != nil {
		return 0, err
	}
	sent, err := writeOutbox(w, dir, verbose)
	if err != nil || sent == 0 {
		return sent, err
	}
	return sent, save()
}

// stampRoom is what numbering and signing may add to a packet: a few hundred
// bytes in fact, so a packet under MaxPacketSize less this stays under it.
const stampRoom = 64 << 10

// dropOversized takes out of the outbox, before StampOutbox numbers them, the
// packets every board would refuse for their size (#340). The sizes their
// producers are held to (mod.MaxModSetSize, bulletin.MaxSetSize) keep this
// from happening; it is here so a packet that gets past them anyway costs no
// sequence number and is named to the sysop.
func dropOversized(w *game.World) {
	kept := w.Outbox[:0]
	for _, p := range w.Outbox {
		if data, err := json.MarshalIndent(p, "", "  "); err == nil && len(data) > MaxPacketSize-stampRoom {
			to := p.ToBoard
			if to == "" {
				to = "every board"
			}
			w.SysopNotices = append(w.SysopNotices, fmt.Sprintf(
				"A packet for %s was not sent: it is %d bytes, and a board reads at most %d.",
				to, len(data), MaxPacketSize))
			continue
		}
		kept = append(kept, p)
	}
	w.Outbox = kept
}

// packetFilename gives private game directories a canonical, stable name.
// Modern packets are identified exactly by origin node, final destination node,
// and the origin's monotonic sequence number. Older packets without that
// identity use a stable 128-bit content digest instead. An FTN transport uses an
// independent 8.3 bundle alias, so its path-length limits do not constrain this
// name.
func packetFilename(p game.Packet, data []byte) string {
	return PacketFilename(p, data)
}

// PacketFilename derives the canonical private-directory name from a decoded
// packet. Transport adapters use this after validation so an external filename
// never enters a game inbound directory as authority.
func PacketFilename(p game.Packet, data []byte) string {
	var identity string
	if p.FromNode > 0 && p.Seq > 0 {
		sequence := strconv.FormatUint(p.Seq, 36)
		if padding := maxUint64Base36Digits - len(sequence); padding > 0 {
			sequence = strings.Repeat("0", padding) + sequence
		}
		identity = strconv.FormatInt(int64(p.FromNode), 36) + "-" + sequence + "-" +
			strconv.FormatInt(int64(p.ToNode), 36)
		if p.League <= 0 {
			// With no league prefix, the same node numbers in two leagues sharing
			// a directory need a short discriminator. Matching board names still
			// denote the same origin, as they did in the old descriptive names.
			identity = shortDigest([]byte(p.FromBoard), 10) + "-" + identity
		}
	} else {
		identity = shortDigest(data, 16)
	}
	return leaguePrefix(p.League) + identity + PacketExt
}

func shortDigest(data []byte, size int) string {
	digest := sha256.Sum256(data)
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(digest[:size])
}

// writePacketAtomic keeps an incomplete packet under a non-.brp temporary
// name. Consumers only discover the final name after the signed JSON has been
// completely written and closed.
func writePacketAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if existing, readErr := os.ReadFile(path); readErr == nil {
		if bytes.Equal(existing, data) {
			return nil // an earlier attempt already published this packet
		}
		return fmt.Errorf("packet filename collision at %s", path)
	} else if !os.IsNotExist(readErr) {
		return readErr
	}
	if err := os.Rename(tmpPath, path); err == nil {
		return nil
	} else if existing, readErr := os.ReadFile(path); readErr == nil && bytes.Equal(existing, data) {
		// Windows will not rename over an existing target. An identical target
		// means this packet was already published by an earlier attempt.
		return nil
	} else {
		return err
	}
}

// leaguePrefix marks a packet's filename with the league it belongs to, so a
// sysop looking at an inbound directory shared by two leagues can see which is
// which. League 0 means the number was never set, and the prefix is left off.
func leaguePrefix(league int) string {
	if league <= 0 {
		return ""
	}
	return fmt.Sprintf("L%03d-", league)
}

// InboundResult is what ReadInbound did: how many packets were applied and how
// many were skipped, broken down by reason. The per-reason breakdown matters
// more than the total — "already seen" and "another league" send the sysop to
// completely different places.
type InboundResult struct {
	Applied     int
	OtherLeague int
	MeshCopy    int
	AlreadySeen int
	Refused     int
	// Held counts packets set aside for a protocol this build cannot read, and
	// HeldRules those set aside because they were written under rules that are
	// not the league's. Two counters rather than one because the two need different acts
	// from different people — an upgrade on one board or the other, against a
	// ruleset the sending board has not taken — and a run that reported both as
	// "held for a protocol" sent the sysop looking for the wrong fault.
	Held      int
	HeldRules int
	HeldGame  int // from a league game this board has not begun (#396)
	// Quarantined counts packets that could not even be parsed as JSON and
	// were set aside instead of stopping the run. See quarantinePacket.
	Quarantined int
	// Deferred counts packets left untouched under quarantineGrace: young
	// enough to plausibly still be mid-write, so neither applied nor
	// quarantined this run. Counted separately from Quarantined so a
	// scheduled (non-verbose) run does not report nothing happened while a
	// file sits unread — a mailer that keeps rewriting the same broken name
	// can otherwise hold one under the grace window indefinitely with no
	// visible symptom at all.
	Deferred int
	// Bundles counts FTN transport bundles found in the inbound directory. The
	// unwrap before the planetary step turns each into plain packets; one still
	// here was not unwrapped this run, and parsing it as a packet would set a
	// readable bundle aside as corrupt (#230).
	Bundles int
	// OrderNotice, when non-empty, names the order groups were actually
	// applied in for a batch contested by more than one origin — the line
	// a league dispute would be settled from. Deliberately separate from
	// SysopNotices: SysopNotices flows into PlanetaryRun.Notices, which
	// reportPlanetary prints to the same stdout an interactive door
	// session shares with the caller, and this line is meant for the
	// sysop's planetary log only. See RunPlanetary for where it reaches
	// AppendPlanetaryLog instead.
	OrderNotice string
	// Log is a line per packet this run took out of inbound or set aside, for
	// the packet log (PacketLogFile).
	Log []string
	// taken is the inbound files this run is finished with. They are removed
	// only once the world that applied them is saved (removeTaken).
	taken []string
	// rulesHeld is the newest ruleset-held packet from each board this batch,
	// reported once the batch is done (reportRulesHolds).
	rulesHeld map[string]game.Packet
}

// stagedPacket is an inbound file that parsed cleanly, waiting to be applied
// in the order ReadInbound decides rather than the order os.ReadDir returned
// it in.
type stagedPacket struct {
	path   string
	packet game.Packet
	raw    []byte // the file as it arrived, which a relay passes on
}

// originKey identifies a packet's sender for grouping. It keys on FromBoard
// first, matching IsPacketSeen/SeenPacket's replay tracking (HighSeq is keyed
// by FromBoard alone) — NOT preferring FromNode the way fromCoordinator does,
// because the two keys disagreeing is exactly what would split one origin's
// packets across two groups. A board's own packets do not all carry the same
// FromNode within one batch: an older or backlogged packet can predate the
// board's roster entry (FromNode 0) while a newer one from the same board
// carries it, and grouping those two apart lets the group with the higher Seq
// apply first, marking the other group's lower Seq a false replay — a packet
// silently lost, not just misordered. FromNode is still the fallback for a
// packet old or malformed enough to carry no board name at all.
func originKey(p game.Packet) string {
	if p.FromBoard != "" {
		return "b" + p.FromBoard
	}
	if p.FromNode != 0 {
		return "n" + strconv.Itoa(p.FromNode)
	}
	return ""
}

// shuffleGroupOrder puts keys in a fresh order every call, reading randomness
// from src (crypto/rand.Reader in production, something that can be made to
// fail in tests) rather than anything derived from packet content — so no
// origin can grind for a favorable position by crafting what it sends (#178).
// It is all-or-nothing: the shuffle happens on a scratch copy, and keys is
// touched only once the WHOLE shuffle has succeeded. A source of randomness
// that fails partway through a Fisher-Yates in place would otherwise leave
// keys neither in this run's random order nor its original scan order, just
// whatever the swaps before the failure happened to produce.
func shuffleGroupOrder(keys []string, src io.Reader) {
	shuffled := append([]string(nil), keys...)
	for i := len(shuffled) - 1; i > 0; i-- {
		j, err := rand.Int(src, big.NewInt(int64(i+1)))
		if err != nil {
			return
		}
		shuffled[i], shuffled[int(j.Int64())] = shuffled[int(j.Int64())], shuffled[i]
	}
	copy(keys, shuffled)
}

// inboundShuffleSrc is the randomness source ReadInbound shuffles group
// order with. A package variable rather than rand.Reader hardcoded at the
// call site, so a test can substitute a source that produces a specific
// sequence and pin the between-origin order of a whole batch end to end —
// shuffleGroupOrder's own src parameter already makes the shuffle itself
// testable in isolation, but nothing previously let a test (or a sysop
// investigating a disputed run) reproduce what ReadInbound actually did
// with it.
var inboundShuffleSrc io.Reader = rand.Reader

// lastVerifiedOrdersIndex returns the index, within group (already sorted by
// Seq — see ReadInbound), of the LAST packet that actually earns first-mover
// priority: one that carries something only the Coordinator may send
// (game.CarriesCoordinatorOrders — the same predicate
// SignAsCoordinator/VerifyCoordinatorOrders use, so there is one definition
// of "league-wide state" instead of two drifting out of sync) AND verifies
// against this board's CoordPub. Returns -1 if no packet in group qualifies.
//
// VerifyCoordinatorOrders alone is not enough on its own — it returns true
// for a packet carrying no coordinator orders at all — so both checks are
// required together, closing the spoofable gap where staging runs before any
// signature is examined.
//
// The LAST index, not the first: ReadInbound applies group[:idx+1] ahead of
// the rest of the batch and defers group[idx+1:] to the shuffle. Cutting at
// the last qualifying packet guarantees every verified-orders packet in the
// group is included in that applied-first prefix, and that the deferred
// remainder — if any — has strictly higher Seq than everything already
// applied, so it can never be mistaken for a replay by that early
// application. Cutting at the FIRST qualifying packet instead would leave
// any LATER verified-orders packet in the group unapplied until its
// deferred, shuffled turn — the very thing the carve-out exists to prevent.
//
// This only does what it is meant to when the Coordinator's own
// verified-orders packets actually carry the LOWEST Seq in the group.
// ExportNodeList, ExportLeagueConfig and ExportBulletins all prepend their
// packet to Outbox rather than appending, specifically so StampOutbox (which
// assigns Seq in Outbox slice order) gives them the lowest Seq of the batch
// ahead of whatever ordinary play the Coordinator's own board already
// queued that day — appending would give them the HIGHEST Seq instead, and
// cutting at the last index would then include the entire group in the
// applied-first prefix regardless of what actually needed the priority.
func lastVerifiedOrdersIndex(w *game.World, group []stagedPacket) int {
	last := -1
	for i, sp := range group {
		if game.CarriesCoordinatorOrders(sp.packet) && w.VerifyCoordinatorOrders(sp.packet) {
			last = i
		}
	}
	return last
}

// ReadInbound reads every packet file in dir addressed to this board (or
// broadcast) and applies it, queuing any result packet to the world's Outbox
// and removing the consumed files. In a routed league a packet for another
// board is picked up and queued for forwarding, so a hub passes traffic on
// instead of collecting it (#106); in a mesh it is left alone, being a copy of
// one the addressee got directly. A packet stamped with a different league's
// number is left alone too: it belongs to the other game sharing this
// directory.
//
// Application order is NOT filename order (#178): every packet in dir is
// parsed and staged first, grouped by origin the same way everywhere (see
// originKey) so one origin's packets are never split across two groups no
// matter which of its fields happen to be set — that grouping is fixed once
// staging is done and nothing below ever re-splits it. The Coordinator's own
// group — identified by comparing a group's key against the roster's actual
// node #1, never by asking an individual packet whether it CLAIMS to be the
// Coordinator — has its verified-orders packets applied first, because the
// rest of this run's checks read the roster they can update; deciding the
// group by key rather than by a per-packet claim also means setting
// FromNode: 1 buys nothing for an origin whose FromBoard is not actually the
// Coordinator's registered name. Only the Coordinator
// group's OWN APPLICATION is ever split, into a prefix applied ahead of
// everything else and a deferred remainder that takes its chances in the
// shuffle like any other group — see lastVerifiedOrdersIndex for why an
// ordinary packet from the Coordinator's own board does not inherit that
// priority just by riding alongside a genuine, verified orders packet.
// Every other group is applied in an order reshuffled every run.
// Each origin's own packets stay in their own Seq order within their group:
// only the order BETWEEN origins was ever the problem. Base-36 encodes the
// origin node near the front of every filename, so alphabetical order gave
// the same origin first place in every batch for as long as the roster
// stood — a fixed, permanent advantage on anything two origins contest in the
// same run, such as a trade bid or a land claim.
func ReadInbound(w *game.World, dir string, verbose bool) (InboundResult, error) {
	var result InboundResult
	groups, scanned, err := stageInbound(w, &result, dir, verbose)
	if err != nil {
		return result, err
	}
	var batch []stagedPacket
	batch, result.OrderNotice = orderInbound(w, groups, scanned)
	for _, sp := range batch {
		if err := applyStagedPacket(w, &result, sp.path, sp.packet, sp.raw, verbose); err != nil {
			return result, err
		}
	}
	reportRulesHolds(w, &result)
	return result, nil
}

// stageInbound reads and parses every packet file in dir, grouped by origin and
// each group in Seq order. scanned is the groups' keys in the order their first
// files were listed. A file it cannot read is set aside or left for later.
func stageInbound(w *game.World, result *InboundResult, dir string, verbose bool) (groups map[string][]stagedPacket, scanned []string, err error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	groups = map[string][]stagedPacket{}

	for _, e := range entries {
		if e.IsDir() || !IsPacketFile(e.Name()) {
			continue
		}
		path := filepath.Join(dir, e.Name())
		data, err := ReadInboundFile(path)
		if err != nil {
			if os.IsNotExist(err) {
				continue // the file was removed or renamed after ReadDir listed it
			}
			// A read failure (permission denied, an I/O fault) must not
			// abort the whole run any more than a parse failure does — the
			// ReadDir listing is a snapshot, and a mailer that removes or
			// rewrites a file a moment later leaves this the same
			// permanently-blocked batch the parse path below was fixed to
			// avoid. Same defer-or-quarantine treatment as an unparseable
			// packet gets.
			deferOrQuarantine(w, result, path, e, err, verbose)
			continue
		}
		// A bundle is left for the unwrap step, which runs before this one on a
		// league board. Off a league nothing will ever unwrap it, so it falls
		// through to the parse below and is set aside like any foreign file.
		if IsBundle(data) && w.Config.InterBBSEnabled() {
			result.Bundles++
			if verbose {
				fmt.Printf("  Left transport bundle %s for the unwrap to take\n", e.Name())
			}
			continue
		}
		var p game.Packet
		if err := json.Unmarshal(data, &p); err != nil {
			// Corrupt JSON, a truncated transfer, or a foreign file dropped in
			// the wrong directory must not block every other packet behind it
			// (#178) — set it aside for a sysop to look at and move on.
			deferOrQuarantine(w, result, path, e, err, verbose)
			continue
		}
		// Before anything prints or logs the packet's board names, and before
		// it is grouped by them. ApplyPacket refuses it too; this is what keeps
		// the raw name off the sysop's terminal and out of the order notice.
		if p.UnsafeIdentity() {
			result.Refused++
			if verbose {
				fmt.Printf("  Deleted packet from %s: a board name in it holds a control character\n", logSafe(p.FromBoard))
			}
			result.discard(p, path, "deleted: a board name in it holds a control character")
			continue
		}
		key := originKey(p)
		if _, seen := groups[key]; !seen {
			scanned = append(scanned, key)
		}
		groups[key] = append(groups[key], stagedPacket{path, p, data})
	}

	for _, g := range groups {
		sort.SliceStable(g, func(a, b int) bool { return g[a].packet.Seq < g[b].packet.Seq })
	}
	return groups, scanned, nil
}

// orderInbound puts the staged groups in the order this run applies them: the
// Coordinator's verified orders, then everything else in an order drawn afresh.
// notice names that order when there was a choice to make.
func orderInbound(w *game.World, groups map[string][]stagedPacket, scanned []string) (batch []stagedPacket, notice string) {
	// A board never sends a packet with FromBoard blank — every export path
	// sets it explicitly at construction, the Coordinator's included — so the
	// Coordinator's real group key is always "b"+CoordinatorBoardID once this
	// board's roster names one (and this board isn't the Coordinator itself
	// hearing its own echo). Matching on the group key this way, instead of
	// asking whether some packet CLAIMS FromNode 1, means a forged FromNode: 1
	// on a packet naming some OTHER board buys that board's group nothing:
	// its group key is still that other board's name.
	var coordKey string
	if !w.IsLeagueCoordinator() {
		if cb := w.CoordinatorBoardID(); cb != "" {
			coordKey = "b" + cb
		} else {
			// This board's roster names no Coordinator at all yet, so there is
			// nothing to check a FromBoard claim against — the same situation
			// that made fromCoordinator prefer FromNode in the first place
			// (#105). Falling back to a self-declared FromNode: 1 here, same
			// trust level as before the fix, means a board's very first
			// roster packet — the one that ESTABLISHES its roster — is not
			// stuck unprioritized for lack of the very roster it is about to
			// provide. Once a roster names a Coordinator this fallback never
			// fires again, closing the gap above for the league's steady
			// state, which is where it matters.
			//
			// Every candidate group is scanned, not just the first one
			// claiming FromNode: 1 (review on this PR): a decoy claiming
			// FromNode: 1 under some other board, with a filename that
			// happens to sort first, would otherwise make coordKey point at
			// the decoy; the verified-orders check below then rejects it,
			// clearing coordKey entirely and costing the GENUINE signed
			// roster its carve-out — filename order deciding the outcome
			// again, in the one case (a board's first-ever roster) this
			// exists to prevent. Requiring the verified-orders check to pass
			// HERE too, not just after the loop, is what lets the loop skip
			// a false match and keep looking instead of stopping on it.
			for _, key := range scanned {
				claimsFromNode1 := false
				for _, sp := range groups[key] {
					if sp.packet.FromNode == 1 {
						claimsFromNode1 = true
						break
					}
				}
				if claimsFromNode1 && lastVerifiedOrdersIndex(w, groups[key]) >= 0 {
					coordKey = key
					break
				}
			}
		}
	}
	// The carve-out is earned only by the packets that actually carry
	// verified coordinator orders, not by the whole group: ExportNodeList
	// queues a signed roster broadcast on every planetary run of the
	// Coordinator's board, so riding ordinary gameplay packets from that
	// same board (a player's trade bid, land claim, or strike) inherited
	// that packet's priority for free on essentially every run — reproduced
	// at 30/30 trials before this fix. group[:idx+1]
	// is applied ahead of the rest of the batch; group[idx+1:], if any, is
	// deferred to the shuffle with everyone else. See
	// lastVerifiedOrdersIndex for why the split lands after the LAST
	// verified-orders packet rather than the first.
	coordFullyApplied := false
	if coordKey != "" {
		if idx := lastVerifiedOrdersIndex(w, groups[coordKey]); idx >= 0 {
			batch = groups[coordKey][:idx+1]
			if idx+1 == len(groups[coordKey]) {
				coordFullyApplied = true
			} else {
				groups[coordKey] = groups[coordKey][idx+1:]
			}
		} else {
			coordKey = "" // no verified orders anywhere in the group: no carve-out at all
		}
	}
	var rest []string
	for _, key := range scanned {
		if coordKey != "" && key == coordKey && coordFullyApplied {
			continue // fully consumed by the priority prefix; nothing left to shuffle
		}
		rest = append(rest, key)
	}
	haveCoordGroup := len(batch) > 0
	shuffleGroupOrder(rest, inboundShuffleSrc)
	// The order actually applied, the Coordinator's group included: a
	// league dispute is settled from this line, so it has to name every
	// group that ran and the order they ran in, not just the shuffled tail.
	// Only worth a line at all when there was an
	// actual choice to make — one origin's batch applies in the same order
	// regardless, and logging that every run buries the runs where the
	// order mattered.
	order := rest
	if haveCoordGroup {
		// Named apart from any deferred remainder of the same origin: when
		// the split leaves packets behind, coordKey legitimately appears
		// twice in order (once here, once again inside rest at its
		// shuffled position), and the two entries are not interchangeable
		// — a sysop reading "Coordinator BBS, Coordinator BBS, Honest BBS"
		// cannot tell which entry carried the verified orders.
		order = append([]string{coordKey + " (verified orders)"}, rest...)
	}
	if len(order) > 1 {
		names := make([]string, len(order))
		for i, k := range order {
			switch {
			case k == "":
				names[i] = "(unidentified)"
			case k[0] == 'n':
				names[i] = "node " + k[1:]
			default:
				names[i] = k[1:]
			}
		}
		// "groups", not "origins": a split Coordinator group can make one
		// origin legitimately appear twice, so counting entries as origins
		// overstates how many distinct boards were actually involved.
		notice = fmt.Sprintf(
			"Inbound batch: %d groups applied in this order: %s", len(order), strings.Join(names, ", "))
	}
	batch = slices.Clip(batch) // a prefix of a group whose remainder is in rest
	for _, key := range rest {
		batch = append(batch, groups[key]...)
	}
	return batch, notice
}

// reportRulesHolds records the batch's ruleset holds, tells the sysop and
// bounces a notice to each board, once the whole batch has been applied. A
// packet held for its rules stays held until it expires, however the board
// behaves afterward, so it is re-checked on every run; reporting each re-check
// told a board that had already taken the Coordinator's ruleset, run after run,
// to go and take it, and put the stale fingerprint back on BBSINFO. A board
// whose later packet, a bounce included, has been accepted stating the league's
// rules is back in step, so its old held packets are left to expire quietly.
func reportRulesHolds(w *game.World, result *InboundResult) {
	for _, board := range slices.Sorted(maps.Keys(result.rulesHeld)) {
		p := result.rulesHeld[board]
		if w.HighSeq[board] > p.Seq && w.PlayingLeagueRules(board) {
			continue
		}
		// Recorded here as well as on an applied packet: a board that has never
		// played the league's rules has no applied packet to learn it from, and
		// BBSINFO would report the one board this is about as "unknown".
		w.NoteBoardRuleset(board, p.Ruleset)
		if first := w.NoteRulesetHold(p); first {
			// The board at fault is the only one that can fix it, and it cannot
			// see this board's held directory (#187). On the Coordinator of a
			// modded game, the league's mods go with the notice (#402).
			w.Outbox = append(w.Outbox, w.BounceRuleset(p))
			w.OfferLeagueMods(board)
		}
	}
}

// deferOrQuarantine handles a packet file ReadInbound could not read or
// parse, without letting it abort the run — the same failure that used to
// abort the whole batch (an unreadable file, corrupt JSON) is now confined
// to this one file (#178).
//
// A file young enough to plausibly still be mid-write is left alone under
// quarantineGrace instead: scp, plain FTP, and several FTN mailers write
// straight to the final name instead of a temp-then-rename dance, and
// quarantining a packet mid-transfer would permanently lose one that would
// apply cleanly once the write finishes. That case counts as Deferred, not
// Quarantined, so a scheduled (non-verbose) run does not silently report
// nothing happened while a file sits unread run after run.
func deferOrQuarantine(w *game.World, result *InboundResult, path string, e os.DirEntry, cause error, verbose bool) {
	if info, serr := e.Info(); serr == nil && time.Since(info.ModTime()) < quarantineGrace {
		result.Deferred++
		if verbose {
			fmt.Printf("  Leaving unreadable packet %s in place: written too recently to trust as complete, will retry next run\n", e.Name())
		}
		return
	}
	// Quarantine BEFORE recording anything happened: if the move itself
	// fails (read-only data dir, full disk), the file is still sitting in
	// inbound and has to be left there to retry next run, not reported as
	// "set aside" when it never moved.
	if qerr := quarantinePacket(w.Config.DataDir, path); qerr != nil {
		w.SysopNotices = append(w.SysopNotices, fmt.Sprintf(
			"Packet %s could not be read and could not be set aside either: %v", e.Name(), qerr))
		if verbose {
			fmt.Printf("  Could not quarantine unreadable packet %s: %v\n", e.Name(), qerr)
		}
		return
	}
	result.Quarantined++
	result.Log = append(result.Log, PacketLogLine("in", "%s: unreadable, set aside in %s", e.Name(), BadDir))
	w.SysopNotices = append(w.SysopNotices, fmt.Sprintf(
		"Packet %s could not be read and has been set aside in %s: %v", e.Name(), BadDir, cause))
	if verbose {
		fmt.Printf("  Quarantined packet %s (unreadable: %v)\n", e.Name(), cause)
	}
}

// packetFate is what this board does with a packet that has arrived.
type packetFate int

const (
	fateOtherLeague packetFate = iota // another league's, sharing this directory
	fateMeshCopy                      // for another board, which got its own copy
	fateInTransit                     // for another board, passed on by this hub
	fateHeld                          // waits in HeldDir
	fateUnnumbered                    // deleted: no number or no board name
	fateSeen                          // deleted: applied here before
	fateApplied
)

// decideFate is the one place that decides whether a packet is ours, waits, or is
// applied. It reads w and changes nothing. held is the answer of holdReason for a
// packet addressed here, "" for any other; an unnumbered packet and a copy
// already seen are deleted whatever it says, unless this build cannot read them.
func decideFate(w *game.World, p game.Packet) (fate packetFate, held HeldReason) {
	switch {
	case w.Config.LeagueNumber != 0 && p.League != 0 && p.League != w.Config.LeagueNumber:
		return fateOtherLeague, ""
	// Asked before any hold: a hub passes on bytes it never interprets, and
	// holding one in transit would stall delivery to a board that reads it
	// perfectly well.
	case !w.AddressedToMe(p) && w.Routed():
		return fateInTransit, ""
	case !w.AddressedToMe(p):
		return fateMeshCopy, ""
	}
	held = holdReason(w, p)
	switch {
	case held == HeldProtocol:
		return fateHeld, held
	case p.Unnumbered():
		return fateUnnumbered, held
	case w.IsPacketSeen(p):
		return fateSeen, held
	case held != HeldClear:
		return fateHeld, held
	}
	return fateApplied, held
}

// applyStagedPacket carries out decideFate for one already-parsed inbound packet.
// Factored out of ReadInbound so staging and ordering packets ahead of applying
// them did not have to change what happens to any one packet, only when.
func applyStagedPacket(w *game.World, result *InboundResult, path string, p game.Packet, raw []byte, verbose bool) error {
	fate, held := decideFate(w, p)
	// An arrival counts only once its origin is known, so a forged packet cannot
	// name a lost answer as arrived and stop its resend (#393). A protocol hold
	// cannot be checked, and counts when it is released and read again.
	switch held {
	case "", HeldProtocol, HeldSignature:
	case HeldRules, HeldGame:
		w.NoteHeld(p)
	default:
		w.NoteArrival(p)
	}
	say := func(format string, a ...any) {
		if verbose {
			fmt.Printf("  "+format+"\n", a...)
		}
	}
	switch fate {
	case fateOtherLeague:
		result.OtherLeague++
		say("Skipped packet from %s (wrong league)", p.FromBoard)
	case fateMeshCopy:
		result.MeshCopy++
		say("Skipped packet from %s (not addressed here)", p.FromBoard)
	case fateInTransit:
		// The file goes either way, so a packet that has run out of hops is not
		// re-read on every later run.
		done := "passed on for " + p.ToBoard
		if !w.ForwardPacket(p, raw) {
			done = "destroyed, not passed on for " + p.ToBoard + " (see planetary.log)"
		}
		say("Forwarded packet from %s to %s (%s, dated %s)", p.FromBoard, p.ToBoard, p.PacketType(), p.Date)
		result.discard(p, path, done)
	case fateUnnumbered:
		w.RefusedUnnumbered(p) // tells the sysop
		say("Deleted packet from %s: it has no sequence number or board name", p.FromBoard)
		result.discard(p, path, "deleted: no sequence number or board name")
	case fateSeen:
		result.AlreadySeen++
		say("Skipped packet from %s (already seen)", p.FromBoard)
		result.discard(p, path, "deleted: already seen")
	case fateHeld:
		why := noteHold(w, result, p, held, say)
		return result.settle(p, "held: "+why, holdPacket(w.Config.DataDir, path))
	case fateApplied:
		done := applyHere(w, result, p)
		say("Applied packet from %s (%s, dated %s)", p.FromBoard, p.PacketType(), p.Date)
		result.discard(p, path, done)
	}
	return nil
}

// noteHold counts and reports a packet about to be set aside, and returns the
// reason for the packet log.
func noteHold(w *game.World, result *InboundResult, p game.Packet, held HeldReason, say func(string, ...any)) (why string) {
	switch held {
	case HeldProtocol:
		result.Held++
		w.NoteProtocolHold(p.FromBoard, p.Protocol)
		return fmt.Sprintf("protocol %d", p.Protocol)
	// A board playing by rules the Coordinator never sent is playing a different
	// game, and its scores, strikes and trades would carry that into every other
	// board's.
	//
	// The test is on the fingerprint the PACKET carries — the rules it was
	// written under — so a packet produced under rules the league never agreed is
	// never applied, whatever its board does afterward: it is held, re-checked
	// on every later run, and expires at Config.HeldMaxAge. Packets in flight across a
	// legitimate rules change are the case RulesetGraceDays covers.
	case HeldRules:
		result.HeldRules++
		if result.rulesHeld == nil {
			result.rulesHeld = map[string]game.Packet{}
		}
		if have, ok := result.rulesHeld[p.FromBoard]; !ok || p.Seq > have.Seq {
			result.rulesHeld[p.FromBoard] = p
		}
		say("Held packet from %s (%s): it was written under rules that are not the league's", p.FromBoard, p.PacketType())
		return "not the league's rules"
	case HeldGame:
		result.HeldGame++
		say("Held packet from %s (%s): it is from a league game this board has not begun", p.FromBoard, p.PacketType())
		return "from a later league game"
	}
	// HeldSignature. HELD, not destroyed (#185): ApplyPacket refuses the origin
	// BEFORE it records anything, so the packet was never marked seen, and it can
	// take the ordinary inbound path again with every check run afresh. That
	// matters most for a ruleset broadcast: the Coordinator re-sends its roster and
	// bulletins on every planetary run, but -league-config is a manual command, so
	// a ruleset refused once used to be gone for good and a re-send would then be
	// discarded as a duplicate. Config.HeldMaxAge bounds the wait for a board that
	// is simply forging.
	w.ApplyPacket(p) // applies nothing, and tells the sysop of the refusal
	result.Refused++
	why = "does not match that board's key"
	if roster, ok := w.OriginNameMismatch(p); ok {
		why = fmt.Sprintf("names its board differently from the roster's %q for node %d", roster, p.FromNode)
	}
	say("Held packet from %s (%s): it %s", p.FromBoard, p.PacketType(), why)
	return why
}

// applyHere applies p, queues whatever answers it, and returns what became of it
// for the packet log.
func applyHere(w *game.World, result *InboundResult, p game.Packet) (done string) {
	late := w.ArrivedLate(p) // asked before the packet is recorded as arrived
	reply, outcome := w.ApplyPacketOutcome(p)
	if reply.HasPayload() {
		w.Outbox = append(w.Outbox, reply)
	}
	result.Applied++
	done = "applied"
	switch {
	case reply.Notice != "":
		done = "refused, and the sender told why"
	case p.Notice != "":
		done = "a refusal notice from that board (see planetary.log)"
	case outcome.EarlierGame:
		done = "set aside: written before the league game here began"
	case late:
		done = "applied, after a later packet from that board"
	}
	if outcome.OrdersRefused {
		done += "; its Coordinator orders were refused (see planetary.log)"
	}
	return done
}

// newNotices returns the notices in now that were not in before. Order is
// preserved, so a caller reporting them shows them as the run did.
func newNotices(now, before []string) []string {
	if len(now) == 0 {
		return nil
	}
	had := make(map[string]bool, len(before))
	for _, n := range before {
		had[n] = true
	}
	var fresh []string
	for _, n := range now {
		if !had[n] {
			fresh = append(fresh, n)
		}
	}
	return fresh
}
