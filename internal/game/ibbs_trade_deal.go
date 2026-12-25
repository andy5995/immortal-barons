package game

import (
	"errors"
)

// The interplanetary trade deal (#195). The original keeps this in a routine of
// its own — BRE.OVR 0x024212, whose sole caller is the InterBBS menu — separate
// from the local deal at 0x0260cd, and the two mechanics are not variants of one
// another:
//
//   - It is ONE-WAY. You may demand nothing in return, and the recipient is
//     given no choice: the goods land when the packet is processed. There is no
//     pending offer, no accept, no decline (docs/bre.doc:2088). The sender is
//     still told it arrived (IPTradeReceipt).
//   - It charges a FLAT fee to send, where the local deal charges over a span of
//     days. There is no day span here at all, so nothing arrives "on a turn":
//     it arrives when the packet does.
//   - It needs NO treaty or relation. The local deal refuses a realm you hold no
//     pact with; this one asks nothing of the two realms, and nothing of the two
//     planets' diplomacy either.
//   - It cannot address your OWN planet. The picker refuses it outright, which
//     is what keeps this from being the local mechanic with a longer reach.
//
// IB DIVERGES on one rule, deliberately. The original delivers a deal aimed at a
// realm under New Realm Protection into a routine that checks protection and
// returns — the goods and the fee are gone, and neither side is told anything
// (resolve_received_trade_offer, BRE.OVR 0x043df1). IB refuses the target at the
// picker instead, where the sender can still do something about it, and #214
// made protection visible on exactly those lists. A realm the League Coordinator
// has protected since the deal left turns it back on arrival (ibbs_protect.go).

// ErrTradeDealOwnPlanet is returned when an interplanetary deal is addressed to
// the sender's own planet, which the original's planet picker refuses.
var ErrTradeDealOwnPlanet = errors.New("A trade deal to your own planet is a local deal; send it from the Trading menu.")

// ErrTradeDealNoRealm refuses a deal that names no realm, which the arriving
// board would otherwise hand to its top realm (remoteTarget's empty-name case).
var ErrTradeDealNoRealm = errors.New("A trade deal must name the realm it is for.")

// ErrNotInterBBSGame is returned when an interplanetary action is attempted on a
// stand-alone board, which has no other planet to reach.
var ErrNotInterBBSGame = errors.New("This board is not part of an inter-BBS league.")

// ErrEmptyTradeDeal is the original's own refusal of a deal with nothing in it
// (send_trade_offer 0x0534; docs/whatsnew.doc records it being added).
var ErrEmptyTradeDeal = errors.New("A trade deal must ship something.")

// IPTradeDeal is a shipment of goods travelling to a realm on another planet.
// It carries no price and no demand: what is in the basket is a gift, already
// paid for and already taken off the sender.
type IPTradeDeal struct {
	// ID matches the deal to its InFlight entry on the sending board, and the
	// receipt echoes it back.
	ID         int `json:",omitempty"`
	FromBoard  string
	FromEmpire string
	ToEmpire   string // the realm on ToBoard the goods are for
	Goods      TradeBasket
	When       string
}

// TradeDealCarriers is how many carriers a basket needs to travel, local or
// interplanetary. BINARY-VERIFIED (BRE.OVR ovr_050dfb_entry_0436): the original
// sums each good against its own per-carrier capacity and takes the ceiling of
// the total, so one carrier is only ever enough for a small shipment. Food,
// bombers, agents and carriers ride free — they need no carrier space at all.
//
// IB charged a flat ONE carrier per deal until #195, which made a shipment of a
// million troopers cost the same transport as a single jet; a capture has the
// original asking for twenty (docs/dev/bre-screens.md).
//
// The arithmetic is done in hundred-thousandths of a carrier so it stays in
// integers: every capacity below divides carrierScale exactly. The original adds
// 0.9999 and truncates rather than taking a true ceiling, so a total whose
// fraction lands within the last ten-thousandth comes out one carrier low;
// carrierRoundUp reproduces that exactly rather than rounding it away, because
// the point of a verified constant is to match.
func TradeDealCarriers(b TradeBasket) int {
	var units int64
	for _, g := range MarketGoods {
		if g.CarrierPer > 0 {
			units += int64(*g.Basket(&b)) * (carrierScale / int64(g.CarrierPer))
		}
	}
	units += int64(b.Gold) * (carrierScale / GoldPerCarrier)
	return int(carrierRoundUp(units))
}

// carrierRoundUp turns hundred-thousandths of a carrier into whole carriers the
// way the original does: add all but a ten-thousandth of one and truncate.
func carrierRoundUp(units int64) int64 {
	return (units + carrierScale - carrierScale/10_000) / carrierScale
}

// TradeOfferCost is what shipping a basket costs: the whole fee for a deal to
// another planet, and the per-day rate of a local one (TradeDealGoldPerDayBetween).
// BINARY-VERIFIED (BRE.OVR 0x0513e7, calculate_trade_offer_cost): the nine goods
// are summed against fixed weights, divided by five, and a flat base is added;
// the sysop's Trade Deal Costs ladder then scales the whole figure, and it is
// capped. An empty basket costs nothing — the original tests the weighted sum
// for zero before adding its base, so a deal with nothing in it is free rather
// than costing the base on its own.
//
// The weights are exact decimals here and Real48 approximations in the original
// (0.01 and 0.05 have no binary form), so on a very large basket the two can
// part company by a gold or two. Integers are the right answer for a treasury.
//
// A Protective Trade agreement is not applied here. The original divides by it
// in the local routine only (create_trade_offer 0x1f5b), which follows: the
// pact is between two realms on one planet, and a planet-crossing deal is not.
func (w *World) TradeOfferCost(b TradeBasket) int64 {
	var weighted int64
	for _, g := range MarketGoods {
		weighted += int64(*g.Basket(&b)) * int64(g.ShipWeight)
	}
	weighted += int64(b.Gold) * GoldShipWeight
	if weighted == 0 {
		return 0
	}
	cost := weighted/(shipWeightScale*TradeDealCostDivisor) + TradeDealGoldBase
	cost = w.Config.TradeCosts.TradeCostScaled(cost)
	if cost > MoneyCapMax {
		cost = MoneyCapMax
	}
	return cost
}

// SendIPTradeDeal ships goods to a named realm on another planet. It charges the
// flat fee, spends the carriers the basket needs, takes the goods off the sender
// and queues the shipment. There is no pending offer to withdraw. The shipment
// waits in InFlight for its receipt, so a lost packet gives the goods and the
// carriers back after LostForcesDays (IB's own, the original keeps no record).
func (w *World) SendIPTradeDeal(from *Empire, toBoard, toEmpire string, goods TradeBasket) error {
	if !w.Config.IBBS {
		return ErrNotInterBBSGame
	}
	if toBoard == "" || toBoard == w.Config.BoardID {
		return ErrTradeDealOwnPlanet
	}
	if toEmpire == "" {
		return ErrTradeDealNoRealm
	}
	if from.Protected() {
		return ErrInProtection
	}
	if goods.IsEmpty() {
		return ErrEmptyTradeDeal
	}
	if !empireHasBasket(from, goods) {
		return ErrCantAfford
	}
	need := TradeDealCarriers(goods)
	if !CanCarry(from, goods) {
		return ErrTradeNeedsCarrier
	}
	cost := w.TradeOfferCost(goods)
	// The fee is paid out of gold in hand AFTER the basket's own gold is set
	// aside, so a deal cannot be funded with the gold it is shipping.
	if from.Gold-int64(goods.Gold) < cost {
		return ErrCantAfford
	}
	subBasket(from, goods)
	from.Carriers -= need
	from.Gold -= cost
	w.NextAttackID++
	id := w.NextAttackID
	w.enqueueIPTradeDeal(toBoard, IPTradeDeal{
		ID:         id,
		FromBoard:  w.Config.BoardID,
		FromEmpire: from.Name,
		ToEmpire:   toEmpire,
		Goods:      goods,
		When:       StoredStamp(timeNow()),
	})
	w.sendOff(InFlightStrike{
		ID: id, Kind: SentDeal, TargetBoard: toBoard, TargetEmpire: toEmpire,
		LaunchedDay: w.GameDay, Owner: from.Owner, Realm: from.RealmID, Goods: &goods, Carriers: need,
		Paid: goldPaid(nil).add(from, cost),
	})
	return nil
}

func (w *World) enqueueIPTradeDeal(board string, d IPTradeDeal) {
	p := w.outboxFor(board)
	p.TradeDeals = append(p.TradeDeals, d)
}

// deliverIPTradeDeal hands an arriving shipment to the realm it names and
// returns the receipt that goes home to the sender. Nobody else hears of it: the
// original files a private report for each side and writes no news, and no .dat
// template carries a trade-deal news category. A realm that has died since the
// deal left keeps nothing, and the receipt says so; the sender then gets the
// goods back (applyTradeReceipt), which the original never does.
func (w *World) deliverIPTradeDeal(d IPTradeDeal) IPTradeReceipt {
	r := IPTradeReceipt{ID: d.ID, FromEmpire: d.FromEmpire, ToEmpire: d.ToEmpire, Goods: d.Goods}
	to := w.remoteTarget(d.ToEmpire)
	if to == nil {
		return r
	}
	if to.Protected() {
		r.Protected = true
		return r
	}
	w.addBasket(to, d.Goods)
	to.addEvent(say("{who} of {board} shipped you a trade deal: {goods}.",
		"who", d.FromEmpire, "board", d.FromBoard, "goods", describeBasket(d.Goods)))
	r.Delivered = true
	return r
}

// IPTradeReceipt tells the sender of an interplanetary trade deal whether it
// landed. The delivered case is the original's: resolve_received_trade_offer
// builds a "Trade Deal arrived at" report keyed to the sender and posts it home
// through append_report_record (BRE.OVR 0x048b31). The LOST case is IB's own —
// the original returns before building either report, so a deal to a dead realm
// looked to its sender like one still in transit.
type IPTradeReceipt struct {
	ID         int    `json:",omitempty"` // the deal's ID, echoed
	FromEmpire string // the sender, on the board the receipt is addressed to
	ToEmpire   string
	Goods      TradeBasket
	Delivered  bool // false: the goods were not taken, and come home
	// Protected says why: the realm is under protection. Without it, no living
	// realm of that name was there.
	Protected bool `json:",omitempty"`
}

// applyTradeReceipt files a returning receipt on its sender's recap. by is
// the board the shipment went to.
func (w *World) applyTradeReceipt(by answerer, r IPTradeReceipt) {
	sent, waiting := w.takeAnswered(by, r.ID, SentDeal)
	if !waiting {
		return
	}
	from := w.homeFor(sent.Owner, sent.Realm)
	if from == nil {
		return
	}
	if sent.late() {
		// Already given back by the lost-packet timer: crediting now would pay
		// twice (see applyTradeFill). A delivered deal now sits on both planets,
		// so the sender hears of it.
		if r.Delivered {
			from.addEvent(say("Word came late from {board}: your trade deal reached {who} after all.",
				"board", by.board, "who", r.ToEmpire))
			return
		}
		why := say("Word came late from {board}: your trade deal to {who} found no such realm there.",
			"board", by.board, "who", r.ToEmpire)
		if r.Protected {
			why = say("Word came late from {board}: your trade deal to {who} found the realm under protection.",
				"board", by.board, "who", r.ToEmpire)
		}
		from.addEvent(lines(why, w.turnedBack(from, sent)))
		return
	}
	if r.Delivered {
		// IB's own: the original never returns an interplanetary deal's carriers
		// (only send_trade_offer writes the field), while a local deal gets them
		// back on accept. IB treats the delivered receipt as that accept.
		from.Carriers += sent.Carriers
		from.addEvent(say("Your trade deal reached {who} of {board}: {goods}.",
			"who", r.ToEmpire, "board", by.board, "goods", describeBasket(r.Goods)))
		return
	}
	// IB's own: a local deal whose target is gone comes home (returnDeal), so
	// this one does too.
	if sent.Goods != nil {
		why := say("Your trade deal to {who} of {board} found no such realm there, and your trade fleet has brought the goods home.",
			"who", r.ToEmpire, "board", by.board)
		if r.Protected {
			why = say("Your trade deal to {who} of {board} found the realm under protection, and your trade fleet has brought the goods home.",
				"who", r.ToEmpire, "board", by.board)
		}
		from.addEvent(lines(why, w.turnedBack(from, sent)))
	}
}

// describeBasket lists a basket's contents for an event line, in the canonical
// good order and in the original's own tally shape (listIn), so a shipment
// reads the way the raid and battle reports read.
// Figures are SHORTENED, gold included: the original's arriving-deal line runs
// "They shipped 1000k Turrets and 188m Gold."
// (cap/20240527-134Pho_Lazarus_Public.cap), and its
// resolve_received_trade_offer reaches the same helper the score table uses.
// This is a shipment report, not one of the money screens that print a figure
// in full — BRE spells gold both ways and which applies is per screen.
func describeBasket(b TradeBasket) []Msg { return basketParts(b, short[int]) }

// basketParts is describeBasket with the figure shape left to the caller.
func basketParts(b TradeBasket, fig func(int) Arg) []Msg {
	parts := []Msg{}
	if b.Gold > 0 {
		parts = append(parts, say("{n} Gold", "n", fig(b.Gold)))
	}
	for _, g := range MarketGoods {
		if n := *g.Basket(&b); n > 0 {
			parts = append(parts, counted(g, fig(n)))
		}
	}
	return parts
}

// Describe is a basket's contents in the reader's language with every figure
// in full, for the screens that price or confirm a deal. Only the event lines
// shorten them (describeBasket).
func (b TradeBasket) Describe(lang string) string {
	return listIn(lang, nil, basketParts(b, comma[int]))
}

// Summary is a basket's contents in English, for the sysop panel.
func (b TradeBasket) Summary() string { return listIn("", nil, describeBasket(b)) }

// counted is g.Counted for a count already shaped as a figure (short, comma).
func counted(g *Good, n Arg) Msg {
	return Msg{T: g.Counted.one, P: g.Counted.many, N: "n", A: map[string]Arg{"n": n}}
}
