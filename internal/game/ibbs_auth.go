package game

import (
	"bytes"
	"cmp"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// League packet authentication (#53).
//
// BRE guarded its inter-BBS traffic with CRCs, duplicate detection and a binary
// COORD.KEY that authenticated the League Coordinator. IB's transport is a plain
// file drop, so the two threats worth spending code on are the ones BRE's own
// error strings name: a packet applied twice ("Duplicate or Late Attack Return
// Recieved"), and someone other than the Coordinator dictating the league's
// rules.
//
// A shared league secret cannot do the second job — every member would hold it
// and could forge with it. So the Coordinator holds an ed25519 private key and
// every board holds the matching public key; only the Coordinator can produce a
// signature that verifies, and holding the public key lets nobody forge one.
//
// What this does NOT do, and BRE could not do either: stop a sysop inventing
// their own board's figures. A board is trusted to report itself honestly. The
// point is to stop a board dictating to OTHER boards, and to stop the same
// packet landing twice.
var (
	ErrNotCoordinator = errors.New("this board is not the League Coordinator")
	ErrNoCoordKey     = errors.New("no coordinator key is loaded")
)

// signedField is one field of the Coordinator payload: the JSON name it is
// written under, its value, and whether this packet actually uses it. The list
// is APPEND-ONLY and its order is the signed byte order — reordering, renaming
// or removing an entry invalidates every signature every board in the league
// has already been taught to accept.
type signedField struct {
	name  string
	value any
	inUse bool
}

// signedFields is the part of a packet the Coordinator's signature covers: the
// fields that dictate to other boards. Scores and strikes are self-reported and
// deliberately left out — signing them would imply a guarantee nothing can give.
func signedFields(p Packet) []signedField {
	return []signedField{
		{"FromBoard", p.FromBoard, p.FromBoard != ""},
		{"Seq", p.Seq, p.Seq != 0},
		{"LeagueConfig", p.LeagueConfig, p.LeagueConfig != nil},
		{"LeagueNodes", p.LeagueNodes, len(p.LeagueNodes) > 0},
		{"Reset", p.Reset, p.Reset != nil},
		{"Bulletins", p.Bulletins, p.Bulletins != nil},
		{"Freeze", p.Freeze, p.Freeze != nil},
		{"Game", p.Game, p.Game != 0},
		{"Protect", p.Protect, p.Protect != nil},
	}
}

// Payload shapes, and why more than one is accepted.
//
// The signature is taken over the marshalled payload, so ADDING a field changes
// the bytes of every packet — including ones that leave the new field empty,
// which marshal it as null. A Coordinator running the older build then signs a
// five-field payload while every newer board verifies a six-field one, and each
// board silently refuses every league order the other sends. That is exactly
// what happened when Bulletins was added (1da5698): a real six-board league's
// orders stopped that same day, looking for all the world like a wrong key.
//
// So verification accepts a signature taken over any shape a released build
// signed, newest first. Adding a field to signedFields means appending its old
// length here — one line — and boards on either side of the change go on
// verifying each other. Signing always uses the newest shape.
const (
	// shapeCurrent is the whole of signedFields.
	shapeCurrent = 9
	// shapePreProtect is what builds before the Coordinator's protection order
	// (#450) signed: the same fields without Protect.
	shapePreProtect = 8
	// shapePreGame is what builds before the league game number (#396) signed:
	// the same fields without Game.
	shapePreGame = 7
	// shapePreFreeze is what builds before the league freeze signed (v0.1.2
	// and earlier): the same fields without Freeze.
	shapePreFreeze = 6
	// shapePreBulletins is what builds before 1da5698 signed: the same fields
	// without Bulletins.
	shapePreBulletins = 5
)

var payloadShapes = []int{shapeCurrent, shapePreProtect, shapePreGame, shapePreFreeze, shapePreBulletins}

// shapeCovers reports whether a signature of the given shape could legitimately
// have covered p. This is the whole security argument for the fallback: an older
// shape stops short of the newer fields, so accepting one for a packet that USES
// a newer field would apply content no signature ever covered — a bulletin set
// anyone could have appended to a validly signed roster packet. A shorter shape
// is therefore accepted only for a packet that leaves every field beyond it
// empty, where the two renderings differ in nothing but the null.
func shapeCovers(p Packet, shape int) bool {
	fields := signedFields(p)
	if shape > len(fields) {
		return false
	}
	for _, f := range fields[shape:] {
		if f.inUse {
			return false
		}
	}
	return true
}

// signingBytes renders the first shape fields of the signed payload. It builds
// the object by hand so the shape is data rather than a struct per version; the
// bytes are what encoding/json writes for a struct of those fields in that
// order, which is what the deployed signatures were taken over.
func signingBytes(p Packet, shape int) ([]byte, error) {
	fields := signedFields(p)
	if shape > len(fields) {
		return nil, fmt.Errorf("unknown payload shape %d", shape)
	}
	var b bytes.Buffer
	b.WriteByte('{')
	for i, f := range fields[:shape] {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "%q:", f.name)
		v, err := json.Marshal(f.value)
		if err != nil {
			return nil, err
		}
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// CarriesCoordinatorOrders reports whether a packet contains anything only the
// Coordinator may send. Those parts are the ones that need a signature.
func CarriesCoordinatorOrders(p Packet) bool {
	return p.LeagueConfig != nil || len(p.LeagueNodes) > 0 || p.Reset != nil || p.Bulletins != nil ||
		p.Freeze != nil || p.Protect != nil
}

// SignAsCoordinator signs a packet's coordinator-authored parts. A no-op for a
// packet that carries none.
func (w *World) SignAsCoordinator(p *Packet) error {
	if !CarriesCoordinatorOrders(*p) {
		return nil
	}
	if len(w.CoordKey) != ed25519.PrivateKeySize {
		return ErrNoCoordKey
	}
	msg, err := signingBytes(*p, payloadShapes[0])
	if err != nil {
		return err
	}
	p.Signature = ed25519.Sign(ed25519.PrivateKey(w.CoordKey), msg)
	return nil
}

// VerifyCoordinatorOrders reports whether a packet's coordinator-authored parts
// are genuine. A packet carrying no such parts is fine unsigned. When this board
// holds no public key it cannot check, and refuses the orders rather than
// trusting them — an unverifiable instruction is not a safer one.
func (w *World) VerifyCoordinatorOrders(p Packet) bool {
	if !CarriesCoordinatorOrders(p) {
		return true
	}
	if len(w.CoordPub) != ed25519.PublicKeySize || len(p.Signature) == 0 {
		return false
	}
	for _, shape := range payloadShapes {
		if !shapeCovers(p, shape) {
			continue
		}
		msg, err := signingBytes(p, shape)
		if err != nil {
			return false
		}
		if ed25519.Verify(ed25519.PublicKey(w.CoordPub), msg, p.Signature) {
			return true
		}
	}
	return false
}

// CoordRefusalReason says WHY an order-bearing packet was turned away, in the
// receiving sysop's terms. Six different situations refuse a packet and they
// need six different fixes — three of them on the sending board, not here — so
// a bare "was refused" sends the wrong person looking. It reports the first
// gate that failed, in the order the caller applies them, and is meaningful
// only for a packet that actually failed one.
//
// It keeps the "cannot check" and "failed the check" cases apart, as the rest
// of the league auth does: no key recorded is a setup step nobody has done, a
// signature that does not verify is a mismatch between two boards.
func (w *World) CoordRefusalReason(p Packet) string {
	switch {
	case w.IsLeagueCoordinator():
		return "this board is the League Coordinator and takes orders from no one"
	case p.FromNode != 0 && p.FromNode != 1:
		return fmt.Sprintf("it came from node %d, and only node 1 may issue orders", p.FromNode)
	case p.FromNode == 0 && w.CoordinatorBoardID() == "":
		return "this board's roster names no node 1, so it has no Coordinator to trust"
	case p.FromNode == 0 && p.FromBoard != w.CoordinatorBoardID():
		return fmt.Sprintf("this board's Coordinator is %s", w.CoordinatorBoardID())
	case len(w.CoordPub) != ed25519.PublicKeySize:
		return "no Coordinator key is recorded here; the sysop should run -league-check"
	case len(p.Signature) == 0:
		return "the sending board did not sign it"
	}
	return "the signature did not match the Coordinator key recorded here"
}

// NextSeq is this board's next outbound packet number. Sequence numbers only
// ever go up, which is what lets the far side spot a packet it has already
// applied.
func (w *World) NextSeq() uint64 {
	w.OutSeq++
	return w.OutSeq
}

// LedgerRestartFloor is the earliest instant a restarted ledger counts from. No
// board restarted one before this code was written, so a clock that reads
// earlier is wrong, and one before 1970 would wrap the count.
var LedgerRestartFloor = time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)

// RestartCounts renumbers OutSeq and BattleSeq from the clock, for a board
// whose ledger was lost or put back from a backup: above any count a board
// reaches by sending, and above an earlier restart unless more than 2^20
// packets a second were sent since it. It never lowers a count. A clock that
// reads earlier than LastMaintRun, the last day this board ran maintenance, is
// wrong, so the count starts from the day after it instead, and the sentence
// returned tells the sysop so; it is empty when the clock was used as read. A
// clock behind an earlier restart but not behind that day goes unnoticed.
// BattleSeq is an int, 32 bits on the 386 builds, so it counts minutes rather
// than seconds.
func (w *World) RestartCounts(now time.Time) (clock string) {
	from := now
	if from.Before(LedgerRestartFloor) {
		from = LedgerRestartFloor
	}
	if d, err := time.ParseInLocation(time.DateOnly, w.LastMaintRun, time.Local); err == nil && from.Before(d) {
		from = d.AddDate(0, 0, 1)
	}
	w.OutSeq = max(w.OutSeq, uint64(from.Unix())<<20)
	w.BattleSeq = max(w.BattleSeq, int(from.Unix()/60))
	if from.Equal(now) {
		return ""
	}
	return fmt.Sprintf(" The system clock reads %s, earlier than this board has already run, so the count starts from %s; set the clock right.",
		now.Format(time.DateOnly), from.Format(time.DateOnly))
}

// ReplayWindow is how far below the highest packet number applied from a board
// an unseen number is still accepted. Packets from one board can arrive out of
// order across runs: two routes, or a bundle a mailer holds back for one
// exchange. A guard holding only the highest number deleted the earlier packet
// as a replay, unapplied and with nobody told. A board numbers every
// packet it sends to any board, so the window is in the sender's numbers, and
// this covers several days of a busy league's traffic.
const ReplayWindow = 4096

// IsPacketSeen reports whether a packet has already been applied here, without
// recording it. Use this for a read-only check — for example, counting skipped
// packets in ReadInbound — where the caller will call SeenPacket or ApplyPacket
// afterward and needs the side effects to fire exactly once.
//
// A number above the board's highest is new. One at or below its floor is
// refused: the floor trails the highest by ReplayWindow, and a board recorded
// before the window existed starts with its floor at its highest. Between the
// two, the number is checked against the exact set applied.
func (w *World) IsPacketSeen(p Packet) bool {
	// An unnumbered packet cannot have been seen; ApplyPacket refuses it.
	if p.Seq == 0 {
		return false
	}
	if p.Seq > w.HighSeq[p.FromBoard] { // reading a nil map is safe
		return false
	}
	if p.Seq <= w.replayFloor(p.FromBoard) {
		return true
	}
	_, found := slices.BinarySearch(w.SeenSeqs[p.FromBoard], p.Seq)
	return found && !w.reusedSeq(p)
}

// reusedSeq reports whether p, numbered as a packet already applied here, was
// sent later than the packet applied under that number: a board put back from
// a backup reusing the number (Packet.Sent), not a copy of what was applied.
// A number applied with no send time recorded is taken as a copy.
func (w *World) reusedSeq(p Packet) bool {
	t, ok := ParseStamp(p.Sent)
	was, known := w.SentAt[p.FromBoard][p.Seq]
	return ok && known && t.Unix() > was
}

// ArrivedLate reports whether p arrived after a later packet from its board was
// applied here. Ask it before ApplyPacket, which raises the board's highest.
func (w *World) ArrivedLate(p Packet) bool {
	return p.Seq < w.HighSeq[p.FromBoard]
}

// replayFloor is the number at or below which every packet from board counts
// as seen. A board with a highest number and no floor was recorded by a build
// that kept only the highest, so nothing below it can be told apart.
func (w *World) replayFloor(board string) uint64 {
	if f, ok := w.ReplayFloor[board]; ok {
		return f
	}
	return w.HighSeq[board]
}

// forgetOldGamePackets counts every packet numbered at or below the highest
// already applied from each board as seen, for a reset of this board's own.
// Those were written before the board sent one this board applied in the old
// game, so they belong to it: a late copy, or one the sender resends because
// the reset lost the record of its arrival (#393), is dropped instead of
// applied to the new game. A league reset does not call it: the league game
// number tells the games apart exactly (ibbs_game.go), and a floor would also
// drop a later Coordinator order that arrived behind the reset (#398).
func (w *World) forgetOldGamePackets() {
	for b, high := range w.HighSeq {
		if w.ReplayFloor == nil {
			w.ReplayFloor = map[string]uint64{}
		}
		w.ReplayFloor[b] = high
		delete(w.SeenSeqs, b)
	}
}

// Unnumbered reports whether p names no board or carries no number, so nothing
// could tell a second copy of it from the first.
func (p Packet) Unnumbered() bool { return p.Seq == 0 || p.FromBoard == "" }

// RefusedUnnumbered refuses a packet with no sequence number or no board name,
// telling the sysop, and reports whether it did. Replay protection rests on the
// two, which every board stamps on everything it sends (StampOutbox); a packet
// without them could be applied any number of times.
func (w *World) RefusedUnnumbered(p Packet) bool {
	if !p.Unnumbered() {
		return false
	}
	w.noteSysop("A packet from %s carried no sequence number or board name and was refused.",
		cmp.Or(p.FromBoard, "an unnamed board"))
	return true
}

// SeenPacket reports whether a packet has already been applied here, and records
// it if not. Every packet carries its board's name and a number that only goes
// up (StampOutbox), so the highest number, a floor below it and the numbers
// applied in between cover every packet ever applied (IsPacketSeen). The set is
// pruned as the floor rises, so it holds at most ReplayWindow numbers per board.
// ApplyPacket refuses an unnumbered or unnamed packet before it gets here.
func (w *World) SeenPacket(p Packet) bool {
	if w.IsPacketSeen(p) {
		return true
	}
	if w.HighSeq == nil {
		w.HighSeq = map[string]uint64{}
	}
	if w.ReplayFloor == nil {
		w.ReplayFloor = map[string]uint64{}
	}
	if w.SeenSeqs == nil {
		w.SeenSeqs = map[string][]uint64{}
	}
	b := p.FromBoard
	floor := w.replayFloor(b)
	seen := w.SeenSeqs[b]
	if i, found := slices.BinarySearch(seen, p.Seq); !found {
		seen = slices.Insert(seen, i, p.Seq)
	}
	if t, ok := ParseStamp(p.Sent); ok {
		if w.SentAt == nil {
			w.SentAt = map[string]map[uint64]int64{}
		}
		if w.SentAt[b] == nil {
			w.SentAt[b] = map[uint64]int64{}
		}
		w.SentAt[b][p.Seq] = t.Unix()
	}
	if p.Seq > w.HighSeq[b] {
		w.HighSeq[b] = p.Seq
	}
	if high := w.HighSeq[b]; high > ReplayWindow && high-ReplayWindow > floor {
		floor = high - ReplayWindow
	}
	cut, _ := slices.BinarySearch(seen, floor+1)
	for _, n := range seen[:cut] {
		delete(w.SentAt[b], n)
	}
	w.ReplayFloor[b], w.SeenSeqs[b] = floor, seen[cut:]
	return false
}

// StampOutbox numbers every queued packet and signs the ones carrying
// Coordinator orders, just before they are written out. Doing it here rather
// than at each enqueue means nothing can be queued unnumbered (#53).
//
// The broadcast fan-out happens FIRST, so each addressed copy is signed with
// the destination it will carry. It used to happen further down, in
// the store's outbox writer, which left every copy signed as the unaddressed broadcast
// it was made from and refused by every board that checked it. The fan-out
// belongs with the signing for that reason: separate them again and the
// signature stops covering what is sent.
func (w *World) StampOutbox() {
	w.Outbox = w.addressBroadcasts(w.Outbox)
	for i := range w.Outbox {
		// A packet a frozen board is holding is numbered when it is finally
		// sent, not now. Numbered now, it would sit below the quiet report that
		// goes out ahead of it, and a board on a build before the replay window
		// drops a sequence number that has gone backwards as a replay.
		if w.Frozen && !FrozenSendable(w.Outbox[i]) {
			continue
		}
		w.Outbox[i].League = w.Config.LeagueNumber
		// EVERY packet says what this board runs, not just the ones whose
		// builders remembered to. A board's version is a property of the board,
		// and the receiving end tests it on everything that arrives: a mail or
		// recon packet that omitted it read as "states no version", which fails
		// a Coordinator's requirement and got the board bounced while it was
		// running the required version all along. Forwarded packets are left
		// alone — Transit is not stamped here — so a relayed packet keeps the
		// version of the board that wrote it.
		w.Outbox[i].Version = VersionString()
		w.Outbox[i].Protocol = Protocol
		w.Outbox[i].Ruleset = w.RulesetFingerprint()
		w.Outbox[i].Settings = w.Config.RulesetFingerprint()
		w.Outbox[i].FromNode = w.NodeNumber(w.Config.BoardID)
		// A node number already set (a reply, from its sender's packet) stands
		// when the roster cannot place the name; clearing it would send the
		// packet to every board. Only the FTN transport routes by the number;
		// per-node outbound directories still go by the name.
		if w.Outbox[i].ToBoard != "" {
			if n := w.NodeNumber(w.Outbox[i].ToBoard); n != 0 {
				w.Outbox[i].ToNode = n
			}
		}
		if w.Outbox[i].Seq == 0 {
			w.Outbox[i].Seq = w.NextSeq()
			w.Outbox[i].Game = w.LeagueGame
		}
		// Apart from the number: a reset, mods or freeze order is numbered when it
		// is declared (nextOrderSeq), and its time in the mail counts too (#110).
		if w.Outbox[i].Sent == "" {
			w.Outbox[i].Sent = Recorded(timeNow())
		}
		w.stampReceipts(&w.Outbox[i])
		w.awaitReceipt(w.Outbox[i])
		if len(w.Outbox[i].Signature) == 0 {
			// A board with no key simply sends unsigned, and the far side refuses
			// any orders in it — which is the intended outcome, not a failure to
			// report here.
			_ = w.SignAsCoordinator(&w.Outbox[i])
		}
		// The origin signature goes on LAST, so it covers the Coordinator
		// signature just written and nothing can lift that onto another packet.
		// A board with no key of its own sends unsigned, exactly as above: the
		// far side applies it only while its roster names no key for us, which
		// is the transition state, not an error to report from here.
		w.Outbox[i].BoardSig = nil
		_ = w.SignAsBoard(&w.Outbox[i])
	}
}

// SealOutbox moves every packet this board may send now from the Outbox to
// Outgoing, where nothing adds to it again. Call it after StampOutbox and save
// the world before writing the files (store.SendOutbox). A packet a frozen
// board is holding stays in the Outbox, unnumbered, for the thaw.
//
// Without it a packet was written before the world that numbered it was
// saved. A run that stopped between the two gave the same number to the next
// packet for that board, with whatever had been queued since, and the far
// board deleted it as already seen.
func (w *World) SealOutbox() {
	var waiting []Packet
	for _, p := range w.Outbox {
		if w.Frozen && !FrozenSendable(p) {
			waiting = append(waiting, p)
			continue
		}
		w.Outgoing = append(w.Outgoing, p)
	}
	w.Outbox = waiting
}

// Per-board packet origin (#118).
//
// The Coordinator signature above answers "may this board dictate to me". It
// says nothing about the rest of a packet, so scores, strikes, terror ops,
// results and mail were applied on the strength of a plain FromBoard string —
// the same string the comment above calls "just a string a file can claim".
// Writing one file into an inbound directory was enough to grant a realm an
// army, or take regions off one.
//
// So every board now signs every packet with a key of its own, and the roster
// carries the matching public half. The two mechanisms have different jobs and
// different trust roots on purpose:
//
//   - coord.key / coord.pub — recorded once by hand, and the anchor. It is what
//     makes the ROSTER trustworthy.
//   - board.key + LeagueNode.PublicKey — distributed inside that signed roster.
//     It is what makes every OTHER packet trustworthy.
//
// The chain closes: a sysop records one key out of band, and every board key
// after that arrives inside something already verifiable.
//
// What it still does not do, and cannot: vouch for the figures a board reports
// about itself, or stop a transport quietly dropping traffic. Origin is not
// honesty, and it is not delivery.

// boardSigningBytes renders a packet for its origin signature: everything it
// carries, with the fields that must not be signed zeroed. BoardSig is the
// signature itself, Hops is incremented by each forwarding hub, and Protocol is
// excluded so that adding it did not invalidate every signature written before
// it existed (see Packet.Protocol). The Coordinator's own Signature IS covered,
// so it cannot be lifted from one packet onto another.
//
// This marshals the whole struct, so it holds only while every field added from
// here on is either omitempty or zeroed here. That is a convention enforced by
// nothing but this comment; TestOriginSignatureIgnoresProtocol is the part a
// build can check.
func boardSigningBytes(p Packet) ([]byte, error) {
	p.BoardSig = nil
	p.Hops = 0
	p.Protocol = 0
	p.Ruleset = "" // see Packet.Ruleset: excluded for Protocol's reason, and it buys nothing signed
	// A Gooie's arrival instant is excluded for Ruleset's reason, and it is not
	// optional. Signing covers the marshalled packet, so a board that predates
	// the field drops it on parse, re-marshals without it, and the signature
	// fails — the whole status is refused rather than merely arriving without an
	// instant. That is the Bulletins breakage this file's golden test was
	// written for, and `omitempty` does not prevent it: omitempty protects every
	// packet that does NOT carry the field, never the one that does.
	//
	// Unsigned costs little here. A forger able to inject packets could shift
	// when a weapon appears to land; every field that moves armies or gold stays
	// signed.
	if p.Annihilator != nil {
		st := *p.Annihilator // copy: the caller's packet must keep its instant
		st.ArrivesAt = ""
		p.Annihilator = &st
	}
	return json.Marshal(p)
}

// SignAsBoard stamps a packet with this board's origin signature.
func (w *World) SignAsBoard(p *Packet) error {
	if len(w.BoardKey) != ed25519.PrivateKeySize {
		return errors.New("no board key is loaded")
	}
	msg, err := boardSigningBytes(*p)
	if err != nil {
		return err
	}
	p.BoardSig = ed25519.Sign(ed25519.PrivateKey(w.BoardKey), msg)
	return nil
}

// BoardPublicKey returns the roster's public key for a board, and whether the
// roster names one. Matched by roster node number when the packet carries one
// (#105) — a number cannot collide the way two boards sharing a name could,
// and survives that board renaming — falling back to the name for a packet, or
// a roster, that predates node identity. A roster written before either
// existed carries no key at all, which is the difference between "cannot
// check" and "failed the check". A key that is there but does not decode to
// one is reported as keyed with a nil key: the board meant to be checked, so
// its packets must fail rather than go through unchecked.
func (w *World) BoardPublicKey(board string, node int) (ed25519.PublicKey, bool) {
	if board == "" && node == 0 {
		return nil, false
	}
	for _, n := range w.LeagueNodes {
		if node != 0 {
			if n.Number != node {
				continue
			}
		} else if n.Name != board {
			// Exact match, as fromCoordinator and IsLeagueCoordinator compare
			// board names. A case-insensitive match here would answer "which
			// board is this" differently from the two checks either side of it.
			continue
		}
		key := strings.TrimSpace(n.PublicKey)
		if key == "" {
			return nil, false
		}
		raw, err := hex.DecodeString(key)
		if err != nil || len(raw) != ed25519.PublicKeySize {
			return nil, true
		}
		return ed25519.PublicKey(raw), true
	}
	return nil, false
}

// OriginRefused reports whether p fails the origin check ApplyPacket enforces,
// so a caller can say what happened to it. ApplyPacket answers with an empty
// packet whether it refused one, dropped a replay, or simply had no reply to
// send, and a refusal counted as an application is how a league whose every
// broadcast was being rejected went on reporting "Applied N packets".
func (w *World) OriginRefused(p Packet) bool {
	ok, checked := w.VerifyBoardOrigin(p)
	return checked && !ok
}

// OriginNameMismatch reports the roster's name for p's node when p gives a
// different name for its board. It is the likelier cause of an origin refusal,
// and one the sysop can fix: a Board ID that differs from the roster, even in
// case, or a rename this board's roster does not have yet.
func (w *World) OriginNameMismatch(p Packet) (roster string, ok bool) {
	roster = w.NodeName(p.FromNode)
	return roster, p.FromNode != 0 && roster != "" && roster != p.FromBoard
}

// VerifyBoardOrigin checks a packet against the sending board's roster key.
// checked is false when the roster names no key for that board, which is the
// state every league is in until its Coordinator publishes one — see
// ApplyPacket for what is done about it.
//
// The node number picks the key, but the name is what replay protection and
// everything shown to players go by. So when the name or the node belongs to a
// keyed board, both must be that board: otherwise a packet naming a keyed
// board could skip its key by giving another node, and a keyed board could
// sign under another board's name with its own. A packet with no node number
// is checked by its name alone, so an unkeyed name stays as forgeable as it
// always was.
func (w *World) VerifyBoardOrigin(p Packet) (ok, checked bool) {
	if p.FromNode != 0 {
		named, nameKeyed := w.BoardPublicKey(p.FromBoard, 0)
		byNode, nodeKeyed := w.BoardPublicKey("", p.FromNode)
		if (nameKeyed || nodeKeyed) && !(nameKeyed && nodeKeyed && named.Equal(byNode) && w.NodeName(p.FromNode) == p.FromBoard) {
			return false, true
		}
	}
	pub, found := w.BoardPublicKey(p.FromBoard, p.FromNode)
	if !found {
		return false, false
	}
	if pub == nil || len(p.BoardSig) == 0 {
		return false, true
	}
	msg, err := boardSigningBytes(p)
	if err != nil {
		return false, true
	}
	return ed25519.Verify(pub, msg, p.BoardSig), true
}
