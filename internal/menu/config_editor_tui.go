package menu

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/store"
)

// The tview Configuration Editor: the polished, tabbed form used when -reset
// runs on a real terminal. Fields are grouped into four tabs so the whole
// ruleset never overflows a screen (issue #7), with a fifth, Mods, on a
// stand-alone board; a ★ marks the league-ruleset
// fields (the inter-BBS ones, marked as BRE marks them). When stdin is
// not a terminal (piped -reset, CI) the caller falls back to the line-based
// runConfigEditor, which shares the same clamping/validation intent.

var configTabTitles = []string{"Game & Timing", "Economy", "Military", "Weapons", "Caps & Node"}

// star marks a label as a league-ruleset field; noStar pads the rest so labels
// line up whether or not they carry the mark.
const (
	star   = "★ "
	noStar = "  "
)

// footerKeys is the status bar under the editor. The star's legend is only
// included on a league board: a stand-alone one is never shown an inter-BBS
// field, so the star never appears and the legend would explain a mark that is
// not on screen.
func footerKeys(ibbs bool) string {
	last := "F6" // the Mods tab, which a league board does not get
	if ibbs {
		last = "F5"
	}
	keys := " F1–" + last + " / Ctrl-N,P: tabs · Tab/Shift-Tab: move · ↑↓ or click: change a choice · Ctrl-S: save · Esc: cancel"
	if ibbs {
		keys += " · ★ = inter-BBS option"
	}
	return keys
}

// mark prefixes a field label with BRE's star, which means "inter-BBS option"
// — a setting that does nothing on a stand-alone board. The set comes from the
// line editor's ibbsOnlyFields, matched by label, so the two editors cannot
// disagree about which fields carry it.
func mark(label string) string {
	// Prefix, not equality: these labels carry hints the line editor puts in its
	// prompt instead ("Max Group Attacks/Day (0=unlimited)"), so an exact match
	// silently missed half the set.
	for l := range ibbsOnlyLabels() {
		if strings.HasPrefix(label, l) {
			return star
		}
	}
	return noStar
}

// Built once at startup rather than memoised on first use: it reads only the
// static field tables, so there is nothing to defer and no shared state to
// write from whichever session gets there first.
var ibbsOnlyLabelSet = func() map[string]bool {
	m := map[string]bool{}
	for _, page := range configPages(true) {
		for _, f := range page.fields {
			if ibbsOnlyFields[f.n] {
				m[f.label] = true
			}
		}
	}
	return m
}()

func ibbsOnlyLabels() map[string]bool { return ibbsOnlyLabelSet }

// fieldBgColor darkens the input background; tview's default (ColorBlue) leaves
// white field text washed out (Andy's contrast note).
var fieldBgColor = tcell.NewHexColor(0x0d2b50)

// Per-field help shown in the bottom pane when a field is focused. The facts are
// BRE's (rates, caps, behavior); the wording is our own — BRE's help text is
// copyrighted, so it is paraphrased, not copied.
const (
	defaultHelp            = "Move with Tab / Shift-Tab; each field's help appears here."
	helpTurnsPerDay        = "How many turns each player may take per day."
	helpProtection         = "New-realm protection: turns a fresh empire cannot attack and cannot be attacked, giving newcomers time to get established."
	helpGameLength         = "Game days before this board's game ends. The realm with the most regions is crowned Planetary Master, every realm is removed, and a new game starts. 0 means the game never ends."
	helpIdleRemove         = "Days a realm may go unplayed before it is removed. A realm whose owner never played a turn is removed the next day, once the game is more than three days old. 0 never removes anything."
	helpStartDate          = "The date the game starts. Before it, players can join and read the instructions, but cannot play and no new day begins. Blank starts the game right away."
	helpJoinDate           = "New players may not join after this date. Blank leaves joining open."
	helpInitialLand        = "Extra regions each new realm may buy when it is created, on top of its first day's allowance."
	helpLandPerDay         = "Regions added each day to what each realm may buy."
	helpInterest           = "Bank interest over 10 days: 50 is 5% a day, and the maximum (200) is 20% a day. It is paid in equal parts at the end of each turn a player takes. High rates let banking dominate the game, so a value near the minimum keeps play balanced."
	helpStdInvest          = "The investment return over 10 days when Steady Investment Rate is on: 35 is 3.5% a day, and the maximum (100) is 10% a day. When Steady Investment Rate is off, the return drifts each day with how much is invested, and the bank pulls it back when it falls below half of this value or rises above one and a half times it."
	helpSteadyInvest       = "When on, the investment return stays fixed at the Standard Investment Rate instead of drifting each day with how much is invested."
	helpMaxTax             = "The highest tax rate a player is allowed to set."
	helpPlanetaryTax       = "The crown tax the Queen Royale takes from each turn's gold income, as a whole percent (default 5, maximum 20). The gold goes to the Queen's purse, which she refunds a share of to each baron at the start of their playing day."
	helpFoodUnlimited      = "When on, the food market never runs short — its daily supply is unlimited."
	helpFullBankStart      = "When on, a new realm starts with its savings full and the most allowed returning on each of the next 10 days, starting the day it is created. Those returns count as heavy investing, so the investment rate falls while new realms join, unless Steady Investment Rate is on."
	helpStartingRegions    = "How many regions a new realm is founded with (default 15, maximum 20,000). Its troopers, food and gold scale by the same factor, its people start just under the realm's capacity, and its land is split in the same proportions as the default 2 Agricultural, 5 Desert, 5 Mountain and 3 Coastal."
	helpBuyMilitary        = "Whether players may buy military units. Yes: they may buy them freely. No: they must build them with industry. Limited is not built yet and works like Yes."
	helpMaintCosts         = "Upkeep cost for regions and forces: High, Medium, Low, or None."
	helpTradeCosts         = "Cost of trade deals: High, Medium, Low, or None."
	helpRegionCosts        = "How fast the price of a region rises for a realm with 300 or more regions. Smaller realms and realms under protection are not affected. None removes the extra rise; it does not make regions free."
	helpAttackDamage       = "How much of its force each side loses before it breaks off a battle: High, Medium, or Low. It applies to attacks on this board and on other boards."
	helpAttackRewards      = "How large a share of a beaten realm's regions the winner takes: High, Medium, or Low. Only regions change hands."
	helpSabre              = "How S3-Sabre missiles sent to other boards are aimed. User Select: the player sets the dial. Random: a random dial for each launch. Constant: always the dial set below. None: the missile cannot be used."
	helpSabreDial          = "Which dial Constant handling fires (0-10). Ignored by the other modes."
	helpMaxLocalAttacks    = "The most attacks a player may make on this board in one day. Regular attacks, nuclear, chemical and biological attacks, and attacks on pirates all count. A player can still make only one per turn. 0 means no daily limit beyond that."
	helpMaxAttacks         = "The most Individual Attack Forces a player may send to other boards in one day. 0 means no limit. Attacks on this board are limited by Max Local Attacks instead."
	helpMaxGroupAttacks    = "The most group (interplanetary) attacks a player may create in one day. Joining one is not limited. 0 means no limit."
	helpMaxTerrorOps       = "The most terrorist operations a player may launch in one day. Each agent sent counts as one operation. 0 means no limit."
	helpMaxBombingOps      = "The most bombing operations a player may launch in one day. 0 means no limit."
	helpLostForcesDays     = "Game days to wait for a result from another board before giving up. Packets go missing; this stops an army being lost for good. Troops and agents come home, but gold spent on special operations does not. Interplanetary trade deals and bids wait the same number of days. Set it longer than the slowest round trip in the league."
	helpMinTravel          = "The least minutes a round trip to another board takes (default 0, no minimum; maximum 720). An attack and its result each take at least half of it. It counts from when the packet was sent, so one that has already spent its half in the mail does not wait. A packet is applied on the first planetary run after its time is up."
	helpWorldReportDelay   = "Game days before a battle is listed in the World Report, on screen and in the bulletin files (default 3, maximum 10). It keeps other planets from reading that a realm was just beaten and attacking it too. A planet's own news still reports its battles at once. 0 lists them at once."
	helpAttackCosts        = "How much gold an attack sent to another board costs to launch."
	helpTerrorCosts        = "How much gold terrorist operations cost to launch."
	helpNuclear            = "Whether players may fire nuclear missiles."
	helpChemical           = "Whether players may fire chemical missiles."
	helpMissileLeague      = " This covers missiles fired on this planet and at other planets. Sending one to another planet needs Missile Ops on too."
	helpBiological         = "Whether players may fire biological missiles. They reach only realms on the player's own planet."
	helpBombOp             = "Whether players may send this bombing operation to other boards. Bombing Ops must be on too."
	helpBombingOps         = "Whether players may send the four bombing operations to other boards: Bomb Food Market, Bomb Trading Market, Bomb Trade Routes and Undermine Investments. One that is off by itself stays off."
	helpLocalAttacks       = "Whether barons on this board may attack each other in a league game."
	helpLocalAttackScoring = "Whether winning a regular attack on a baron on this board earns score. The loser never loses score."
	helpDupeChecking       = "Whether a baron found playing on another board in the league is locked out here."
	helpMissileOps         = "Whether players may send nuclear, chemical and S3-Sabre missiles to other boards. A missile that is off by itself stays off. Attacks on this board are not affected."
	helpPirates            = "Whether there are pirates at all. Off, nobody is raided and Attack Pirates is gone."
	helpIPTrading          = "Whether barons may bid on an ALLIED planet's Trading Market. IB's own feature; the original has no such thing."
	helpGooieKablooie      = "Whether the Gooie Kablooie doomsday weapon may be built."
	helpMaxRegions         = "The most regions a player may buy in one turn. It does not limit how many regions a player may own. 0 means no limit."
	helpMaxPlayers         = "The most players on this board, 1 to 25. 0 means as many as the planet has room for (25)."
	helpBoardID            = "The name this board uses in inter-BBS packets. Set in bbs.cfg, which the game reads but never writes; shown here so you can see what it is running on."
	helpLeagueNumber       = "The number this league runs under, 1-999. A board playing in a league needs one: left at 0 it takes every league's packets as its own, and the inter-BBS runs refuse to start. Set in bbs.cfg."
	helpMinVersion         = "The game version every board in the league must run (blank for no requirement). A board below it has its packets refused."
	helpInboundDir         = "The game's own directory of packets from the other boards, waiting to be applied. Relative to the data directory unless you give a full path. Set in bbs.cfg."
	helpOutboundDir        = "The game's own directory of packets written for the other boards. Relative to the data directory unless you give a full path. Set in bbs.cfg."
	helpIdleTimeout        = "Disconnect a player after this many seconds with no keypress. The player is warned first. 0 never times out."
	helpIdleWarnings       = "How many times in a row a player may let the idle warning appear before pressing a key. After that, the next idle period disconnects without a warning."
)

// configTUI holds the tview app and the widget read-back closures. Each field's
// widget appends a binder that reads its current value (clamped/validated) back
// into a Config on Save, so collect() needs no per-field wiring at the call site
// and is testable without a live screen.
type configTUI struct {
	app       *tview.Application
	pages     *tview.Pages
	tabs      *tview.TextView
	titles    []string        // the tabs' titles, configTabTitles plus Mods off a league
	help      *tview.TextView // right-hand pane; shows the focused field's help
	forms     []*tview.Form
	root      tview.Primitive // the main layout, restored after a modal
	world     *game.World
	base      game.Config
	binders   []func(*game.Config)
	resetters []func() // restore each widget to its opening (default) value
	aligns    []rangeField
	cur       int
	saved     bool
	modalUp   bool // a confirm/error modal owns the screen; global keys stand down
}

// rangeField remembers an int field so alignRanges can right-align its [lo-hi]
// hint against the form's (fixed) input column once every field is known.
type rangeField struct {
	form  *tview.Form
	field *tview.InputField
	base  string // label without the range
	rng   string // "[lo-hi]"
}

// ConfigEditorTUI runs the tabbed Configuration Editor on the process's real
// terminal, returning whether the sysop saved. A screen-init failure (no usable
// terminal) is returned so the caller can fall back to the line editor.
func ConfigEditorTUI(w *game.World) (saved bool, err error) {
	t := newConfigTUI(w)
	screen, err := tcell.NewScreen()
	if err != nil {
		return false, err
	}
	t.app.SetScreen(screen)
	if err := t.app.SetRoot(rootLayout(t), true).EnableMouse(true).Run(); err != nil {
		return false, err
	}
	return t.saved, nil
}

func newConfigTUI(w *game.World) *configTUI {
	t := &configTUI{app: tview.NewApplication(), world: w, base: w.Config}
	c := w.Config
	// A stand-alone board is never asked the league settings (see
	// ibbsOnlyFields); -ibbs-reset is what turns them on.
	ibbs := c.IBBS

	costOpts := []string{"High", "Medium", "Low", "None"}
	costVals := []game.Level{game.High, game.Medium, game.Low, game.None}
	dmgOpts := []string{"High", "Medium", "Low"}
	dmgVals := []game.Level{game.High, game.Medium, game.Low}
	buyOpts := []string{"Yes", "No", "Limited"}
	buyVals := []game.BuyMode{game.BuyYes, game.BuyNo, game.BuyLimited}
	sabreVals := []game.SabreMode{game.SabreUserSelect, game.SabreNone, game.SabreRandom, game.SabreConstant}
	sabreOpts := make([]string, len(sabreVals))
	for i, v := range sabreVals {
		sabreOpts[i] = v.String()
	}

	timing := tview.NewForm()
	t.addInt(timing, "Turns per day", helpTurnsPerDay, c.TurnsPerDay, 1, game.MaxTurnsPerDay, func(c *game.Config, n int) { c.TurnsPerDay = n })
	t.addInt(timing, "Turns of Protection", helpProtection, c.ProtectionTurns, 0, game.MaxProtectionTurns, func(c *game.Config, n int) { c.ProtectionTurns = n })
	t.addInt(timing, "Game length (days, 0=endless)", helpGameLength, c.GameLength, 0, 100000, func(c *game.Config, n int) { c.GameLength = n })
	t.addInt(timing, "Remove idle realms (days, 0=never)", helpIdleRemove, c.IdleDaysRemove, 0, game.MaxIdleDaysRemove, func(c *game.Config, n int) { c.IdleDaysRemove = n })
	t.addDate(timing, "Game Start Date (YYYY-MM-DD)", helpStartDate, c.GameStartDate, func(c *game.Config, v string) { c.GameStartDate = v })
	t.addDate(timing, "Join Cutoff Date (YYYY-MM-DD)", helpJoinDate, c.JoinDate, func(c *game.Config, v string) { c.JoinDate = v })
	t.addBool(timing, "Pirates", helpPirates, c.Pirates, func(c *game.Config, b bool) { c.Pirates = b })

	econ := tview.NewForm()
	t.addInt(econ, "Initial Market Land", helpInitialLand, c.InitialMarketLand, 0, game.MaxInitialMarketLand, func(c *game.Config, n int) { c.InitialMarketLand = n })
	t.addInt(econ, "Land Created / Day", helpLandPerDay, c.LandPerDay, 0, game.MaxLandPerDay, func(c *game.Config, n int) { c.LandPerDay = n })
	t.addInt(econ, "Interest Rate", helpInterest, c.InterestRate, game.MinBankInterest, game.MaxBankInterest, func(c *game.Config, n int) { c.InterestRate = n })
	t.addInt(econ, "Standard Investment Rate", helpStdInvest, c.StdInvestRate, game.MinStdInvestRate, game.MaxStdInvestRate, func(c *game.Config, n int) { c.StdInvestRate = n })
	t.addBool(econ, "Steady Investment Rate", helpSteadyInvest, c.SteadyInvest, func(c *game.Config, b bool) { c.SteadyInvest = b })
	t.addInt(econ, "Max Tax Rate", helpMaxTax, c.MaxTaxRate, 0, game.MaxPlayerTaxRate, func(c *game.Config, n int) { c.MaxTaxRate = n })
	t.addInt(econ, "Planetary Tax Rate (%)", helpPlanetaryTax, c.PlanetaryTaxRate, 0, game.MaxPlanetaryTaxRate, func(c *game.Config, n int) { c.PlanetaryTaxRate = n })
	t.addBool(econ, "Food Unlimited", helpFoodUnlimited, c.FoodUnlimited, func(c *game.Config, b bool) { c.FoodUnlimited = b })
	t.addBool(econ, "Full Bank Start", helpFullBankStart, c.FullBankStart, func(c *game.Config, b bool) { c.FullBankStart = b })
	t.addInt(econ, "Starting Regions", helpStartingRegions, c.StartingRegions, game.StartRegions, game.MaxStartingRegions, func(c *game.Config, n int) { c.StartingRegions = n })

	mil := tview.NewForm()
	addChoice(t, mil, "Buy Military", helpBuyMilitary, buyOpts, buyVals, c.BuyMilitary, func(c *game.Config, v game.BuyMode) { c.BuyMilitary = v })
	addChoice(t, mil, "Maintenance Costs", helpMaintCosts, costOpts, costVals, c.MaintCosts, func(c *game.Config, v game.Level) { c.MaintCosts = v })
	addChoice(t, mil, "Trade Deal Costs", helpTradeCosts, costOpts, costVals, c.TradeCosts, func(c *game.Config, v game.Level) { c.TradeCosts = v })
	addChoice(t, mil, "Region Costs", helpRegionCosts, costOpts, costVals, c.RegionCosts, func(c *game.Config, v game.Level) { c.RegionCosts = v })
	addChoice(t, mil, "Attack Damage", helpAttackDamage, dmgOpts, dmgVals, c.AttackDamage, func(c *game.Config, v game.Level) { c.AttackDamage = v })
	addChoice(t, mil, "Attack Rewards", helpAttackRewards, dmgOpts, dmgVals, c.AttackRewards, func(c *game.Config, v game.Level) { c.AttackRewards = v })
	if ibbs {
		t.addInt(mil, "Max Individual Attacks/Day (0=unlimited)", helpMaxAttacks, c.MaxIndividualAttacks, 0, 100, func(c *game.Config, n int) { c.MaxIndividualAttacks = n })
		t.addInt(mil, "Max Group Attacks/Day (0=unlimited)", helpMaxGroupAttacks, c.MaxGroupAttacks, 0, 100, func(c *game.Config, n int) { c.MaxGroupAttacks = n })
		t.addInt(mil, "Max Terrorist Ops/Day (0=unlimited)", helpMaxTerrorOps, c.MaxTerrorOps, 0, 100, func(c *game.Config, n int) { c.MaxTerrorOps = n })
		t.addInt(mil, "Max Bombing Ops/Day (0=unlimited)", helpMaxBombingOps, c.MaxBombingOps, 0, 100, func(c *game.Config, n int) { c.MaxBombingOps = n })
	}
	if ibbs {
		addChoice(t, mil, "Attack Costs", helpAttackCosts, costOpts, costVals, c.AttackCosts, func(c *game.Config, v game.Level) { c.AttackCosts = v })
		addChoice(t, mil, "Terrorism Costs", helpTerrorCosts, costOpts, costVals, c.TerrorCosts, func(c *game.Config, v game.Level) { c.TerrorCosts = v })
	}
	t.addInt(mil, "Max Local Attacks/Day (0=unlimited)", helpMaxLocalAttacks, c.MaxLocalAttacks, 0, 100, func(c *game.Config, n int) { c.MaxLocalAttacks = n })
	if ibbs {
		t.addBool(mil, "Local Attacks", helpLocalAttacks, c.LocalAttacks, func(c *game.Config, b bool) { c.LocalAttacks = b })
		t.addBool(mil, "Local Attack Scoring", helpLocalAttackScoring, c.LocalAttackScoring, func(c *game.Config, b bool) { c.LocalAttackScoring = b })
		t.addBool(mil, "Allow IP Allies to Trade at Market", helpIPTrading, c.IPTrading, func(c *game.Config, b bool) { c.IPTrading = b })
	}

	weapons := tview.NewForm()
	missileNote := ""
	if ibbs {
		missileNote = helpMissileLeague
	}
	t.addWeapon(weapons, "Nuclear Missiles", helpNuclear+missileNote, func(o *game.WeaponsOff) *bool { return &o.Nuclear })
	t.addWeapon(weapons, "Chemical Missiles", helpChemical+missileNote, func(o *game.WeaponsOff) *bool { return &o.Chemical })
	t.addWeapon(weapons, "Biological Missiles", helpBiological, func(o *game.WeaponsOff) *bool { return &o.Biological })
	if ibbs {
		t.addBool(weapons, "Missile Ops", helpMissileOps, c.MissileOps, func(c *game.Config, b bool) { c.MissileOps = b })
		addChoice(t, weapons, "S3-Sabre Handling", helpSabre, sabreOpts, sabreVals, c.SabreHandling, func(c *game.Config, v game.SabreMode) { c.SabreHandling = v })
		t.addInt(weapons, "S3-Sabre Constant Dial", helpSabreDial, c.SabreConstantDial, game.SabreDialMin, game.SabreDialMax, func(c *game.Config, n int) { c.SabreConstantDial = n })
		t.addBool(weapons, "Bombing Ops", helpBombingOps, c.BombingOps, func(c *game.Config, b bool) { c.BombingOps = b })
		t.addWeapon(weapons, "Bomb Food Market", helpBombOp, func(o *game.WeaponsOff) *bool { return &o.BombFood })
		t.addWeapon(weapons, "Bomb Trading Market", helpBombOp, func(o *game.WeaponsOff) *bool { return &o.BombMarket })
		t.addWeapon(weapons, "Bomb Trade Routes", helpBombOp, func(o *game.WeaponsOff) *bool { return &o.BombRoutes })
		t.addWeapon(weapons, "Undermine Investments", helpBombOp, func(o *game.WeaponsOff) *bool { return &o.Undermine })
		t.addBool(weapons, "Gooie Kablooies", helpGooieKablooie, c.GooieKablooie, func(c *game.Config, b bool) { c.GooieKablooie = b })
	}

	caps := tview.NewForm()
	t.addInt(caps, "Max Purchasable Regions", helpMaxRegions, c.MaxRegions, 0, game.MaxPurchasableRegions, func(c *game.Config, n int) { c.MaxRegions = n })
	t.addInt(caps, "Max Players Per BBS (0=unlimited)", helpMaxPlayers, c.MaxPlayers, 0, game.MaxPlayersPerBoard, func(c *game.Config, n int) { c.MaxPlayers = n })
	if ibbs {
		t.addStatic(caps, 16, "Board ID", helpBoardID, c.BoardID)
		t.addText(caps, 47, "Required Version", helpMinVersion, c.MinBoardVersion, func(c *game.Config, v string) {
			c.MinBoardVersion = strings.TrimPrefix(strings.TrimSpace(v), "v")
		})
		t.addStatic(caps, 16, "League Number", helpLeagueNumber, strconv.Itoa(c.LeagueNumber))
		t.addStatic(caps, 40, "GameInbound", helpInboundDir, c.InboundDir)
		t.addStatic(caps, 40, "GameOutbound", helpOutboundDir, c.OutboundDir)
		t.addBool(caps, "Dupe Checking", helpDupeChecking, c.DupeChecking, func(c *game.Config, b bool) { c.DupeChecking = b })
		t.addInt(caps, "Days before lost forces return", helpLostForcesDays, c.LostForcesDays, game.MinLostForcesDays, game.MaxLostForcesDays, func(c *game.Config, n int) { c.LostForcesDays = n })
		t.addInt(caps, "Minimum travel time (min, 0=none)", helpMinTravel, c.MinTravelMinutes, 0, game.MaxTravelMinutes, func(c *game.Config, n int) { c.MinTravelMinutes = n })
		t.addInt(caps, "World Report delay (0=none)", helpWorldReportDelay, c.WorldReportDelay, 0, game.MaxWorldReportDelay, func(c *game.Config, n int) { c.WorldReportDelay = n })
	}
	t.addInt(caps, "Idle timeout (sec, 0=never)", helpIdleTimeout, c.IdleTimeoutSecs, 0, 86400, func(c *game.Config, n int) { c.IdleTimeoutSecs = n })
	t.addInt(caps, "Idle warnings before boot", helpIdleWarnings, c.MaxIdleWarnings, 1, 100, func(c *game.Config, n int) { c.MaxIdleWarnings = n })

	t.forms = []*tview.Form{timing, econ, mil, weapons, caps}
	t.titles = slices.Clone(configTabTitles)
	if !ibbs {
		t.forms = append(t.forms, t.modsForm())
		t.titles = append(t.titles, modsTitle)
	}
	t.pages = tview.NewPages()
	for i, f := range t.forms {
		f.AddButton("Save", t.save).AddButton("Cancel", t.cancel).AddButton("Load Defaults", t.loadDefaults)
		// No blank line between fields, so all fields + the buttons fit above the
		// help pane on an 80x25 screen.
		f.SetItemPadding(0)
		f.SetBorder(true).SetTitle(" " + t.titles[i] + " ")
		f.SetFieldBackgroundColor(fieldBgColor).
			SetFieldTextColor(tcell.ColorWhite).
			SetLabelColor(tcell.ColorSkyblue)
		// Orange normally, bright yellow when focused, so the active button is
		// unmistakable.
		f.SetButtonBackgroundColor(tcell.ColorOrange).
			SetButtonTextColor(tcell.ColorBlack).
			SetButtonActivatedStyle(tcell.StyleDefault.Background(tcell.ColorYellow).Foreground(tcell.ColorBlack).Bold(true))
		t.pages.AddPage(strconv.Itoa(i), f, true, i == 0)
	}
	t.alignRanges()
	return t
}

// rootLayout assembles the header/tab-bar/pages/footer and installs the global
// key handler (onKey).
func rootLayout(t *configTUI) tview.Primitive {
	header := tview.NewTextView().SetTextAlign(tview.AlignCenter).SetText("Immortal Barons — Configuration Editor")
	t.tabs = tview.NewTextView().SetDynamicColors(true).SetRegions(true)
	// Clicking a tab highlights its region; use that as a click handler, then clear
	// the highlight so renderTabs' color stays the source of the active-tab look.
	t.tabs.SetHighlightedFunc(func(added, _, _ []string) {
		if len(added) == 0 {
			return
		}
		if i, err := strconv.Atoi(added[0]); err == nil {
			t.tabs.Highlight()
			t.gotoTab(i)
		}
	})
	t.renderTabs()
	// Full-width help along the bottom (BRE puts config help full-width too); a
	// right-hand pane would starve the forms at 80 columns.
	t.help = tview.NewTextView().SetWordWrap(true).SetDynamicColors(true)
	t.help.SetBorder(true).SetTitle(" Help ")
	t.showHelp("")

	footer := tview.NewTextView().SetDynamicColors(true).SetWordWrap(true).SetText(footerKeys(t.base.IBBS))

	t.app.SetInputCapture(t.onKey)

	t.root = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(header, 1, 0, false).
		AddItem(t.tabs, 1, 0, false).
		AddItem(t.pages, 0, 1, true).
		AddItem(t.help, 5, 0, false).
		AddItem(footer, 2, 0, false)
	return t.root
}

// showHelp puts text (or a default when empty) in the bottom help pane.
func (t *configTUI) showHelp(text string) {
	if t.help == nil {
		return
	}
	if text == "" {
		text = defaultHelp
	}
	t.help.SetText(text)
}

// onKey is the global key handler. Tabs switch via F1–F6, Ctrl-N/P, or a mouse
// click; Tab/Shift-Tab move within the current form (tview's own wrap). Up/Down
// cycle a focused choice field but are otherwise inert (they don't navigate
// between fields, and inertness dodges tview's InputField eating ↓ for
// autocomplete).
func (t *configTUI) onKey(ev *tcell.EventKey) *tcell.EventKey {
	if t.modalUp {
		return ev // a modal owns the screen; let its buttons handle keys
	}

	n := len(t.forms)
	switch ev.Key() {
	case tcell.KeyF1:
		t.gotoTab(0)
	case tcell.KeyF2:
		t.gotoTab(1)
	case tcell.KeyF3:
		t.gotoTab(2)
	case tcell.KeyF4:
		t.gotoTab(3)
	case tcell.KeyF5:
		t.gotoTab(4)
	case tcell.KeyF6:
		if n > 5 {
			t.gotoTab(5)
		}
	case tcell.KeyCtrlN:
		t.gotoTab((t.cur + 1) % n)
	case tcell.KeyCtrlP:
		t.gotoTab((t.cur - 1 + n) % n)
	case tcell.KeyCtrlS:
		t.save()
	case tcell.KeyEscape:
		t.confirmCancel()
	case tcell.KeyUp, tcell.KeyDown:
		if _, isCycle := t.app.GetFocus().(*cycleField); isCycle {
			return ev // let the choice field cycle its options
		}
		// otherwise arrows don't navigate between fields
	default:
		return ev // Tab/Shift-Tab (and cycle-field keys) go to the focused field
	}
	return nil
}

func (t *configTUI) renderTabs() {
	var sb strings.Builder
	for i, name := range t.titles {
		if i == t.cur {
			fmt.Fprintf(&sb, `["%d"][black:white] F%d %s [-:-][""]`, i, i+1, name)
		} else {
			fmt.Fprintf(&sb, `["%d"][white] F%d %s [-][""]`, i, i+1, name)
		}
	}
	t.tabs.SetText(sb.String())
}

// gotoTab shows tab i and focuses its first field.
func (t *configTUI) gotoTab(i int) {
	t.cur = i
	t.pages.SwitchToPage(strconv.Itoa(i))
	t.renderTabs()
	t.forms[i].SetFocus(0)
	t.app.SetFocus(t.forms[i])
}

// collect applies every widget's read-back closure to a copy of the config the
// editor opened with, so a field left invalid (a bad date) keeps its original.
func (t *configTUI) collect() game.Config {
	c := t.base
	for _, b := range t.binders {
		b(&c)
	}
	return c
}

func (t *configTUI) save() {
	c := t.collect()
	if err := modsError(c); err != nil {
		t.showError(err)
		return
	}
	if err := store.SaveConfig(c); err != nil {
		t.showError(err)
		return
	}
	t.world.Config = c
	t.saved = true
	t.app.Stop()
}

func (t *configTUI) cancel() {
	t.saved = false
	t.app.Stop()
}

// loadDefaults restores every field to the value the editor opened with. Under
// -reset that opening value is game.DefaultConfig(), so this is "load defaults".
func (t *configTUI) loadDefaults() {
	for _, r := range t.resetters {
		r()
	}
}

func (t *configTUI) showError(err error) {
	t.showModal(tview.NewModal().
		SetText("Could not save config.json:\n" + err.Error()).
		AddButtons([]string{"OK"}).
		SetDoneFunc(func(int, string) { t.dismissModal() }))
}

// confirmCancel guards Esc: discarding edits takes a deliberate second press, so
// a stray Esc doesn't throw away a reset the sysop was in the middle of. "Keep
// editing" is the default (Enter), so the safe choice is the easy one.
func (t *configTUI) confirmCancel() {
	t.showModal(tview.NewModal().
		SetText("Discard changes and exit the editor?").
		AddButtons([]string{"Keep editing", "Discard"}).
		SetDoneFunc(func(_ int, label string) {
			if label == "Discard" {
				t.cancel()
				return
			}
			t.dismissModal()
		}))
}

func (t *configTUI) showModal(m tview.Primitive) {
	t.modalUp = true
	t.app.SetRoot(m, true)
}

func (t *configTUI) dismissModal() {
	t.modalUp = false
	t.app.SetRoot(t.root, true)
}

// addInt adds a digits-only field that clamps to [lo, hi] on read-back.
// clampRange holds a typed number inside a knob's [lo, hi]. Named rather than
// written out at both sites so the test can assert the clamp the editor really
// applies: asserting the expression instead reduces to lo != lo, which cannot
// fail and was covering nothing.
func clampRange(n, lo, hi int) int { return min(max(n, lo), hi) }

func (t *configTUI) addInt(form *tview.Form, label, help string, val, lo, hi int, set func(*game.Config, int)) {
	base := mark(label) + label
	f := tview.NewInputField().
		SetLabel(base).
		SetText(strconv.Itoa(val)).
		SetFieldWidth(12).
		SetAcceptanceFunc(tview.InputFieldInteger)
	f.SetFocusFunc(func() { t.showHelp(help) })
	// Clamp to [lo, hi] when the field loses focus, so an out-of-range entry
	// visibly snaps to the bound (belt-and-suspenders with the Save-time clamp).
	f.SetDoneFunc(func(tcell.Key) {
		n, _ := strconv.Atoi(strings.TrimSpace(f.GetText()))
		f.SetText(strconv.Itoa(clampRange(n, lo, hi)))
	})
	form.AddFormItem(zebra(form, f))
	openText := strconv.Itoa(val)
	t.resetters = append(t.resetters, func() { f.SetText(openText) })
	// The [lo-hi] hint is right-aligned to the input column by alignRanges.
	t.aligns = append(t.aligns, rangeField{form: form, field: f, base: base, rng: fmt.Sprintf("[%d-%d]", lo, hi)})
	t.binders = append(t.binders, func(c *game.Config) {
		n, _ := strconv.Atoi(strings.TrimSpace(f.GetText()))
		set(c, clampRange(n, lo, hi))
	})
}

// alignRanges right-aligns every int field's [lo-hi] hint so it ends at the
// form's input column, giving a consistent one-space gap to the field. tview's
// vertical Form pins all inputs to maxLabelWidth+1, so the hint can hug either
// the label or the input but not both; the input side is the useful one.
func (t *configTUI) alignRanges() {
	for _, form := range t.forms {
		w := 0
		for i := 0; i < form.GetFormItemCount(); i++ {
			if lw := tview.TaggedStringWidth(form.GetFormItem(i).GetLabel()); lw > w {
				w = lw
			}
		}
		for _, a := range t.aligns {
			if a.form == form {
				if need := tview.TaggedStringWidth(a.base) + 1 + tview.TaggedStringWidth(a.rng); need > w {
					w = need
				}
			}
		}
		for _, a := range t.aligns {
			if a.form != form {
				continue
			}
			pad := w - tview.TaggedStringWidth(a.base) - tview.TaggedStringWidth(a.rng)
			if pad < 1 {
				pad = 1
			}
			a.field.SetLabel(a.base + strings.Repeat(" ", pad) + a.rng)
		}
	}
}

// addWeapon is a bool field for one weapon, ON while the weapon is in the game.
func (t *configTUI) addWeapon(form *tview.Form, label, help string, off func(*game.WeaponsOff) *bool) {
	o := t.base.WeaponsOff
	t.addBool(form, label, help, !*off(&o), func(c *game.Config, on bool) { *off(&c.WeaponsOff) = !on })
}

func (t *configTUI) addBool(form *tview.Form, label, help string, val bool, set func(*game.Config, bool)) {
	f := tview.NewCheckbox().SetLabel(mark(label) + label).SetChecked(val)
	f.SetFocusFunc(func() { t.showHelp(help) })
	form.AddFormItem(zebra(form, f))
	t.resetters = append(t.resetters, func() { f.SetChecked(val) })
	t.binders = append(t.binders, func(c *game.Config) { set(c, f.IsChecked()) })
}

func (t *configTUI) addText(form *tview.Form, width int, label, help, val string, set func(*game.Config, string)) {
	f := tview.NewInputField().SetLabel(mark(label) + label).SetText(val).SetFieldWidth(width)
	f.SetFocusFunc(func() { t.showHelp(help) })
	form.AddFormItem(zebra(form, f))
	t.resetters = append(t.resetters, func() { f.SetText(val) })
	t.binders = append(t.binders, func(c *game.Config) { set(c, strings.TrimSpace(f.GetText())) })
}

// addDate adds an ISO-date field; an empty value clears it, a malformed one is
// ignored (keeps the opening value), matching the line editor's promptDate.
// addStatic shows a setting this editor does not own. The four that name this
// board live in bbs.cfg, which the game reads and never writes (#152), so the
// field is disabled rather than absent: the sysop still sees what the board is
// running on, and the help pane says where to change it.
func (t *configTUI) addStatic(form *tview.Form, width int, label, help, val string) {
	f := tview.NewInputField().SetLabel(mark(label) + label).SetText(val).SetFieldWidth(width)
	f.SetFocusFunc(func() { t.showHelp(help) })
	f.SetDisabled(true)
	form.AddFormItem(zebra(form, f))
}

func (t *configTUI) addDate(form *tview.Form, label, help, val string, set func(*game.Config, string)) {
	f := tview.NewInputField().SetLabel(mark(label) + label).SetText(val).SetFieldWidth(14)
	f.SetFocusFunc(func() { t.showHelp(help) })
	form.AddFormItem(zebra(form, f))
	t.resetters = append(t.resetters, func() { f.SetText(val) })
	t.binders = append(t.binders, func(c *game.Config) {
		v := strings.TrimSpace(f.GetText())
		if v == "" || validISODate(v) {
			set(c, v)
		}
	})
}

// addChoice adds a cycle-through-options field (no dropdown popup — for a few
// options, cycling in place reads better). A free function because Go methods
// cannot carry type parameters.
func addChoice[T comparable](t *configTUI, form *tview.Form, label, help string, opts []string, vals []T, cur T, set func(*game.Config, T)) {
	idx := 0
	for i, v := range vals {
		if v == cur {
			idx = i
		}
	}
	cf := newCycleField(mark(label)+label, opts, idx, stripeBg(form))
	cf.Box.SetFocusFunc(func() { t.showHelp(help) })
	form.AddFormItem(cf)
	t.resetters = append(t.resetters, func() { cf.index = idx })
	t.binders = append(t.binders, func(c *game.Config) {
		if cf.index >= 0 && cf.index < len(vals) {
			set(c, vals[cf.index])
		}
	})
}

// cycleField is a choose-one-of-N form field: it shows the current option and
// cycles with ↑/↓ (also ←/→ or Space), or a click while already focused. No
// popup — for a handful of options that beats a dropdown. It carries its own
// zebra background (SetFormAttributes ignores the Form's uniform field colors)
// and a brighter background while focused.
type cycleField struct {
	*tview.Box
	label      string
	labelWidth int
	labelColor tcell.Color
	options    []string
	index      int
	fieldBg    tcell.Color
	finished   func(tcell.Key)
	wasFocused bool // recorded on mouse-down so the first click only selects
}

func newCycleField(label string, options []string, index int, fieldBg tcell.Color) *cycleField {
	return &cycleField{
		Box:        tview.NewBox(),
		label:      label,
		options:    options,
		index:      index,
		fieldBg:    fieldBg,
		labelColor: tcell.ColorSkyblue,
	}
}

func (c *cycleField) GetLabel() string { return c.label }

func (c *cycleField) SetFormAttributes(labelWidth int, labelColor, bgColor, _, _ tcell.Color) tview.FormItem {
	c.labelWidth = labelWidth
	c.labelColor = labelColor
	c.SetBackgroundColor(bgColor)
	return c
}

func (c *cycleField) GetFieldWidth() int {
	w := 0
	for _, o := range c.options {
		if len(o) > w {
			w = len(o)
		}
	}
	return w + 2
}

func (c *cycleField) GetFieldHeight() int                              { return 1 }
func (c *cycleField) SetDisabled(bool) tview.FormItem                  { return c }
func (c *cycleField) SetFinishedFunc(h func(tcell.Key)) tview.FormItem { c.finished = h; return c }

func (c *cycleField) cycle(delta int) {
	n := len(c.options)
	c.index = (c.index + delta + n) % n
}

func (c *cycleField) Draw(screen tcell.Screen) {
	c.Box.DrawForSubclass(screen, c)
	x, y, width, height := c.GetInnerRect()
	if height < 1 || width <= 0 {
		return
	}
	labelW := c.labelWidth
	if labelW > width {
		labelW = width
	}
	tview.Print(screen, c.label, x, y, labelW, tview.AlignLeft, c.labelColor)
	fx, fw := x+labelW, width-labelW
	if fw <= 0 {
		return
	}
	bg := c.fieldBg
	if c.HasFocus() {
		bg = cycleFocusBg
	}
	st := tcell.StyleDefault.Foreground(tcell.ColorWhite).Background(bg)
	for i := 0; i < fw; i++ {
		screen.SetContent(fx+i, y, ' ', nil, st)
	}
	for i, r := range []rune(c.options[c.index]) {
		if i+1 >= fw {
			break
		}
		screen.SetContent(fx+1+i, y, r, nil, st)
	}
}

func (c *cycleField) InputHandler() func(*tcell.EventKey, func(tview.Primitive)) {
	return c.WrapInputHandler(func(event *tcell.EventKey, _ func(tview.Primitive)) {
		switch key := event.Key(); key {
		case tcell.KeyDown, tcell.KeyRight:
			c.cycle(1)
		case tcell.KeyUp, tcell.KeyLeft:
			c.cycle(-1)
		case tcell.KeyRune:
			if event.Rune() == ' ' {
				c.cycle(1)
			}
		case tcell.KeyTab, tcell.KeyBacktab, tcell.KeyEnter, tcell.KeyEscape:
			if c.finished != nil {
				c.finished(key)
			}
		}
	})
}

func (c *cycleField) MouseHandler() func(tview.MouseAction, *tcell.EventMouse, func(tview.Primitive)) (bool, tview.Primitive) {
	return c.WrapMouseHandler(func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(tview.Primitive)) (bool, tview.Primitive) {
		x, y := event.Position()
		if !c.InRect(x, y) {
			return false, nil
		}
		switch action {
		case tview.MouseLeftDown:
			c.wasFocused = c.HasFocus() // a click that first focuses shouldn't also cycle
			setFocus(c)
			return true, nil
		case tview.MouseLeftClick:
			if c.wasFocused {
				c.cycle(1)
			}
			return true, nil
		}
		return false, nil
	})
}

// styledField wraps a form field to force its field foreground/background,
// overriding the Form's uniform per-field styling (it repaints every field the
// same color on each Draw). Used for the yellow dropdowns and the zebra-striped
// inputs, which stack with no blank line between them.
type styledField struct {
	tview.FormItem
	fg, bg tcell.Color
}

func (s *styledField) SetFormAttributes(labelWidth int, labelColor, bgColor, _, _ tcell.Color) tview.FormItem {
	s.FormItem.SetFormAttributes(labelWidth, labelColor, bgColor, s.fg, s.bg)
	return s
}

// stripeAltColor is the darker zebra row that alternates with fieldBgColor so
// stacked fields (no blank line between them) stay legible; cycleFocusBg is the
// brighter background a choice field shows while focused.
var (
	stripeAltColor = tcell.NewHexColor(0x1f242b)
	cycleFocusBg   = tcell.NewHexColor(0x2d6cb0)
)

// stripeBg is the zebra background for the next row added to form.
func stripeBg(form *tview.Form) tcell.Color {
	if form.GetFormItemCount()%2 == 1 {
		return stripeAltColor
	}
	return fieldBgColor
}

// zebra wraps an input field with the striped background for its row.
func zebra(form *tview.Form, f tview.FormItem) *styledField {
	return &styledField{FormItem: f, fg: tcell.ColorWhite, bg: stripeBg(form)}
}

func validISODate(s string) bool {
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}
