package store

import (
	"crypto/rand"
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

// inbound.go — reading the inbound directory: staging the packet files, choosing
// the order they are applied in, and deciding what becomes of each.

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
	// Traveling counts packets left in inbound because they have not traveled
	// their half of the league's minimum time yet (#110). See leftTraveling.
	Traveling int
	// waiting is the senders (originKey) with a packet counted in Traveling.
	waiting map[string]bool
	// freezing is set while the Coordinator's packets up to a new freeze order
	// are applied: none of them waits.
	freezing bool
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
// Orders still waiting out the minimum travel time do not count, a new freeze
// aside: the Coordinator sends some on every run, so its ordinary packets ahead
// of them would go first in every batch.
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
		if game.CarriesCoordinatorOrders(sp.packet) && w.VerifyCoordinatorOrders(sp.packet) &&
			(startsFreeze(w, sp.packet) || !traveling(w, sp.path, sp.packet)) {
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
	var applied []string
	for _, g := range orderInbound(w, groups, scanned) {
		// A freeze order does not wait, or boards would stop hours apart. The packets
		// the Coordinator sent before it go with it, to keep them in order.
		result.freezing = g.orders && slices.ContainsFunc(g.packets, func(sp stagedPacket) bool {
			return startsFreeze(w, sp.packet) && w.VerifyCoordinatorOrders(sp.packet)
		})
		before := result.Traveling
		for _, sp := range g.packets {
			if err := applyStagedPacket(w, &result, sp.path, sp.packet, sp.raw, verbose); err != nil {
				return result, err
			}
		}
		// A group whose every packet is still traveling was not applied.
		if result.Traveling-before < len(g.packets) {
			applied = append(applied, g.name())
		}
	}
	result.OrderNotice = orderNotice(applied)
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

// inboundGroup is one origin's staged packets, applied together. orders marks the
// Coordinator's packets up to its last verified orders, which go first.
type inboundGroup struct {
	key     string // originKey
	orders  bool
	packets []stagedPacket
}

// name is the group's name in the order notice. The Coordinator's orders are
// named apart from any deferred remainder of the same origin: when the split
// leaves packets behind, the Coordinator appears twice, and a sysop reading
// "Coordinator BBS, Coordinator BBS, Honest BBS" could not tell which entry
// carried the verified orders.
func (g inboundGroup) name() string {
	var name string
	switch {
	case g.key == "":
		name = "(unidentified)"
	case g.key[0] == 'n':
		name = "node " + g.key[1:]
	default:
		name = g.key[1:]
	}
	if g.orders {
		name += " (verified orders)"
	}
	return name
}

// orderNotice names the order the groups were actually applied in, the
// Coordinator's included: a league dispute is settled from this line. It is empty
// when there was no choice to make, since one origin's batch applies in the same
// order regardless, and logging that every run buries the runs where the order
// mattered.
func orderNotice(applied []string) string {
	if len(applied) < 2 {
		return ""
	}
	// "groups", not "origins": a split Coordinator group can make one
	// origin legitimately appear twice, so counting entries as origins
	// overstates how many distinct boards were actually involved.
	return fmt.Sprintf("Inbound batch: %d groups applied in this order: %s", len(applied), strings.Join(applied, ", "))
}

// orderInbound puts the staged groups in the order this run applies them: the
// Coordinator's verified orders, then everything else in an order drawn afresh.
func orderInbound(w *game.World, groups map[string][]stagedPacket, scanned []string) (ordered []inboundGroup) {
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
			ordered = append(ordered, inboundGroup{key: coordKey, orders: true, packets: groups[coordKey][:idx+1]})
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
	shuffleGroupOrder(rest, inboundShuffleSrc)
	for _, key := range rest {
		ordered = append(ordered, inboundGroup{key: key, packets: groups[key]})
	}
	return ordered
}

// traveling reports whether p, in the file at path, has yet to travel its half
// of the league's minimum time (World.TravelTimeLeft, #110). Nothing waits on a
// frozen board: its game is stopped, and the freeze is there to let everything
// in flight arrive.
func traveling(w *game.World, path string, p game.Packet) bool {
	return w.Config.MinTravelMinutes > 0 && !w.Frozen && w.TravelTimeLeft(p, arrivedAt(path)) > 0
}

// startsFreeze reports whether p carries a freeze order this board has not
// carried out. The caller verifies the order. A frozen board is asked too: a
// thaw ahead of p in the same batch ends its freeze before p is reached.
func startsFreeze(w *game.World, p game.Packet) bool {
	return p.Freeze != nil && p.Freeze.Frozen && w.NewerFreeze(p.Freeze)
}

// leftTraveling reports whether p, addressed here and about to be applied,
// must stay in inbound for a later run, neither applied nor recorded as arrived.
// It is asked when p's turn comes, so a roster, ruleset, freeze or thaw applied
// earlier in the batch counts.
//
// Once one packet waits, every later one from that sender waits behind it, even
// if its own time is up. Receipts depend on it: a sender that hears of a later
// packet and not an earlier one takes the earlier one for lost
// (World.noteReceipts).
func leftTraveling(w *game.World, result *InboundResult, path string, p game.Packet) bool {
	if result.freezing {
		return false
	}
	key := originKey(p)
	// Asked even of a packet that waits anyway: arrivedAt may have to record the
	// arrival, and must do it on the first run that sees the file.
	if !traveling(w, path, p) && !result.waiting[key] {
		return false
	}
	if result.waiting == nil {
		result.waiting = map[string]bool{}
	}
	result.waiting[key] = true
	result.Traveling++
	w.NoteAnswersWaiting(p)
	return true
}

// arrivedAt is when the packet file at path reached this board: its
// modification time. A mailer may keep the sender's, and a clock that is ahead
// there leaves it in the future, so a future one is set to now and the wait
// counts from this run. The zero time, long past any wait, is returned when the
// file cannot be read or set, so that no packet waits forever.
func arrivedAt(path string) time.Time {
	info, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}
	at, now := info.ModTime(), game.Now()
	if !at.After(now) {
		return at
	}
	if err := os.Chtimes(path, now, now); err != nil {
		return time.Time{}
	}
	return now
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
	fateTraveling                     // stays in inbound for a later run (leftTraveling)
	fateApplied
)

// decideFate is the one place that decides whether a packet is ours, waits, or is
// applied. It reads w and changes nothing. held is the answer of holdReason for a
// packet addressed here, "" for any other; an unnumbered packet and a copy
// already seen are deleted whatever it says, unless this build cannot read them.
// Only the league's minimum travel time is asked elsewhere (leftTraveling), since
// the answer depends on the packets before it in the batch.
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
	// Asked before its arrival counts. A packet that fails its origin check does not
	// wait, so a forged one cannot make the real sender's packets wait behind it,
	// and neither does one this build cannot read.
	waits := fate == fateApplied || (fate == fateHeld && held != HeldProtocol && held != HeldSignature)
	if waits && leftTraveling(w, result, path, p) {
		fate, held = fateTraveling, ""
	}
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
	case fateTraveling:
		say("Left packet from %s (%s): the league's minimum travel time is %d minutes there and back, and it was sent %s",
			p.FromBoard, p.PacketType(), w.Config.MinTravelMinutes, logSafe(p.Sent))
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
	case outcome.BeforeOwnGame:
		done = "set aside, except any Coordinator orders: sent before this board's own game began"
	case late:
		done = "applied, after a later packet from that board"
	}
	if outcome.OrdersRefused {
		done += "; its Coordinator orders were refused (see planetary.log)"
	}
	return done
}
