package game

import (
	"errors"
	"strings"
	"testing"
)

// protectPair is a Coordinator's board and a member with one realm past its
// New Realm Protection.
func protectPair(t *testing.T) (lc, m *World, realm *Empire) {
	t.Helper()
	lc, m = freezePair(t)
	realm = m.AddHuman("bob", "Bravo Hold")
	realm.Protection = 0
	return lc, m, realm
}

// order declares an order and carries its packet to the member and the answer
// back, returning the line the Coordinator's sysop reads.
func order(t *testing.T, lc, m *World, realm string, days int) string {
	t.Helper()
	if a, err := lc.DeclareProtection(2, realm, days); err != nil || a != nil {
		t.Fatalf("DeclareProtection: answer %v, err %v", a, err)
	}
	lc.StampOutbox()
	reply := m.receive(lc.Outbox[len(lc.Outbox)-1])
	lc.SysopReports = nil
	lc.receive(reply)
	if len(lc.SysopReports) != 1 {
		t.Fatalf("the Coordinator read %q, want one line", lc.SysopReports)
	}
	if len(lc.SysopNotices) != 0 {
		t.Errorf("an answer raised an alarm: %q", lc.SysopNotices)
	}
	return lc.SysopReports[0]
}

func TestTheCoordinatorPlacesAndLiftsProtection(t *testing.T) {
	lc, m, realm := protectPair(t)
	steps := []struct {
		name  string
		realm string
		days  int
		nrp   int
		left  int
		says  string
	}{
		{"nothing to lift", "Bravo Hold", 0, 0, 0, "Bravo Hold of BravoBBS is not under your protection."},
		{"placed, in any case", "bravo hold", 3, 0, 3, "Bravo Hold of BravoBBS is under your protection for 3 game days."},
		{"a new number replaces the old", "Bravo Hold", 1, 0, 1, "for 1 game day."},
		{"lifted", "Bravo Hold", 0, 0, 0, "is no longer under your protection."},
		{"already a new realm", "Bravo Hold", 5, 7, 0, "is already under New Realm Protection. Nothing was changed."},
		{"New Realm Protection is not the Coordinator's to lift", "Bravo Hold", 0, 7, 0, "only its player can end early."},
		{"nobody of that name", "Atlantis", 5, 0, 0, "BravoBBS has no living realm called Atlantis."},
	}
	for _, s := range steps {
		realm.Protection = s.nrp
		if got := order(t, lc, m, s.realm, s.days); !strings.Contains(got, s.says) {
			t.Errorf("%s: the Coordinator read %q, want %q", s.name, got, s.says)
		}
		if realm.LeagueProtection != s.left || realm.Protection != s.nrp {
			t.Errorf("%s: %d days and %d turns left, want %d and %d", s.name, realm.LeagueProtection, realm.Protection, s.left, s.nrp)
		}
	}
}

func TestProtectionOrdersThatAreNotTaken(t *testing.T) {
	lc, m, realm := protectPair(t)
	for _, c := range []struct {
		node  int
		realm string
		days  int
		want  error
	}{
		{9, "Bravo Hold", 3, ErrNoSuchBoard},
		{2, " ", 3, ErrProtectNoRealm},
		{2, "Bravo Hold", 366, ErrProtectDays},
	} {
		if _, err := lc.DeclareProtection(c.node, c.realm, c.days); !errors.Is(err, c.want) {
			t.Errorf("%+v: err %v", c, err)
		}
	}
	if _, err := lc.DeclareProtection(2, "Q", 3); err == nil {
		t.Error("a letter no realm there has was sent")
	}
	if _, err := m.DeclareProtection(2, "Bravo Hold", 3); !errors.Is(err, ErrNotCoordinator) {
		t.Errorf("a member board gave an order: %v", err)
	}

	// A signed order for one board does nothing on another, and an unsigned one
	// or one changed on the way does nothing at all.
	sent := func(change func(*Packet)) Packet {
		lc.Outbox = nil
		if _, err := lc.DeclareProtection(2, "Bravo Hold", 3); err != nil {
			t.Fatal(err)
		}
		lc.StampOutbox()
		p := lc.Outbox[0]
		change(&p)
		return p
	}
	for name, change := range map[string]func(*Packet){
		"unsigned": func(p *Packet) { p.Signature = nil },
		"tampered": func(p *Packet) { o := *p.Protect; o.Days = 300; p.Protect = &o },
	} {
		if m.receive(sent(change)); realm.LeagueProtection != 0 {
			t.Errorf("%s: the order was carried out", name)
		}
	}
	m.LeagueNodes = []LeagueNode{{Number: 1, Name: "AlphaBBS"}, {Number: 3, Name: "BravoBBS"}}
	if reply := m.receive(sent(func(*Packet) {})); realm.LeagueProtection != 0 || reply.ProtectAnswer != nil {
		t.Error("an order for node 2 was carried out on node 3")
	}
}

// Two orders that cross on the way leave the later one standing.
func TestAnOlderProtectionOrderDoesNotUndoANewerOne(t *testing.T) {
	lc, m, realm := protectPair(t)
	for _, days := range []int{5, 0} {
		if _, err := lc.DeclareProtection(2, "Bravo Hold", days); err != nil {
			t.Fatal(err)
		}
	}
	lc.StampOutbox()
	placed, lifted := lc.Outbox[0], lc.Outbox[1]
	realm.LeagueProtection = 2
	m.receive(lifted)
	reply := m.receive(placed)
	if realm.LeagueProtection != 0 {
		t.Errorf("the older order put %d days back", realm.LeagueProtection)
	}
	if a := reply.ProtectAnswer; a == nil || a.Result != ProtectSuperseded {
		t.Errorf("answer %+v, want superseded", a)
	}

	// An order overtaken by other traffic is still the newest for its realm.
	if _, err := lc.DeclareProtection(2, "Bravo Hold", 4); err != nil {
		t.Fatal(err)
	}
	lc.ExportNodeList()
	lc.StampOutbox()
	var late, first Packet
	for _, p := range lc.Outbox[len(lc.Outbox)-2:] {
		if p.Protect != nil {
			late = p
		} else {
			first = p
		}
	}
	if first.Seq < late.Seq {
		first.Seq, first.Signature = late.Seq+1, nil
	}
	m.receive(first)
	if m.receive(late); realm.LeagueProtection != 4 {
		t.Errorf("an order that arrived late left %d days, want 4", realm.LeagueProtection)
	}
}

// The Coordinator's own board is ordered without a packet, and by letter.
func TestTheCoordinatorProtectsARealmOnItsOwnBoard(t *testing.T) {
	lc, _, _ := protectPair(t)
	e := lc.AddHuman("alice", "Alpha Hold")
	e.Protection = 0
	a, err := lc.DeclareProtection(1, strings.ToLower(e.Letter()), 2)
	if err != nil || a == nil || a.Result != ProtectDone || e.LeagueProtection != 2 {
		t.Fatalf("answer %+v, err %v, %d days", a, err, e.LeagueProtection)
	}
	if len(lc.Outbox) != 0 {
		t.Error("an order to the Coordinator's own board was put in a packet")
	}
}

// Protection given for two days is gone after the second daily maintenance, and
// the player can not waive it.
func TestLeagueProtectionEndsByItself(t *testing.T) {
	w, e, _ := newAttackerAndTarget(t)
	w.LastMaintDate, w.LastMaintRun = "2026-01-01", "2026-01-01"
	w.placeProtection(e, 2)
	w.WaiveProtection(e)
	w.PlayTurn(e, "2026-01-01")
	if e.LeagueProtection != 2 {
		t.Fatalf("waiving or playing a turn left %d days, want 2", e.LeagueProtection)
	}
	e.LastPlayed = "2026-01-03"
	w.DailyMaintenance("2026-01-02")
	if !e.Protected() {
		t.Fatal("the protection ended a day early")
	}
	w.DailyMaintenance("2026-01-03")
	if e.Protected() {
		t.Error("the protection did not end")
	}
	if last := e.Events[len(e.Events)-1].Text; !strings.Contains(last, "protection of your realm has ended") {
		t.Errorf("the player is not told: %q", last)
	}
}

// Both ways, on the realm's own planet: it is no target, and it cannot attack,
// trade, bid or run covert operations.
func TestLeagueProtectionShieldsAndBinds(t *testing.T) {
	w, a, d := newAttackerAndTarget(t)
	a.Gold, a.Agents = 1_000_000, 10
	w.placeProtection(d, 3)
	if n := len(w.OathBreakerTargets(a)); n != 0 {
		t.Errorf("%d targets, want none", n)
	}
	if err := w.SendTradeDeal(a, d, TradeBasket{Troopers: 1}, TradeBasket{}, 1); !errors.Is(err, ErrTheyProtected) {
		t.Errorf("trade deal to a protected realm: %v", err)
	}
	w.endLeagueProtection(d)
	w.placeProtection(a, 3)
	if err := w.SendTradeDeal(a, d, TradeBasket{Troopers: 1}, TradeBasket{}, 1); !errors.Is(err, ErrInProtection) {
		t.Errorf("trade deal from a protected realm: %v", err)
	}
	if err := w.SetMarketListing(a, "Trooper", 1, 100); !errors.Is(err, ErrInProtection) {
		t.Errorf("market listing: %v", err)
	}
	if _, err := w.StirRevolts(a, d); !errors.Is(err, ErrCovertInProtection) {
		t.Errorf("covert operation: %v", err)
	}
	if err := w.RenameEmpire(a, "Another Name"); !errors.Is(err, ErrRenameProtected) {
		t.Errorf("rename: %v", err)
	}
}

// A trade offer waiting on the realm goes home at once and a covert agent when
// it arrives, each with its fee and the reason.
func TestPlacingProtectionSendsHomeWhatIsWaitingLocally(t *testing.T) {
	w, a, d := newAttackerAndTarget(t)
	a.Gold, a.Agents, a.Troopers, a.Carriers = 1_000_000, 10, 5_000, 10
	w.setRelation(a.Name, d.Name, "Free Trade Agreement")
	before := holdingsOf(a)
	if err := w.SendTradeDeal(a, d, TradeBasket{Troopers: 1_000}, TradeBasket{}, 2); err != nil {
		t.Fatal(err)
	}
	w.placeProtection(d, 3)
	if got := holdingsOf(a); got != before {
		t.Errorf("after the offer came home: %+v, want %+v", got, before)
	}
	if last := a.Events[len(a.Events)-1].Text; !strings.Contains(last, "League Coordinator's protection") || !strings.Contains(last, "refunded") {
		t.Errorf("the trader read %q", last)
	}

	w.endLeagueProtection(d)
	before = holdingsOf(a)
	if _, err := w.StirRevolts(a, d); err != nil {
		t.Fatal(err)
	}
	support := d.Support
	w.placeProtection(d, 1) // its last day: the agent arrives before it ends
	w.resolveCovertQueue()
	w.countLeagueProtection()
	if got := holdingsOf(a); got != before || d.Support != support {
		t.Errorf("after the agent came home: %+v, want %+v; support %d, want %d", got, before, d.Support, support)
	}
	if last := a.Events[len(a.Events)-1].Text; !strings.Contains(last, "League Coordinator's protection") || !strings.Contains(last, "refunded") {
		t.Errorf("the spymaster read %q", last)
	}
}

// A deal in flight when its target is protected comes home whole, and says the
// realm is under protection rather than missing.
func TestADealInFlightToAProtectedRealmComesHome(t *testing.T) {
	for _, late := range []bool{false, true} {
		wA, wB, from, victim := turnBackBoards(t)
		before := holdingsOf(from)
		if err := wA.SendIPTradeDeal(from, "boardB", "Victim", TradeBasket{Troopers: 1_000}); err != nil {
			t.Fatal(err)
		}
		wB.placeProtection(victim, 3)
		held := victim.Troopers
		answer := wB.receive(wA.Outbox[0])
		if victim.Troopers != held {
			t.Error("a protected realm took delivery")
		}
		if late {
			wA.GameDay += 30
			wA.ReturnLostForces(nil)
		}
		wA.receive(answer)
		if got := holdingsOf(from); got != before {
			t.Errorf("late %v: sender holds %+v, want %+v", late, got, before)
		}
		if last := from.Events[len(from.Events)-1].Text; !strings.Contains(last, "under protection") {
			t.Errorf("late %v: the sender read %q", late, last)
		}
	}
}
