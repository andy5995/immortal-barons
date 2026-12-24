package game

import "runtime/debug"

// version.go — what this build calls itself, and the packet protocol number
// that decides whether another board can read what it sends.

// Version is the single source of truth for the game's version string,
// displayed in the status bar and reported by the front-ends. Between releases
// it is the next version with a "-dev" suffix, which the release commit removes
// and the bump after publishing restores (docs/dev/releasing.md).
const Version = "0.3.3-dev"

// Protocol is the packet format this build speaks. It moves ONLY when the wire
// format changes, which is what lets a board take a menu fix or a balance change
// without the whole league moving with it — the game version cannot say that,
// because it moves for everything.
//
// It says nothing about whether two boards agree on the RULES. A retuned
// formula leaves the wire identical, so this number stays put while the two
// compute different outcomes — and an interplanetary attack is resolved on the
// target board, so the same attack resolves differently depending on which end
// receives it. Config.MinBoardVersion gates on the game version and is what
// covers that; the two are not alternatives.
//
// v0.0.7 additionally accepted a packet that stated NO protocol, so that
// introducing the field was a soft change rather than a cutover that stranded
// every board on the release meant to fix them. That concession is gone as of
// v0.0.8: a build old enough to omit the field is exactly the kind this exists
// to hold, and letting it through left the mechanism with a permanent hole.
//
// "Old enough" is about the BUILD, not the version it reports. Version stayed
// "0.0.7" for that whole development cycle while the field landed late in it,
// so a snapshot taken during it calls itself v0.0.7 and still states no
// protocol. A board on the v0.0.7 RELEASE stamps this number and is unaffected;
// a board on a snapshot from before the field is held, whatever it calls
// itself. One more reason a league board should run a release.
//
// # Changing a field is soft; changing the container is not
//
// Introducing this very field is the worked example of a safe wire change. It
// is optional (omitempty) and unsigned, so a board that predates it omits it,
// a board that has it signs as though it did not, and the two verify each
// other across the change. A receiver that meets an unknown FIELD ignores it;
// one that meets a MISSING field carries on. Either way it parses the document
// and reaches the compatibility logic.
//
// A change to the CONTAINER has no such property, because the receiver fails
// before any of that runs. It cannot ignore bytes it cannot parse, and a
// receiver old enough to predate the new container is by definition old enough
// to predate whatever tolerance was added alongside it. The old form therefore
// has to stay on the wire until every board can read the new one — a whole
// release cycle, not a coordinated afternoon.
//
// This number does not cover that, and cannot. It describes the PACKET, and
// the packet is not the only thing on the wire: the FTN transport wraps packets in a
// transport bundle of its own, and that envelope changed shape (JSON to ZIP)
// in #226 without this number moving, correctly, because no packet changed.
// Nothing guards the envelope. Before changing one, work out what a board
// running the newest RELEASE does when it meets it — for the ZIP bundle the
// answer was that its whole planetary run aborts (issue #230).
// Moved to 2 in v0.0.9 for RemoteScore.FormerName (#235). It is omitempty, but
// that is not enough here: the field is SIGNED, and Empire.FormerName is kept
// for the life of the realm, so once any realm on a board has renamed, every
// scores packet that board sends carries it forever. A v0.0.8 board drops the
// field it does not know, re-marshals without it, and the origin signature
// fails — on ordinary scores, not just on the rename. Better that it holds the
// packet and says why.
//
// **Upgrading across a bump (#229).** Boards need not switch together: each
// holds packets on a number it does not speak. A held packet is released only
// when the READER comes to speak the number the packet already carries, so at a
// staggered upgrade the board that moves FIRST holds everything from the boards
// still behind it and nothing ever releases it. A league that wants to lose
// nothing closes the game, lets every board finish sending what it has queued,
// and only then upgrades, so no packet is in flight across the boundary. Say so
// in the release notes whenever this number moves.
//
// Moved to 3 in v0.2.0 for the unit counts and morale on SpyReport, which the
// target card before an attack prints. Every report carries them, so omitempty
// could not keep a report byte-identical for an older board.
//
// Moved to 4 in v0.2.2 for Packet.TradeReceipts, the answer to every
// interplanetary trade deal: an older board would drop the field and fail to
// verify the reply packet carrying it.
//
// Moved to 5 in v0.2.5 for the ID on IPTradeDeal and IPTradeReceipt. The field
// is omitempty, so an older board still verifies the packet, but it would answer
// without the ID, and the sender's lost-packet timer would then give back a deal
// that had already arrived.
//
// Moved to 6 in v0.2.7 for RemoteScore.Founded, which lets Dupe Checking lock
// only the newer of a baron's two realms (#323). Every score a board with
// checking on sends carries it, so omitempty cannot keep scores byte-identical
// for an older board. Packet.NoRealms (#314), RemoteScore.PriorNames (#321)
// and IPMessage.Bounce (#313) ride the same number.
//
// Moved to 7 in v0.2.8: SpyReport lost Offense, Defense and Gold, which the
// original's spy record never held. An older board would put them back as zero
// when it re-marshals a report, and every signature on it would fail.
//
// Moved to 8 in v0.3.0: Packet.Battles is now signed, which an older board,
// still removing it before checking, would fail to verify. LeagueNode.Relay
// (#358) and Contribution.TankPct/MoralePct (#404) ride the same number.
//
// Moved to 9 in v0.3.2: LeagueConfig.WorldReportDelay (#348) is in every
// ruleset, so an older board would fail to verify one, and would show battles
// the rest of the league holds back. RemoteScore.Letter (#332) is signed under
// the same number: every score carries it, and it picks the realm an attack or
// a message goes to. LeagueConfig.WeaponsOff (#362), Packet.Settings (#418) and
// LeagueReset.ModsSerial (#425) ride it too, and so do Contribution.Realm (#436)
// and AttackResult.Missile (#422).
//
// Moved to 10 in v0.3.3 for Packet.Protect and Packet.ProtectAnswer (#450): an
// older board would drop the order it cannot read and leave the realm open.
// IPTradeReceipt.Protected rides it too, and so does
// LeagueConfig.MinTravelMinutes (#110). That one is omitted while a league sets no
// minimum, but once one is set an older board would fail to verify the
// Coordinator's orders, and would apply packets without waiting.
const Protocol = 10

// SpeaksOurProtocol reports whether a packet's format is one this build can
// apply. A packet that states no protocol is NOT one of them — see Protocol.
func SpeaksOurProtocol(p int) bool { return p == Protocol }

// Revision is the short VCS revision (7 hex chars, git's default short hash) the
// binary was built from, with a "-dirty" suffix when the working tree had
// uncommitted changes, or "" when the build carries no VCS info (e.g. `go build`
// outside a repo, or an unversioned release tarball). Go embeds this automatically
// for a `go build` from a git checkout. Shared by -version and the About screen.
func Revision() string {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	var rev string
	var dirty bool
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if rev == "" {
		return ""
	}
	if len(rev) > 7 {
		rev = rev[:7]
	}
	if dirty {
		rev += "-dirty"
	}
	return rev
}

// VersionString is the game's full version identity: the release version plus the
// short VCS revision when the build has one — "0.0.1 (ffdec31)", or "0.0.1
// (ffdec31-dirty)" for a dirty build, else just "0.0.1". The single source both
// the -version output and the in-game About screen use, so they never diverge.
func VersionString() string {
	if rev := Revision(); rev != "" {
		return Version + " (" + rev + ")"
	}
	return Version
}

// NameVersion is how the game introduces itself on screen: the program name and
// its full version, "Immortal Barons  v0.0.8 (ffdec31)". The single definition
// the About screen and the pre-menu banner both render, so the two cannot drift.
// Not translated — a proper noun and a numeral.
func NameVersion() string { return "Immortal Barons  v" + VersionString() }
