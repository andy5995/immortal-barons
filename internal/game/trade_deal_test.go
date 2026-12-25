package game

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Sending escrows the offered goods, takes a transport carrier, and charges the
// per-day fee. Accepting delivers the offered goods to the recipient, pays the
// demanded goods from the recipient to the sender, and returns the carrier.
func TestSendTradeDealChargesAndAcceptTransfersBaskets(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	from := w.AddHuman("f", "Fromland")
	to := w.AddHuman("t", "Toland")
	pastProtection(w)
	pactAll(w, fullDefenseAlliance)
	from.Tanks, from.Carriers, from.Gold = 500, 1, 300_000
	to.Gold, to.Tanks = 100_000, 0

	send := TradeBasket{Tanks: 100}
	demand := TradeBasket{Gold: 5_000}
	// 100 tanks weigh 100 x 1.00, over five, plus the 100,000 base, per day.
	fee := int64(2 * 100_020)
	if err := w.SendTradeDeal(from, to, send, demand, TradeDealMinDays); err != nil {
		t.Fatalf("send: %v", err)
	}
	if from.Tanks != 400 {
		t.Errorf("send should escrow the offered tanks: %d, want 400", from.Tanks)
	}
	if from.Carriers != 0 {
		t.Errorf("send should consume the transport carrier: %d, want 0", from.Carriers)
	}
	if from.Gold != 300_000-fee {
		t.Errorf("send should charge the fee: Gold = %d, want %d", from.Gold, 300_000-fee)
	}
	if len(to.TradeDeals) != 1 {
		t.Fatalf("recipient should have 1 pending deal, got %d", len(to.TradeDeals))
	}

	if err := w.AcceptTradeDeal(to, to.TradeDeals[0]); err != nil {
		t.Fatalf("accept: %v", err)
	}
	if to.Tanks != 100 || to.Gold != 95_000 {
		t.Errorf("accept should deliver 100 tanks and take 5000 gold: Tanks=%d Gold=%d", to.Tanks, to.Gold)
	}
	if from.Gold != 300_000-fee+5_000 {
		t.Errorf("accept should pay the demanded gold to the sender: %d", from.Gold)
	}
	if from.Carriers != 1 {
		t.Errorf("accept should bring the transport carrier home: %d, want 1", from.Carriers)
	}
}

// Sending without a carrier fails and moves nothing.
func TestSendTradeDealNeedsCarrier(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	from := w.AddHuman("f", "Fromland")
	to := w.AddHuman("t", "Toland")
	pastProtection(w)
	pactAll(w, fullDefenseAlliance)
	from.Tanks, from.Carriers, from.Gold = 500, 0, 1_000_000

	if err := w.SendTradeDeal(from, to, TradeBasket{Tanks: 100}, TradeBasket{}, 2); err != ErrTradeNeedsCarrier {
		t.Fatalf("send without a carrier should return ErrTradeNeedsCarrier, got %v", err)
	}
	if from.Tanks != 500 || len(to.TradeDeals) != 0 {
		t.Error("a failed send must move nothing")
	}
}

// Sending without enough gold for the fee fails.
func TestSendTradeDealNeedsFee(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	from := w.AddHuman("f", "Fromland")
	to := w.AddHuman("t", "Toland")
	pastProtection(w)
	pactAll(w, fullDefenseAlliance)
	from.Tanks, from.Carriers, from.Gold = 500, 1, 100 // can't cover a 200,000 fee

	if err := w.SendTradeDeal(from, to, TradeBasket{Tanks: 100}, TradeBasket{}, 2); err != ErrCantAfford {
		t.Fatalf("send without the fee should return ErrCantAfford, got %v", err)
	}
	if from.Carriers != 1 || from.Tanks != 500 {
		t.Error("a failed send must move nothing")
	}
}

// Declining drops the deal and sends the escrow home, carriers included, as the
// original's rejection branch does (process_trade_offer +0x0d73).
func TestDeclineTradeDealReturnsEscrow(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	from := w.AddHuman("f", "Fromland")
	to := w.AddHuman("t", "Toland")
	pastProtection(w)
	pactAll(w, fullDefenseAlliance)
	from.Tanks, from.Carriers, from.Gold = 500, 1, 300_000
	toGoldBefore := to.Gold

	w.SendTradeDeal(from, to, TradeBasket{Tanks: 100}, TradeBasket{Gold: 5_000}, TradeDealMinDays)
	if !w.DeclineTradeDeal(to, to.TradeDeals[0]) {
		t.Fatal("decline should find and drop the deal")
	}
	if from.Tanks != 500 {
		t.Errorf("decline returns the escrow, as the original does: %d, want 500", from.Tanks)
	}
	if from.Carriers != 1 {
		t.Errorf("decline returns the carrier: %d, want 1", from.Carriers)
	}
	if len(from.Events) != 1 {
		t.Errorf("the sender should be told once, got %v", from.Events)
	}
	if to.Gold != toGoldBefore {
		t.Errorf("decline should not move the recipient's gold: %d, want %d", to.Gold, toGoldBefore)
	}
	if len(to.TradeDeals) != 0 {
		t.Error("declined deal should be removed")
	}
}

// Accepting fails (deal stays pending) when the recipient can't cover the demand.
func TestAcceptTradeDealFailsWhenRecipientCantPay(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	from := w.AddHuman("f", "Fromland")
	to := w.AddHuman("t", "Toland")
	pastProtection(w)
	pactAll(w, fullDefenseAlliance)
	from.Tanks, from.Carriers, from.Gold = 500, 1, 300_000
	to.Gold = 100 // can't cover a 5,000 demand

	w.SendTradeDeal(from, to, TradeBasket{Tanks: 100}, TradeBasket{Gold: 5_000}, TradeDealMinDays)
	if err := w.AcceptTradeDeal(to, to.TradeDeals[0]); err != ErrCantAfford {
		t.Fatalf("accept with too little gold should return ErrCantAfford, got %v", err)
	}
	if len(to.TradeDeals) != 1 || to.Tanks != 0 {
		t.Error("a failed accept should leave the deal pending and deliver nothing")
	}
}

// An all-empty deal is rejected.
func TestSendTradeDealRejectsEmpty(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	from := w.AddHuman("f", "Fromland")
	to := w.AddHuman("t", "Toland")
	pastProtection(w)
	pactAll(w, fullDefenseAlliance)
	from.Carriers, from.Gold = 1, 1_000_000
	if err := w.SendTradeDeal(from, to, TradeBasket{}, TradeBasket{}, 2); err == nil {
		t.Error("an empty trade deal should be rejected")
	}
}

// Delivered gold clamps to the money cap (excess lost).
func TestAcceptTradeDealClampsGoldToMoneyCap(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	from := w.AddHuman("f", "Fromland")
	to := w.AddHuman("t", "Toland")
	pastProtection(w)
	pactAll(w, fullDefenseAlliance)
	from.Carriers, from.Gold = 1, w.MoneyCap()
	to.Gold = w.MoneyCap() - 50

	w.SendTradeDeal(from, to, TradeBasket{Gold: 1_000}, TradeBasket{}, TradeDealMinDays)
	if err := w.AcceptTradeDeal(to, to.TradeDeals[0]); err != nil {
		t.Fatalf("accept: %v", err)
	}
	if to.Gold != w.MoneyCap() {
		t.Errorf("delivered gold should clamp to the money cap: %d, want %d", to.Gold, w.MoneyCap())
	}
}

// A Protective Trade agreement puts guards on the route and makes the deal
// cheaper to send: BRE divides the PER-DAY rate by three, so a two-day deal of
// 100 tanks costs 2 x 33,340 rather than 2 x 100,020. Golden literals — these are the
// binary's figures, not a playtest knob (see ProtectiveTradeCostDivisor).
func TestProtectiveTradeMakesDealsCheaper(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	from := w.AddHuman("f", "Fromland")
	to := w.AddHuman("t", "Toland")
	pastProtection(w)
	pactAll(w, fullDefenseAlliance)
	from.Tanks, from.Carriers, from.Gold = 100, 2, 1_000_000
	send := TradeBasket{Tanks: 100}

	if got := w.TradeDealCostBetween(from, to, send, 2); got != 200_040 {
		t.Fatalf("undiscounted 2-day cost = %d, want 200040", got)
	}
	w.setRelation(from.Name, to.Name, protectiveTrade)
	if got := w.TradeDealGoldPerDayBetween(from, to, send); got != 33_340 {
		t.Errorf("guarded per-day rate = %d, want 33340", got)
	}
	if got := w.TradeDealCostBetween(from, to, send, 2); got != 66_680 {
		t.Errorf("guarded 2-day cost = %d, want 66680", got)
	}

	before := from.Gold
	if err := w.SendTradeDeal(from, to, send, TradeBasket{Food: 1}, 2); err != nil {
		t.Fatalf("send: %v", err)
	}
	if before-from.Gold != 66_680 {
		t.Errorf("send charged %d, want the guarded 66680", before-from.Gold)
	}
}

// The sysop's Trade Deal Costs setting has to reach the price. It is one of the
// original's five cost knobs and IB stored and broadcast it while it changed
// nothing at all (#56).
func TestTradeDealCostFollowsTheCostSetting(t *testing.T) {
	rate := func(l Level) int64 {
		cfg := DefaultConfig()
		cfg.TradeCosts = l
		w := NewWorldSeed(cfg, 1)
		a, b := w.AddHuman("a", "Alpha"), w.AddHuman("b", "Bravo")
		return w.TradeDealGoldPerDayBetween(a, b, TradeBasket{Tanks: 100})
	}
	if got := rate(Medium); got != 100_020 {
		t.Fatalf("Medium should be the unscaled rate: got %d, want 100,020", got)
	}
	// Golden literals, not the constants: this ladder is the original's own and
	// differs from BOTH the others — Low divides by six where the attack knobs
	// divide by five, and the generic presets halve.
	if got := rate(Low); got != 16_670 {
		t.Errorf("Low = %d, want 100,020/6 = 16,670", got)
	}
	if got := rate(High); got != 300_060 {
		t.Errorf("High = %d, want 100,020x3 = 300,060", got)
	}
	if got := rate(None); got != 0 {
		t.Errorf("None = %d, want a free deal", got)
	}
}

// A Protective Trade pact discounts what the setting leaves, not the raw rate —
// so at None there is nothing to discount and the deal is still free.
func TestProtectiveTradeDiscountsTheScaledRate(t *testing.T) {
	for _, c := range []struct {
		level Level
		want  int64
	}{
		{Medium, 33_340},
		{High, 100_020},
		{None, 0},
	} {
		cfg := DefaultConfig()
		cfg.TradeCosts = c.level
		w := NewWorldSeed(cfg, 1)
		a, b := w.AddHuman("a", "Alpha"), w.AddHuman("b", "Bravo")
		w.setRelation(a.Name, b.Name, protectiveTrade)
		if got := w.TradeDealGoldPerDayBetween(a, b, TradeBasket{Tanks: 100}); got != c.want {
			t.Errorf("%v with Protective Trade: got %d, want %d", c.level, got, c.want)
		}
	}
}

// Both answers reach the proposer on their recap, and neither the offer nor an
// answer goes to the mailbox.
func TestTradeDealAnswersAreFiledOnTheProposersRecap(t *testing.T) {
	for _, tc := range []struct {
		name   string
		answer func(w *World, to *Empire)
		want   string
	}{
		{"accept", func(w *World, to *Empire) { w.AcceptTradeDeal(to, to.TradeDeals[0]) }, "Toland accepted your trade deal."},
		{"decline", func(w *World, to *Empire) { w.DeclineTradeDeal(to, to.TradeDeals[0]) }, "Toland rejected your trade deal."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := NewWorldSeed(DefaultConfig(), 1)
			from := w.AddHuman("f", "Fromland")
			to := w.AddHuman("t", "Toland")
			pastProtection(w)
			pactAll(w, fullDefenseAlliance)
			from.Tanks, from.Carriers, from.Gold = 500, 1, 300_000
			to.Gold = 100_000

			if err := w.SendTradeDeal(from, to, TradeBasket{Tanks: 100}, TradeBasket{Gold: 5_000}, TradeDealMinDays); err != nil {
				t.Fatalf("send: %v", err)
			}
			if len(to.Mail) != 0 {
				t.Errorf("the offer should mail nothing; got %d message(s)", len(to.Mail))
			}
			before := len(from.Events)
			tc.answer(w, to)
			if len(from.Mail) != 0 {
				t.Errorf("the answer should mail nothing; got %d message(s)", len(from.Mail))
			}
			if len(from.Events) != before+1 {
				t.Fatalf("proposer should get one recap entry, got %d", len(from.Events)-before)
			}
			if got := from.Events[before].Text; got != tc.want {
				t.Errorf("recap entry = %q, want %q", got, tc.want)
			}
		})
	}
}

// A deal outlives the span it was sent for by nobody's action: it lapses the
// next time a turn sweeps the list, the sender is told, and the goods and
// carriers come home (#175). BRE stores now + days on the record and compares it against the clock
// at turn start (process_trade_offer 0x24E5).
func TestTradeDealExpiresAfterItsSpan(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	from := w.AddHuman("f", "Fromland")
	to := w.AddHuman("t", "Toland")
	pastProtection(w)
	pactAll(w, fullDefenseAlliance)
	from.Tanks, from.Carriers, from.Gold = 500, 1, 300_000

	if err := w.SendTradeDeal(from, to, TradeBasket{Tanks: 100}, TradeBasket{}, TradeDealMinDays); err != nil {
		t.Fatalf("send: %v", err)
	}
	sent := to.TradeDeals[0]
	if sent.Expires.IsZero() {
		t.Fatal("a sent deal should carry the day it lapses")
	}

	w.ExpireTradeDeals(sent.Expires.Add(-time.Hour))
	if len(to.TradeDeals) != 1 {
		t.Fatal("a deal inside its span must not be swept")
	}

	before := len(from.Events)
	w.ExpireTradeDeals(sent.Expires.Add(time.Hour))
	if len(to.TradeDeals) != 0 {
		t.Error("a deal past its span should be swept")
	}
	if from.Tanks != 500 || from.Carriers != 1 {
		t.Errorf("a lapse returns the escrow: %d tanks, %d carriers, want 500 and 1", from.Tanks, from.Carriers)
	}
	if len(from.Events) != before+1 {
		t.Fatalf("the sender should be told once, got %v", from.Events[before:])
	}
}

// A deal saved before deals carried an expiry stands, rather than lapsing the
// moment it is next looked at.
func TestTradeDealWithNoExpiryNeverLapses(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	from := w.AddHuman("f", "Fromland")
	to := w.AddHuman("t", "Toland")
	to.TradeDeals = []TradeDeal{{From: from.Name, Send: TradeBasket{Tanks: 1}}}

	w.ExpireTradeDeals(time.Now().AddDate(1, 0, 0))
	if len(to.TradeDeals) != 1 {
		t.Error("a deal with no recorded expiry should stand")
	}
}

// A realm leaving the world ends its pending deals, and the escrow comes HOME
// rather than being destroyed: the target never declined and never could have
// (#248, on top of the notice from #174).
func TestRemovingARealmReturnsTheEscrowToTheSender(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	from := w.AddHuman("f", "Fromland")
	to := w.AddHuman("t", "Toland")
	pastProtection(w)
	pactAll(w, fullDefenseAlliance)
	from.Tanks, from.Carriers, from.Gold = 500, 1, 300_000
	if err := w.SendTradeDeal(from, to, TradeBasket{Tanks: 100}, TradeBasket{}, TradeDealMinDays); err != nil {
		t.Fatalf("send: %v", err)
	}

	before := len(from.Events)
	w.RemoveEmpire(to)
	if len(from.Events) != before+1 {
		t.Fatalf("the sender should be told the fleet found nobody, got %v", from.Events[before:])
	}
	if from.Tanks != 500 {
		t.Errorf("the escrow should come home: %d tanks, want the full 500 back", from.Tanks)
	}
	if from.Carriers != 1 {
		t.Errorf("the fleet should come home too: %d carriers, want 1", from.Carriers)
	}
	if from.Gold != 300_000 {
		t.Errorf("the fee should be refunded: %d gold, want 300000", from.Gold)
	}
	if got := from.Events[len(from.Events)-1].Text; !strings.Contains(got, "brought the goods home") {
		t.Errorf("the sender should be told the goods came back, got %q", got)
	}
}

// A strike on the trade routes cuts what a pending deal carries but not the
// fleet carrying it: accepting still returns every carrier the deal took, as
// the original refunds the count it stored at sending (record +0x52), not one
// worked out again from the reduced cargo.
func TestBombedTradeDealReturnsEveryCarrierItTook(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	from := w.AddHuman("f", "Fromland")
	to := w.AddHuman("t", "Toland")
	pastProtection(w)
	pactAll(w, fullDefenseAlliance)
	from.Troopers, from.Carriers, from.Gold = 20_000, 20, 10_000_000
	if err := w.SendTradeDeal(from, to, TradeBasket{Troopers: 20_000}, TradeBasket{}, TradeDealMinDays); err != nil {
		t.Fatalf("send: %v", err)
	}
	if from.Carriers != 0 {
		t.Fatalf("20,000 troopers should take all 20 carriers, %d left", from.Carriers)
	}
	bombDealBasket(&to.TradeDeals[0].Send, 30)
	if to.TradeDeals[0].Send.Troopers != 14_000 {
		t.Fatalf("the strike should leave 14,000 troopers, left %d", to.TradeDeals[0].Send.Troopers)
	}
	if err := w.AcceptTradeDeal(to, to.TradeDeals[0]); err != nil {
		t.Fatalf("accept: %v", err)
	}
	if from.Carriers != 20 {
		t.Errorf("sender holds %d carriers after accept, want all 20 back", from.Carriers)
	}
}

// A deal saved before the carrier count was kept still returns its transport,
// worked out from what it carries.
func TestTradeDealSavedWithoutACarrierCountStillReturnsOne(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	from := w.AddHuman("f", "Fromland")
	to := w.AddHuman("t", "Toland")
	pastProtection(w)
	pactAll(w, fullDefenseAlliance)
	to.TradeDeals = []TradeDeal{{From: from.Name, Send: TradeBasket{Tanks: 100}}}
	if err := w.AcceptTradeDeal(to, to.TradeDeals[0]); err != nil {
		t.Fatalf("accept: %v", err)
	}
	if from.Carriers != 1 {
		t.Errorf("sender holds %d carriers, want 1", from.Carriers)
	}
}

// A deal is stamped with the sender's own turn of the day and does not reach the
// recipient until they get that far into theirs — BRE compares the two directly
// (`process_trade_offer`, BRE.OVR 0x24D6B unit offset 0x05B1).
func TestTradeDealArrivesNoEarlierInTheDayThanItWasSent(t *testing.T) {
	cfg := DefaultConfig()
	w := NewWorldSeed(cfg, 1)
	from := w.AddHuman("f", "Fromland")
	to := w.AddHuman("t", "Toland")
	pastProtection(w)
	pactAll(w, fullDefenseAlliance)
	from.Tanks, from.Carriers, from.Gold = 500, 1, 300_000

	from.TurnsLeft = cfg.TurnsPerDay - 2 // the sender is on turn 3 of their day
	if err := w.SendTradeDeal(from, to, TradeBasket{Tanks: 100}, TradeBasket{}, TradeDealMinDays); err != nil {
		t.Fatalf("send: %v", err)
	}
	d := to.TradeDeals[0]
	if d.ArrivesOnTurn != 3 {
		t.Fatalf("deal should be stamped with the sender's turn: %d, want 3", d.ArrivesOnTurn)
	}

	for _, tc := range []struct {
		turnsLeft int
		want      bool
	}{
		{cfg.TurnsPerDay, false},     // their turn 1
		{cfg.TurnsPerDay - 1, false}, // their turn 2
		{cfg.TurnsPerDay - 2, true},  // their turn 3 — it has landed
		{cfg.TurnsPerDay - 5, true},  // and every turn after
	} {
		to.TurnsLeft = tc.turnsLeft
		if got := w.TradeDealArrived(d, to); got != tc.want {
			t.Errorf("on turn %d of their day, arrived = %v, want %v",
				w.TurnOfDay(to), got, tc.want)
		}
	}
}

// The gate holds on the day the deal was sent only: the next day's maintenance
// lifts it, as the original's pass over the offer list sets every survivor's
// stamp to 0xFF (pack_trade_offer_list, BRE.OVR 0x050e1a). IB held the deal back
// every day until it expired.
func TestTradeDealArrivalGateLiftsAtTheTurnOfTheDay(t *testing.T) {
	cfg := DefaultConfig()
	w := NewWorldSeed(cfg, 1)
	from := w.AddHuman("f", "Fromland")
	to := w.AddHuman("t", "Toland")
	pastProtection(w)
	pactAll(w, fullDefenseAlliance)
	w.DailyMaintenance("2026-01-01")
	from.LastPlayed, to.LastPlayed = "2026-01-01", "2026-01-01" // not reaped as never played
	from.Tanks, from.Carriers, from.Gold = 500, 1, 10_000_000

	from.TurnsLeft = 1 // the sender's last turn of the day
	if err := w.SendTradeDeal(from, to, TradeBasket{Tanks: 100}, TradeBasket{}, TradeDealMaxDays); err != nil {
		t.Fatalf("send: %v", err)
	}
	if w.TradeDealArrived(to.TradeDeals[0], to) {
		t.Fatal("on the day it was sent, the deal reached a recipient still on turn 1")
	}
	w.DailyMaintenance("2026-01-02")
	if len(to.TradeDeals) != 1 {
		t.Fatalf("the deal should still be pending, have %d", len(to.TradeDeals))
	}
	to.TurnsLeft = cfg.TurnsPerDay // turn 1 of the new day
	if !w.TradeDealArrived(to.TradeDeals[0], to) {
		t.Error("the next day, the deal is still held behind the turn it was sent on")
	}
}

// A deal saved before arrival turns were recorded carries no stamp, and must go
// on landing at once rather than waiting for a turn it was never given. The
// fixture is written out by hand precisely because marshalling a TradeDeal here
// would produce the key the old save does not have.
func TestTradeDealSavedWithoutAnArrivalTurnLandsAtOnce(t *testing.T) {
	const saved = `{"From":"Fromland","Send":{"Tanks":100},"Demand":{}}`
	var d TradeDeal
	if err := json.Unmarshal([]byte(saved), &d); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if d.ArrivesOnTurn != 0 {
		t.Fatalf("a save with no arrival key should decode to 0, got %d", d.ArrivesOnTurn)
	}
	cfg := DefaultConfig()
	w := NewWorldSeed(cfg, 1)
	to := w.AddHuman("t", "Toland")
	to.TurnsLeft = cfg.TurnsPerDay // their very first turn of the day
	if !w.TradeDealArrived(d, to) {
		t.Error("an unstamped deal should arrive immediately, not be held")
	}
}

// The per-day rate is the cargo's weighted cost, not a flat fee, and the span is
// held to 2..10 days (create_trade_offer, BRE.OVR 0x268a1 and 0x268de). A deal
// that sends nothing only asks, and costs nothing to send.
func TestTradeDealRateFollowsTheCargo(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	from, to := w.AddHuman("f", "Fromland"), w.AddHuman("t", "Toland")
	if got := w.TradeDealGoldPerDayBetween(from, to, TradeBasket{Gold: 50_000_000}); got != 200_000 {
		t.Errorf("50M gold: %d a day, want 50,000,000 x 0.01 / 5 + 100,000 = 200,000", got)
	}
	if got := w.TradeDealCostBetween(from, to, TradeBasket{Tanks: 100}, 50); got != 10*100_020 {
		t.Errorf("a 50-day span cost %d, want the 10-day ceiling's 1,000,200", got)
	}
	if got := w.TradeDealCostBetween(from, to, TradeBasket{}, 10); got != 0 {
		t.Errorf("an empty Send basket cost %d, want 0", got)
	}
}
