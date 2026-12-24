package store

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/base32"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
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
	run.Traveling = inResult.Traveling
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
		// overtaken by the recovery timer, even one left waiting out the minimum
		// travel time (World.NoteAnswersWaiting).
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
	Traveling     int      // packets left in inbound until half the league's minimum travel time has passed (#110)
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
