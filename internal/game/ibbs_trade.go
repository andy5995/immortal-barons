package game

import (
	"errors"
	"slices"
)

// Interplanetary trading — IB's own, not the original's. BRE never let a baron
// touch another planet's market; this is what the feature looks like if the
// original had grown one.
//
// The shape follows from the transport rather than from taste. A buyer is
// looking at a market snapshot that arrived with the last packet, so by the time
// their order lands the listing may be gone, smaller, or repriced. An order is
// therefore a BID, not a purchase: the gold leaves the buyer's hands when the
// bid is sent, the far board fills it only if the listing still matches what the
// buyer was quoted, and either the goods or the gold comes home on the next
// packet. Nothing is created or destroyed in between — at every instant the
// value is in exactly one of three places (the buyer's escrow, the seller's
// proceeds, the returning packet), which is what makes a lost packet recoverable
// rather than a hole.

var (
	ErrIPTradingOff   = errors.New("Trading with other planets is turned off in this league.")
	ErrNotAllied      = errors.New("You may only trade with a planet your Coordinator has marked Allied.")
	ErrOwnPlanet      = errors.New("That is your own planet's market.")
	ErrBadTradeAmount = errors.New("Enter how many units to bid for.")
	ErrBadTradePrice  = errors.New("That listing's price is not valid.")
)

// RemoteListing is one row of another planet's market as this board last heard
// it. It is a SNAPSHOT and is expected to go stale — that staleness is the whole
// reason a bid can fail.
type RemoteListing struct {
	Realm string // the seller's realm on that planet
	Good  string
	Qty   int
	Price int // gold per unit
}

// IPTradeBid is a buy order travelling to another planet. Price is what the
// buyer was quoted, and the far board fills the bid only at that price — a
// seller who has since raised it is not made to honor the old one, and a buyer
// who would have paid more is not charged it.
type IPTradeBid struct {
	ID         int
	FromBoard  string
	FromOwner  string // the buyer's handle, so the answer reaches them
	FromEmpire string // and their realm name, for the seller's event
	Seller     string // the realm on the target planet whose listing this is
	Good       string
	Qty        int
	Price      int
}

// IPTradeFill is a bid's answer coming home: the goods if it filled, the gold
// back if it did not. Reason carries the seller-side wording so the buyer is
// told WHY rather than just handed their money back. It travels as a Msg, put
// into words on the buyer's board (#297); it was English text, under the key
// "Reason", until Protocol 4.
type IPTradeFill struct {
	ID     int
	Filled bool
	Good   string
	Qty    int
	Gold   int64 // the refund when Filled is false
	Reason *Msg  `json:"ReasonMsg,omitempty"`
}

// TradeBidCost is what a bid escrows: the quoted price for every unit asked for.
func TradeBidCost(qty, price int) int64 { return int64(qty) * int64(price) }

// SendTradeBid escrows the gold for a bid and queues it for the target planet.
// The bid is only offered to a planet the Coordinator has marked Allied — this
// is a favor between allies, not an open exchange.
func (w *World) SendTradeBid(e *Empire, targetBoard, seller, good string, qty, price int) (int, error) {
	if e.Protection > 0 {
		return 0, ErrInProtection
	}
	if !w.Config.IPTrading {
		return 0, ErrIPTradingOff
	}
	if targetBoard == "" || targetBoard == w.Config.BoardID {
		return 0, ErrOwnPlanet
	}
	if w.PlanetRelationWith(targetBoard) != PlanetAllied {
		return 0, ErrNotAllied
	}
	if qty <= 0 {
		return 0, ErrBadTradeAmount
	}
	// A price of 0 is a real listing — a giveaway between allies — and the local
	// market has always allowed one. Only a negative price is rejected, and that
	// can only arrive from a malformed snapshot packet, never from a seller here.
	if price < 0 {
		return 0, ErrBadTradePrice
	}
	cost := TradeBidCost(qty, price)
	if e.Gold < cost {
		return 0, ErrCantAfford
	}
	e.Gold -= cost
	w.NextAttackID++
	id := w.NextAttackID
	w.enqueueTradeBid(targetBoard, IPTradeBid{
		ID: id, FromBoard: w.Config.BoardID, FromOwner: e.Owner, FromEmpire: e.Name,
		Seller: seller, Good: good, Qty: qty, Price: price,
	})
	// The bid waits in the same list a strike does, so the lost-packet timer
	// (ReturnLostForces) covers it without a second mechanism.
	w.sendOff(InFlightStrike{
		ID: id, Kind: "trade", TargetBoard: targetBoard, TargetEmpire: seller,
		LaunchedDay: w.GameDay, Owner: e.Owner, Realm: e.RealmID,
		Gold: cost, Good: good, Qty: qty, Price: price,
	})
	return id, nil
}

// resolveRemoteTradeBid fills a bid against this board's market, or refuses it.
// It fills only what the buyer was quoted and only at that price: a listing that
// has shrunk fills partially, one that has repriced or gone fills not at all.
func (w *World) resolveRemoteTradeBid(b IPTradeBid) IPTradeFill {
	fill := IPTradeFill{ID: b.ID}
	// Through the former name too: a seller who renamed while the bid crossed
	// still holds the listing it was placed against, under its new key.
	seller := w.FindByNameOrFormer(b.Seller)
	realm := b.Seller
	if seller != nil {
		realm = seller.Name
	}
	have := w.MarketForSale(realm, b.Good)
	switch {
	// The standing is judged HERE and NOW, not as the buyer saw it when they
	// bid. An alliance broken while the bid was in transit closes this market to
	// them, the same way New Realm Protection is checked on an arriving strike
	// rather than at launch — a packet crossing takes days, and what a board owes
	// a stranger is decided by where things stand when the order lands.
	case !w.Config.IPTrading:
		fill.Reason = optMsg(say("{board} no longer trades with other planets.", "board", w.Config.BoardID))
	case w.PlanetRelationWith(b.FromBoard) != PlanetAllied:
		fill.Reason = optMsg(say("Our alliance with {board} has ended; the market is closed to you.", "board", b.FromBoard))
	case seller == nil || !seller.Alive:
		fill.Reason = optMsg(say("{who} is no longer on our planet.", "who", b.Seller))
	case have <= 0:
		fill.Reason = optMsg(say("{who} no longer offers {good}.", "who", b.Seller, "good", say(b.Good)))
	case w.MarketPrice(realm, b.Good) != b.Price:
		fill.Reason = optMsg(say("{who} has repriced its {good} since you were quoted.", "who", b.Seller, "good", say(b.Good)))
	}
	if fill.Reason != nil {
		fill.Gold = TradeBidCost(b.Qty, b.Price)
		return fill
	}
	// A shrunken listing sells what it still has; the rest of the gold goes back.
	qty := min(b.Qty, have)
	w.takeFromMarket(realm, b.Good, qty)
	paid := TradeBidCost(qty, b.Price)
	if w.MarketProceeds == nil {
		w.MarketProceeds = map[string]int64{}
	}
	w.MarketProceeds[realm] += paid
	// The seller is told privately and the planet is not: a market sale is
	// business between two realms, and putting every one on the news both fills
	// the paper on a trading planet and tells every rival what a realm is
	// stocking up on.
	seller.addEvent(say("{who} of {board} bought {n} {good} from your market for {gold} gold.",
		"who", b.FromEmpire, "board", b.FromBoard, "n", comma(qty), "good", say(b.Good), "gold", comma(paid)))
	fill.Filled = true
	fill.Good, fill.Qty = b.Good, qty
	fill.Gold = TradeBidCost(b.Qty-qty, b.Price) // the unfilled remainder
	if qty < b.Qty {
		fill.Reason = optMsg(say("{who} had only {n} left.", "who", b.Seller, "n", comma(qty)))
	}
	return fill
}

// applyTradeFill hands a returning bid's goods and any refund to the buyer.
func (w *World) applyTradeFill(from answerer, f IPTradeFill) {
	sent, waiting := w.takeAnswered(from, f.ID, "trade")
	if !waiting {
		// A duplicate packet, or one too late to match. Crediting now would pay
		// twice, which is the same trap the returning attack path guards
		// (applyAttackResult).
		return
	}
	e := w.homeFor(sent.Owner, sent.Realm)
	if e == nil {
		return
	}
	if f.Filled && f.Qty > 0 {
		if sent.late() {
			w.holdLateFill(e, sent, f)
		} else {
			w.deliverFill(e, LateFill{Board: sent.TargetBoard, Good: f.Good, Qty: f.Qty})
		}
	}
	// A bid given up had all its gold back then.
	if f.Gold > 0 && !sent.late() {
		w.creditGold(e, f.Gold, say("an unfilled interplanetary bid"))
	}
	if f.Reason != nil {
		e.addEvent(*f.Reason)
	}
	if !f.Filled {
		e.addEvent(say("Your bid on {board} was not filled; the gold is back in your treasury.", "board", sent.TargetBoard))
	}
}

// LateFill is goods bought on another planet whose gold came home before they
// did. Price is what was bid for each.
type LateFill struct {
	Board string
	Good  string
	Qty   int
	Price int
}

// Cost is what the goods were bought for.
func (l LateFill) Cost() int64 { return TradeBidCost(l.Qty, l.Price) }

// holdLateFill sets aside the goods of a bid filled after the lost-forces timer
// returned its gold. The seller was paid when it filled, so the buyer still
// owes for them, and is asked when there is somebody to ask. Handing them over
// unpaid would make every purchase free on a link slower than the timer. A
// giveaway owes nothing and is delivered at once.
func (w *World) holdLateFill(e *Empire, sent InFlightStrike, f IPTradeFill) {
	l := LateFill{Board: sent.TargetBoard, Good: f.Good, Qty: f.Qty, Price: sent.Price}
	if l.Cost() <= 0 {
		w.deliverFill(e, l)
		return
	}
	e.LateFills = append(e.LateFills, l)
	e.addEvent(say("Your bid on {board} was filled after its gold came back. {n} {good} are waiting for you, and {gold} gold is owed for them.",
		"board", l.Board, "n", comma(l.Qty), "good", say(l.Good), "gold", comma(l.Cost())))
}

// deliverFill hands over what a filled bid bought.
func (w *World) deliverFill(e *Empire, l LateFill) {
	w.giveGood(e, l.Good, l.Qty)
	e.addEvent(say("Your bid on {board} came home with {n} {good}.",
		"board", l.Board, "n", comma(l.Qty), "good", say(l.Good)))
}

// SettleLateFill answers for goods waiting in e.LateFills: paid for from gold in
// hand and handed over, or given up. l is the entry the player was shown; one
// that is no longer there was answered in another session, and nothing happens.
func (w *World) SettleLateFill(e *Empire, l LateFill, pay bool) error {
	i := slices.Index(e.LateFills, l)
	if i < 0 {
		return nil
	}
	if pay {
		if e.Gold < l.Cost() {
			return ErrCantAfford
		}
		e.Gold -= l.Cost()
		w.giveGood(e, l.Good, l.Qty)
	}
	e.LateFills = slices.Delete(e.LateFills, i, i+1)
	return nil
}

// ExportMarket is this board's market as the other planets should see it, for
// the snapshot that rides the scores packet. Only living human realms are
// listed: a computer baron's stock is not on offer across the league.
func (w *World) ExportMarket() []RemoteListing {
	var out []RemoteListing
	for _, l := range w.Market {
		if l.Qty <= 0 {
			continue
		}
		if e := w.FindByName(l.Realm); e == nil || !e.Alive || e.Owner == "" {
			continue
		}
		out = append(out, RemoteListing{Realm: l.Realm, Good: l.Good, Qty: l.Qty, Price: l.Price})
	}
	return out
}

// RemoteMarket is the last-known market of board, or nil when this board has
// heard nothing from it.
func (w *World) RemoteMarket(board string) []RemoteListing {
	for i := range w.RemoteBoards {
		if w.RemoteBoards[i].BoardID == board {
			return w.RemoteBoards[i].Market
		}
	}
	return nil
}

// AlliedMarketBoards are the planets a baron here may bid on: those the
// Coordinator has marked Allied, in roster order, whether or not this board has
// a market snapshot for them yet (an ally that has sent none is still an ally,
// and saying so beats hiding it).
func (w *World) AlliedMarketBoards() []string {
	var out []string
	for _, b := range w.RemoteBoards {
		if b.BoardID != w.Config.BoardID && !w.IsRelay(b.BoardID) && w.PlanetRelationWith(b.BoardID) == PlanetAllied {
			out = append(out, b.BoardID)
		}
	}
	return out
}
