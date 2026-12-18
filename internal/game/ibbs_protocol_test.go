package game

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
)

// Introducing Protocol must not invalidate a single signature already in the
// wild. That is the whole reason it is omitempty AND zeroed in
// boardSigningBytes: a board that predates the field omits it, and one that has
// it signs as though it did not, so the two agree byte for byte. Getting this
// wrong is what broke a live league when Bulletins was added.
func TestOriginSignatureIgnoresProtocol(t *testing.T) {
	base := Packet{FromBoard: "Alpha BBS", ToBoard: "Bravo BBS", Seq: 7}
	withProto := base
	withProto.Protocol = Protocol

	a, err := boardSigningBytes(base)
	if err != nil {
		t.Fatal(err)
	}
	b, err := boardSigningBytes(withProto)
	if err != nil {
		t.Fatal(err)
	}
	if string(a) != string(b) {
		t.Errorf("Protocol changed the signed bytes, so it breaks every older board:\n old %s\n new %s", a, b)
	}

	// And a signature made without the field still verifies with it present.
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	w := &World{}
	w.Config.BoardID = "Bravo BBS"
	w.BoardKey = priv
	w.LeagueNodes = []LeagueNode{{Number: 1, Name: "Alpha BBS", PublicKey: hex.EncodeToString(pub)}, {Number: 2, Name: "Bravo BBS"}}

	signed := base
	if err := w.SignAsBoard(&signed); err != nil {
		t.Fatal(err)
	}
	signed.Protocol = Protocol // as a newer sender would stamp it
	if ok, checked := w.VerifyBoardOrigin(signed); checked && !ok {
		t.Error("a packet signed before Protocol existed no longer verifies with it set")
	}
}

// v0.0.7 accepted a packet stating no protocol, so introducing the field was a
// soft change. v0.0.8 does not: a build old enough to omit it is exactly the
// kind this mechanism exists to hold, and letting it through left a permanent
// hole in the check.
func TestAnAbsentProtocolIsAMismatch(t *testing.T) {
	if SpeaksOurProtocol(0) {
		t.Error("a packet stating no protocol predates the field and must be held")
	}
	if !SpeaksOurProtocol(Protocol) {
		t.Error("this build should read its own protocol")
	}
	if SpeaksOurProtocol(Protocol + 1) {
		t.Error("a future protocol should not be treated as readable")
	}
}

// The notice names both numbers and appears once per board, not once per
// packet: a mismatch affects every packet that board sends.
func TestProtocolHoldIsAnnouncedOncePerBoard(t *testing.T) {
	w := &World{}
	w.NoteProtocolHold("Alpha BBS", 9)
	w.NoteProtocolHold("Alpha BBS", 9)
	w.NoteProtocolHold("Bravo BBS", 9)

	if len(w.SysopNotices) != 2 {
		t.Fatalf("got %d notices, want one per board: %q", len(w.SysopNotices), w.SysopNotices)
	}
	if len(w.NewsToday) != 0 {
		t.Errorf("a transport fault reached the planet's news: %q", w.NewsToday)
	}
	for _, want := range []string{"Alpha BBS", "protocol 9"} {
		if !strings.Contains(w.SysopNotices[0], want) {
			t.Errorf("notice should mention %q: %q", want, w.SysopNotices[0])
		}
	}
}

// The battle log is signed: a hop that renumbers one entry must break the
// signature, or a single entry numbered far ahead could keep the sender's
// battles out of every World Report (mergeBattles).
func TestBattleLogIsSigned(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	w := &World{}
	w.Config.BoardID = "Alpha BBS"
	w.BoardKey = priv
	w.LeagueNodes = []LeagueNode{{Number: 1, Name: "Alpha BBS", PublicKey: hex.EncodeToString(pub)}, {Number: 2, Name: "Bravo BBS"}}

	p := Packet{FromBoard: "Alpha BBS", ToBoard: "Bravo BBS", Seq: 7,
		Battles: []BattleLogEntry{{Planet: "Alpha BBS", Attacker: "A", Defender: "D", Seq: 3}}}
	if err := w.SignAsBoard(&p); err != nil {
		t.Fatal(err)
	}
	if ok, checked := w.VerifyBoardOrigin(p); !checked || !ok {
		t.Fatal("an untouched packet did not verify")
	}
	p.Battles = []BattleLogEntry{{Planet: "Alpha BBS", Attacker: "A", Defender: "D", Seq: 999999999}}
	if ok, _ := w.VerifyBoardOrigin(p); ok {
		t.Error("a renumbered battle entry still verified")
	}
}

// A board that predates RemoteScore.Letter must still verify a score packet
// carrying it (#421). Such a board drops the field on parse and re-marshals
// without it, so a signed Letter would fail every score packet it reads.
func TestABoardThatPredatesScoreLettersStillVerifiesThePacket(t *testing.T) {
	pub, sec, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	p := Packet{FromBoard: "xbit", Scores: []RemoteScore{{Empire: "Penguins", Letter: "C"}}}
	msg, err := boardSigningBytes(p)
	if err != nil {
		t.Fatal(err)
	}
	p.BoardSig = ed25519.Sign(sec, msg)
	if p.Scores[0].Letter != "C" {
		t.Fatal("signing emptied the caller's own packet")
	}
	raw, _ := json.Marshal(p)
	if !strings.Contains(string(raw), `"Letter":"C"`) {
		t.Fatal("the letter never reached the wire, so this proves nothing")
	}
	var older Packet
	if err := json.Unmarshal(raw, &older); err != nil {
		t.Fatal(err)
	}
	older.Scores[0].Letter = "" // what an older board, which drops the field, holds
	olderMsg, err := boardSigningBytes(older)
	if err != nil {
		t.Fatal(err)
	}
	if !ed25519.Verify(pub, olderMsg, p.BoardSig) {
		t.Error("an older board refuses every score packet that carries a letter")
	}
}
