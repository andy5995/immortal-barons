package menu

import (
	"strings"
	"testing"

	"github.com/andy5995/immortal-barons/internal/game"
)

// Goods whose bid filled after its refund are offered at the start of the
// buyer's next turn, once, with the bank open to a buyer short of gold in hand.
func TestLateFillStage(t *testing.T) {
	bill := game.LateFill{Board: "Bravo", Good: "Tank", Qty: 40, Price: 500}
	for _, c := range []struct {
		name            string
		gold, bank      int64
		steps           []step
		tanks           int
		goldAfter, left int64
	}{
		{"paid from gold in hand", 25_000, 100, []step{{"from your bid on Bravo are waiting: 40 Tanks, for 20,000 gold", "y"}, {"You paid for 40 Tanks", " "}}, 40, 5_000, 100},
		{"declined", 25_000, 100, []step{{"Pay for them?", "n"}, {"The goods are lost", " "}}, 0, 25_000, 100},
		{"paid after a withdrawal", 5_000, 50_000, []step{{"Pay for them?", "y"}, {"Withdraw 15,000 gold", "1"}, {"You paid for 40 Tanks", " "}}, 40, 0, 35_000},
		{"the bank turned down", 5_000, 50_000, []step{{"Pay for them?", "y"}, {"Withdraw 15,000 gold", "0"}, {"The goods are lost", " "}}, 0, 5_000, 50_000},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld()
			w.bank = BuildMenus().Bank
			w.With(func() {
				p := w.Player()
				p.Gold, p.Bank, p.Tanks = c.gold, c.bank, 0
				p.LateFills = []game.LateFill{bill}
			})
			s := newStepSession(c.steps)
			lateFillStage(s, w)
			if err := s.finish(); err != nil {
				t.Fatal(err)
			}
			p := w.Player()
			if p.Tanks != c.tanks || p.Gold != c.goldAfter || p.Bank != c.left || len(p.LateFills) != 0 {
				t.Errorf("tanks %d, gold %d, bank %d, %d waiting; want %d, %d, %d, none",
					p.Tanks, p.Gold, p.Bank, len(p.LateFills), c.tanks, c.goldAfter, c.left)
			}
		})
	}
}

// A caller cut off at the question has not answered it, so it is asked again.
func TestLateFillKeptWhenTheSessionEnds(t *testing.T) {
	w := newWorld()
	w.With(func() { w.Player().LateFills = []game.LateFill{{Board: "Bravo", Good: "Tank", Qty: 40, Price: 500}} })
	f := &fakeSession{boot: true}
	func() {
		defer func() { _ = recover() }()
		lateFillStage(f, w)
	}()
	if !strings.Contains(stripANSI(f.out.String()), "Pay for them?") {
		t.Fatal("the question was never asked")
	}
	if len(w.Player().LateFills) != 1 {
		t.Error("the goods were given up by a caller who never answered")
	}
}

// A bid beyond the gold in hand offers the bank before it goes.
func TestAlliedBidOffersTheBank(t *testing.T) {
	w := newWorld()
	w.bank = BuildMenus().Bank
	w.With(func() {
		w.Config.IBBS, w.Config.IPTrading, w.Config.BoardID = true, true, "Alpha"
		w.World.ImportBoard(game.RemoteBoard{BoardID: "Bravo", Scores: []game.RemoteScore{{Empire: "Redlands", Land: 500}},
			Market: []game.RemoteListing{{Realm: "Redlands", Good: "Tank", Qty: 100, Price: 500}}})
		w.World.SetPlanetRelationWith("Bravo", game.PlanetAllied)
		p := w.Player()
		p.Gold, p.Bank, p.Protection = 5_000, 50_000, 0
	})
	s := newStepSession([]step{
		{"Bid on which listing?", "1\r"},
		{"Bid for how many?", "40\r"},
		{"Send the bid?", "y"},
		{"Withdraw 15,000 gold", "1"},
		{"Your bid is away", " "},
	})
	browseRemoteMarket(s, w, "Bravo")
	if err := s.finish(); err != nil {
		t.Fatal(err)
	}
	p := w.Player()
	if p.Gold != 0 || p.Bank != 35_000 || len(w.World.InFlight) != 1 {
		t.Errorf("gold %d, bank %d, %d in flight; want 0, 35000, 1", p.Gold, p.Bank, len(w.World.InFlight))
	}
}
