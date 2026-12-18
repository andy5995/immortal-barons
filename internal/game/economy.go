package game

import (
	"errors"
	"math"
)

var (
	// One refusal for every site that runs out of gold. The covert and terror
	// menus carried the original's own two wordings until 2026-09-12; they were
	// collapsed into this because three near-identical refusals in two registers
	// read as three different systems talking.
	ErrCantAfford   = errors.New("You do not have enough gold for that.")
	ErrNoBank       = errors.New("You do not have that much in the bank.")
	ErrNoDebt       = errors.New("You do not owe that much.")
	ErrNoAgents     = errors.New("You have no agents for that operation.")
	ErrHQExists     = errors.New("Your HeadQuarters is already under construction or built.")
	ErrRegionCap    = errors.New("You have reached your region purchase limit for this turn.")
	ErrNoFoodSupply = errors.New("The food market is out of food for today.")
	ErrUnitCap      = errors.New("Your realm cannot hold that many.")
	ErrNoLand       = errors.New("No land is available at this time.")
)

// FoodBuyPrice is today's price to buy one unit of food, varying planet-wide
// within [FoodBuyPriceMin, 3×FoodBuyPriceMin] — BRE's [20,60] band (IB is
// BRE-native scale). Deterministic per game-day, so it holds for the whole day.
func (w *World) FoodBuyPrice() int {
	span := 2*FoodBuyPriceMin + 1 // range min .. 3×min
	return FoodBuyPriceMin + newDraw().num(w.GameDay).text("foodprice").roll(span)
}

// FoodSellPrice is today's price the market pays per unit sold: buy/3 (BRE's
// sell ≈ buy/3, band ~[7,20]).
func (w *World) FoodSellPrice() int { return w.FoodBuyPrice() / 3 }

// HQPrice is the gold it costs e to start a HeadQuarters right now. Unlike the
// unit prices, which walk around a fixed base, this climbs with the empire's
// lifetime turn count — the constants and the shape are BRE's (see balance.go).
// The jitter is keyed per empire and turn, like stepPrice, so the price a player
// is shown is the price they are charged.
//
// Gold is int64, so the sum is worked in it: base + per-turn x turns would pass
// 2^31 on a 32-bit build for a long-lived realm under a modded rate. The cap
// is held to what an int holds (Rules.Validate), so the result fits.
func (w *World) HQPrice(e *Empire) int {
	hq := w.rules().HQ
	price := hq.PriceBase + hq.PricePerTurn*int64(e.TurnsPlayed) + int64(w.priceJitter(e, "hq", int(hq.PriceJitter)))
	if cap := hq.PriceCap - int64(w.priceJitter(e, "hqcap", int(hq.PriceCapJitter))); price > cap {
		price = cap
	}
	return int(price)
}

// priceJitter is a deterministic draw in [0, n) for empire e this turn.
func (w *World) priceJitter(e *Empire, tag string, n int) int {
	return newDraw().num(w.GameDay).num(e.TurnsPlayed).text(tag).text(e.Name).roll(n)
}

// StartHQ begins HeadQuarters construction (HQBuildStart% the first turn); it
// then advances during daily play. Errors if already started/built or
// unaffordable.
func (w *World) StartHQ(e *Empire) error {
	if e.HQ > 0 {
		return ErrHQExists
	}
	price := int64(w.HQPrice(e))
	if e.Gold < price {
		return ErrCantAfford
	}
	e.Gold -= price
	e.HQ = w.rules().HQ.BuildStart
	return nil
}

// spend deducts gold for buying n units at unit cost, returning an error
// if the empire can't afford it. n <= 0 is a no-op.
func (e *Empire) spend(n, unit int) error {
	if n <= 0 {
		return nil
	}
	cost := goldCost(n, unit)
	if e.Gold < cost {
		return ErrCantAfford
	}
	e.Gold -= cost
	return nil
}

// regionCost is the gold cost of the next region when the empire already owns
// `owned` regions: RegionPriceBase + climb x (owned + 1/2). LandPrice,
// MaxAffordableRegions and BuyRegions all build on it.
//
// The climb is where the sysop's Region Cost Change setting lands, and it does
// NOT scale the price. BINARY-VERIFIED at BRE.OVR 0x3019C, which selects a value
// from config byte +0x185 (None 0, Low 15, Medium 35, High 55), multiplies it by
// a FLAG — one when the realm owns RegionCostSurchargeAt regions or more, zero
// below — and adds LandPerRegion:
//
//	climb = LandPerRegion + (owned >= 300 ? levelValue : 0)
//
// So the knob is a big-realm surcharge, inert until a realm passes 300 regions
// and then steep: at Medium the climb goes 33 -> 68, at High 33 -> 88. It also
// explains why live sampling put the climb at a flat 33 — every realm sampled
// was under the threshold, so the knob had not engaged.
//
// IB used to multiply the WHOLE price by a percentage of the level instead,
// which is the wrong shape and hits small realms the original never touches.
func (w *World) regionCost(e *Empire, owned int) int {
	climb := w.regionClimb(e, owned)
	// The half step is BRE's, not a rounding artefact: its price routine values
	// the next region at the MIDPOINT of the step it spans, so the figure moves
	// with the climb. (climb+1)/2 is that half rounded up, which reproduces both
	// live quotes exactly -- 33 -> 17 and 68 -> 34. See RegionPriceBase.
	return RegionPriceBase + owned*climb + (climb+1)/2
}

// regionClimb is the per-region price step at the given size — see regionCost.
//
// NEW REALM PROTECTION WAIVES THE SURCHARGE ENTIRELY, whatever the realm's
// size. BINARY-VERIFIED (BRE.OVR 0x3019C): the guard tests is_under_protection
// (056d:19b5) on the caller FIRST and zeroes the multiplier flag when it holds,
// only then comparing total_regions (056d:0ec6) against RegionCostSurchargeAt.
// Two gates, and IB modelled only the second.
//
// It is not a corner case. Protection is spent per TURN PLAYED, so a sysop who
// sets a long allowance — 130 turns in one captured league game against this
// install's 0 — leaves a realm shielded well past 300 regions, and the original
// sells it land at the un-surcharged climb the whole time. Confirmed by driving
// BRE with a staged realm (2026-09-08): 1,000 regions, Region Cost Change
// Medium, Protection Turns 0, and the Spending Menu quoted 68,934 = 934 + 1000
// x 68, the surcharged climb. The same fit against 65 purchase screens from a
// game with 130 protection turns matches 33 exactly and 68 not at all.
func (w *World) regionClimb(e *Empire, owned int) int {
	if owned < RegionCostSurchargeAt || e.Protection > 0 {
		return LandPerRegion
	}
	return LandPerRegion + w.Config.RegionCosts.RegionCostSurcharge()
}

// regionBuyLimit is the most regions e may still buy this turn, from the
// league's Max Purchasable Regions knob minus what e has already bought
// since the turn began (Empire.RegionsBoughtThisTurn, which is reset to 0 at
// the start of each turn). The cap is cumulative across every purchase made
// during the turn, not just the single transaction in front of the player —
// re-entering the Spending menu does not refresh it. A knob of 0 means
// unlimited.
func (w *World) regionBuyLimit(e *Empire) int {
	if w.Config.MaxRegions <= 0 {
		return 1 << 30
	}
	remaining := w.Config.MaxRegions - e.RegionsBoughtThisTurn
	if remaining < 0 {
		return 0
	}
	return remaining
}

// LandPrice is the current gold cost of the next region for empire e.
func (w *World) LandPrice(e *Empire) int {
	return w.regionCost(e, e.Land)
}

// MaxAffordableRegions is the most regions e can buy at the current rising
// price, also bounded by the Max Purchasable Regions cap and by the realm's
// own land allowance (LandAvailable), the three limits BuyRegions enforces.
// BRE's "You can afford N" is the same minimum (docs/dev/bre-screens.md,
// "Regions buy screen"). Because each successive region costs more (see
// BuyRegions), a simple gold/price divide overcounts — this sums the real
// climbing cost.
func (w *World) MaxAffordableRegions(e *Empire) int {
	limit := max(min(w.regionBuyLimit(e), e.LandAvailable), 0)
	var total int64
	for n := 0; ; n++ {
		if n >= limit {
			return n
		}
		cost := int64(w.regionCost(e, e.Land+n))
		if total+cost > e.Gold {
			return n
		}
		total += cost
	}
}

// BuyRegions buys n regions of the type pointed to by field (a pointer into
// e.Regions, e.g. &e.Regions.Coastal), using the same rising-price formula
// as before region types existed. All-or-nothing: either the whole
// purchase is affordable or nothing happens.
func (w *World) BuyRegions(e *Empire, field *int, n int) error {
	if n <= 0 {
		return nil
	}
	if n > w.regionBuyLimit(e) {
		return ErrRegionCap
	}
	if n > e.LandAvailable {
		return ErrNoLand // this realm's Daily Land Creation allowance is used up
	}
	var total int64
	for i := 0; i < n; i++ {
		total += int64(w.regionCost(e, e.Land+i))
	}
	if e.Gold < total {
		return ErrCantAfford // must afford the whole purchase
	}
	e.Gold -= total
	*field += n
	e.RegionsBoughtThisTurn += n
	e.LandAvailable -= n
	e.syncLand()
	return nil
}

// GrantRegions adds n regions to a specific field of e's mix and resyncs Land.
// It is the no-cost analogue of BuyRegions, for land AWARDED rather than bought:
// a winning attacker allocating the regions captured in a Regular Attack (#58).
// field must point into e.Regions (use the menu's regionField). Unlike a
// purchase it ignores the per-turn buy cap and gold.
func (w *World) GrantRegions(e *Empire, field *int, n int) {
	if n <= 0 {
		return
	}
	*field += n
	e.syncLand()
}

// ParkUntyped moves n regions that a won attack or a decontamination has just
// placed as Coastal into PendingRegions, the untyped pool the owner's region
// picker drains. The original puts such land straight into that pool (+0xBA);
// Attack and Decontaminate place it as Coastal because the AI keeps it that way,
// so a session with a player behind it parks it here in the same save.
func (w *World) ParkUntyped(e *Empire, n int) {
	if n <= 0 {
		return
	}
	e.Regions.Coastal -= n
	e.PendingRegions += n
	e.syncLand()
}

// BuyLand is a thin wrapper over BuyRegions that buys Coastal regions, kept
// for callers that don't care about region type.
func (w *World) BuyLand(e *Empire, n int) error {
	return w.BuyRegions(e, &e.Regions.Coastal, n)
}

// Food market prices (FoodBuyPrice / FoodSellPrice) live in balance.go: the
// market sells food to you for more than it pays to buy it back.

// BuyFoodMarket buys n units of food at today's FoodBuyPrice. Unless the sysop's
// Food Unlimited toggle is on, purchases draw from the shared planet-wide daily
// pool (FoodMarketSupply) and are clamped to what remains. This is the canonical
// way to buy food; the Spending Menu's "Buy Food" item routes here too.
func (w *World) BuyFoodMarket(e *Empire, n int) error {
	if n <= 0 {
		return nil
	}
	if !w.Config.FoodUnlimited {
		if w.FoodMarketSupply <= 0 {
			return ErrNoFoodSupply
		}
		if n > w.FoodMarketSupply {
			n = w.FoodMarketSupply // buy what's left today
		}
	}
	cost := goldCost(n, w.FoodBuyPrice())
	if e.Gold < cost {
		return ErrCantAfford
	}
	e.Gold -= cost
	e.Food += n
	if !w.Config.FoodUnlimited {
		w.FoodMarketSupply -= n
	}
	return nil
}

// SetTax sets e's tax rate, held inside the range a player may choose:
// 0 to Config.MaxTaxRate. The rate reaches population income every turn, so the
// bound belongs with the rule rather than with whichever prompt collected the
// number — the human path had been relying on its prompt to clamp.
//
// aiSetTax comes through here too, so a setting of 0 means nobody taxes rather
// than only the humans (#203). BRE caps nothing here, so the ceiling is IB's
// own and there is no reference behavior to copy.
func (w *World) SetTax(e *Empire, n int) {
	e.Tax = min(max(n, 0), w.Config.MaxTaxRate)
}

// SellFood sells n units of food at today's FoodSellPrice, clamped to what e
// owns. In limited mode the sold food goes back into the planet-wide pool.
func (w *World) SellFood(e *Empire, n int) error {
	if n <= 0 {
		return nil
	}
	if n > e.Food {
		n = e.Food
	}
	e.Food -= n
	w.creditGold(e, goldCost(n, w.FoodSellPrice()), say("a food sale"))
	if !w.Config.FoodUnlimited {
		w.FoodMarketSupply += n
	}
	return nil
}

// curPrice returns e's stored walk price for a unit, or the world base when the
// walk hasn't seeded it yet (stored==0: a fresh empire's first turn, or a save
// from before per-empire prices existed).
func curPrice(stored, base int) int {
	if stored <= 0 {
		return base
	}
	return stored
}

// Current per-turn buy prices for each unit: the empire's own stored walk value
// (World.stepPrices advances it once per turn), falling back to the world base
// until seeded. Both the Spending-menu display and the charge/sell paths call
// these, so shown == charged within a turn; each empire sees its own prices.
// Regions have no equivalent — their price rises with holdings (see regionCost)
// but takes no per-turn walk.
// UnitPrice is what one of g costs e right now: the realm's own stored walk
// value, falling back to the world base until seeded, and a good with a rule of
// its own (the covert agent) through that rule. One function over the table
// where there were six near-identical methods (#209).
func (w *World) UnitPrice(e *Empire, g *Good) int {
	switch {
	case g.Stored != nil:
		return curPrice(*g.Stored(&e.Prices), *g.Stored(&w.Prices))
	case g.Price != nil:
		return g.Price(w, e)
	}
	return 0
}

// AgentPrice is what a covert agent costs e right now. Agents take no walk: like
// the HeadQuarters price this climbs with the empire's lifetime turn count, but
// with no cap, so a long-lived realm pays steadily more to recruit (balance.go).
func (w *World) AgentPrice(e *Empire) int {
	return AgentPriceBase + AgentPricePerTurn*e.TurnsPlayed + w.priceJitter(e, "agent", AgentPriceJitter)
}

// midPrice is a band's center — the point BRE's walk reverts towards.
func midPrice(lo, hi int) int { return (lo + hi) / 2 }

// walkRoll is a deterministic draw in [0, n) for the k-th random number BRE's
// price walk needs for one unit this turn. Keyed per empire and turn (like
// priceJitter and riversFish) so the walk is reproducible and needs no shared RNG.
func (w *World) walkRoll(e *Empire, tag string, k, n int) int {
	return newDraw().num(w.GameDay).num(e.TurnsLeft).num(k).text(tag).text(e.Name).roll(n)
}

// stepPrice advances one stored per-empire price by one turn of BRE's walk (the
// exact shape is in balance.go). It is mean-reverting: the move away from the
// band's midpoint is divided by 1..PriceWalkDampMax while the move back is not,
// so a price wanders but keeps being pulled towards the middle. A zero `stored`
// seeds from the band floor the way BRE's own floor clamp does (fresh empire, or
// a save from before per-empire prices existed).
func (w *World) stepPrice(e *Empire, stored, lo, hi, step int, tag string) int {
	if stored <= 0 {
		stored = lo + w.walkRoll(e, tag, 0, PriceFloorJitter)
	}
	mid := midPrice(lo, hi)
	up, down := 1, 1
	if stored < mid {
		down = w.walkRoll(e, tag, 1, PriceWalkDampMax) + 1
	}
	if stored > mid {
		up = w.walkRoll(e, tag, 2, PriceWalkDampMax) + 1
	}
	stored += w.walkRoll(e, tag, 3, step) / up
	stored -= w.walkRoll(e, tag, 4, step) / down
	if stored < lo {
		stored = lo + w.walkRoll(e, tag, 5, PriceFloorJitter)
	}
	if stored > hi {
		stored = hi - w.walkRoll(e, tag, 6, PriceCeilJitter)
	}
	return stored
}

// stepPrices advances every per-empire unit price one walk step. Called once per
// turn from PlayTurn (after the turn's buys), so a price is stable during a turn
// (shown == charged) and drifts turn to turn, persisting across days via the save.
func (w *World) stepPrices(e *Empire) {
	// Each price is keyed by its own tag, so the order this walks the table in
	// does not reach the numbers (draw.go).
	for _, g := range MilitaryGoods {
		slot := g.Stored(&e.Prices)
		u := w.unit(g)
		*slot = w.stepPrice(e, *slot, u.PriceLo, u.PriceHi, u.PriceStep, g.WalkTag)
	}
}

// Buy buys n of g at its current price, and Sell sells n back. One pair over the
// table where there were twelve one-line methods, one per unit per direction
// (#209): the row carries the stock and the price, so a unit added to the table
// is buyable and sellable without a method of its own.
//
// A fighting unit is refused while the sysop's Buy Military is No. The rule sits
// here rather than only at the menu so the computer barons are held to it too.
func (w *World) Buy(e *Empire, g *Good, n int) error {
	if g.Military && w.Config.BuyMilitary == BuyNo {
		return ErrMilitaryNotForSale
	}
	return buyUnit(g.Count(e), n, w.UnitPrice(e, g), e)
}

func (w *World) Sell(e *Empire, g *Good, n int) error {
	return w.sellUnit(g.Count(e), n, w.UnitPrice(e, g), e)
}

// buyUnit buys n of a unit at its current price, the mirror of sellUnit: spend
// (which validates n and affordability), then credit the stock.
// MaxUnits is the most of one unit a realm can hold. A count is an int, 32 bits
// on the door builds, and adding past this wraps it negative: within reach in a
// long game, and in a couple of purchases under a mod that makes a unit cheap.
const MaxUnits = math.MaxInt32

// addUnits is a + n held at MaxUnits.
func addUnits(a, n int) int {
	if n > MaxUnits-a {
		return MaxUnits
	}
	return a + n
}

func buyUnit(stock *int, n, price int, e *Empire) error {
	if n > MaxUnits-*stock {
		return ErrUnitCap
	}
	if err := e.spend(n, price); err != nil {
		return err
	}
	*stock += n
	return nil
}

// BuildJetsWithCarriers spends what n jets alone would have cost on jets AND the
// carriers to lift them, so the purchase arrives able to fight instead of
// sitting grounded. The gold is fixed at the plain buy's price: the budget buys
// one carrier per whole flight (JetsPerCarrier jets plus its carrier) it covers,
// and the remainder goes on bare jets. Fewer jets than asked for, never more
// gold. IB's own — the original sells the two separately.
//
// The new jets always fit: the budget covered `carriers` whole flights, so what
// is left after paying for the carriers still buys at least carriers x
// JetsPerCarrier jets.
func (w *World) BuildJetsWithCarriers(e *Empire, n int) (jets, carriers int, err error) {
	jets, carriers = w.JetCarrierBundle(e, n)
	if n <= 0 || e.Gold < goldCost(n, w.UnitPrice(e, Jet)) {
		return 0, 0, ErrCantAfford
	}
	e.Gold -= goldCost(jets, w.UnitPrice(e, Jet)) + goldCost(carriers, w.UnitPrice(e, Carrier))
	e.Jets += jets
	e.Carriers += carriers
	return jets, carriers, nil
}

// JetCarrierBundle is what BuildJetsWithCarriers would buy for the price of n
// jets, without buying it — the buy screen quotes the exact counts before asking
// whether to take them. It charges nothing and changes nothing.
func (w *World) JetCarrierBundle(e *Empire, n int) (jets, carriers int) {
	jetPrice, carrierPrice := w.UnitPrice(e, Jet), w.UnitPrice(e, Carrier)
	budget := goldCost(n, jetPrice)
	flight := goldCost(JetsPerCarrier, jetPrice) + int64(carrierPrice)
	carriers = int(budget / flight)
	jets = UnitsAffordable(budget-goldCost(carriers, carrierPrice), jetPrice)
	return jets, carriers
}

func (w *World) RecruitAgents(e *Empire, n int) error {
	return buyUnit(&e.Agents, n, w.AgentPrice(e), e)
}

// sellUnit sells n of a unit back to the market for a third of its buy price
// (BRE's rate), clamped to what's owned (*stock).
func (w *World) sellUnit(stock *int, n, price int, e *Empire) error {
	if n <= 0 {
		return nil
	}
	if n > *stock {
		n = *stock
	}
	*stock -= n
	// PER UNIT, then times the quantity — the quoted price is what is paid, n
	// times (#204). BINARY-VERIFIED: sell_empire_assets (BRE.OVR 0x0166a9)
	// loads the unit's 32-bit price, divides it by 3 into a local at its very
	// first arithmetic (0x04c7-0x04db), and only at 0x0702 multiplies that local
	// by the quantity before adding it to gold. The same local is what item '7'
	// is overwritten with at a flat 100, which is IB's SellAgentPrice — so the
	// slot is the per-unit sell price beyond doubt.
	//
	// IB divided the whole sale instead until 2026-09-11, which paid a shade
	// MORE than the menu quoted and by more as the quantity grew.
	w.creditGold(e, goldCost(n, UnitSellPrice(price)), say("a unit sale"))
	return nil
}

// UnitSellPrice is the per-unit buy-back price: a third of the buy price,
// truncated, which is both what the Sell menu quotes and what the sale pays for
// each unit. See sellUnit for where the original's own division falls.
func UnitSellPrice(buy int) int { return buy / UnitSellPriceDivisor }

func (w *World) SellAgents(e *Empire, n int) error {
	// BRE sells agents at a flat SellAgentPrice, not buy/3 like other units.
	if n <= 0 {
		return nil
	}
	if n > e.Agents {
		n = e.Agents
	}
	e.Agents -= n
	w.creditGold(e, goldCost(n, SellAgentPrice), say("an agent sale"))
	return nil
}

// SellRegions returns regions of the type pointed to by field for half
// their current market price per region. n is clamped to *field.
func (w *World) SellRegions(e *Empire, field *int, n int) error {
	if n <= 0 {
		return nil
	}
	if n > *field {
		n = *field
	}
	for i := 0; i < n; i++ {
		*field--
		e.syncLand()
		w.creditGold(e, int64(w.LandPrice(e)/2), say("a region sale"))
	}
	return nil
}

// SellLand is a thin wrapper over SellRegions that sells Coastal regions,
// kept for callers that don't care about region type.
func (w *World) SellLand(e *Empire, n int) error {
	return w.SellRegions(e, &e.Regions.Coastal, n)
}

// DropRegions abandons n regions of the type pointed to by field. Unlike a
// sale, no gold is returned — BRE lets you drop regions, not sell them. n is
// clamped to *field.
func (w *World) DropRegions(e *Empire, field *int, n int) error {
	if n <= 0 {
		return nil
	}
	if n > *field {
		n = *field
	}
	*field -= n
	e.syncLand()
	return nil
}

func (w *World) Deposit(e *Empire, n int64) error {
	if n <= 0 {
		return nil
	}
	if e.Gold < n {
		return ErrCantAfford
	}
	// Don't consume gold that won't fit under the money cap — only bank as
	// much as there is room for.
	if room := w.MoneyCap() - e.Bank; n > room {
		n = room
	}
	if n <= 0 {
		return nil
	}
	e.Gold -= n
	e.Bank += n
	return nil
}

func (w *World) Withdraw(e *Empire, n int64) error {
	if n <= 0 {
		return nil
	}
	if e.Bank < n {
		return ErrNoBank
	}
	// Mirror Deposit: don't draw savings that won't fit under the money cap —
	// take only as much as there is room for in hand, and leave the rest banked.
	if room := w.MoneyCap() - e.Gold; n > room {
		n = room
	}
	if n <= 0 {
		return nil
	}
	e.Bank -= n
	e.Gold += n
	return nil
}

func (w *World) Repay(e *Empire, n int64) error {
	if n <= 0 {
		return nil
	}
	if n > e.Debt {
		return ErrNoDebt
	}
	if e.Gold < n {
		return ErrCantAfford
	}
	e.Gold -= n
	e.Debt -= n
	return nil
}
