package menu

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/andy5995/immortal-barons/internal/ansi"
	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/session"
	"github.com/andy5995/immortal-barons/internal/store"
)

// nextIn steps v to the value after it in order, wrapping at the end. A value
// order does not list — a config written by another version, or a zero value —
// lands on the first, which is what each knob's default arm did when these were
// four separate switches.
func nextIn[T comparable](v T, order []T) T {
	for i, o := range order {
		if o == v {
			return order[(i+1)%len(order)]
		}
	}
	return order[0]
}

// The orders the sysop's keypress walks, one per knob. BRE prompts the cost
// knobs "[H,M,L,N]"; the damage and reward knobs have no None.
var (
	costOrder  = []game.Level{game.High, game.Medium, game.Low, game.None}
	hmlOrder   = []game.Level{game.High, game.Medium, game.Low}
	buyOrder   = []game.BuyMode{game.BuyYes, game.BuyNo, game.BuyLimited}
	sabreOrder = []game.SabreMode{
		game.SabreUserSelect, game.SabreNone,
		game.SabreRandom, game.SabreConstant,
	}
)

func cycleCost(l game.Level) game.Level    { return nextIn(l, costOrder) }
func cycleHML(l game.Level) game.Level     { return nextIn(l, hmlOrder) }
func cycleBuy(b game.BuyMode) game.BuyMode { return nextIn(b, buyOrder) }
func cycleSabre(m game.SabreMode) game.SabreMode {
	return nextIn(m, sabreOrder)
}

// ConfigEditor runs the Configuration Editor standalone (used by the door's
// -reset command, BRE's "reset" being the settings screen). It edits w.Config
// in place, saves config.json when the sysop exits with S, and reports whether
// they saved (true) or canceled with Q/0 (false) — so -reset can abort.
func ConfigEditor(s session.Session, w *game.World) (saved bool) {
	// -reset runs this on a bare console with no GameLoop above it, so recover
	// an End panic (a closed stdin during editing) here and report "not saved"
	// instead of crashing. The in-game path lets End propagate to GameLoop.
	defer func() {
		if r := recover(); r != nil {
			if _, ok := session.AsEnd(r); ok {
				saved = false
				return
			}
			panic(r)
		}
	}()
	return runConfigEditor(s, w)
}

// configTitleRule heads the editor. Its rules are plain, like BRE's: the fading
// rules (titleRule, closingRule) belong to the menus players see.
const configTitleRule = ansi.FgBrightBlue + "────────────────────[" + ansi.FgBrightWhite +
	"Configuration Editor" + ansi.FgBrightBlue + "]────────────────────" + ansi.Reset

// runConfigEditor is BRE's Configuration Editor: the LC (or a single-BBS sysop)
// sets the league ruleset. It edits the world's Config in place and writes it
// back to config.json. Defaults and the turns/day cap come from BRE's compiled
// code; other caps are generous where BRE's exact max isn't confirmed. The
// inter-BBS fields (marked *, as the original marks them) are the ones that do
// nothing on a stand-alone board. Returns true if saved, false if canceled.
//
// Changes take effect going forward: a new TurnsPerDay applies at the next
// daily maintenance rather than to the turn in hand.
func runConfigEditor(s session.Session, w *game.World) bool {
	c := &w.Config
	pages := configPages(c.IBBS)
	page := 0
	for {
		g := pages[page]
		fmt.Fprintf(s, "%s\n", configTitleRule)
		fmt.Fprintf(s, "%s  %s  (page %d of %d)%s\n", ansi.FgBrightCyan, g.title, page+1, len(pages), ansi.Reset)
		for _, f := range g.fields {
			label := f.label
			if ibbsOnlyFields[f.n] {
				label = "* " + label
			}
			fmt.Fprintf(s, "  %2d) %-30s %s\n", f.n, label, f.value(c))
		}
		// A stand-alone board never sees a starred field (withoutIBBSFields drops
		// them), so the legend would explain a mark that is not on the screen.
		fmt.Fprintf(s, "%s\n", ansi.FgBrightBlue+rule+ansi.Reset)
		if c.IBBS {
			fmt.Fprintf(s, "%s* = inter-BBS option%s\n", ansi.FgWhite, ansi.Reset)
		}

		choice := strings.ToLower(strings.TrimSpace(prompt(s, "Edit which (N = next page, P = previous, S = save & exit, Q = cancel)?")))
		switch choice {
		case "n", "next":
			page = (page + 1) % len(pages)
			continue
		case "p", "prev", "previous":
			page = (page - 1 + len(pages)) % len(pages)
			continue
		case "s", "save":
			if err := modsError(*c); err != nil {
				fail(s, fmt.Errorf(tr(s, "not saved: %w"), err))
				continue
			}
			if err := store.SaveConfig(*c); err != nil {
				fail(s, err)
			} else {
				okNoPause(s, "Configuration saved.")
			}
			return true
		case "q", "quit", "cancel", "0":
			ok(s, "Canceled — no changes were saved.")
			return false
		}
		n, err := strconv.Atoi(choice)
		if err != nil {
			continue
		}
		// A field number reaches its field from any page: the numbers are stable
		// identifiers, not positions on the current screen.
		if f := findConfigField(pages, n); f != nil {
			f.edit(s, c)
		}
	}
}

// cfgField is one editable setting. n is a stable identifier — it does not
// track the field's position, so regrouping the pages renumbers nothing (28 and
// 29 already sat outside the printed sequence before there were pages).
type cfgField struct {
	n     int
	label string
	value func(*game.Config) string
	edit  func(session.Session, *game.Config)
}

// boardOwned is a field this editor shows but does not change: the settings
// that name this board live in bbs.cfg, which the game reads and never writes
// (#152). Keeping them on the screen keeps BRE's field numbering intact and
// tells the sysop where they are; an editable field would be a lie, because the
// editor saves config.json and these no longer go there.
func boardOwned(n int, label string, value func(*game.Config) string) cfgField {
	return cfgField{n: n, label: label, value: value, edit: func(s session.Session, c *game.Config) {
		ok(s, "%s is set in %s, which the game reads but never writes. Edit that file instead.", label, store.BoardConfigFile)
	}}
}

// cfgPage is one screenful of fields.
type cfgPage struct {
	title  string
	fields []cfgField
}

// configPages groups the settings into the same topics the tview editor uses
// as tabs (five, and Mods on a stand-alone board), so a sysop sees one layout whichever editor they land in — and,
// unlike the single 38-field list this replaces, each page fits an 80x24 screen
// (issue #100).
func configPages(ibbs bool) []cfgPage {
	// Shorthands: most fields either prompt for a number or cycle a choice.
	// num prompts for a value in [minV, maxV]. The prompt itself carries the
	// current value and the ceiling; a field with a floor above zero names its
	// range in the prompt text, since the "(current; max)" hint cannot show one.
	// The tview editor holds the same bounds through addInt.
	num := func(n int, label string, prompt string, get func(*game.Config) int, set func(*game.Config, int), minV, maxV int) cfgField {
		return cfgField{
			n: n, label: label,
			value: func(c *game.Config) string { return fmt.Sprintf("%d", get(c)) },
			edit: func(s session.Session, c *game.Config) {
				set(c, max(minV, promptSuggested(s, prompt, get(c), maxV)))
			},
		}
	}
	toggle := func(n int, label string, get func(*game.Config) bool, set func(*game.Config, bool)) cfgField {
		return cfgField{
			n: n, label: label,
			value: func(c *game.Config) string { return onOffStr(get(c)) },
			edit:  func(_ session.Session, c *game.Config) { set(c, !get(c)) },
		}
	}
	// weapon is one weapon's switch. The config records what is off; the editor
	// shows ON for a weapon in the game, as its other switches do.
	weapon := func(n int, label string, off func(*game.WeaponsOff) *bool) cfgField {
		return toggle(n, label,
			func(c *game.Config) bool { return !*off(&c.WeaponsOff) },
			func(c *game.Config, v bool) { *off(&c.WeaponsOff) = !v })
	}
	// perDayCap is one of the per-day allowances, where 0 lifts the cap. The
	// prompt is the whole msgid and the label is the prompt without its "(0 =
	// unlimited)", so the translation catalog keeps one literal per field.
	perDayCap := func(n int, prompt string, get func(*game.Config) int, set func(*game.Config, int)) cfgField {
		return cfgField{
			n: n, label: strings.TrimSuffix(prompt, " (0 = unlimited)"),
			value: func(c *game.Config) string { return fmt.Sprintf("%d (0 = unlimited)", get(c)) },
			edit: func(s session.Session, c *game.Config) {
				set(c, promptSuggested(s, prompt, get(c), 100))
			},
		}
	}
	cycle := func(n int, label string, get func(*game.Config) game.Level, set func(*game.Config, game.Level), step func(game.Level) game.Level) cfgField {
		return cfgField{
			n: n, label: label,
			value: func(c *game.Config) string { return get(c).String() },
			edit:  func(_ session.Session, c *game.Config) { set(c, step(get(c))) },
		}
	}

	timing := []cfgField{
		{n: 1, label: "Turns per day",
			value: func(c *game.Config) string { return fmt.Sprintf("%d", c.TurnsPerDay) },
			edit: func(s session.Session, c *game.Config) {
				c.TurnsPerDay = max(1, promptSuggested(s, "Turns per day", c.TurnsPerDay, game.MaxTurnsPerDay))
			}},
		num(2, "Turns of Protection", "Turns of Protection",
			func(c *game.Config) int { return c.ProtectionTurns },
			func(c *game.Config, v int) { c.ProtectionTurns = v }, 0, game.MaxProtectionTurns),
		{n: 3, label: "Game length (days)",
			value: func(c *game.Config) string { return fmt.Sprintf("%d (0 = endless)", c.GameLength) },
			edit: func(s session.Session, c *game.Config) {
				c.GameLength = promptSuggested(s, "Game length in days (0 = endless)", c.GameLength, 100000)
			}},
		{n: 29, label: "Remove idle realms (days)",
			value: func(c *game.Config) string { return fmt.Sprintf("%d (0 = never)", c.IdleDaysRemove) },
			edit: func(s session.Session, c *game.Config) {
				c.IdleDaysRemove = promptSuggested(s, "Remove a realm unplayed for how many days (0 = never)", c.IdleDaysRemove, game.MaxIdleDaysRemove)
			}},
		{n: 19, label: "Game Start Date",
			value: func(c *game.Config) string { return dateOr(c.GameStartDate, "starts immediately") },
			edit: func(s session.Session, c *game.Config) {
				c.GameStartDate = promptDate(s, "Game Start Date", c.GameStartDate)
			}},
		{n: 20, label: "Join Cutoff Date",
			value: func(c *game.Config) string { return dateOr(c.JoinDate, "always open") },
			edit:  func(s session.Session, c *game.Config) { c.JoinDate = promptDate(s, "Join Cutoff Date", c.JoinDate) }},
		// 45 is past the original's own field numbers, which end at 44: pirates are
		// IB's switch, so it takes the next free number rather than one of BRE's.
		toggle(46, "Allow IP Allies to Trade at Market", func(c *game.Config) bool { return c.IPTrading },
			func(c *game.Config, v bool) { c.IPTrading = v }),
		toggle(45, "Pirates", func(c *game.Config) bool { return c.Pirates },
			func(c *game.Config, v bool) { c.Pirates = v }),
	}

	econ := []cfgField{
		num(4, "Initial Market Land", "Initial Market Land",
			func(c *game.Config) int { return c.InitialMarketLand },
			func(c *game.Config, v int) { c.InitialMarketLand = v }, 0, game.MaxInitialMarketLand),
		num(5, "Land Created / Day", "Land Created / Day",
			func(c *game.Config) int { return c.LandPerDay },
			func(c *game.Config, v int) { c.LandPerDay = v }, 0, game.MaxLandPerDay),
		num(6, "Interest Rate", "Interest Rate (50-200)",
			func(c *game.Config) int { return c.InterestRate },
			func(c *game.Config, v int) { c.InterestRate = v }, game.MinBankInterest, game.MaxBankInterest),
		num(7, "Standard Investment Rate", "Standard Investment Rate (35-100)",
			func(c *game.Config) int { return c.StdInvestRate },
			func(c *game.Config, v int) { c.StdInvestRate = v }, game.MinStdInvestRate, game.MaxStdInvestRate),
		{n: 8, label: "Steady Investment Rate",
			value: func(c *game.Config) string { return enabledStr(c.SteadyInvest) },
			edit:  func(_ session.Session, c *game.Config) { c.SteadyInvest = !c.SteadyInvest }},
		num(9, "Max Tax Rate", "Max Tax Rate",
			func(c *game.Config) int { return c.MaxTaxRate },
			func(c *game.Config, v int) { c.MaxTaxRate = v }, 0, game.MaxPlayerTaxRate),
		{n: 28, label: "Planetary Tax Rate",
			value: func(c *game.Config) string { return fmt.Sprintf("%d%%", c.PlanetaryTaxRate) },
			edit: func(s session.Session, c *game.Config) {
				c.PlanetaryTaxRate = promptSuggested(s, "Planetary Tax Rate (%)", c.PlanetaryTaxRate, game.MaxPlanetaryTaxRate)
			}},
		toggle(26, "Food Unlimited",
			func(c *game.Config) bool { return c.FoodUnlimited },
			func(c *game.Config, v bool) { c.FoodUnlimited = v }),
		toggle(51, "Full Bank Start",
			func(c *game.Config) bool { return c.FullBankStart },
			func(c *game.Config, v bool) { c.FullBankStart = v }),
		num(52, "Starting Regions", "Starting Regions",
			func(c *game.Config) int { return c.StartingRegions },
			func(c *game.Config, v int) { c.StartingRegions = v }, game.StartRegions, game.MaxStartingRegions),
	}

	mil := []cfgField{
		{n: 12, label: "Buy Military",
			value: func(c *game.Config) string { return c.BuyMilitary.String() },
			edit:  func(_ session.Session, c *game.Config) { c.BuyMilitary = cycleBuy(c.BuyMilitary) }},
		cycle(13, "Maintenance Costs", func(c *game.Config) game.Level { return c.MaintCosts },
			func(c *game.Config, v game.Level) { c.MaintCosts = v }, cycleCost),
		cycle(14, "Trade Deal Costs", func(c *game.Config) game.Level { return c.TradeCosts },
			func(c *game.Config, v game.Level) { c.TradeCosts = v }, cycleCost),
		cycle(15, "Region Costs", func(c *game.Config) game.Level { return c.RegionCosts },
			func(c *game.Config, v game.Level) { c.RegionCosts = v }, cycleCost),
		cycle(16, "Attack Damage", func(c *game.Config) game.Level { return c.AttackDamage },
			func(c *game.Config, v game.Level) { c.AttackDamage = v }, cycleHML),
		cycle(17, "Attack Rewards", func(c *game.Config) game.Level { return c.AttackRewards },
			func(c *game.Config, v game.Level) { c.AttackRewards = v }, cycleHML),
		perDayCap(27, "Max Individual Attacks/Day (0 = unlimited)",
			func(c *game.Config) int { return c.MaxIndividualAttacks },
			func(c *game.Config, v int) { c.MaxIndividualAttacks = v }),
		perDayCap(30, "Max Group Attacks/Day (0 = unlimited)",
			func(c *game.Config) int { return c.MaxGroupAttacks },
			func(c *game.Config, v int) { c.MaxGroupAttacks = v }),
		perDayCap(31, "Max Terrorist Ops/Day (0 = unlimited)",
			func(c *game.Config) int { return c.MaxTerrorOps },
			func(c *game.Config, v int) { c.MaxTerrorOps = v }),
		perDayCap(32, "Max Bombing Ops/Day (0 = unlimited)",
			func(c *game.Config) int { return c.MaxBombingOps },
			func(c *game.Config, v int) { c.MaxBombingOps = v }),
		cycle(34, "Attack Costs", func(c *game.Config) game.Level { return c.AttackCosts },
			func(c *game.Config, v game.Level) { c.AttackCosts = v }, cycleCost),
		cycle(35, "Terrorism Costs", func(c *game.Config) game.Level { return c.TerrorCosts },
			func(c *game.Config, v game.Level) { c.TerrorCosts = v }, cycleCost),
		toggle(42, "Local Attacks", func(c *game.Config) bool { return c.LocalAttacks },
			func(c *game.Config, v bool) { c.LocalAttacks = v }),
		toggle(43, "Local Attack Scoring", func(c *game.Config) bool { return c.LocalAttackScoring },
			func(c *game.Config, v bool) { c.LocalAttackScoring = v }),
	}

	// Each weapon's own switch sits beside the group switch over it.
	weapons := []cfgField{
		weapon(55, "Nuclear Missiles", func(o *game.WeaponsOff) *bool { return &o.Nuclear }),
		weapon(56, "Chemical Missiles", func(o *game.WeaponsOff) *bool { return &o.Chemical }),
		weapon(57, "Biological Missiles", func(o *game.WeaponsOff) *bool { return &o.Biological }),
		toggle(37, "Missile Ops", func(c *game.Config) bool { return c.MissileOps },
			func(c *game.Config, v bool) { c.MissileOps = v }),
		{n: 18, label: "S3-Sabre Handling",
			value: func(c *game.Config) string { return c.SabreHandling.String() },
			edit: func(_ session.Session, c *game.Config) {
				c.SabreHandling = cycleSabre(c.SabreHandling)
			}},
		num(50, "S3-Sabre Constant Dial", "S3-Sabre Constant Dial (0-10)",
			func(c *game.Config) int { return c.SabreConstantDial },
			func(c *game.Config, v int) { c.SabreConstantDial = v }, game.SabreDialMin, game.SabreDialMax),
		toggle(36, "Bombing Ops", func(c *game.Config) bool { return c.BombingOps },
			func(c *game.Config, v bool) { c.BombingOps = v }),
		weapon(58, "Bomb Food Market", func(o *game.WeaponsOff) *bool { return &o.BombFood }),
		weapon(59, "Bomb Trading Market", func(o *game.WeaponsOff) *bool { return &o.BombMarket }),
		weapon(60, "Bomb Trade Routes", func(o *game.WeaponsOff) *bool { return &o.BombRoutes }),
		weapon(61, "Undermine Investments", func(o *game.WeaponsOff) *bool { return &o.Undermine }),
		toggle(38, "Gooie Kablooies", func(c *game.Config) bool { return c.GooieKablooie },
			func(c *game.Config, v bool) { c.GooieKablooie = v }),
	}

	caps := []cfgField{
		num(10, "Max Purchasable Regions", "Max Purchasable Regions",
			func(c *game.Config) int { return c.MaxRegions },
			func(c *game.Config, v int) { c.MaxRegions = v }, 0, game.MaxPurchasableRegions),
		num(11, "Max Players Per BBS", "Max Players Per BBS (1-25; 0 = unlimited)",
			func(c *game.Config) int { return c.MaxPlayers },
			func(c *game.Config, v int) { c.MaxPlayers = v }, 0, game.MaxPlayersPerBoard),
		perDayCap(49, "Max Local Attacks/Day (0 = unlimited)",
			func(c *game.Config) int { return c.MaxLocalAttacks },
			func(c *game.Config, v int) { c.MaxLocalAttacks = v }),
		boardOwned(23, "Board ID", func(c *game.Config) string { return c.BoardID }),
		boardOwned(41, "League Number", func(c *game.Config) string {
			return fmt.Sprintf("%d (0 = not set; a league board needs one)", c.LeagueNumber)
		}),
		{n: 47, label: "Required Version",
			value: func(c *game.Config) string {
				if c.MinBoardVersion == "" {
					return "any"
				}
				return "v" + c.MinBoardVersion
			},
			edit: func(s session.Session, c *game.Config) {
				v := strings.TrimSpace(prompt(s, "Version every board must run (blank for no requirement, e.g. 0.0.5):"))
				c.MinBoardVersion = strings.TrimPrefix(v, "v")
			}},
		num(33, "Days before lost forces return", "Days before lost forces return",
			func(c *game.Config) int { return c.LostForcesDays },
			func(c *game.Config, v int) { c.LostForcesDays = v }, game.MinLostForcesDays, game.MaxLostForcesDays),
		{n: 62, label: "Minimum travel time",
			value: func(c *game.Config) string { return fmt.Sprintf("%d minutes (0 = none)", c.MinTravelMinutes) },
			edit: func(s session.Session, c *game.Config) {
				c.MinTravelMinutes = promptSuggested(s, "Least minutes a round trip to another board takes (0 = no minimum)", c.MinTravelMinutes, game.MaxTravelMinutes)
			}},
		{n: 54, label: "World Report delay",
			value: func(c *game.Config) string { return fmt.Sprintf("%d days (0 = none)", c.WorldReportDelay) },
			edit: func(s session.Session, c *game.Config) {
				c.WorldReportDelay = promptSuggested(s, "Days before a battle is in the World Report (0 = at once)", c.WorldReportDelay, game.MaxWorldReportDelay)
			}},
		boardOwned(39, "GameInbound", func(c *game.Config) string { return c.InboundDir }),
		boardOwned(40, "GameOutbound", func(c *game.Config) string { return c.OutboundDir }),
		toggle(44, "Dupe Checking", func(c *game.Config) bool { return c.DupeChecking },
			func(c *game.Config, v bool) { c.DupeChecking = v }),
		{n: 24, label: "Idle timeout (sec)",
			value: func(c *game.Config) string { return fmt.Sprintf("%d (0 = never)", c.IdleTimeoutSecs) },
			edit: func(s session.Session, c *game.Config) {
				c.IdleTimeoutSecs = promptSuggested(s, "Idle timeout in seconds (0 = never)", c.IdleTimeoutSecs, 86400)
			}},
		{n: 25, label: "Idle warnings before boot",
			value: func(c *game.Config) string { return fmt.Sprintf("%d", c.MaxIdleWarnings) },
			edit: func(s session.Session, c *game.Config) {
				c.MaxIdleWarnings = max(1, promptSuggested(s, "Idle warnings before boot", c.MaxIdleWarnings, 100))
			}},
	}

	pages := []cfgPage{
		{configTabTitles[0], timing},
		{configTabTitles[1], econ},
		{configTabTitles[2], mil},
		{configTabTitles[3], weapons},
		{configTabTitles[4], caps},
	}
	if !ibbs {
		for i := range pages {
			pages[i].fields = withoutIBBSFields(pages[i].fields)
		}
		// A league board refuses mods, so only a stand-alone one is asked.
		pages = append(pages, cfgPage{modsTitle, []cfgField{modsField()}})
	}
	return pages
}

// ibbsOnlyFields are the settings that mean nothing on a stand-alone board, so
// only -ibbs-reset offers them. Two other places know the same set — the tview
// editor, which branches on it, and Game Setup, which reports it — and each has
// a test holding it to this one (TestBothEditorsHideTheSameLeagueFields,
// TestGameSetupHidesLeagueRulesOffLeague). A sysop must never read a rule they
// were never asked.
var ibbsOnlyFields = map[int]bool{
	23: true, // Board ID
	41: true, // League Number
	39: true, // GameInbound
	40: true, // GameOutbound
	27: true, // Max Individual Attacks/Day — the original's "InterBBS: Max Individual Attacks"
	30: true, // Max Group Attacks/Day
	31: true, // Max Terrorist Ops/Day
	32: true, // Max Bombing Ops/Day
	33: true, // Days before lost forces return
	35: true, // Terrorism Costs
	34: true, // Attack Costs — only a strike sent to another board is charged
	18: true, // S3-Sabre Handling — the Sabre flies only between planets
	50: true, // S3-Sabre Constant Dial
	36: true, // Bombing Ops — gates only the InterPlanetary Special Operations
	37: true, // Missile Ops — likewise; local strikes are not gated by it
	38: true, // Gooie Kablooie
	42: true, // Local Attacks
	43: true, // Local Attack Scoring
	46: true, // Allow IP Allies to Trade at Market — meaningless off a league
	47: true, // Required Version — a league rule, and only the LC's to set
	44: true, // Dupe Checking
	62: true, // Minimum travel time — a rule for packets between boards
	54: true, // World Report delay — only a league board has the report
	58: true, // Bomb Food Market — the bombing ops fly only between planets
	59: true, // Bomb Trading Market
	60: true, // Bomb Trade Routes
	61: true, // Undermine Investments
}

func withoutIBBSFields(fields []cfgField) []cfgField {
	out := make([]cfgField, 0, len(fields))
	for _, f := range fields {
		if !ibbsOnlyFields[f.n] {
			out = append(out, f)
		}
	}
	return out
}

// findConfigField returns the field with identifier n, or nil if there is none.
func findConfigField(pages []cfgPage, n int) *cfgField {
	for _, g := range pages {
		for i := range g.fields {
			if g.fields[i].n == n {
				return &g.fields[i]
			}
		}
	}
	return nil
}

// dateOr renders an ISO date, or a placeholder when it is unset.
func dateOr(d, unset string) string {
	if d == "" {
		return "(" + unset + ")"
	}
	return d
}

// promptDate reads an ISO date (YYYY-MM-DD); blank keeps the current value and
// "-" clears it. A malformed date is rejected and the current value kept.
func promptDate(s session.Session, label, cur string) string {
	in := strings.TrimSpace(prompt(s, fmt.Sprintf(tr(s, "%s (YYYY-MM-DD, blank = keep, - = clear)"), tr(s, label))))
	switch in {
	case "":
		return cur
	case "-":
		return ""
	}
	if _, err := time.Parse("2006-01-02", in); err != nil {
		fail(s, errors.New("not a valid date (use YYYY-MM-DD)"))
		return cur
	}
	return in
}

func onOffStr(b bool) string {
	if b {
		return "ON"
	}
	return "OFF"
}

func enabledStr(b bool) string {
	if b {
		return "Enabled"
	}
	return "Disabled"
}
