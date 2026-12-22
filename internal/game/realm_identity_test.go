package game

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// awayCase is one thing a realm can have out on another planet: how it leaves,
// and the packet that answers it.
type awayCase struct {
	name   string
	send   func(t *testing.T, w *World, e *Empire)
	answer func(id int, contributors []Contribution) Packet
}

var awayCases = []awayCase{
	{"individual strike", func(t *testing.T, w *World, e *Empire) {
		must(t, second(w.CreateIndividualAttack(e, "far", "Rome", NormalAttack, AttackForce{Troopers: 1000, Tanks: 10})))
	}, strikeAnswer},
	{"group strike", func(t *testing.T, w *World, e *Empire) {
		must(t, second(w.CreateGroupAttack(e, "far", "Rome", GroupAttackHoursMin, AttackForce{Troopers: 1000, Tanks: 10})))
		w.LaunchDueGroupAttacksAt(afterDeparture())
	}, strikeAnswer},
	{"terror op", func(t *testing.T, w *World, e *Empire) {
		must(t, second(w.SendTerror(e, "far", "Rome", 2, TerrorOpDemoralize)))
	}, func(id int, _ []Contribution) Packet {
		return Packet{FromBoard: "far", Results: []AttackResult{{ID: id, TargetBoard: "far", TargetEmpire: "Rome",
			Kind: "terror", Won: true, Outcome: OutcomeWon, Hit: 2}}}
	}},
	{"missile", func(t *testing.T, w *World, e *Empire) {
		must(t, w.SendSpecialOp(e, "far", "Rome", OpNuclear, 0))
	}, func(id int, _ []Contribution) Packet {
		return Packet{FromBoard: "far", Results: []AttackResult{{ID: id, TargetBoard: "far", TargetEmpire: "Rome",
			Kind: string(OpNuclear), Won: true, Outcome: OutcomeWon, Score: 40}}}
	}},
	{"trade bid", func(t *testing.T, w *World, e *Empire) {
		must(t, second(w.SendTradeBid(e, "far", "Rome", "Tank", 5, 100)))
	}, func(id int, _ []Contribution) Packet {
		return Packet{FromBoard: "far", TradeFills: []IPTradeFill{{ID: id, Filled: true, Good: "Tank", Qty: 3, Gold: 200}}}
	}},
	{"trade deal", func(t *testing.T, w *World, e *Empire) {
		must(t, w.SendIPTradeDeal(e, "far", "Rome", TradeBasket{Troopers: 1000, Gold: 500}))
	}, func(id int, _ []Contribution) Packet {
		return Packet{FromBoard: "far", TradeReceipts: []IPTradeReceipt{{ID: id, FromEmpire: "Alethia", ToEmpire: "Rome"}}}
	}},
}

func strikeAnswer(id int, contributors []Contribution) Packet {
	return Packet{FromBoard: "far", Results: []AttackResult{{ID: id, TargetBoard: "far", TargetEmpire: "Rome",
		Kind: "Normal Attack", Won: true, Outcome: OutcomeWon, LandTaken: 60, Survivors: contributors}}}
}

func second[T any](_ T, err error) error { return err }

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// identityWorld is a league board with alice's realm on it, rich enough to send
// anything in awayCases at the far board.
func identityWorld(t *testing.T) (*World, *Empire) {
	t.Helper()
	cfg := DefaultConfig()
	cfg.IBBS, cfg.IPTrading = true, true
	cfg.BoardID = "home"
	cfg.LostForcesDays = 2
	w := NewWorldSeed(cfg, 1)
	w.ImportBoard(RemoteBoard{BoardID: "far", Scores: []RemoteScore{{Empire: "Rome", Land: 500}}})
	w.SetPlanetRelationWith("far", PlanetAllied)
	return w, equipped(w.AddHuman("alice", "Alethia"))
}

func equipped(e *Empire) *Empire {
	e.Protection = 0
	e.Gold = 500_000_000
	e.Troopers, e.Tanks, e.Bombers, e.Carriers, e.Agents = 100_000, 1000, 2000, 500, 50
	return e
}

func realmJSON(t *testing.T, e *Empire) string {
	t.Helper()
	b, err := json.Marshal(e)
	must(t, err)
	return string(b)
}

// What a removed realm has out never reaches the realm its caller founds next,
// though it holds the same handle and even the same name (#436).
func TestNothingComesHomeToASuccessor(t *testing.T) {
	for _, c := range awayCases {
		for _, how := range []string{"answered", "given up"} {
			t.Run(c.name+" "+how, func(t *testing.T) {
				w, old := identityWorld(t)
				c.send(t, w, old)
				if len(w.InFlight) != 1 {
					t.Fatalf("in flight: %+v, want one item", w.InFlight)
				}
				sent := w.InFlight[0]
				w.RemoveEmpire(old)
				heir := equipped(w.AddHuman("alice", "Alethia"))
				before := realmJSON(t, heir)
				if how == "answered" {
					w.receive(c.answer(sent.ID, sent.Contributors))
				} else {
					w.GameDay += 10
					w.ReturnLostForces(nil)
				}
				if len(w.InFlight) != 0 {
					t.Fatal("the item is still in flight")
				}
				// A strike's outcome is told to every realm that had no part in
				// it, and the new realm may be told as one of those.
				for _, ev := range heir.Events {
					if strings.Contains(ev.Text, "Your ") || strings.Contains(ev.Text, "You ") {
						t.Errorf("the new realm was told: %s", ev.Text)
					}
				}
				heir.Events, heir.TerrorReports = nil, nil
				if got := realmJSON(t, heir); got != before {
					t.Errorf("the new realm changed:\n%s\nwas\n%s", got, before)
				}
			})
		}
	}
}

// The same items do come home to the realm that sent them, whatever its name
// and handle have become since.
func TestReturnsFollowARenamedRealm(t *testing.T) {
	for _, c := range awayCases {
		t.Run(c.name, func(t *testing.T) {
			w, e := identityWorld(t)
			c.send(t, w, e)
			sent := w.InFlight[0]
			answer := c.answer(sent.ID, slices.Clone(sent.Contributors))
			must(t, w.RenameOwner(e, "alicia"))
			must(t, w.SysopRenameEmpire(e, "Newthia"))
			equipped(w.AddHuman("alice", "Other"))
			troopers, events := e.Troopers, len(e.Events)
			w.receive(answer)
			if len(e.Events) == events && e.Tanks == 1000 {
				t.Error("the renamed realm heard nothing")
			}
			if strings.HasSuffix(c.name, "strike") && e.Troopers != troopers+1000 {
				t.Errorf("troopers = %d, want the 1000 survivors on top of %d", e.Troopers, troopers)
			}
		})
	}
}

// Every way a realm ends takes its detachment out of a party still forming.
func TestRemovedRealmLeavesAssemblingAttacks(t *testing.T) {
	for name, end := range map[string]func(w *World, e *Empire){
		"abdicated": func(w *World, e *Empire) { w.Abdicate(e) },
		"starved": func(w *World, e *Empire) {
			e.People = 0
			w.Config.IdleDaysRemove = 0
			var rep MaintReport
			w.LastMaintDate = "2026-08-06"
			w.advanceOneDay("2026-08-07", &rep)
		},
		"idle": func(w *World, e *Empire) {
			e.LastPlayed = "2026-01-01"
			w.Config.IdleDaysRemove = 10
			w.removeIdleEmpires("2026-08-06")
		},
		"never played": func(w *World, e *Empire) {
			e.LastPlayed = ""
			w.Config.IdleDaysRemove = 10
			w.StartedDate = "2026-01-01"
			w.GameDay = e.CreatedDay + 1
			w.removeUnplayedEmpires("2026-08-06")
		},
		"deleted by the sysop": func(w *World, e *Empire) { w.RemoveEmpire(e) },
	} {
		t.Run(name, func(t *testing.T) {
			w, alice := identityWorld(t)
			bob := equipped(w.AddHuman("bob", "Bobland"))
			alice.LastPlayed, bob.LastPlayed = "2026-08-06", "2026-08-06"
			w.SpyGuys = map[string]int{"far": 9}
			w.Config.MaxGroupAttacks = 2
			joined, err := w.CreateGroupAttack(alice, "far", "Rome", GroupAttackHoursMax, AttackForce{Troopers: 1000})
			must(t, err)
			joinedID := joined.ID
			must(t, w.JoinGroupAttack(bob, joinedID, AttackForce{Troopers: 300}))
			alone, err := w.CreateGroupAttack(alice, "far", "", GroupAttackHoursMax, AttackForce{Troopers: 1000})
			must(t, err)
			aloneID := alone.ID
			w.Outbox = nil

			end(w, alice)

			if len(w.GroupAttacks) != 1 || w.GroupAttacks[0].ID != joinedID {
				t.Fatalf("parties left: %+v, want only the one bob joined", w.GroupAttacks)
			}
			if cs := w.GroupAttacks[0].Contributors; len(cs) != 1 || cs[0].Owner != "bob" || cs[0].Troopers != 300 {
				t.Errorf("contributors = %+v, want bob's 300 troopers alone", cs)
			}
			// The watcher on the target planet learns of the one called off.
			var gone []int
			var told int
			for _, p := range w.Outbox {
				for _, th := range p.Threats {
					if th.Gone && th.Kind == ThreatAttack {
						gone = append(gone, th.ID)
					}
				}
				told += len(p.News)
			}
			if !slices.Equal(gone, []int{aloneID}) || told != 1 {
				t.Errorf("called-off records %v and %d news lines, want [%d] and 1", gone, told, aloneID)
			}
		})
	}
}

// A deal a removed realm had offered a neighbor goes with it: declined, it would
// bring the goods home to whoever holds the name by then.
func TestRemovedRealmsLocalDealsGoWithIt(t *testing.T) {
	w, alice := identityWorld(t)
	bob := equipped(w.AddHuman("bob", "Bobland"))
	bob.TradeDeals = []TradeDeal{{From: "Alethia", Send: TradeBasket{Tanks: 9}}, {From: "Other", Send: TradeBasket{Tanks: 2}}}
	w.RemoveEmpire(alice)
	if len(bob.TradeDeals) != 1 || bob.TradeDeals[0].From != "Other" {
		t.Errorf("deals pending with bob: %+v, want only the one from Other", bob.TradeDeals)
	}
}

// A sysop can give a removed realm's handle to another realm while the old
// one's force is away. The force is still not that realm's.
func TestRenameOntoARemovedRealmsHandleInheritsNothing(t *testing.T) {
	w, alice := identityWorld(t)
	awayCases[0].send(t, w, alice)
	sent := w.InFlight[0]
	w.RemoveEmpire(alice)
	bob := equipped(w.AddHuman("bob", "Bobland"))
	must(t, w.RenameOwner(bob, "alice"))
	w.receive(strikeAnswer(sent.ID, sent.Contributors))
	if bob.Troopers != 100_000 || bob.PendingRegions != 0 {
		t.Errorf("bob holds %d troopers and %d regions to place, want 100000 and 0", bob.Troopers, bob.PendingRegions)
	}
}

// A world saved before realms were numbered: what is out belongs to the
// handle's holder, unless that realm was founded after it left.
func TestEnsureRealmIDsSettlesALegacyWorld(t *testing.T) {
	w, alice := identityWorld(t)
	bob, carol := equipped(w.AddHuman("bob", "Bobland")), equipped(w.AddHuman("carol", "Carolia"))
	alice.RealmID, bob.RealmID, carol.RealmID, w.LastRealmID = 0, 0, 0, 0
	w.GameDay = 20
	alice.CreatedDay, bob.CreatedDay, carol.CreatedDay = 1, 12, 1
	force := AttackForce{Troopers: 100}
	cs := func(owners ...string) (out []Contribution) {
		for _, o := range owners {
			out = append(out, Contribution{Owner: o, AttackForce: force})
		}
		return out
	}
	w.InFlight = []InFlightStrike{
		{ID: 1, Kind: "attack", TargetBoard: "far", TargetEmpire: "Rome", LaunchedDay: 10, Group: true, Contributors: cs("alice", "bob", "dave")},
		{ID: 2, Kind: "terror", TargetBoard: "far", TargetEmpire: "Rome", LaunchedDay: 10, Owner: "carol", Agents: 5},
	}
	w.GroupAttacks = []GroupAttack{
		{ID: 3, TargetBoard: "far", DepartDay: 90, Contributors: cs("alice", "dave")},
		{ID: 4, TargetBoard: "far", DepartDay: 90, Contributors: cs("dave")},
	}
	w.EnsureRealmIDs()
	if alice.RealmID != 1 || bob.RealmID != 2 || carol.RealmID != 3 {
		t.Fatalf("realm IDs %d, %d, %d, want 1, 2, 3", alice.RealmID, bob.RealmID, carol.RealmID)
	}
	if len(w.GroupAttacks) != 1 || len(w.GroupAttacks[0].Contributors) != 1 {
		t.Errorf("group attacks = %+v, want alice's alone", w.GroupAttacks)
	}
	// Dave has no realm, and founds one only now.
	dave := equipped(w.AddHuman("dave", "Davos"))
	w.EnsureRealmIDs()
	w.ReturnLostForces(nil)
	for _, c := range []struct {
		e    *Empire
		want int
	}{{alice, 100_100}, {bob, 100_000}, {dave, 100_000}} {
		if c.e.Troopers != c.want {
			t.Errorf("%s holds %d troopers, want %d", c.e.Name, c.e.Troopers, c.want)
		}
	}
	if carol.Agents != 55 {
		t.Errorf("carol holds %d agents, want her 5 back on top of 50", carol.Agents)
	}
}

// A Gooie Kablooie's creator is the realm that began it, not the next one its
// caller founds. One saved before the record held a realm is matched by handle.
func TestAGooieKeepsItsOwnCreator(t *testing.T) {
	w, old := identityWorld(t)
	must(t, w.StartAnnihilator(old, "far"))
	d := w.Annihilator
	if w.SenderRealm(d.Creator, d.Realm) != old {
		t.Fatal("the weapon does not name the realm that began it")
	}
	d.Realm = 0
	w.EnsureRealmIDs()
	if d.Realm != old.RealmID {
		t.Errorf("an older record settled on realm %d, want %d", d.Realm, old.RealmID)
	}
	w.RemoveEmpire(old)
	w.AddHuman("alice", "Alethia II")
	if e := w.SenderRealm(d.Creator, d.Realm); e != nil {
		t.Errorf("the weapon names %s as its creator", e.Name)
	}
}
