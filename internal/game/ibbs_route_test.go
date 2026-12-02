package game

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// The routing tree from BRE's own documentation (docs/bre.doc, "Host Routing
// System"), which draws it as:
//
//	        BBS #1
//	      /        \
//	   BBS #2     BBS #4
//	 / |  |  \    |  |  \
//	3  5  7  8    6  9  11
//	                       |
//	                      10
func breRoutingExample() []LeagueNode {
	nodes := []LeagueNode{
		{Number: 1, Hosts: []int{2, 4}},
		{Number: 2, Hosts: []int{3, 5, 7, 8}},
		{Number: 4, Hosts: []int{6, 9, 11}},
		{Number: 11, Hosts: []int{10}},
	}
	have := map[int]bool{}
	for _, n := range nodes {
		have[n.Number] = true
	}
	for i := 1; i <= 11; i++ {
		if !have[i] {
			nodes = append(nodes, LeagueNode{Number: i})
		}
	}
	for i := range nodes {
		nodes[i].Name = planetName(nodes[i].Number)
	}
	return nodes
}

func planetName(n int) string {
	return string(rune('A'+n-1)) + " BBS"
}

func routingWorld(me int) *World {
	w := &World{}
	w.LeagueNodes = breRoutingExample()
	w.Config.BoardID = planetName(me)
	return w
}

func TestNextHopFollowsTheHostTree(t *testing.T) {
	cases := []struct {
		from, to, want int
	}{
		// A leaf sends everything to its uplink, whoever the target is.
		{3, 5, 2}, {3, 1, 2}, {3, 10, 2},
		// The Coordinator picks the branch the target sits under.
		{1, 3, 2}, {1, 10, 4}, {1, 2, 2},
		// A hub delivers into its own subtree and passes the rest upward.
		{2, 7, 7}, {2, 10, 1},
		{4, 10, 11}, {4, 3, 1},
		// Two hops down: 10 hangs off 11, which hangs off 4.
		{1, 11, 4}, {11, 3, 4},
	}
	for _, c := range cases {
		w := routingWorld(c.from)
		if got := w.NextHop(planetName(c.to)); got != planetName(c.want) {
			t.Errorf("from %d to %d: NextHop = %q, want %q", c.from, c.to, got, planetName(c.want))
		}
	}
}

// With no HOST lines anywhere, every board still reaches every other board —
// the league is a full mesh, which is what a small one already is.
func TestNextHopWithNoRoutingIsDirect(t *testing.T) {
	w := &World{}
	w.Config.BoardID = "Alpha BBS"
	w.LeagueNodes = []LeagueNode{{Number: 1, Name: "Alpha BBS"}, {Number: 2, Name: "Bravo BBS"}}
	if got := w.NextHop("Bravo BBS"); got != "Bravo BBS" {
		t.Errorf("NextHop = %q, want Bravo BBS", got)
	}
}

// A board with no roster at all — the common single-board case — must not have
// its packets sent somewhere else.
func TestNextHopWithNoRosterIsDirect(t *testing.T) {
	w := &World{}
	w.Config.BoardID = "Alpha BBS"
	if got := w.NextHop("Somewhere Else"); got != "Somewhere Else" {
		t.Errorf("NextHop = %q, want Somewhere Else", got)
	}
}

// A roster typed into a cycle must not hang the game working out a next hop.
func TestNextHopSurvivesACircularRoster(t *testing.T) {
	w := &World{}
	w.Config.BoardID = "A"
	w.LeagueNodes = []LeagueNode{
		{Number: 1, Name: "A"},
		{Number: 2, Name: "B", Hosts: []int{3}},
		{Number: 3, Name: "C", Hosts: []int{2}},
	}
	if got := w.NextHop("C"); got == "" {
		t.Error("NextHop returned nothing for a circular roster")
	}
}

// A packet must not be forwarded round a loop forever. Nothing catches this at
// the routing layer — a cycle in the roster is a typo one sysop makes and every
// board obeys — so the hop count is what stops it.
func TestForwardPacketStopsAtTheHopLimit(t *testing.T) {
	w := &World{}
	for i := range MaxPacketHops + 5 {
		w.ForwardPacket(Packet{FromBoard: "Alpha BBS", ToBoard: "Bravo BBS", Hops: i}, nil)
	}
	if len(w.Transit) != MaxPacketHops {
		t.Errorf("queued %d packets, want %d", len(w.Transit), MaxPacketHops)
	}
}

// Destroying the packet is only half the job. A hop count that ate the traffic
// in silence would leave a mis-routed league with no symptom but disappearing
// mail, which is the failure the count exists to make survivable.
//
// It is reported to the SYSOP, not to the planet: a player can do nothing about
// a routing cycle, and a fault that repeats every exchange would bury the
// day's real events.
func TestADestroyedPacketIsReported(t *testing.T) {
	w := &World{}
	w.ForwardPacket(Packet{FromBoard: "Alpha BBS", ToBoard: "Charlie BBS", Hops: MaxPacketHops}, nil)

	if len(w.Transit) != 0 {
		t.Errorf("queued %d packets, want 0", len(w.Transit))
	}
	if len(w.NewsToday) != 0 {
		t.Errorf("a transport fault reached the planet's news: %q", w.NewsToday)
	}
	if len(w.SysopNotices) != 1 {
		t.Fatalf("recorded %d sysop notices, want 1", len(w.SysopNotices))
	}
	note := w.SysopNotices[0]
	for _, want := range []string{"Alpha BBS", "Charlie BBS"} {
		if !strings.Contains(note, want) {
			t.Errorf("the notice should name %q, got %q", want, note)
		}
	}
}

// A forwarded packet keeps the sequence number and signature of the board that
// wrote it: a hub that re-stamped one would be vouching for another board's
// orders.
func TestForwardPacketDoesNotRestampTheOriginal(t *testing.T) {
	w := &World{}
	w.Config.BoardID = "Hub BBS"
	w.Config.LeagueNumber = 7
	sig := []byte{1, 2, 3}
	w.ForwardPacket(Packet{FromBoard: "Alpha BBS", ToBoard: "Bravo BBS", Seq: 42, Signature: sig, League: 7}, nil)
	w.StampOutbox() // stamps the Outbox only

	var got Packet
	if err := json.Unmarshal(w.Transit[0], &got); err != nil {
		t.Fatal(err)
	}
	if got.Seq != 42 {
		t.Errorf("Seq = %d, want 42", got.Seq)
	}
	if string(got.Signature) != string(sig) {
		t.Errorf("Signature = %v, want %v", got.Signature, sig)
	}
	if got.Hops != 1 {
		t.Errorf("Hops = %d, want 1", got.Hops)
	}
}

// The live fault this guard exists for: a board that once introduced itself
// under the default BoardID ("local") is recorded in RemoteBoards, and
// LeaguePlanets hands it an invented node number so it can be listed and
// picked. NodeNumber never learns that number, so anything addressed to it is
// unroutable by construction -- and the travel probe addressed one every day,
// which circled the league and was destroyed, once a day, on every board.
func TestTheTravelProbeSkipsABoardTheRosterCannotPlace(t *testing.T) {
	w := &World{}
	w.Config.BoardID = "The X-Bit BBS"
	w.LeagueNodes = []LeagueNode{
		{Number: 1, Name: "The X-Bit BBS", Hosts: []int{2}},
		{Number: 2, Name: "Nite Eyes BBS"},
	}
	w.RemoteBoards = []RemoteBoard{{BoardID: "local"}}
	w.LastMaintDate = "2026-08-23"

	// It is still a planet as far as the screens are concerned -- the guard must
	// stop it being ADDRESSED, not make it vanish.
	var listed bool
	for _, p := range w.LeaguePlanets() {
		if p.Name == "local" {
			listed = true
		}
	}
	if !listed {
		t.Fatal("LeaguePlanets should still list a board heard from off-roster")
	}

	w.PingTravelTimes()
	for _, p := range w.Outbox {
		if p.ToBoard == "local" {
			t.Error("the travel probe addressed a board the roster cannot place")
		}
	}
	if len(w.Outbox) == 0 {
		t.Error("no probe was sent at all; the guard is too broad")
	}
}

// An undeliverable packet dies on arrival rather than after 25 hops, and the
// notice says which name is missing instead of describing a circle.
func TestAnUnroutablePacketIsDroppedAtOnce(t *testing.T) {
	w := &World{}
	w.Config.BoardID = "The X-Bit BBS"
	w.LeagueNodes = []LeagueNode{{Number: 1, Name: "The X-Bit BBS", Hosts: []int{2}}, {Number: 2, Name: "Nite Eyes BBS"}}

	w.ForwardPacket(Packet{FromBoard: "Nite Eyes BBS", ToBoard: "local"}, nil)

	if len(w.Transit) != 0 {
		t.Errorf("queued %d packets, want 0", len(w.Transit))
	}
	if len(w.SysopNotices) != 1 {
		t.Fatalf("recorded %d notices, want 1", len(w.SysopNotices))
	}
	if !strings.Contains(w.SysopNotices[0], "roster") {
		t.Errorf("the notice should name the roster as the problem, got %q", w.SysopNotices[0])
	}
}

// A board with no roster entry of its own routes nothing and leans on the
// transport, so nothing there is unroutable -- the guard must not strand it.
func TestAnUnrosteredBoardStillAddressesEveryone(t *testing.T) {
	w := &World{}
	w.Config.BoardID = "Lonely BBS"
	w.RemoteBoards = []RemoteBoard{{BoardID: "Nite Eyes BBS"}}
	if !w.Routable("Nite Eyes BBS") {
		t.Error("a board that is not on the roster itself must still address its peers")
	}
}

// The backstop under every call site that addresses a board by name: a
// destination the roster cannot place never reaches the Outbox at all, and the
// fault is reported to the sysop rather than to the planet, which can do
// nothing about a routing problem.
func TestTheOutboxRefusesAnUnroutableDestination(t *testing.T) {
	w := &World{}
	w.Config.BoardID = "The X-Bit BBS"
	w.LeagueNodes = []LeagueNode{
		{Number: 1, Name: "The X-Bit BBS", Hosts: []int{2}},
		{Number: 2, Name: "Nite Eyes BBS"},
	}

	w.enqueue("local", RemoteAttack{})
	w.enqueue("local", RemoteAttack{})
	w.enqueue("Nite Eyes BBS", RemoteAttack{})

	if len(w.Outbox) != 1 || w.Outbox[0].ToBoard != "Nite Eyes BBS" {
		t.Fatalf("Outbox = %+v, want one packet, for Nite Eyes BBS", w.Outbox)
	}
	if len(w.Outbox[0].Attacks) != 1 {
		t.Errorf("the routable board lost its payload: %+v", w.Outbox[0])
	}
	if len(w.NewsToday) != 0 {
		t.Errorf("a transport fault reached the planet's news: %q", w.NewsToday)
	}
	if len(w.SysopNotices) != 1 {
		t.Fatalf("recorded %d sysop notices, want 1 — one per board, not one per payload", len(w.SysopNotices))
	}
	for _, want := range []string{"local", "roster"} {
		if !strings.Contains(w.SysopNotices[0], want) {
			t.Errorf("the notice should mention %q, got %q", want, w.SysopNotices[0])
		}
	}
}

// A board with no roster entry of its own routes nothing, so the backstop must
// not stop it queueing anything (the mirror of Routable's own exemption).
func TestTheOutboxBackstopSparesAnUnrosteredBoard(t *testing.T) {
	w := &World{}
	w.Config.BoardID = "Lonely BBS"
	w.RemoteBoards = []RemoteBoard{{BoardID: "Nite Eyes BBS"}}

	w.enqueue("Nite Eyes BBS", RemoteAttack{})

	if len(w.Outbox) != 1 || len(w.SysopNotices) != 0 {
		t.Errorf("Outbox = %+v, notices = %q; the backstop stranded an unrostered board", w.Outbox, w.SysopNotices)
	}
}

// A board that has stopped answering has to reach the SYSOP, who otherwise
// meets it only by opening a report they have no reason to suspect. The
// transport fault counter cannot see it: a fault there is a packet that arrived
// and could not be read, so a board sending nothing produces none and silence
// reads as health.
func TestASilentBoardIsReportedToTheSysop(t *testing.T) {
	now := time.Date(2026, 9, 12, 12, 0, 0, 0, time.UTC)
	w := routingWorld(1)
	w.LastPacketFrom = map[string]string{
		planetName(2): Recorded(now.Add(-(LinkSilentAlarmDays + 2) * 24 * time.Hour)),
		planetName(3): Recorded(now.Add(-time.Hour)),
		// planetName(4) has never been heard from at all.
	}

	w.NoteSilentLinks(now)

	joined := strings.Join(w.SysopNotices, "\n")
	if !strings.Contains(joined, planetName(2)) {
		t.Errorf("a board silent for %d days was not reported:\n%s", LinkSilentAlarmDays+2, joined)
	}
	if !strings.Contains(joined, "9 days") {
		t.Errorf("the notice should say how long the silence has run:\n%s", joined)
	}
	if strings.Contains(joined, planetName(3)) {
		t.Errorf("a board that answered an hour ago was reported quiet:\n%s", joined)
	}
	// Never heard from is every league before its first exchange; a notice on
	// each fresh setup teaches the sysop to ignore this one.
	if strings.Contains(joined, planetName(4)) {
		t.Errorf("a board never heard from was reported quiet:\n%s", joined)
	}
}

// The sysop's threshold is deliberately longer than the one a player addressing
// the planet sees: a link that polls every few days works, and a notice that
// fires on it is noise in the channel that is supposed to mean something broke.
func TestTheSysopAlarmIsSlowerThanThePlayerWarning(t *testing.T) {
	now := time.Date(2026, 9, 12, 12, 0, 0, 0, time.UTC)
	w := routingWorld(1)
	quiet := LinkSilentMax + 1 // past the player's warning, inside the sysop's
	w.LastPacketFrom = map[string]string{planetName(2): Recorded(now.Add(-time.Duration(quiet) * 24 * time.Hour))}

	if !w.LinkQuiet(planetName(2), now) {
		t.Fatalf("%d days should already warn a player", quiet)
	}
	w.NoteSilentLinks(now)
	if len(w.SysopNotices) != 0 {
		t.Errorf("the sysop was alarmed at %d days:\n%s", quiet, strings.Join(w.SysopNotices, "\n"))
	}
}

// A board whose packets still arrive while no probe to it comes back points at
// this board's own outbound, which NoteSilentLinks cannot see. A board past the
// threshold is reported; one answering recently, one never measured, and one
// that is silent altogether (NoteSilentLinks' case) are not.
func TestUnansweredProbesReachTheSysop(t *testing.T) {
	now := time.Date(2026, 9, 25, 12, 0, 0, 0, time.UTC)
	w := routingWorld(1)
	recent := Recorded(now.Add(-time.Hour))
	w.LastPacketFrom = map[string]string{
		planetName(2): recent,
		planetName(3): recent,
		planetName(4): recent,
		planetName(5): Recorded(now.Add(-(LinkSilentAlarmDays + 2) * 24 * time.Hour)),
	}
	old := now.Add(-4 * 24 * time.Hour).Format(time.RFC3339)
	w.TravelSeen = map[string]string{
		planetName(2): old,
		planetName(3): now.Add(-time.Hour).Format(time.RFC3339),
		// planetName(4) has never completed a round trip.
		planetName(5): old,
	}

	w.NoteUnansweredProbes(now)

	joined := strings.Join(w.SysopNotices, "\n")
	if !strings.Contains(joined, planetName(2)) || !strings.Contains(joined, "4 days") {
		t.Errorf("a board answering none of our probes for 4 days was not reported:\n%s", joined)
	}
	for _, p := range []int{3, 4, 5} {
		if strings.Contains(joined, planetName(p)) {
			t.Errorf("%s should not be reported:\n%s", planetName(p), joined)
		}
	}
}

// A hub relays what it received, not what it understood. A packet from a newer
// board carries fields this build does not know, and the origin signature
// covers them; a hub that re-encoded its own Packet dropped them, and the
// destination refused the packet as forged. The hop count is the one change.
func TestForwardPacketKeepsFieldsThisBuildDoesNotKnow(t *testing.T) {
	w := &World{}
	raw := []byte(`{"FromBoard":"Alpha BBS","ToBoard":"Bravo BBS","Hops":2,"Seq":9,` +
		`"ReconReports":[{"Board":"Alpha BBS","Empire":"Rome","FutureField":7}],"NewTopLevel":{"x":1}}`)
	var p Packet
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	w.ForwardPacket(p, raw)
	if len(w.Transit) != 1 {
		t.Fatalf("queued %d packets, want 1", len(w.Transit))
	}
	out := string(w.Transit[0])
	for _, want := range []string{`"FutureField":7`, `"NewTopLevel":{"x":1}`, `"Hops":3`, `"Seq":9`} {
		if !strings.Contains(out, want) {
			t.Errorf("relayed packet lost %s:\n%s", want, out)
		}
	}
}

// A board whose roster does not know the sender's name still answers it by the
// node number the sender stamped. With the number cleared, the answer was sent
// to every board and the strike's owner never heard back.
func TestAReplyToAnUnrosteredNameGoesBackByNode(t *testing.T) {
	cfg := DefaultConfig()
	cfg.BoardID, cfg.LeagueNumber = "Alpha BBS", 100
	w := NewWorldSeed(cfg, 1)
	w.LeagueNodes = []LeagueNode{{Number: 1, Name: "Alpha BBS", Hosts: []int{2}}, {Number: 2, Name: "Bravo BBS"}}

	reply := w.ApplyPacket(Packet{
		FromBoard: "Bravo Renamed BBS", FromNode: 2, Seq: 1, League: 100, Protocol: Protocol,
		TradeDeals: []IPTradeDeal{{ID: 7, FromEmpire: "Sender", FromBoard: "Bravo Renamed BBS", ToEmpire: "Nobody Here"}},
	})
	if len(reply.TradeReceipts) != 1 {
		t.Fatalf("reply = %+v, want the trade receipt", reply)
	}
	w.Outbox = append(w.Outbox, reply)
	w.StampOutbox()
	if got := w.Outbox[0].ToNode; got != 2 {
		t.Errorf("reply ToNode = %d, want 2, the sender's node", got)
	}
}
