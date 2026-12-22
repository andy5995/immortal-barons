package menu

import (
	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/session"
)

// opshelp.go — the (?) Help browsers on the two InterPlanetary submenus.
//
// DELIBERATE DIVERGENCE. The original lists these ops and nothing else: the
// Terrorist Ops menu is nine numbered items and a Quit, the Special Operations
// menu eight and a Quit, both confirmed across the captures. Its parent
// InterPlanetary menu DOES carry a Help item, so dropping into either submenu
// is the one place the help key stops answering.
//
// IB adds one, in the shape the Attack Type menu already uses (showTopicHelp):
// a browser the reader stays inside, so nine ops can be read one after another
// without returning to the menu each time.
//
// The reason is that the ops are NOT interchangeable, whatever a stale comment
// in tree.go used to claim. Each lands on a different holding at its own rate,
// all binary-verified (TerrorOpLosses and applyTerrorOp), so choosing between
// them is a real decision and the menu gave the reader nothing to make it with.
//
// The prose is IB's own and the figures are IB's constants; nothing here is the
// original's text.

// terrorOpTopics documents the nine Terrorist Ops. The percentages are the
// bands in game.TerrorOpLosses, written as the reader sees them rather than as
// Base/Spread.
var terrorOpTopics = []attackTypeTopic{
	{name: "Send Spy", body: "Brings home a report on the target's land, gold, forces and morale, and files it in your Spy Database. The target loses nothing and is not told. The first spy who gets in ends the mission, so extra spies only raise the chance that one gets in."},
	{name: "Bomb Intelligence", body: "Destroys 2 to 4 percent of the target's agents. Its agents defend it against your operations and carry out its own."},
	{name: "Demoralize", body: "Lowers the target's military morale by one seventh. Morale affects how well its army attacks and defends."},
	{name: "Cause Dissensions", body: "Destroys 2 to 4 percent of the target's troopers."},
	{name: "Bomb AirBases", body: "Destroys 3 to 7 percent of the target's jets."},
	{name: "Stir Emigrations", body: "Drives out 4 to 10 percent of the target's people. Its people pay its taxes and eat its food."},
	{name: "Spread Propaganda", body: "Lowers the target's popular support by two parts in thirteen, about 15 percent."},
	{name: "Bomb Food Stores", body: "Destroys from 0 to 29 percent of the target's food. No other operation varies as much: one agent can take nothing and the next almost a third."},
	{name: "Sabotage HQ", body: "Sets the target's HeadQuarters back by 15 points of its 100. The HeadQuarters makes its tanks stronger, so this weakens every tank it has."},
}

// ipSpecialOpTopics documents the eight InterPlanetary Special Operations. All
// eight are built and resolve on the receiving board: the four bombing ops in
// applyPlanetOp, the three missiles in the arriving-missile resolver, and
// Send SpyGuy in the watcher path. An earlier draft of these topics called four
// of them "recorded but not yet built", copied from a stale comment in tree.go
// -- the captures show them landing and reporting.
var ipSpecialOpTopics = []attackTypeTopic{
	{name: "Bomb Food Market", op: game.OpBombFood, body: "Aimed at the target planet's food market, not at one realm: a run that lands burns a fifth to nearly all of the supply it holds. Two runs in three of any of the four bombing operations are driven off before they land and do nothing."},
	{name: "Bomb Trading Market", op: game.OpBombMarket, body: "Destroys a few percent of everything listed on the target planet's trading market; the gold owed to sellers is not touched. Worth nothing against a planet selling nothing, and it can be driven off before it lands."},
	{name: "Bomb Trade Routes", op: game.OpBombRoutes, body: "Aimed at the trade deals in transit across the target planet. A run that is not driven off still misses some deals, and takes a few percent of the goods, gold included, from each deal it hits."},
	{name: "Undermine Investments", op: game.OpUndermine, body: "Trims a few percent off every investment in the target planet's bank that is due within three days, principal and return alike. It can be driven off before it lands, and a planet holding no investments loses nothing."},
	{name: "Nuclear Assault", op: game.OpNuclear, body: "A nuclear missile at a realm on another planet. One of each missile per game day. The target's SDI may stop it, and so may a large turret force. An arriving strike ruins a wider swath than a neighbor's does."},
	{name: "Chemical Bombing", op: game.OpChemical, body: "A chemical missile at a realm on another planet. It kills population rather than ruining land. A large tank force may bring it down."},
	{name: "S3-Sabre", op: game.OpSabre, body: "A variable-return missile: what it destroys depends on a dial. A large trooper army may bring it down. It can backfire, which costs you nothing but opens new land for the realm you aimed at. Whether you are asked for that dial is a setting your sysop chooses."},
	{name: "Send SpyGuy", body: "Posts a watcher on another planet for a number of days you pay for. He gathers no intelligence; he reports the group attacks and Gooie Kablooies being readied against your planet, as planet news."},
}

func showTerrorOpHelp(s session.Session, w *ctx) Result {
	showTopicHelp(s, terrorOpTopics)
	return Stay
}

// showIPSpecialOpHelp leaves out the operations the sysop has switched off, as
// the menu does. One whose launches are spent for the day keeps its topic.
func showIPSpecialOpHelp(s session.Session, w *ctx) Result {
	var topics []attackTypeTopic
	for _, t := range ipSpecialOpTopics {
		if t.op == "" || w.World.SpecialOpDisabled(t.op) == nil {
			topics = append(topics, t)
		}
	}
	showTopicHelp(s, topics)
	return Stay
}
