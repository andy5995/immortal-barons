package menu

import (
	"fmt"
	"strings"
	"time"

	"github.com/andy5995/immortal-barons/internal/ansi"
	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/help"
	"github.com/andy5995/immortal-barons/internal/i18n"
)

// Menus holds every top-level and sub menu built by BuildMenus, so the
// outer game flow (gameflow.go) can drive them as turn-pipeline stages
// without re-parsing the tree.
type Menus struct {
	Spending       *Menu // the "Spending Menu" (formerly "buy")
	Sell           *Menu
	Bank           *Menu
	Attack         *Menu
	InterPlanetary *Menu
	IPSpecial      *Menu // the interplanetary "Special Operations" submenu
	IPTrading      *Menu // the interplanetary "Trade" submenu (InterPlanetary item 3)
	TerrorOps      *Menu
	Covert         *Menu
	Trading        *Menu
	Diplomacy      *Menu
	Messages       *Menu
	System         *Menu
	Game           *Menu
	Food           *Menu
	Prefs          *Menu // System > Preferences; exported so its layout is testable
}

// noBombingOps, noMissileOps and noAnnihilator are the sysop's three special-
// attack switches as menu gates. A disabled class leaves the menu rather than
// refusing at the prompt; byKey skips a hidden item, so the hotkey goes too.
//
// BINARY-VERIFIED reach (2026-08-23). Each byte has exactly TWO testers in the
// whole product — the Configuration Editor that sets it, and one menu that reads
// it: Gooie Kablooies (cfg+0x18a) in run_interbbs_menu, Bombing Ops (cfg+0x18b)
// and Missile Ops (cfg+0x18c) both in run_bombing_operations_menu, which is
// Special Operations. **Nothing local is gated by any of them** — these are
// inter-BBS switches about what may be sent to another board, exactly as
// game/reset.hlp words them. IB used to hide the local Attack menu's WMDs behind
// Missile Ops and Bomb Enemy Targets behind Bombing Ops; neither is BRE's, and
// both are gone.
func noBombingOps(w *ctx) bool { return !w.Config.BombingOps }
func noMissileOps(w *ctx) bool { return !w.Config.MissileOps }

// bombingOpsSpent hides the four bombing ops once the day's allowance is used,
// as well as when the sysop has turned them off. BINARY-VERIFIED: the Special
// Operations menu draws items 1-4 only while the realm's count (+0x27c) is
// below Maximum Bombing Operations Per Day (cfg+0x68), BRE.OVR ovr_029088
// +0xe3f..+0xe50, so a spent allowance leaves the menu rather than refusing on
// selection. IB keeps its own reading of a 0 limit as "no cap" (combat.go).
func bombingOpsSpent(w *ctx) bool {
	if noBombingOps(w) {
		return true
	}
	p := w.Player()
	return p != nil && !w.World.CanBombingOp(p)
}

// bombingOpHidden is bombingOpsSpent for one bombing op, which the sysop may
// also have switched off by itself (game.WeaponsOff).
func bombingOpHidden(op game.SpecialOp) func(*ctx) bool {
	return func(w *ctx) bool { return w.Config.WeaponsOff.Op(op) || bombingOpsSpent(w) }
}

// missileSpent hides a missile whose once-a-day launch has been used. The
// original drops the item from the menu rather than refusing it on selection
// (BRE.OVR 0x29f9c/0x29fd0/0x2a004 test the three flags while drawing), so a
// player sees at a glance what is still available this day. A missile the sysop
// has switched off by itself (game.WeaponsOff) is hidden too.
func missileSpent(op game.SpecialOp) func(*ctx) bool {
	return func(w *ctx) bool {
		if noMissileOps(w) || w.Config.WeaponsOff.Op(op) {
			return true
		}
		// No lock here: draw already runs the whole menu inside w.With, so taking
		// one deadlocks (it did, on TestInterPlanetarySpecialOpsMenu). Every other
		// Hidden predicate reads straight through for the same reason.
		p := w.Player()
		return p != nil && !w.World.CanSpecialOp(p, op)
	}
}

// sabreUnavailable hides the S3-Sabre when its launch is spent, as
// missileSpent does, and also when the sysop's Sabre Handling is None.
// BINARY-VERIFIED: the menu draws item 7 only when the realm's Sabre flag
// (+0x280) is clear AND the handling byte (cfg+0x3d9) is non-zero, BRE.OVR
// ovr_029088 +0xf78..+0xf8e. IB drew it and refused on selection until
// 2026-10-01.
func sabreUnavailable(w *ctx) bool {
	return missileSpent(game.OpSabre)(w) || w.Config.SabreHandling == game.SabreNone
}
func noAnnihilator(w *ctx) bool { return !w.Config.GooieKablooie }

// noIPTrading hides Trading when the league has turned it off. It is IB's own
// feature, so a league that wants the original's shape says so and the menu
// entry goes with it, hotkey included.
func noIPTrading(w *ctx) bool { return !w.Config.IPTrading }

// noLocalAttacks hides the ways of striking a baron on this board. With Local
// Attacks disabled BRE's Attack Menu collapses to the pirate and alliance
// entries, captured live in docs/dev/bre-screens.md ("Attack Menu (InterBBS,
// local attacks OFF)") — Regular, Nuclear, Chemical and Biological all go.
func noLocalAttacks(w *ctx) bool { return !w.LocalAttacksAllowed() }

// noLocalMissile hides a same-planet missile when local attacks are off or the
// sysop has switched that missile off.
func noLocalMissile(kind game.EffectKind) func(*ctx) bool {
	return func(w *ctx) bool { return noLocalAttacks(w) || w.Config.WeaponsOff.Strike(kind) }
}

// quitOnEnter makes Enter activate a menu's own '0' Quit item, so the prompt
// shows and selects "Quit" uniformly across submenus (#62). The Spending
// menu is the one exception: its Enter-to-exit stays gated behind the
// EnterExitsBuy preference (see buy.ExitOnEnter below), so it does not use
// this hook.
func quitOnEnter(m *Menu) func(*ctx) *Item {
	return func(g *ctx) *Item { return m.byKey('0', g) }
}

// The Spending and Sell accents are named because the trade-deal baskets wear
// them too: what you request is shopping, what you offer is selling.
const (
	spendingColor = ansi.FgBrightRed
	sellColor     = ansi.FgBrightGreen
)

// BuildMenus constructs the full BRE menu tree. Menus are created first,
// then wired, so submenus can reference each other (e.g. several menus
// offer "Visit Bank").
func BuildMenus() *Menus {
	buy := &Menu{Title: "Spending", Color: spendingColor, ExitOnEnter: true, Status: spendingStatus, Notice: spendingNotice, Width: 44}
	sell := &Menu{Title: "Sell", Color: sellColor}
	bank := &Menu{Title: "Goldie Luck's Bank", Color: ansi.FgBrightCyan, Columns: 2}
	// Width: BRE's captured Attack box is 23 columns and IB's content measures the
	// same, so the box fits it exactly (docs/dev/bre-screens.md).
	attack := &Menu{Title: "Attack", Color: ansi.FgBrightMagenta, ExitOnEnter: true, Width: 23}
	interplanetary := &Menu{Title: "InterPlanetary Operations", Color: ansi.FgBrightYellow, ExitOnEnter: true, Columns: 2}
	// Width: BRE's box is 32 columns (re-captured live 2026-08-17,
	// cap/covert-menu-20260817.cap), sized to its widest row. IB's same row runs
	// 34: the engine indents every menu item two columns, and IB comma-groups
	// figures BRE prints bare — a recorded divergence. So 34 follows BRE's rule,
	// sizing the box to its own content, where 32 would clip every priced row.
	covert := &Menu{Title: "Covert Operations", Color: ansi.FgBrightGreen, ExitOnEnter: true, Status: covertStatus, Width: 34}
	// One column and the red accent, both from the captures: the menu is eight
	// priced items in a 37-column box (docs/dev/bre-screens.md), and its accent
	// is in the red family with Spending and Trading, not the InterPlanetary
	// menu's yellow it had inherited. IB uses BRIGHT red where BRE uses plain
	// `31`, as those two do, for the contrast reason recorded there. Width 38,
	// one past BRE's 37, for the reason the covert menu is 34 against BRE's 32:
	// the engine indents every item two columns, and the default 62 is this
	// file's rule constant rather than a house width.
	ipSpecial := &Menu{Title: "Special Operations", Color: ansi.FgBrightRed, ExitOnEnter: true, Width: 38}
	// BRE's Terrorist Ops submenu (IP Operations item '2') shows 9 named
	// operations, each landing on its own holding (applyTerrorOp). Order,
	// labels and hotkeys match the binary-verified string table.
	// Width 23 from the capture (docs/dev/bre-screens.md): four rules, the title,
	// four more. Sized to its own content, as the original sizes every box — the
	// 62-column default is not a house width, it is this file's rule constant.
	// Red, with Special Operations and Spending: the accent table read off every
	// capture puts this menu in the red family, not the InterPlanetary menu's
	// yellow it had inherited (docs/dev/bre-screens.md). Bright red for the
	// contrast reason recorded there.
	terrorOps := &Menu{Title: "Terrorist Ops", Color: ansi.FgBrightRed, ExitOnEnter: true, Width: 23}
	// BRE draws IP Messages as a narrow single-column box (24 columns, measured
	// across every capture) rather than at the full menu width. A comment here
	// said 25 until the widths were swept.
	ipMessages := &Menu{Title: "IP Messages", Color: ansi.FgBrightCyan, ExitOnEnter: true, Width: 24}
	ipTrading := &Menu{Title: "Trading", Color: ansi.FgBrightYellow, ExitOnEnter: true, Header: tradingHeader}
	trading := &Menu{Title: "Trading", Color: ansi.FgBrightRed, ExitOnEnter: true}
	diplomacy := &Menu{Title: "Diplomacy", Color: ansi.FgBrightGreen}
	messages := &Menu{Title: "Messages", Color: ansi.FgBrightCyan}
	prefs := &Menu{Title: "Preferences", Color: ansi.FgBrightCyan}
	coord := &Menu{Title: "Coordinator", Color: ansi.FgBrightBlue}
	// Two columns, not BRE's three: several labels ("Configuration Editor",
	// "Specialize Industry") are already wide in English and grow when translated,
	// so a 3-column row overflows 80 cols. The wider 2-column cell fits them.
	// Width: sized to IB's own content, which is the rule BRE follows. Its own
	// captures are 69 and 75 because it lays this menu out in THREE columns and
	// its width tracks whichever items are showing; IB uses two, so it measures
	// 59 at its widest (57 once Specialize Industry is spent).
	system := &Menu{Title: "System", Color: ansi.FgBrightBlue, Columns: 2, Width: 59}
	food := &Menu{Title: "Chopper's Fair Market", Color: ansi.FgBrightCyan}

	// owned adapts a per-empire count into a menu column function, and price the
	// same for a good's current price. Both read the goods table, so the figure
	// shown is the figure the buy or sell charges (#30, #209).
	owned := func(f func(*game.Empire) int) func(*ctx) int {
		return func(w *ctx) int { return f(w.Player()) }
	}
	ownedGood := func(g *game.Good) func(*ctx) int {
		return owned(func(p *game.Empire) int { return *g.Count(p) })
	}
	price := func(g *game.Good) func(*ctx) int {
		return func(w *ctx) int { return w.UnitPrice(w.Player(), g) }
	}
	// sellPrice is the buy-back price shown on the Sell menu; game.UnitSellPrice
	// is the same rule the sell itself is paid at (agents are the exception — a
	// flat SellAgentPrice).
	sellPrice := func(g *game.Good) func(*ctx) int {
		return func(w *ctx) int { return game.UnitSellPrice(w.UnitPrice(w.Player(), g)) }
	}
	land := func(p *game.Empire) int { return p.Land }

	// BRE's own key order for this menu, which is not the table's: each item
	// names the row it buys and takes its label, price and count from it.
	buy.Items = []Item{
		{Key: '*', Label: "System Menu", Do: gotoMenu(system), Count: systemMenuCount},
		{Key: '1', Label: "Troopers", Price: price(game.Trooper), Owned: ownedGood(game.Trooper),
			Do: buyGood(game.Trooper)},
		{Key: '2', Label: "Jets", Price: price(game.Jet), Owned: ownedGood(game.Jet),
			Do: buyJets},
		{Key: '3', Label: "Turrets", Price: price(game.Turret), Owned: ownedGood(game.Turret),
			Do: buyGood(game.Turret)},
		{Key: '4', Label: "Bombers", Price: price(game.Bomber), Owned: ownedGood(game.Bomber),
			Do: buyGood(game.Bomber)},
		{Key: '5', Label: "HeadQuarters", Price: func(w *ctx) int { return w.HQPrice(w.Player()) }, Owned: owned(func(p *game.Empire) int { return p.HQ }), Do: buildHQ},
		{Key: '6', Label: "Regions", Price: func(w *ctx) int { return w.LandPrice(w.Player()) }, Owned: owned(land), Do: buyLand},
		{Key: '7', Label: "Covert Agents", Price: price(game.Agent), Owned: ownedGood(game.Agent),
			Do: buyGood(game.Agent)},
		{Key: '8', Label: "Tanks", Price: price(game.Tank), Owned: ownedGood(game.Tank),
			Do: buyGood(game.Tank)},
		{Key: '9', Label: "Carriers", Price: price(game.Carrier), Owned: ownedGood(game.Carrier),
			Do: buyCarriers},
		// IB's own: BRE cleans waste only at the maintenance prompt. Grayed with
		// no waste to clean; choosing it then says so.
		{Key: 'D', Label: "Decontaminate Waste", Price: func(w *ctx) int { return int(w.DecontaminatePrice(w.Player())) },
			Owned: owned(func(p *game.Empire) int { return p.Regions.Waste }), Do: decontaminateWaste,
			Dimmed: func(w *ctx) bool { return w.Player().Regions.Waste <= 0 }},
		{Key: 'S', Label: "Sell", Do: gotoMenu(sell)},
		{Key: 'V', Label: "Visit Bank", Do: gotoMenu(bank)},
		{Key: '?', Label: "Help", Do: helpBrowse},
		{Key: '0', Label: "Quit", Do: back},
	}

	sell.Items = []Item{
		{Key: 'B', Label: "Buy", Do: back},
		{Key: '1', Label: "Troopers", Price: sellPrice(game.Trooper), Owned: ownedGood(game.Trooper),
			Do: sellGood(game.Trooper)},
		{Key: '2', Label: "Jets", Price: sellPrice(game.Jet), Owned: ownedGood(game.Jet),
			Do: sellGood(game.Jet)},
		{Key: '3', Label: "Turrets", Price: sellPrice(game.Turret), Owned: ownedGood(game.Turret),
			Do: sellGood(game.Turret)},
		{Key: '4', Label: "Bombers", Price: sellPrice(game.Bomber), Owned: ownedGood(game.Bomber),
			Do: sellGood(game.Bomber)},
		{Key: '6', Label: "Regions", Price: func(w *ctx) int { return 0 }, Owned: owned(land), Do: sellLand},
		// The agent is the exception at both ends: a flat buy-back price, and its
		// own sell path rather than the table's.
		{Key: '7', Label: "Covert Agents", Price: func(w *ctx) int { return game.SellAgentPrice }, Owned: ownedGood(game.Agent),
			Do: sellUnit("Covert Agents", func(p *game.Empire) int { return p.Agents }, (*game.World).SellAgents)},
		{Key: '8', Label: "Tanks", Price: sellPrice(game.Tank), Owned: ownedGood(game.Tank),
			Do: sellGood(game.Tank)},
		{Key: '9', Label: "Carriers", Price: sellPrice(game.Carrier), Owned: ownedGood(game.Carrier),
			Do: sellGood(game.Carrier)},
		{Key: '0', Label: "Quit", Do: back},
	}
	sell.DefaultOnEnter = quitOnEnter(sell)

	bank.Items = []Item{
		{Key: 'C', Label: "Cash Relief / Loans", Do: cashRelief},
		{Key: 'D', Label: "Deposit Funds", Do: money("Deposit how many gold?", func(p *game.Empire) int64 { return p.Gold }, (*game.World).Deposit)},
		{Key: 'W', Label: "Withdraw Funds", Do: money("Withdraw how many gold?", func(p *game.Empire) int64 { return p.Bank }, (*game.World).Withdraw)},
		{Key: 'I', Label: "Investments", Do: investFunds},
		{Key: 'L', Label: "List Investments / Loans", Do: listInvestments},
		{Key: 'V', Label: "View Bank Rates", Do: bankRates},
		{Key: '0', Label: "Quit", Do: back},
	}
	bank.DefaultOnEnter = quitOnEnter(bank)
	bank.Chart = investChart
	bank.Status = func(w *ctx) string {
		p := w.Player()
		lang := playerLang(w)
		// Plain text: the menu footer highlights the figures itself. Through
		// i18n.T like every other status line — it was a bare Sprintf, so the one
		// line a player reads on every visit to the bank stayed English.
		return fmt.Sprintf(i18n.T(lang, "You have %s gold in hand and %s gold in the bank."),
			formatGold(p.Gold, lang), formatGold(p.Bank, lang))
	}

	// Everything that trades across planets, under the InterPlanetary menu's
	// item 3: the markets, the bids still out, and the one-way deal that used to
	// sit on that key by itself. A player looking to trade had to know that two
	// unrelated-looking items were the two halves of it.
	ipTrading.Items = []Item{
		{Key: '1', Label: "Send Trade Deal", Do: needsTurnPlayed(sendIPTradeDeal)},
		{Key: 'M', Label: "Markets", Do: ipMarkets},
		{Key: 'B', Label: "Bids Out", Do: ipPendingBids},
		{Key: 'D', Label: "Deals Out", Do: ipPendingDeals},
		{Key: 'V', Label: "Visit Bank", Do: gotoMenu(bank)},
		{Key: '0', Label: "Quit", Do: back},
	}
	ipTrading.DefaultOnEnter = quitOnEnter(ipTrading)

	attack.Items = []Item{
		{Key: 'R', Label: "Regular Attack", Do: regularAttack, Hidden: noLocalAttacks},
		{Key: 'N', Label: "Nuclear Attack", Do: nuclearAttack, Hidden: noLocalMissile(game.EffectNuclear)},
		{Key: 'C', Label: "Chemical Attack", Do: chemicalAttack, Hidden: noLocalMissile(game.EffectChemical)},
		{Key: 'B', Label: "Biological Attack", Do: biologicalAttack, Hidden: noLocalMissile(game.EffectBiological)},
		{Key: 'P', Label: "Attack Pirates", Do: attackPirates,
			// Hidden while under new-realm protection — a protected realm can't
			// raid — and on a board whose sysop has turned the pirates off.
			Hidden: func(w *ctx) bool { return !w.Config.Pirates || w.Player().Protected() }},
		{Key: 'A', Label: "Alliance Strength", Do: allianceStrength},
		{Key: 'V', Label: "Visit Bank", Do: gotoMenu(bank)},
		{Key: '0', Label: "Quit", Do: back},
	}
	attack.DefaultOnEnter = quitOnEnter(attack)

	// InterPlanetary Operations: BRE gathers the cross-planet actions on their
	// own menu, "only for InterBBS Games", reached by (9) on the opening menu
	// and shown as a turn step after the Spending menu (both gated on IBBS). The
	// gated access carries the whole node, so its items need no per-item Hidden.
	// BRE renders this menu in amber, not the magenta of the war menus; the (9)
	// opening-menu entry is tinted to match.
	// Order and
	// hotkeys match BRE.OVR's full InterPlanetary Operations string table
	// (#75); Gooie Kablooie Ops sits on its '9', as a later capture showed.
	// Send Message reuses the Messages menu's action; Special Operations opens
	// the separate
	// interplanetary Special Operations menu (BRE's cross-planet covert set, not
	// the local Covert menu).
	//
	// Send Trade Deal is the INTERPLANETARY deal, a separate mechanic from the
	// Trading menu's (#195); it ran the local action, against a realm on the
	// sender's own planet, until 2026-08-26.
	//
	// Five items refuse until the caller has begun a turn this entry — see
	// needsTurnPlayed for which, and for where the original gates each (#162).
	interplanetary.Items = []Item{
		{Key: '1', Label: "View IPScores", Do: interbbsScores},
		// BRE prices this item on the menu itself, and it is the only item here
		// that carries a figure. The rate quoted is for ONE agent, and a send
		// costs it once per agent (see World.TerrorOpGoldCost).
		{Key: '2', LabelFn: withPrice("Terrorist Ops", func(w *ctx) int64 {
			if p := w.Player(); p != nil {
				return w.TerrorOpGoldRate(p)
			}
			return 0
		}), Label: "Terrorist Ops", Do: terroristOps(terrorOps)},
		{Key: '3', Label: "Trade", Do: gotoMenu(ipTrading), Hidden: noIPTrading},
		{Key: '4', Label: "Create Group Attack", Do: needsTurnPlayed(createGroupAttack)},
		// Not wrapped in needsTurnPlayed: the table of forming parties is drawn
		// first and the gate is tested before the join itself (joinGroupAttack).
		{Key: '5', Label: "Join Group Attack", Do: joinGroupAttack, Count: formingGroupCount},
		{Key: '6', Label: "Indiv. Attack Force", Do: needsTurnPlayed(indivAttackForce)},
		{Key: '7', Label: "Send Message", Do: gotoMenu(ipMessages)},
		// Send SpyGuy is the one item here the two switches do not govern, so the
		// menu stays reachable even with both off.
		{Key: '8', Label: "Special Operations", Do: needsTurnPlayed(gotoMenu(ipSpecial))},
		{Key: '9', Label: "Gooie Kablooie Ops", Do: gooieKablooie, Hidden: noAnnihilator},
		// IB's own (#268), keyed past the original's nine: what other planets have
		// aimed at this one, counting down. The original has no such screen — its
		// warnings are news lines, frozen at the moment they were written.
		{Key: 'I', Label: "Incoming Attacks", Do: showIncoming, Count: incomingCount},
		// IB's own (#379): this planet's strikes in flight, group and individual,
		// until their results come home.
		{Key: 'W', Label: "Attacks Away", Do: showAttacksAway, Count: awayCount},
		{Key: 'A', Label: "SDI Program", Do: sdiProgram},
		{Key: 'D', Label: "Diplomacy List", Do: planetaryTreaties},
		{Key: 'S', Label: "Spy Database", Do: spyDatabase},
		{Key: 'T', Label: "Travel Times", Do: travelTimes},
		{Key: 'V', Label: "Visit Bank", Do: gotoMenu(bank)},
		{Key: '?', Label: "Help", Do: helpBrowse},
		{Key: '0', Label: "Quit", Do: back},
	}
	interplanetary.Status = goldStatus
	interplanetary.DefaultOnEnter = quitOnEnter(interplanetary)

	// IP Messages: BRE's interplanetary mail, addressed to planets rather than
	// to barons. Items, order and hotkeys are the original's.
	ipMessages.Items = []Item{
		{Key: '1', Label: "Single Planet", Do: ipMessageSingle},
		{Key: '2', Label: "Select Planets", Do: ipMessageSelect},
		{Key: '3', Label: "All Planets", Do: ipMessageAll},
		{Key: '4', Label: "Allied Planets", Do: ipMessageAllied},
		{Key: '5', Label: "Planet Coordinator", Do: ipMessageCoordinator},
		{Key: '0', Label: "Quit", Do: back},
	}
	ipMessages.DefaultOnEnter = quitOnEnter(ipMessages)

	// Order, numeric hotkeys, and per-op gold costs match BRE's live Covert
	// Operations menu (2026-07-21); costs are the balance.go Cost* constants
	// (#73). costOf shows a fixed gold price in the menu's cost column.
	costOf := func(n int) func(*ctx) int { return func(*ctx) int { return n } }
	// The eight operations come from covertRows, which carries each one's
	// game.CovertOp: the label IS the constant, so the screen cannot name an op
	// by a string of its own (#208). Their msgids are still the same English
	// text, so the .po catalogs are untouched.
	for _, row := range covertRows {
		covert.Items = append(covert.Items, Item{
			Key: row.Key, Label: string(row.Op), Price: costOf(row.Cost), Do: row.action(),
		})
	}
	covert.Items = append(covert.Items,
		Item{Key: '9', Label: "Expose Enemy Ops", Price: costOf(game.CostExposeEnemyOps), Do: exposeEnemyOps},
		// IB's own: BRE keeps no local spy results, so it has nowhere to read
		// them. The key is InterPlanetary Ops' for the same database.
		Item{Key: 'S', Label: "Spy Database", Do: spyDatabase},
		Item{Key: 'V', Label: "Visit Bank", Do: gotoMenu(bank)},
		Item{Key: '?', Label: "Help", Do: helpBrowse},
		Item{Key: '0', Label: "Quit", Do: back},
	)
	covert.DefaultOnEnter = quitOnEnter(covert)
	// BRE re-reads the agent count at the head of the covert menu's own loop
	// (enter_covert_operations_menu, BRE.OVR 0x0179db, testing the 32-bit count
	// at record +0x26f) and returns when it hits zero — so the operation that
	// spends the last agent closes the menu and the turn moves on. IB tested it
	// only on the way in, and went on drawing a menu that could do nothing but
	// refuse. The same wrapper serves BRE's System-menu entry, so this applies
	// there too.
	covert.ExitWhen = func(w *ctx) bool {
		p := w.Player()
		return p == nil || p.Agents < 1
	}

	// Interplanetary Special Operations: BRE's cross-planet covert menu — every
	// op targets an empire on another planet. The 8-item table at BRE.OVR 170011
	// is read by `run_bombing_operations_menu` (0x029EA9) alone, whose only caller
	// is the InterBBS menu, so the table belongs to THIS menu and to no other.
	// Labels, order and hotkeys are binary-verified: the menu draws Send SpyGuy
	// with key '8' (ovr_029088 +0xfb8). All eight are built: the four bombing ops
	// resolve in applyPlanetOp, the three missiles in the arriving-missile
	// resolver, and Send SpyGuy in the watcher path. This said only Send SpyGuy
	// was wired until 2026-09-08, long after the rest landed. ('?'/'0' are IB's menu convention; BRE exits via ESC/Q
	// with no listed items.) The original numbers them 1-8 with no Help item,
	// as the live capture draws it; IB adds one anyway (see opshelp.go), since
	// several of these are inert and nothing on the menu said which.
	// The four bombing ops carry their price on the menu, as the original prints
	// it (docs/dev/bre-screens.md) — a flat figure, so it can be quoted before a
	// target is named. The three missiles and Send SpyGuy show none and cannot:
	// a missile is priced off the target's last-known land and the SpyGuy off
	// the planet's, both of which the op quotes for itself once asked.
	ipSpecial.Items = []Item{
		{Key: '1', Label: "Bomb Food Market", Price: opPrice(game.OpBombFood), Do: ipSpecialOp(game.OpBombFood), Hidden: bombingOpHidden(game.OpBombFood)},
		{Key: '2', Label: "Bomb Trading Market", Price: opPrice(game.OpBombMarket), Do: ipSpecialOp(game.OpBombMarket), Hidden: bombingOpHidden(game.OpBombMarket)},
		{Key: '3', Label: "Bomb Trade Routes", Price: opPrice(game.OpBombRoutes), Do: ipSpecialOp(game.OpBombRoutes), Hidden: bombingOpHidden(game.OpBombRoutes)},
		{Key: '4', Label: "Undermine Investments", Price: opPrice(game.OpUndermine), Do: ipSpecialOp(game.OpUndermine), Hidden: bombingOpHidden(game.OpUndermine)},
		{Key: '5', Label: "Nuclear Assault", Do: ipSpecialOp(game.OpNuclear), Hidden: missileSpent(game.OpNuclear)},
		{Key: '6', Label: "Chemical Bombing", Do: ipSpecialOp(game.OpChemical), Hidden: missileSpent(game.OpChemical)},
		{Key: '7', Label: "S3-Sabre", Do: ipSpecialOp(game.OpSabre), Hidden: sabreUnavailable},
		{Key: '8', Label: "Send SpyGuy", Do: sendSpyGuy},
		{Key: '?', Label: "Help", Do: showIPSpecialOpHelp},
		{Key: '0', Label: "Quit", Do: back},
	}
	ipSpecial.Status = goldStatus
	ipSpecial.DefaultOnEnter = quitOnEnter(ipSpecial)

	// Terrorist Ops submenu: BRE's 9-item sub-menu under IP Operations item '2'.
	// Order, labels and hotkeys match the binary-verified string table.
	//
	// The ops are NOT interchangeable. A comment here said they shared one
	// effect -- "each agent destroys 1/7 of one random unit type", labels
	// cosmetic -- until 2026-09-08; TerrorOpLosses and applyTerrorOp give each
	// its own holding and its own band, all binary-verified, so the claim had
	// been wrong since that table landed.
	//
	// The original numbers them 1-9 with no Help item and IB adds one anyway
	// (see opshelp.go): the ops differ materially and the menu said nothing
	// about how.
	terrorOps.Items = []Item{
		{Key: '1', Label: "Send Spy", Do: terrorOp(game.TerrorOpSpy)},
		{Key: '2', Label: "Bomb Intelligence", Do: terrorOp(game.TerrorOpBombIntel)},
		{Key: '3', Label: "Demoralize", Do: terrorOp(game.TerrorOpDemoralize)},
		{Key: '4', Label: "Cause Dissensions", Do: terrorOp(game.TerrorOpDissensions)},
		{Key: '5', Label: "Bomb AirBases", Do: terrorOp(game.TerrorOpBombAirBases)},
		{Key: '6', Label: "Stir Emigrations", Do: terrorOp(game.TerrorOpEmigrations)},
		{Key: '7', Label: "Spread Propaganda", Do: terrorOp(game.TerrorOpPropaganda)},
		{Key: '8', Label: "Bomb Food Stores", Do: terrorOp(game.TerrorOpBombFood)},
		{Key: '9', Label: "Sabotage HQ", Do: terrorOp(game.TerrorOpSabotageHQ)},
		{Key: '?', Label: "Help", Do: showTerrorOpHelp},
		{Key: '0', Label: "Quit", Do: back},
	}
	terrorOps.DefaultOnEnter = quitOnEnter(terrorOps)
	// The menu is opened by terroristOps against one chosen baron, and closes
	// on the send that leaves nothing to send, as the original's loop does.
	terrorOps.ExitWhen = func(w *ctx) bool { return terrorAgentsLeft(w) < 1 }

	trading.Items = []Item{
		{Key: '1', Label: "Send Trade Deal", Do: sendTradeDeal},
		{Key: '2', Label: "Trading Market", Do: tradingMarket},
		{Key: 'V', Label: "Visit Bank", Do: gotoMenu(bank)},
		{Key: '0', Label: "Quit", Do: back},
	}
	trading.DefaultOnEnter = quitOnEnter(trading)

	// Treaty types are direct menu items, matching BRE's Diplomacy menu
	// layout (#68) instead of hiding behind a single "Modify Diplomacy"
	// item. Order and hotkeys match BRE.OVR's string table.
	// The pacts in the original's own menu order, each named by its row rather
	// than by a string typed here: the name is a save-file key, so a typo is a
	// treaty that silently stops applying (#207).
	diplomacy.Items = append(pactItems([]*game.Pact{
		game.TariffTradeAgreement,
		game.ProtectiveTrade,
		game.FreeTradeAgreement,
		game.TerroristPrevention,
		game.IntelligenceAlliance,
		game.TechnologyAgreement,
		game.FullDefenseAlliance,
	}), []Item{
		{Key: '8', Label: "Declaration Of War", Do: declareWar},
		{Key: '9', Label: "View Treaties", Do: viewDiplomacy},
		{Key: '?', Label: "Help", Do: helpBrowse},
		{Key: '0', Label: "Quit", Do: back},
	}...)
	diplomacy.DefaultOnEnter = quitOnEnter(diplomacy)

	messages.Items = []Item{
		{Key: 'R', Label: "Read Messages", Do: readMessages, Count: mailCount},
		{Key: 'S', Label: "Send Message", Do: sendMessage},
		// IB's own: the player's copies of what they sent.
		{Key: 'V', Label: "View Sent Messages", Do: viewSentMessages},
		// IB's own: the "since your last play" events, read ahead of Play. Read
		// here, they are not shown again when the turn starts.
		{Key: 'E', Label: "Event Log", Do: eventLog, Dimmed: noTurnEvents, Count: eventCount},
		// IB's own: the BBS Coordinator's standing notice to the planet.
		{Key: 'D', Label: "Directives from CO", Do: directivesMenu, Hidden: ibbsHidden},
		{Key: '0', Label: "Quit", Do: back},
	}
	messages.DefaultOnEnter = quitOnEnter(messages)

	// Item set and order mirror BRE's Preferences submenu (the three "Visit …
	// Menu" skip-toggles, then the four behavior toggles). The rest is IB's own: rows
	// 8 and 9, the 'L' language and 'T' time-zone pickers, 'N' and '?'.
	prefRows := []toggleRow{
		{Key: '1', Name: "Visit Covert Menu", Get: func(w *ctx) *bool { return &w.prefs().VisitCovert }},
		{Key: '2', Name: "Visit Trading Menu", Get: func(w *ctx) *bool { return &w.prefs().VisitTrading }},
		{Key: '3', Name: "Visit Message Menu", Get: func(w *ctx) *bool { return &w.prefs().VisitMessage }},
		{Key: '4', Name: "Use Enter To Exit BUY Menu", Get: func(w *ctx) *bool { return &w.prefs().EnterExitsBuy }},
		{Key: '5', Name: "Deposit gold at End of Turn", Get: func(w *ctx) *bool { return &w.prefs().DepositEndTurn }},
		{Key: '6', Name: "Auto-Pay Maintenance", Get: func(w *ctx) *bool { return &w.prefs().AutoPayMaint }},
		{Key: '7', Name: "Auto-Feed Empire", Get: func(w *ctx) *bool { return &w.prefs().AutoFeed }},
		{Key: '8', Name: "Show Waste Decon Prompt", Get: func(w *ctx) *bool { return &w.prefs().HideDeconPrompt }, Invert: true},
		{Key: '9', Name: "Auto-Pay Decon, % of Gold", Value: autoDeconValue, Step: func(w *ctx) { w.prefs().StepAutoDecon() }},
	}
	prefs.Items = append(toggleItems(prefRows, modPrefLabels), []Item{
		{Key: 'L', LabelFn: func(w *ctx) string {
			// playerLang, not the raw stored code: on a CP437 session it names the
			// language actually rendering (the CP437-safe fallback), and its
			// endonym is displayable — a stored "Русский" would only mojibake.
			return i18n.T(playerLang(w), "Language") + ": " + languageName(playerLang(w))
		}, Do: pickLanguage},
		// IB's own, and once spent it is gone for good — the way Specialize
		// Industry goes from the System menu. A realm still under New Realm
		// Protection sees it grayed rather than missing, so it can be found again
		// when protection ends; choosing it then says why it is refused.
		{Key: 'T', LabelFn: func(w *ctx) string {
			return i18n.T(playerLang(w), "Time Zone") + ": " + timeZoneName(playerLang(w), w.Player().TimeZone)
		}, Do: pickTimeZone},
		{Key: 'N', Label: "Change Realm Name", Do: changeRealmName,
			Hidden: func(w *ctx) bool { return w.Player().FormerName != "" },
			Dimmed: func(w *ctx) bool { return w.Player().Protected() }},
		{Key: '?', Label: "Help", Do: showPreferencesHelp},
		{Key: '0', Label: "Quit", Do: back},
	}...)
	// The mods in play add their own yes/no rows after the nine above; the
	// Language row and the rest of IB's own follow them.
	prefGroup := make([]string, len(prefRows))
	for i, r := range prefRows {
		prefGroup[i] = r.Name
	}
	prefs.Extra = func(g *ctx) []Item { return modPrefItems(g, prefGroup) }
	prefs.ExtraAt, prefs.Notice = len(prefRows), modPrefNotice
	prefs.DefaultOnEnter = quitOnEnter(prefs)

	// The Coordinator Menu belongs to the elected BBS Coordinator (see the
	// System menu gate below); it holds the planet-coordination functions.
	// BRE's own Coordinator Ops menu, from its handler (run_interbbs_operations_menu,
	// BRE.OVR 0x015e3a): four items keyed '1'-'4', dispatched by cmp al,'1'..'4',
	// drawn from the label offsets 0x00/0x11/0x22/0x37 in that order — Dismantle
	// Gooie, Modify Diplomacy, Global Recon Request, View Diplomacy. See
	// docs/dev/bre-screens.md, which has carried that table since the eight-
	// lettered-hotkey reading was corrected.
	//
	// Player List is IB's own, keyed past the original's four rather than
	// displacing one. IB numbered its three built items 1-3 until 2026-08-18,
	// which put every one of them on the original's key for its neighbor.
	coord.Items = []Item{
		{Key: '1', Label: "Dismantle Gooie", Do: dismantleAnnihilator,
			Hidden: noAnnihilator},
		{Key: '2', Label: "Modify Diplomacy", Do: diplomacyModification},
		{Key: '3', Label: "Global Recon Request", Do: globalReconRequest},
		{Key: '4', Label: "View Diplomacy", Do: planetaryTreaties},
		{Key: '5', Label: "Player List", Do: playerList},
		{Key: '0', Label: "Quit", Do: back},
	}
	coord.DefaultOnEnter = quitOnEnter(coord)

	// A Price column but no "# Owned" one: there is a single holding behind both
	// rows, so a column repeated the same figure twice. The original carries it in
	// the footer instead, beside the gold ("You have 37,505 gold and 1608 units of
	// food.", cap/121125-666H4H_Camembert_Public.cap), and its own market screen
	// has no Owned column at all — see foodMarketStatus.
	food.Items = []Item{
		{Key: 'B', Label: "Buy Food", Do: buyFoodMarket,
			Price: func(w *ctx) int { return w.FoodBuyPrice() }},
		{Key: 'S', Label: "Sell Food", Do: sellFoodMarket,
			Price: func(w *ctx) int { return w.FoodSellPrice() }},
		{Key: 'A', Label: "Visit Advisors", Do: visitAdvisors},
		{Key: 'V', Label: "Visit Bank", Do: gotoMenu(bank)},
		{Key: '0', Label: "Quit", Do: back},
	}
	food.Header = foodMarketSupply
	food.Status = foodMarketStatus
	food.DefaultOnEnter = quitOnEnter(food)

	system.Items = []Item{
		{Key: '#', Label: "Abdicate", Do: abdicate},
		{Key: 'X', Label: "End Protection", Do: endProtection,
			// Only relevant while the realm is still under new-realm protection.
			Hidden: func(w *ctx) bool { return w.Player().Protection <= 0 }},
		{Key: 'A', Label: "Visit Advisors", Do: visitAdvisors},
		// BRE lists Covert Operations here too, and hides it until the realm holds
		// an agent — the same gate as the per-turn covert step, and independent of
		// the Visit Covert Menu preference (captures show it listed with the
		// preference off). Verified in cap/: the item appears the moment agents go
		// 0 -> nonzero, in three separate sessions.
		{Key: 'C', Label: "Covert Operations", Do: gotoMenu(covert),
			Hidden: func(w *ctx) bool { return w.Player().Agents < 1 }},
		{Key: 'D', Label: "Diplomacy", Do: gotoMenu(diplomacy)},
		{Key: 'E', Label: "Empire Status", Do: empireStatus},
		{Key: 'F', Label: "Food Market", Do: gotoMenu(food)},
		{Key: 'G', Label: "Game Setup", Do: gameSetup},
		// BRE reserves 'I' on the System Menu for InterBBS Scores; About (an IB
		// addition) now lives in the Help browser, so the two don't collide (#17).
		{Key: 'I', Label: "InterBBS Scores", Do: interbbsScores, Hidden: ibbsHidden},
		{Key: 'M', Label: "Messages", Do: gotoMenu(messages), Count: messagesCount},
		// IB's own: the terror ops the rest of the planet ran or suffered (#384).
		{Key: 'O', Label: "Terrorist Ops", Do: terrorReports, Count: terrorReportCount, Hidden: ibbsHidden},
		{Key: 'P', Label: "Preferences", Do: gotoMenu(prefs)},
		{Key: 'R', Label: "Set Tax Rate", Do: setTaxRate},
		{Key: 'S', Label: "See Scores", Do: seeScores},
		{Key: 'T', Label: "Trading", Do: gotoMenu(trading)},
		{Key: 'V', Label: "Visit Bank", Do: gotoMenu(bank)},
		{Key: 'W', Label: "Write Macros", Do: writeMacros},
		{Key: '1', Label: "Set Industries", Do: setIndustries},
		{Key: '2', Label: "Show Instructions", Do: showInstructions},
		{Key: '3', Label: "Specialize Industry", Do: specializeIndustry,
			// Specializing is permanent, so hide the option once it's been done.
			Hidden: func(w *ctx) bool { return w.Player().Specialized != "" }},
		// BRE lists the Spy Database on the System Menu ('4') as well as on
		// InterPlanetary Ops ('S'), and only in an inter-BBS game. A local
		// game reaches IB's local reports from Covert Operations instead.
		{Key: '4', Label: "Spy Database", Do: spyDatabase, Hidden: ibbsHidden},
		{Key: '?', Label: "Help", Do: helpBrowse},
		// BRE: Coordinator Vote is '5', shown only in IBBS games and only once the
		// voter's new-realm protection ends — the guard at show_game_settings
		// +0x082f. The Coordinator Menu is '*' and appears only for the empire
		// currently elected Coordinator (most votes).
		//
		// The original contradicts itself here and IB copies both halves: the
		// turn-opening notice tells a protected realm to change its vote in this
		// menu, which is the one menu the same routine has just left the item out
		// of. Out of protection the item is there and the vote can change freely.
		{Key: '5', Label: "Coordinator Vote", Do: voteCoordinator,
			Hidden: func(w *ctx) bool { return ibbsHidden(w) || w.Player().Protection > 0 }},
		{Key: '*', Label: "Coordinator Menu", Do: gotoMenu(coord),
			Hidden: func(w *ctx) bool { return ibbsHidden(w) || w.BBSCoordinator() != w.Player() }},
		{Key: '0', Label: "Quit", Do: back},
	}
	system.DefaultOnEnter = quitOnEnter(system)

	gameMenu := &Menu{Title: "Entry", Color: ansi.FgBrightMagenta, Columns: 2}
	gameMenu.Items = []Item{
		{Key: '1', Label: "Play", Do: runTurn},
		// IB's own key (BRE: (2) See Status, (A) Game Instructions), to match
		// the System menu's. Status moved to (E) for the same reason.
		{Key: '2', Label: "Show Instructions", Do: showInstructions},
		{Key: '3', Label: "See Scores", Do: seeScores},
		{Key: '4', Label: "Today's News", Do: showBulletinToday},
		{Key: '5', Label: "Yesterday's News", Do: showBulletinYesterday},
		{Key: '6', Label: "Messages", Do: gotoMenu(messages), Count: messagesCount},
		{Key: '7', Label: "World Report", Do: showWorldReport, Hidden: ibbsHidden},
		{Key: '8', Label: "Game Bulletins", Do: gameBulletins},
		{Key: '9', Label: "InterPlanetary Ops", Do: gotoMenu(interplanetary), Hidden: ibbsHidden, Color: interplanetary.Color},
		// Also on the System menu, as Messages is. BRE has no Diplomacy item here
		// at all — it sits two menus in, under System — but a treaty is answered
		// between turns, like mail, so it belongs beside it on the way in (#70
		// took it out of the pre-turn flow; this is where it lands instead).
		{Key: 'D', Label: "Diplomacy", Do: gotoMenu(diplomacy)},
		{Key: 'E', Label: "Empire Status", Do: empireStatus}, // BRE: (2); see above
		// Also on the System menu, where BRE keeps it. Listed here as well because
		// a player wants the board's rules — turns per day, protection, how long
		// they may stay away — before starting a turn, not two menus in.
		{Key: 'G', Label: "Game Setup", Do: gameSetup},
		{Key: '?', Label: "Help", Do: helpBrowse}, // About lives inside Help now (#17)
		{Key: 'P', Label: "Preferences", Do: gotoMenu(prefs)},
		{Key: '0', Label: "Quit", Do: quit},
	}
	// Enter picks "Play" while turns remain, else "Quit" — mutually
	// exclusive defaults on the opening menu (#56/#57).
	gameMenu.DefaultOnEnter = func(w *ctx) *Item {
		key := byte('0')
		if p := w.Player(); p != nil && p.TurnsLeft > 0 {
			key = '1'
		}
		return gameMenu.byKey(rune(key), w)
	}
	gameMenu.Header = gameMenuStatus

	return &Menus{
		Spending:       buy,
		Sell:           sell,
		Bank:           bank,
		Attack:         attack,
		InterPlanetary: interplanetary,
		IPSpecial:      ipSpecial,
		IPTrading:      ipTrading,
		TerrorOps:      terrorOps,
		Covert:         covert,
		Trading:        trading,
		Diplomacy:      diplomacy,
		Messages:       messages,
		System:         system,
		Game:           gameMenu,
		Food:           food,
		Prefs:          prefs,
	}
}

// ibbsHidden hides interplanetary/inter-BBS menu items unless the game is
// configured for IBBS or league play.
func ibbsHidden(w *ctx) bool { return !w.Config.InterBBSEnabled() }

// spendingStatus is the Spending menu footer: gold on hand and turns left.
// It runs inside draw's world-lock section, so the reads need no separate
// locking. Like BRE, the count is the turns remaining AFTER the current one, so
// the last turn of the day reads 0 (Empire Status still shows the inclusive
// count). The Spending menu only renders during a turn, so TurnsLeft >= 1 here.
func spendingStatus(w *ctx) string {
	p := w.Player()
	lang := playerLang(w)
	turns := p.TurnsLeft - 1
	if turns == 1 {
		return fmt.Sprintf(i18n.T(lang, "You have %s gold and 1 turn."), formatGold(p.Gold, lang))
	}
	return fmt.Sprintf(i18n.T(lang, "You have %s gold and %d turns."), formatGold(p.Gold, lang), turns)
}

// spendingNotice reports, under the Spending menu's footer, gold the money cap
// cut off what was paid in at the start of this turn, and warns when the end of
// this turn or the start of the next looks set to overflow it too (see
// TurnStartOverflowAhead), while there is still time to spend or bank the
// difference. The loss is shown here rather than as news because it is the
// baron's own turn, not something that happened while they were away.
func spendingNotice(w *ctx, width int) string {
	p := w.Player()
	lang := playerLang(w)
	capGold := formatGold(w.World.MoneyCap(), lang)
	var b strings.Builder
	line := func(color, text string) {
		fmt.Fprintf(&b, "%s%s%s\n", color, help.Wrap(text, width), ansi.Reset)
	}
	if lost := p.TurnStartGoldLost; lost > 0 {
		line(ansi.FgBrightRed, fmt.Sprintf(
			i18n.T(lang, "Treasury full: %s gold paid in at the start of this turn was lost (the limit in hand is %s)."),
			formatGold(lost, lang), capGold))
	}
	if ahead := w.World.TurnStartOverflowAhead(p); ahead > 0 {
		// With the end-of-turn deposit on, a loss is left only when the bank has
		// no room, so banking more cannot help.
		msg := i18n.T(lang, "Warning: about %s gold will be lost by the start of next turn unless you spend or bank it.")
		if p.Prefs.DepositEndTurn {
			msg = i18n.T(lang, "Warning: about %s gold will be lost by the start of next turn unless you spend it. Your bank has no room for it.")
		}
		line(ansi.FgBrightYellow, fmt.Sprintf(msg, formatGold(ahead, lang)))
	}
	return b.String()
}

// covertStatus is the Covert Operations footer: gold on hand and agents held
// (BRE: "You have <gold> gold and <N> agents.").
// goldStatus is BRE's plainest footer, "You have N gold." — what the
// InterPlanetary and Special Operations menus carry.
func goldStatus(w *ctx) string {
	lang := playerLang(w)
	return fmt.Sprintf(i18n.T(lang, "You have %s gold."), formatGold(w.Player().Gold, lang))
}

func covertStatus(w *ctx) string {
	p := w.Player()
	return fmt.Sprintf(i18n.T(playerLang(w), "You have %s gold and %d agents."), formatGold(p.Gold, playerLang(w)), p.Agents)
}

// foodMarketSupply is today's planet-wide supply, drawn ABOVE the market's
// title rule as the original draws it (cap/121125-666H4H_Camembert_Public.cap),
// or "Unlimited" when the sysop has switched the limit off. It was joined to
// the footer below until the food holding moved there and the pair ran to 89
// columns; they are two lines in the original for the same reason.
func foodMarketSupply(w *ctx) string {
	lang := playerLang(w)
	if w.Config.FoodUnlimited {
		return i18n.T(lang, "Unlimited supply today.")
	}
	return fmt.Sprintf(i18n.T(lang, "%s units of food available today."), formatGold(w.FoodMarketSupply, lang))
}

// foodMarketStatus is what the caller holds — gold and food, in the original's
// own sentence. The food belongs here rather than in a "# Owned" column because
// one holding stands behind both menu rows, so a column printed it twice.
func foodMarketStatus(w *ctx) string {
	lang := playerLang(w)
	p := w.Player()
	return fmt.Sprintf(i18n.T(lang, "You have %s gold and %s units of food."),
		formatGold(p.Gold, lang), formatGold(p.Food, lang))
}

// gameMenuStatus is the block ABOVE the opening menu's title rule, where BRE
// puts it. The game day is deliberately absent — BRE does not show it there, and
// it used to sit in a footer under the menu.
//
// The build is named on its first line because the opening menu is the one
// screen a caller always comes back to: printing it once per session instead
// left every redraw after the first without it, which reads as the version
// coming and going.
//
// It reports World.StartedDate, the day the game actually began, NOT
// Config.GameStartDate: the latter is the date a sysop scheduled the game for
// and is empty on the common "start immediately" setup, which left the line
// blank on any default board. Before a scheduled start arrives it announces when
// the game begins instead.
func gameMenuStatus(w *ctx) string {
	lang := playerLang(w)
	facts := GameHeaderFacts(w.World)
	head := facts.Lines(lang)
	if facts.Pending == "" && facts.Started != "" {
		// Its own line: one row would run past 80 columns in German or Russian,
		// and the header is not wrapped.
		if clock := planetaryClock(game.Now(), w.Today, lang); clock != "" {
			head += "\n" + clock
		}
	}
	return head
}

// HeaderFacts is what the opening menu's header says about the game: the
// scheduled start while it is still ahead, otherwise the day the game began.
// Gathered under the world lock and put into words later, so a caller turned
// away before the opening menu is told it in whatever language the refusal
// speaks. The opening menu and every refusal render it through Lines, so the
// two cannot drift apart.
type HeaderFacts struct {
	Pending string // World.PendingStart
	Started string // World.StartedDate
}

// GameHeaderFacts gathers the header's facts. Call it under the world lock. A
// nil world, one that could not be read, has none, and its header is the
// version alone.
func GameHeaderFacts(w *game.World) HeaderFacts {
	if w == nil {
		return HeaderFacts{}
	}
	return HeaderFacts{Pending: w.PendingStart(), Started: w.StartedDate}
}

// Lines is the header's text: the build on the first line, then when the game
// begins or began. A game no maintenance has started yet has no second line.
func (f HeaderFacts) Lines(lang string) string {
	lines := []string{game.NameVersion()}
	switch {
	case f.Pending != "":
		lines = append(lines, fmt.Sprintf(i18n.T(lang, "The game begins %s."), f.Pending))
	case f.Started != "":
		lines = append(lines, fmt.Sprintf(i18n.T(lang, "Game started on %s"), f.Started))
	}
	return strings.Join(lines, "\n")
}

// boardMidnight is the moment the game day turns days from now: the door host's
// midnight, which is when the day turns. It reports false when the host's date
// has moved off the world's own (see planetaryClock), since the count of days
// would then start from the wrong one.
func boardMidnight(now time.Time, today string, days int) (time.Time, bool) {
	if today == "" || now.Format("2006-01-02") != today {
		return time.Time{}, false
	}
	return time.Date(now.Year(), now.Month(), now.Day()+days, 0, 0, 0, 0, now.Location()), true
}

// planetaryClock reports the door host's wall clock and how long is left of the
// game day, which turns at that host's local midnight — the player's only way of
// telling when turns refresh, since the boundary is the server's, not theirs.
//
// This one stays on the BOARD's clock whatever the reader picked in Preferences
// (#267), and only gains the zone marker. It is the one time on any screen whose
// point is the host's own midnight: rendered in UTC beside the countdown, the two
// halves no longer add up to a round hour, and the line stops explaining itself.
//
// It returns nothing when the host's date has moved off the world's own: a
// sysop's pinned -date, or a session held open across midnight, both leave the
// wall clock describing a day the world is not on, and a wrong countdown is
// worse than none.
func planetaryClock(now time.Time, today, lang string) string {
	midnight, ok := boardMidnight(now, today, 1)
	if !ok {
		return ""
	}
	left := midnight.Sub(now)
	return fmt.Sprintf(i18n.T(lang, "Planetary time: %s   New day in %s"),
		now.Format("15:04 MST"), fmt.Sprintf("%d:%02d", int(left.Hours()), int(left.Minutes())%60))
}
