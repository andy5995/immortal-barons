package game

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// signedBoard returns a world configured as `board`, holding a fresh signing
// key, with `peer` on its roster carrying peer's public key.
func signedBoard(t *testing.T, board, peer string, peerPub ed25519.PublicKey) *World {
	t.Helper()
	w := NewWorldSeed(Config{BoardID: board}, 1)
	pub, sec, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	w.BoardKey = sec
	w.LeagueNodes = []LeagueNode{
		{Number: 1, Name: board, PublicKey: hex.EncodeToString(pub)},
		{Number: 2, Name: peer, PublicKey: hex.EncodeToString(peerPub)},
	}
	return w
}

// TestForgedPacketIsRefused is the issue's own scenario (#118): a file written
// into an inbound directory, naming a board it did not come from. Both named
// harms ride the same packet — units handed to a local realm, and land taken
// off one — so both are checked against the same refusal.
func TestForgedPacketIsRefused(t *testing.T) {
	peerPub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	w := signedBoard(t, "Home", "Neighbor", peerPub)
	e := w.AddHuman("tester", "Testland")
	e.Protection = 0
	e.Troopers = 5000
	e.Land = 1000
	before := *e

	// Unsigned, and claiming to be the roster board whose key we hold.
	forged := Packet{
		FromBoard: "Neighbor",
		ToBoard:   "Home",
		// Both harms the issue names, on one packet: survivors credited to a
		// local realm's owner, and a strike aimed at that realm.
		Results: []AttackResult{{ID: 1, Won: true,
			Survivors: []Contribution{{Owner: "tester", AttackForce: AttackForce{Troopers: 999999}}}}},
		Attacks: []RemoteAttack{{ID: 2, FromBoard: "Neighbor", TargetEmpire: "Testland", Offense: 1 << 30}},
	}
	w.receive(forged)

	after := w.FindByOwner("tester")
	if after.Troopers != before.Troopers {
		t.Errorf("forged results changed troopers: %d -> %d", before.Troopers, after.Troopers)
	}
	if after.Land != before.Land {
		t.Errorf("forged attack took land: %d -> %d", before.Land, after.Land)
	}
	// Reported to the SYSOP, not the planet: a player can do nothing about a
	// forged packet, and a repeat would bury the day's events.
	if !strings.Contains(strings.Join(w.SysopNotices, "\n"), "did not match that board's key") {
		t.Errorf("the refusal was not reported to the sysop:\n%s", strings.Join(w.SysopNotices, "\n"))
	}
	if strings.Contains(newsText(w), "did not match that board's key") {
		t.Error("a transport fault reached the planet's news")
	}
}

// TestSignedPacketIsApplied is the other half. Without it the test above passes
// just as well against a build that refuses everything.
func TestSignedPacketIsApplied(t *testing.T) {
	peerPub, peerSec, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	w := signedBoard(t, "Home", "Neighbor", peerPub)

	sender := NewWorldSeed(Config{BoardID: "Neighbor"}, 1)
	sender.BoardKey = peerSec
	sender.Outbox = []Packet{{
		FromBoard: "Neighbor",
		ToBoard:   "Home",
		Scores:    []RemoteScore{{Empire: "Farland", NetWorth: 12345}},
	}}
	sender.StampOutbox()
	p := sender.Outbox[0]
	if len(p.BoardSig) == 0 {
		t.Fatal("StampOutbox left the packet unsigned")
	}

	w.receive(p)
	if len(w.RemoteBoards) == 0 {
		t.Fatalf("a correctly signed packet was not applied; news:\n%s", newsText(w))
	}
}

// A board whose BoardID differs from the roster only in case is refused, and
// the sysop is told the names disagree, not that the key failed.
func TestNameMismatchIsReportedAsOne(t *testing.T) {
	peerPub, peerSec, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	w := signedBoard(t, "Home", "Neighbor", peerPub)
	// The sender's own roster has the new spelling; the receiver's does not yet.
	sender := NewWorldSeed(Config{BoardID: "neighbor"}, 1)
	sender.BoardKey = peerSec
	sender.LeagueNodes = []LeagueNode{{Number: 2, Name: "neighbor", PublicKey: hex.EncodeToString(peerPub)}}
	sender.Outbox = []Packet{{FromBoard: "neighbor", ToBoard: "Home",
		Scores: []RemoteScore{{Empire: "Farland", NetWorth: 12345}}}}
	sender.StampOutbox()
	w.receive(sender.Outbox[0])
	if len(w.RemoteBoards) != 0 {
		t.Fatal("a packet naming its board differently from the roster was applied")
	}
	notes := strings.Join(w.SysopNotices, "\n")
	if !strings.Contains(notes, `named its board "neighbor", but the roster calls node 2 "Neighbor"`) {
		t.Errorf("the sysop was not told the names disagree:\n%s", notes)
	}
}

// TestTamperedPacketIsRefused covers the case a plain origin check misses: a
// real signed packet whose contents were edited in transit. The signature
// covers the payload, so the edit has to break it.
func TestTamperedPacketIsRefused(t *testing.T) {
	peerPub, peerSec, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	w := signedBoard(t, "Home", "Neighbor", peerPub)

	sender := NewWorldSeed(Config{BoardID: "Neighbor"}, 1)
	sender.BoardKey = peerSec
	sender.Outbox = []Packet{{
		FromBoard: "Neighbor",
		ToBoard:   "Home",
		Scores:    []RemoteScore{{Empire: "Farland", NetWorth: 100}},
	}}
	sender.StampOutbox()
	p := sender.Outbox[0]
	p.Scores[0].NetWorth = 999999999 // edited after signing

	if ok, checked := w.VerifyBoardOrigin(p); !checked || ok {
		t.Errorf("tampered packet verified: ok=%v checked=%v", ok, checked)
	}
}

// TestHopsDoNotBreakTheSignature pins the one field a forwarding hub is meant
// to change. If Hops were covered, every routed packet would look forged the
// moment it passed through an uplink — which is how signing breaks HOST routing.
func TestHopsDoNotBreakTheSignature(t *testing.T) {
	peerPub, peerSec, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	w := signedBoard(t, "Home", "Neighbor", peerPub)

	sender := NewWorldSeed(Config{BoardID: "Neighbor"}, 1)
	sender.BoardKey = peerSec
	sender.Outbox = []Packet{{FromBoard: "Neighbor", ToBoard: "Home", Scores: []RemoteScore{{Empire: "Farland"}}}}
	sender.StampOutbox()
	p := sender.Outbox[0]
	p.Hops += 2 // as a hub does

	if ok, checked := w.VerifyBoardOrigin(p); !checked || !ok {
		t.Errorf("a forwarded packet failed its origin check: ok=%v checked=%v", ok, checked)
	}
}

// TestKeylessRosterStillApplies pins the deliberate transition state: a league
// whose Coordinator has not published keys yet keeps working. This is the
// remaining gap, so it is pinned as a decision rather than left to be
// discovered as a surprise.
func TestKeylessRosterStillApplies(t *testing.T) {
	w := NewWorldSeed(Config{BoardID: "Home"}, 1)
	w.LeagueNodes = []LeagueNode{{Number: 2, Name: "Neighbor"}} // no PublicKey
	p := Packet{FromBoard: "Neighbor", ToBoard: "Home", Scores: []RemoteScore{{Empire: "Farland"}}}

	if _, checked := w.VerifyBoardOrigin(p); checked {
		t.Error("a roster entry with no key must report itself unchecked, not failed")
	}
	w.receive(p)
	if len(w.RemoteBoards) == 0 {
		t.Error("an unsigned packet must still apply while the roster names no key")
	}
}

// TestCoordinatorSignatureIsCoveredByTheOriginSignature closes the lift-and-
// shift: a genuine Coordinator order copied into a packet from another board.
// The origin signature is taken over the Coordinator signature, so the graft
// cannot survive both checks.
func TestCoordinatorSignatureIsCoveredByTheOriginSignature(t *testing.T) {
	coordPub, coordSec, _ := ed25519.GenerateKey(rand.Reader)
	attackerPub, attackerSec, _ := ed25519.GenerateKey(rand.Reader)

	// The Coordinator authors a real roster order.
	lc := NewWorldSeed(Config{BoardID: "Coord"}, 1)
	lc.CoordKey = coordSec
	lc.Outbox = []Packet{{FromBoard: "Coord", ToBoard: "Home",
		LeagueNodes: []LeagueNode{{Number: 9, Name: "Ninth"}}}}
	lc.StampOutbox()
	genuine := lc.Outbox[0]

	// Another board lifts the signed orders into a packet of its own and signs
	// that packet correctly with its OWN key.
	graft := Packet{FromBoard: "Attacker", ToBoard: "Home",
		LeagueNodes: genuine.LeagueNodes, Signature: genuine.Signature, Seq: genuine.Seq}
	att := NewWorldSeed(Config{BoardID: "Attacker"}, 1)
	att.BoardKey = attackerSec
	att.Outbox = []Packet{graft}
	att.StampOutbox()

	// The Coordinator is node 1 of the roster (CoordinatorBoardID), so "Coord"
	// has to sit there for the graft to be worth attempting at all.
	w := signedBoard(t, "Home", "Attacker", attackerPub)
	w.CoordPub = coordPub
	w.LeagueNodes = append([]LeagueNode{{Number: 1, Name: "Coord"}}, w.LeagueNodes[1:]...)
	w.receive(att.Outbox[0])

	for _, n := range w.LeagueNodes {
		if n.Name == "Ninth" {
			t.Error("lifted Coordinator orders were applied from a board that is not the Coordinator")
		}
	}
}

// TestEndToEndSignedExchangeOverTheFileDrop is the whole chain as a sysop runs
// it: two boards, keys generated, the Coordinator's signed roster carrying the
// public halves, and a packet that survives being written to disk and read
// back. The JSON trip is the point — signatures are []byte, which marshals as
// base64, so a packet that verifies in memory can still fail on arrival: two boards, keys generated, the
// Coordinator's signed roster carrying the public halves, and a packet that
// survives being marshalled to disk and back.
func TestEndToEndSignedExchangeOverTheFileDrop(t *testing.T) {
	aPub, aSec, _ := ed25519.GenerateKey(rand.Reader)
	bPub, bSec, _ := ed25519.GenerateKey(rand.Reader)
	roster := []LeagueNode{
		{Number: 1, Name: "Alpha", PublicKey: hex.EncodeToString(aPub)},
		{Number: 2, Name: "Bravo", PublicKey: hex.EncodeToString(bPub)},
	}
	alpha := NewWorldSeed(Config{BoardID: "Alpha"}, 1)
	alpha.BoardKey, alpha.LeagueNodes = aSec, roster
	bravo := NewWorldSeed(Config{BoardID: "Bravo"}, 1)
	bravo.BoardKey, bravo.LeagueNodes = bSec, roster

	alpha.Outbox = []Packet{{FromBoard: "Alpha", ToBoard: "Bravo",
		Scores: []RemoteScore{{Empire: "Alphaland", NetWorth: 4242}}}}
	alpha.StampOutbox()

	// Through the file drop: marshalled out, read back in.
	blob, err := json.Marshal(alpha.Outbox[0])
	if err != nil {
		t.Fatal(err)
	}
	var arrived Packet
	if err := json.Unmarshal(blob, &arrived); err != nil {
		t.Fatal(err)
	}
	if ok, checked := bravo.VerifyBoardOrigin(arrived); !checked || !ok {
		t.Fatalf("a real packet failed after a JSON round trip: ok=%v checked=%v", ok, checked)
	}
	bravo.receive(arrived)
	if len(bravo.RemoteBoards) == 0 {
		t.Fatal("the packet was not applied")
	}
}

func newsText(w *World) string { return w.NewsToday.Join("\n") }

// TestForgeryCannotPoisonTheReplayCounter pins the ORDER of the two ingest
// guards. SeenPacket raises HighSeq[FromBoard] as a side effect, so checking
// replay before origin lets a forged packet carrying a large sequence number
// silently drop every genuine packet from the board it impersonates — a denial
// of service cheaper to mount than the forgery the origin check exists to stop.
// Both guards refuse the same packet either way, which is why only a test that
// looks at what happens AFTERWARDS can tell the orderings apart.
func TestForgeryCannotPoisonTheReplayCounter(t *testing.T) {
	pub, sec, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	w := NewWorldSeed(Config{BoardID: "Home"}, 1)
	w.LeagueNodes = []LeagueNode{{Number: 2, Name: "Neighbor", PublicKey: hex.EncodeToString(pub)}}

	w.receive(Packet{FromBoard: "Neighbor", ToBoard: "Home", Seq: 999999,
		Scores: []RemoteScore{{Empire: "Junk"}}})
	if got := w.HighSeq["Neighbor"]; got != 0 {
		t.Errorf("a refused packet moved the replay counter to %d", got)
	}

	sender := NewWorldSeed(Config{BoardID: "Neighbor"}, 1)
	sender.BoardKey = sec
	sender.Outbox = []Packet{{FromBoard: "Neighbor", ToBoard: "Home",
		Scores: []RemoteScore{{Empire: "Farland", NetWorth: 500}}}}
	sender.StampOutbox()
	w.receive(sender.Outbox[0])

	if len(w.RemoteBoards) == 0 {
		t.Fatal("a forged packet locked out every genuine packet from that board")
	}
}

// TestBroadcastCopiesVerifyInARoutedLeague is the regression for the bug that a
// third board exposed: the broadcast fan-out used to happen after signing, so
// every addressed copy carried a signature over the unaddressed broadcast it
// was made from, and every board that checked keys refused all of it. Only
// broadcasts were affected, which is why individual attacks and mail kept
// working and the league looked alive.
//
// The league here ROUTES — node 1 hosts 2 and 3 — because an unrouted league
// does no fan-out and cannot show the fault.
func TestBroadcastCopiesVerifyInARoutedLeague(t *testing.T) {
	hubPub, hubSec, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	roster := []LeagueNode{
		{Number: 1, Name: "Alpha BBS", Hosts: []int{2, 3}, PublicKey: hex.EncodeToString(hubPub)},
		{Number: 2, Name: "Bravo BBS"},
		{Number: 3, Name: "Delta BBS"},
	}

	hub := NewWorldSeed(Config{BoardID: "Alpha BBS"}, 1)
	hub.BoardKey = hubSec
	hub.LeagueNodes = roster
	hub.RemoteBoards = []RemoteBoard{{BoardID: "Bravo BBS"}, {BoardID: "Delta BBS"}}
	hub.Outbox = []Packet{{
		FromBoard: "Alpha BBS",
		Scores:    []RemoteScore{{Empire: "Apples", NetWorth: 4242}},
	}} // no ToBoard: a broadcast
	hub.StampOutbox()

	if len(hub.Outbox) != 2 {
		t.Fatalf("broadcast produced %d copies, want one per member board", len(hub.Outbox))
	}
	member := NewWorldSeed(Config{BoardID: "Bravo BBS"}, 1)
	member.LeagueNodes = roster
	for _, p := range hub.Outbox {
		if p.ToBoard == "" {
			t.Errorf("copy left unaddressed: %+v", p)
		}
		ok, checked := member.VerifyBoardOrigin(p)
		if !checked {
			t.Fatalf("roster names a key for %s but the check was skipped", p.FromBoard)
		}
		if !ok {
			t.Errorf("copy for %s failed its origin check; it was signed before the destination was filled in", p.ToBoard)
		}
	}
}

// ApplyPacketOutcome reports refused orders only when the refusal was made and
// noted, so the packet log's "see planetary.log" always has a line to find. A
// packet bounced for its version never reaches the orders check.
func TestOrdersRefusedOnlyWhenNoted(t *testing.T) {
	cfg := DefaultConfig()
	cfg.IBBS, cfg.BoardID, cfg.MinBoardVersion = true, "Bravo BBS", "0.0.5"
	w := NewWorldSeed(cfg, 1)
	w.LeagueNodes = []LeagueNode{{Number: 1, Name: "Alpha BBS"}, {Number: 2, Name: "Bravo BBS"}}
	roster := []LeagueNode{{Number: 1, Name: "Alpha BBS"}, {Number: 2, Name: "Bravo BBS", City: "Elsewhere"}}

	_, outcome := w.ApplyPacketOutcome(Packet{FromBoard: "Alpha BBS", ToBoard: "Bravo BBS", Seq: 1, Version: "0.0.4", LeagueNodes: roster})
	if outcome.OrdersRefused {
		t.Error("a version bounce reported refused orders")
	}

	w.Config.MinBoardVersion = ""
	_, outcome = w.ApplyPacketOutcome(Packet{FromBoard: "Alpha BBS", ToBoard: "Bravo BBS", Seq: 2, LeagueNodes: roster})
	if !outcome.OrdersRefused {
		t.Fatal("unsigned orders were not reported as refused")
	}
	if !strings.Contains(strings.Join(w.SysopNotices, "\n"), "claimed to carry League Coordinator orders") {
		t.Error("refused orders reported without a sysop notice")
	}
}

// A board with a good key cannot act in another board's name: an item's board
// is the one that signed the packet, whatever the item says.
func TestABoardCannotSignForAnother(t *testing.T) {
	malloryPub, mallorySec, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	w := signedBoard(t, "Home", "Mallory", malloryPub)
	w.Config.IPTrading = true
	w.SetPlanetRelationWith("Ally", PlanetAllied)
	seller := w.AddHuman("seller", "Sellers")
	seller.Protection, seller.Tanks = 0, 100
	must(t, w.SetMarketListing(seller, "Tank", 50, 500))

	sender := NewWorldSeed(Config{BoardID: "Mallory"}, 1)
	sender.BoardKey = mallorySec
	sender.Outbox = []Packet{{FromBoard: "Mallory", ToBoard: "Home",
		TradeBids:  []IPTradeBid{{ID: 1, FromBoard: "Ally", FromEmpire: "Innocent", Seller: "Sellers", Good: "Tank", Qty: 10, Price: 500}},
		IPMessages: []IPMessage{{FromBoard: "Ally", FromEmpire: "Innocent", ToEmpire: "Sellers", Body: "hello"}}}}
	sender.StampOutbox()
	reply := w.receive(sender.Outbox[0])

	if len(reply.TradeFills) != 1 || reply.TradeFills[0].Filled {
		t.Errorf("a bid in an ally's name was answered %+v, want one refusal", reply.TradeFills)
	}
	if len(seller.Mail) != 1 || seller.Mail[0].FromBoard != "Mallory" {
		t.Errorf("mail = %+v, want one message from Mallory", seller.Mail)
	}
}

// Every item type that names a board gets the packet's, so a new one that
// stampItemBoards does not know fails here.
func TestEveryItemComesFromThePacketsBoard(t *testing.T) {
	p := Packet{FromBoard: "Mallory"}
	v := reflect.ValueOf(&p).Elem()
	var named []func() (string, string)
	for i := range v.NumField() {
		f := v.Field(i)
		item := f
		switch {
		case f.Kind() == reflect.Slice && f.Type().Elem().Kind() == reflect.Struct:
			f.Set(reflect.MakeSlice(f.Type(), 1, 1))
			item = f.Index(0)
		case f.Kind() == reflect.Pointer && f.Type().Elem().Kind() == reflect.Struct:
			f.Set(reflect.New(f.Type().Elem()))
			item = f.Elem()
		default:
			continue
		}
		for j := range item.NumField() {
			sf := item.Type().Field(j)
			if sf.Type.Kind() == reflect.String && strings.HasSuffix(sf.Name, "Board") {
				item.Field(j).SetString("Ally")
				named = append(named, func() (string, string) {
					return v.Type().Field(i).Name + "." + sf.Name, item.Field(j).String()
				})
			}
		}
	}
	p.stampItemBoards()
	for _, n := range named {
		if field, got := n(); got != "Mallory" {
			t.Errorf("%s = %q, want the packet's board", field, got)
		}
	}
	if len(named) < 12 {
		t.Errorf("only %d item types name a board; the walk missed some", len(named))
	}
}
