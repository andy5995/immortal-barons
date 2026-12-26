package menu

import (
	"fmt"
	"slices"
	"strings"

	"github.com/andy5995/immortal-barons/internal/ansi"
	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/numfmt"
	"github.com/andy5995/immortal-barons/internal/session"
)

// advisors.go — the four named advisors and the report each gives. They read
// the realm and say what they make of it; none of them changes anything.

// advisorDomain is one of BRE's four advisors. The values match the submenu's
// 1..4 numbering (Civilian, Economic, Military, Technology).
type advisorDomain int

const (
	advisorCivilian advisorDomain = iota + 1
	advisorEconomic
	advisorMilitary
	advisorTechnology
)

// advisorData is a consistent snapshot of the figures the advisors report,
// gathered under one lock so the numbers agree (same discipline as Empire
// Status). The world totals feed the Economic advisor's share-of-world and
// world-average figures.
type advisorData struct {
	p        game.Empire
	avgAgri  int // expected Agricultural food per turn
	avgRiver int // expected river food per turn
	avgOther int // expected food per turn from every other type (a mod's)
	boost    int // the unit-production boost, as a percent of normal
	// The region types whose figures give a boost to unit production, and
	// research: Mountain and Technology under the base rules, but a mod may
	// move either, so the advice names what the rules say.
	boostTypes, researchTypes []*game.Region
	// techGoal is the next mark of technology's potential, in percent, and
	// techTurns the turns to it; techGoal is 0 past the last mark. techStuck
	// is a realm that earns no research points: its share is too small, or it
	// holds no land that does research.
	techGoal, techTurns int
	techStuck           bool
	// hqUnits are the units a HeadQuarters strengthens: tanks, unless a mod
	// gives others an hq_bonus.
	hqUnits     []*game.Good
	foodEaten   int   // this turn's food consumption
	foodAtCap   int   // consumption once population fills its carrying capacity
	income      int64 // this turn's gold income
	worldIncome int64 // Σ income over living empires
	worldLand   int   // Σ Land over living empires
	// away is this realm's forces committed to group attacks, whether still
	// waiting to leave or in flight. They have left the army, and the Military
	// advisor counts them in its totals as the original does (#239).
	away game.AttackForce
}

func gatherAdvisorData(w *ctx) advisorData {
	var d advisorData
	w.Read(func() {
		d.p = *w.Player()
		d.avgAgri = w.AvgFood(&d.p, game.Agricultural)
		d.avgRiver = w.AvgFood(&d.p, game.River)
		for _, g := range game.RegionTypes {
			if g != game.Agricultural && g != game.River {
				d.avgOther += w.AvgFood(&d.p, g)
			}
		}
		d.boost = w.ProductionBoostPercent(&d.p)
		d.boostTypes = w.RegionTypesWith(&d.p, func(r game.RegionRules) bool { return r.ProductionBoost > 0 })
		d.hqUnits = w.UnitsWithHQBonus()
		d.researchTypes = w.RegionTypesWith(&d.p, func(r game.RegionRules) bool { return r.Research > 0 })
		for _, goal := range game.AdvisorTechGoals {
			turns, ok := w.TurnsToTechPotential(w.Player(), goal)
			if !ok {
				d.techStuck = true
				break
			}
			if turns > 0 {
				d.techGoal, d.techTurns = goal, turns
				break
			}
		}
		d.foodEaten = w.FoodDue(&d.p)
		d.foodAtCap = w.FoodUpkeepAtCapacity(&d.p)
		d.income = w.IncomeThisTurn(&d.p).Gold()
		d.away = w.ForcesAway(&d.p)
		for _, e := range w.Empires {
			if e.Alive {
				d.worldIncome += w.IncomeThisTurn(e).Gold()
				d.worldLand += e.Land
			}
		}
	})
	return d
}

// advisorGreeting is the advisor's first-person opening line. BRE's advisors are
// named and speak in first person ("Hi, I'm Joe, your military advisor"); IB's
// carry their own coined names and a light, dry touch of character.
func advisorGreeting(s session.Session, d advisorDomain) string {
	switch d {
	case advisorCivilian:
		return tr(s, "Odris, your civilian advisor, Sire. I keep an ear to the people and an eye on the food supply.")
	case advisorEconomic:
		return tr(s, "Vell, your treasurer, Sire. I count the coin twice — once for hope, once for the truth.")
	case advisorMilitary:
		return tr(s, "Krane, your war advisor, Sire. I will be brief; the enemy rarely is.")
	default:
		return tr(s, "Sable, your technology advisor, Sire. I tend the labs and the small miracles they leak.")
	}
}

// advisorLine is one line an advisor speaks, with the color its FIGURES take.
// BRE varies this: the Civilian advisor reports its tallies in bright-white but
// flags a food shortfall in bright-yellow; hi carries that per-line choice.
//
// A phrase wrapped in {braces} in Text is a KEY TERM, rendered in Emph — BRE
// pulls one phrase out of an advisor sentence and leaves the rest plain: the
// unit type in a piece of military advice ("...the strength of your Tanks",
// bright-yellow) and the aspect name in a Technology report ("Our military
// forces are functioning at...", bright-white). Translators keep the braces;
// they are stripped at render.
type advisorLine struct {
	Text string
	Hi   string // figure highlight color for this line
	Emph string // color for {braced} key terms ("" = none)
	// Note marks the Technology advisor's closing remark, which BRE sets apart
	// from the report above it: a blank line, a bright-cyan "NOTE:" and a cyan
	// body indented to hang under the label (docs/dev/bre-screens.md).
	Note bool
	// Advice marks a line that suggests something rather than reports it. The
	// advice is gathered below the figures, each line marked with a », so a
	// reader can find what to do without reading the report again.
	Advice bool
	// Raw is laid out already (the Military advisor's force rows) and is
	// printed as it stands, never wrapped.
	Raw bool
	// Break starts a new group of figures: a blank line goes before it, so a
	// report reads as a few short blocks rather than one run of lines.
	Break bool
}

// regionList names region types for a sentence, translated: "Mountain",
// "Mountain and Desert", "Coastal, Mountain and Desert". With emph each name is
// braced on its own for hiTerms: a braced run is never split across lines, so
// bracing the whole list could push a long one past the box.
func regionList(s session.Session, types []*game.Region, emph bool) string {
	names := make([]string, len(types))
	for i, g := range types {
		names[i] = tr(s, g.Name)
	}
	return nameList(s, names, emph)
}

// nameList joins translated names for a sentence: "A", "A and B", "A, B and
// C", each braced on its own for hiTerms when emph is set.
func nameList(s session.Session, names []string, emph bool) string {
	if emph {
		names = slices.Clone(names)
		for i := range names {
			names[i] = "{" + names[i] + "}"
		}
	}
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return fmt.Sprintf(tr(s, "%s and %s"), strings.Join(names[:len(names)-1], ", "), names[len(names)-1])
}

// heldRegions is the types in types that p holds any of.
func heldRegions(p *game.Empire, types []*game.Region) []*game.Region {
	var out []*game.Region
	for _, g := range types {
		if *g.Count(&p.Regions) > 0 {
			out = append(out, g)
		}
	}
	return out
}

// hiTerms replaces each {braced} run in s with emph-colored text, returning to
// base afterward. Runs after word-wrapping (wrapTerms keeps a braced phrase on
// one line) and before hiNumsReset, which passes the escape sequences this
// inserts through untouched.
func hiTerms(s, emph, base string) string {
	if emph == "" || !strings.ContainsRune(s, '{') {
		return strings.NewReplacer("{", "", "}", "").Replace(s)
	}
	var b strings.Builder
	for {
		i := strings.IndexByte(s, '{')
		if i < 0 {
			break
		}
		j := strings.IndexByte(s[i:], '}')
		if j < 0 {
			break
		}
		b.WriteString(s[:i])
		b.WriteString(emph)
		b.WriteString(s[i+1 : i+j])
		b.WriteString(base)
		s = s[i+j+1:]
	}
	b.WriteString(s)
	return strings.NewReplacer("{", "", "}", "").Replace(b.String())
}

// reportLines gathers one advisor's lines, each in that advisor's own colors:
// fig for the figures, emph for the {braced} key terms ("" = none).
type reportLines struct {
	fig, emph string
	lines     []advisorLine
}

func (r *reportLines) add(text string) {
	r.lines = append(r.lines, advisorLine{Text: text, Hi: r.fig, Emph: r.emph})
}

// brk is add, starting a new group of figures.
func (r *reportLines) brk(text string) {
	r.lines = append(r.lines, advisorLine{Text: text, Hi: r.fig, Emph: r.emph, Break: true})
}

// warn is a figure line whose figure is flagged bright-yellow.
func (r *reportLines) warn(text string) {
	r.lines = append(r.lines, advisorLine{Text: text, Hi: ansi.FgBrightYellow, Emph: r.emph})
}

func (r *reportLines) advise(text string) {
	r.lines = append(r.lines, advisorLine{Text: text, Hi: ansi.FgBrightYellow, Emph: r.emph, Advice: true})
}

func (r *reportLines) note(text string) {
	r.lines = append(r.lines, advisorLine{Text: text, Hi: r.fig, Note: true})
}

// advisorReport builds the lines one advisor speaks: the figures for its domain
// (mirroring BRE's advisor reports) plus any advice that applies. Kept separate
// from rendering so tests can inspect the lines. The per-line figure color
// follows BRE (docs/dev/bre-screens.md): Economic and Technology figures are
// bright-yellow, the Civilian/Military tallies are bright-white, and a Civilian
// food shortfall is flagged bright-yellow. Key terms take bright-yellow in the
// Military advisor's advice (BRE colors the unit type it names) and bright-white
// in the Technology report (BRE colors the aspect name, leaving the percentage
// yellow). The other two advisors mark none.
func advisorReport(s session.Session, d advisorData, dom advisorDomain) []advisorLine {
	var r reportLines
	switch dom {
	case advisorCivilian:
		r.fig = ansi.FgBrightWhite
		civilianReport(s, d, &r)
	case advisorEconomic:
		r.fig = ansi.FgBrightYellow
		economicReport(s, d, &r)
	case advisorMilitary:
		r.fig, r.emph = ansi.FgBrightWhite, ansi.FgBrightYellow
		militaryReport(s, d, &r)
	case advisorTechnology:
		r.fig, r.emph = ansi.FgBrightYellow, ansi.FgBrightWhite
		technologyReport(s, d, &r)
	}
	return r.lines
}

// civilianReport is the populace and the food: what is grown, what is eaten, and
// how long the stores last.
func civilianReport(s session.Session, d advisorData, r *reportLines) {
	p := &d.p
	r.add(fmt.Sprintf(tr(s, "Our people number %s, and their support stands at %d%%."), localNum(s, p.People), p.Support))
	// Averages rather than this turn's roll, so the figures hold still between
	// turns. Three groups: what we grow, what we eat and the difference, then
	// the stores and how long they last.
	// Every type's food, which a mod may give to types other than these two.
	avgGrown := d.avgAgri + d.avgRiver + d.avgOther
	// By what each source grows, not by what the realm holds: a mod can leave
	// farms that grow nothing.
	ag, river, other := d.avgAgri > 0, d.avgRiver > 0, d.avgOther > 0
	switch {
	case ag:
		r.brk(fmt.Sprintf(tr(s, "Our agricultural regions grow about %s units of food each turn."), localNum(s, d.avgAgri)))
		if river {
			r.add(fmt.Sprintf(tr(s, "Our rivers add about %s more."), localNum(s, d.avgRiver)))
		}
	case river:
		r.brk(fmt.Sprintf(tr(s, "Our rivers yield about %s units of food each turn."), localNum(s, d.avgRiver)))
	case other:
		r.brk(fmt.Sprintf(tr(s, "Our regions grow about %s units of food each turn."), localNum(s, d.avgOther)))
	case p.Regions.Agricultural == 0 && p.Regions.River == 0:
		r.brk(tr(s, "We hold no agricultural regions or rivers, so we grow no food."))
	default:
		r.brk(tr(s, "Our land grows no food."))
	}
	if other && (ag || river) {
		r.add(fmt.Sprintf(tr(s, "Our other regions add about %s more."), localNum(s, d.avgOther)))
	}
	if ag && river || other && (ag || river) {
		r.add(fmt.Sprintf(tr(s, "In all, we grow about %s units of food each turn."), localNum(s, avgGrown)))
	}
	r.brk(fmt.Sprintf(tr(s, "Our people eat %s units each turn."), localNum(s, d.foodEaten)))
	net := avgGrown - d.foodEaten
	// The food bottom line pops in yellow whether short or in surplus (BRE).
	switch {
	case net < 0:
		r.warn(fmt.Sprintf(tr(s, "That is a net loss of about %s units each turn."), localNum(s, -net)))
	case net > 0:
		r.warn(fmt.Sprintf(tr(s, "That is a net gain of about %s units each turn."), localNum(s, net)))
	default:
		r.add(tr(s, "That leaves nothing to spare."))
	}
	r.brk(fmt.Sprintf(tr(s, "Our stores hold %s units of food."), localNum(s, p.Food)))
	// Food is grown at turn start, so p.Food already holds this turn's growth.
	// The feed stage, which comes before the menus, then takes this turn's
	// meal out of it; until it has, the meal is still to come. left is what
	// the stores hold once this turn is fed, so the same turn gets the same
	// forecast either side of the feed stage.
	left := p.Food
	if !p.TurnProgress.Fed {
		left -= d.foodEaten
	}
	switch {
	case left < 0:
		// Only before the feed stage: the stores, this turn's growth already in,
		// cannot cover this turn's meal (turn.go starvation step). Once fed, left
		// is what the meal left behind and never negative.
		r.advise(tr(s, "Our food will not last the turn. Buy or grow more."))
	case net < 0:
		// covered is how many turns after this one the stores see through; the
		// next one after those is the turn they run out on.
		if covered := left / (-net); covered == 0 {
			r.warn(tr(s, "Our stores will run out next turn."))
		} else {
			r.warn(plural(s, float64(covered+1), "Our stores will run out in about %.0f turn.", "Our stores will run out in about %.0f turns."))
		}
	case d.foodAtCap > avgGrown:
		// Fed now, but the populace is still growing toward a support-driven
		// capacity whose food need outruns production (see issue #35).
		r.advise(fmt.Sprintf(tr(s, "We have a surplus now, but our people are still growing. At full size they will eat about %s food each turn, more than we grow. Add agricultural regions before then."), localNum(s, d.foodAtCap)))
	}
	if p.Support < 50 {
		r.advise(tr(s, "Popular support is low. It cuts our coastal income and the number of people our land can hold. Lower taxes or spend on their support."))
	}
}

// economicReport is the treasury and the income, beside the world's.
func economicReport(s session.Session, d advisorData, r *reportLines) {
	p := &d.p
	r.add(fmt.Sprintf(tr(s, "We have %s gold in hand and %s in the bank."), localNum(s, p.Gold), localNum(s, p.Bank)))
	if p.Debt > 0 {
		r.add(fmt.Sprintf(tr(s, "We owe %s gold on loans. The bank takes a payment each turn, and what is unpaid at the end of the day grows."), localNum(s, p.Debt)))
	}
	var share int64
	if d.worldIncome > 0 {
		share = d.income * 100 / d.worldIncome
	}
	r.add(fmt.Sprintf(tr(s, "We earn about %s gold each turn, %d%% of the world total."), localNum(s, d.income), share))
	var perRegion, avg int64
	if p.Land > 0 {
		perRegion = d.income / int64(p.Land)
	}
	if d.worldLand > 0 {
		avg = d.worldIncome / int64(d.worldLand)
	}
	r.add(fmt.Sprintf(tr(s, "That is %s gold per region; the world average is %s."), localNum(s, perRegion), localNum(s, avg)))
	if p.Gold <= 0 && p.Bank <= 0 {
		r.advise(tr(s, "Our treasury is empty, Sire. We should raise gold soon."))
	}
}

// militaryReport is the armed forces, the HeadQuarters, the factories' boost and
// morale.
func militaryReport(s session.Session, d advisorData, r *reportLines) {
	p := &d.p
	for _, row := range forceTable(s, p, d.away) {
		r.lines = append(r.lines, advisorLine{Text: row, Raw: true})
	}
	if away := d.away.Units() + d.away.Carriers; away > 0 {
		r.add(fmt.Sprintf(tr(s, "Of these, %s units are away on attacks."), localNum(s, away)))
	}
	switch {
	case p.HQ == 0:
		// The price climbs with every turn played (World.HQPrice), so "soon" is
		// the actionable half of this advice. The figure itself belongs to the
		// Spending Menu, which quotes the live price.
		switch {
		case len(d.hqUnits) == 1 && d.hqUnits[0] == game.Tank:
			r.advise(tr(s, "We have no {HeadQuarters}. Building one would strengthen our {tanks}, and it costs more with every turn we wait."))
		case len(d.hqUnits) > 0:
			names := make([]string, len(d.hqUnits))
			for i, g := range d.hqUnits {
				names[i] = tr(s, g.Plural)
			}
			r.advise(fmt.Sprintf(tr(s, "We have no {HeadQuarters}. Building one would strengthen our %s, and it costs more with every turn we wait."), nameList(s, names, true)))
		}
	case p.HQ < 100:
		r.brk(fmt.Sprintf(tr(s, "Our {HeadQuarters} is %d%% built."), p.HQ))
	default:
		r.brk(tr(s, "Our {HeadQuarters} is fully built."))
	}
	if int64(p.Carriers)*game.JetsPerCarrier*100 < int64(p.Jets)*game.AdvisorCarrierWarnPct {
		r.advise(tr(s, "We have more {jets} than our {carriers} can carry. Build more {carriers}."))
	}
	mtn := d.boost
	held := heldRegions(p, d.boostTypes)
	switch {
	case len(d.boostTypes) == 0:
		// No land boosts production in this game, so there is nothing to say.
	case len(held) == 0:
		r.advise(fmt.Sprintf(tr(s, "We hold no %s regions. They would make our factories build units faster."), regionList(s, d.boostTypes, true)))
	case mtn >= game.MountainIndustryCapPct:
		r.brk(fmt.Sprintf(tr(s, "Our %s regions have the foundries at their limit, %d%% of normal unit output."), regionList(s, held, true), mtn))
	default:
		r.brk(fmt.Sprintf(tr(s, "With our %s regions, our factories build units at %d%% of normal. The figure depends on their share of our land, so buying other regions lowers it."), regionList(s, held, true), mtn))
	}
	r.brk(fmt.Sprintf(tr(s, "Troop morale stands at %d%%."), p.Morale))
	if p.Morale < game.MoraleDesertBandTop {
		r.advise(tr(s, "Morale is low, so some of our {troopers}, {jets} and {tanks} may desert each turn."))
	}
	if p.Agents == 0 {
		r.advise(tr(s, "We have no {covert agents}. Recruit some for spying and sabotage."))
	} else {
		r.add(fmt.Sprintf(tr(s, "We keep %s covert agents."), localNum(s, p.Agents)))
	}
}

// technologyReport is what research has raised and lowered, and how fast it goes.
func technologyReport(s session.Session, d advisorData, r *reportLines) {
	p := &d.p
	// One line per effect, as BRE's Technology advisor reports them: raised
	// effects as 100xfactor, lowered ones as 100/factor. Research never decays,
	// so a realm that has sold its Technology regions still reports what it
	// banked.
	gold := game.TechPercent(p.TechGoldFactor(), false)
	food := game.TechPercent(p.TechFoodFactor(), false)
	units := game.TechPercent(p.TechUnitFactor(), false)
	mil := game.TechPercent(p.TechMilitaryFactor(), false)
	maint := game.TechPercent(p.TechMaintFactor(), true)
	sdi := game.TechPercent(p.TechSDIFactor(), true)
	decay := game.TechPercent(p.TechDecayFactor(), true)
	researched := gold > 100 || food > 100 || units > 100 || mil > 100 ||
		maint < 100 || sdi < 100 || decay < 100
	researching := heldRegions(p, d.researchTypes)
	switch {
	case !researched && len(d.researchTypes) == 0:
		r.add(tr(s, "No land does research in this game."))
	case !researched && len(researching) == 0:
		r.add(fmt.Sprintf(tr(s, "We have no %s regions."), regionList(s, d.researchTypes, false)))
		r.advise(tr(s, "Building some would raise our military strength, income, and food output, and lower our upkeep — a benefit that builds up over time."))
	case !researched:
		// A share that earns no points builds up nothing; the lines below say so.
		if !d.techStuck {
			r.add(fmt.Sprintf(tr(s, "Our %s regions are new. Their benefits will build up as we hold them."), regionList(s, researching, false)))
		}
	default:
		r.add(fmt.Sprintf(tr(s, "Our {military forces} are functioning at %d%% strength."), mil))
		r.add(fmt.Sprintf(tr(s, "Our {gold producing regions} are at %d%% of normal production."), gold))
		r.add(fmt.Sprintf(tr(s, "Our {food production techniques} increased efficiency to %d%%."), food))
		r.add(fmt.Sprintf(tr(s, "Our {industries} are running at %d%% efficiency."), units))
		r.add(fmt.Sprintf(tr(s, "Our {maintenance costs} have been reduced to %d%% of standard costs."), maint))
		r.add(fmt.Sprintf(tr(s, "Our {SDI yearly funding} needs have been lowered to %d%% normal expenses."), sdi))
		r.add(fmt.Sprintf(tr(s, "{Food decay} is at %d%% of standard levels."), decay))
		if len(researching) == 0 {
			r.add(tr(s, "Our research has halted, since none of our land does research — but what we have already learned is not lost."))
		}
		// BRE closes this advisor with a set-apart NOTE on dilution
		// by realm size, the last line whether or not research has halted.
		r.note(tr(s, "Technology levels are relative to the number of regions in the empire. A larger realm needs more advanced technology to hold the same efficiency as a smaller one."))
	}
	// IB's own lines: the land share sets how fast research goes, and
	// the potential is how much of it has arrived. The share does not limit
	// the potential, so no line may say it does.
	if len(researching) > 0 {
		land := 0
		for _, g := range researching {
			land += *g.Count(&p.Regions)
		}
		share := int((int64(land)*1000 + int64(p.Regions.Total())/2) / int64(p.Regions.Total()))
		r.brk(fmt.Sprintf(tr(s, "Our %s regions are %s%% of our land. The larger that share, the faster our research."), regionList(s, researching, true), game.PctTenths(share)))
	}
	if researched || len(researching) > 0 {
		r.add(fmt.Sprintf(tr(s, "We have reached %s%% of the {full potential} of technology."), game.PctTenths(p.TechPotentialTenths())))
	}
	switch {
	case len(researching) == 0:
	case d.techStuck:
		r.add(tr(s, "That share is too small for our research to advance."))
		r.advise(fmt.Sprintf(tr(s, "More %s regions would get our research moving."), regionList(s, d.researchTypes, true)))
	case d.techGoal > 0:
		r.add(pluralOf(s, "At this rate, we will reach %[2]d%% in about %[1]s turn.",
			"At this rate, we will reach %[2]d%% in about %[1]s turns.",
			d.techTurns, localNum(s, d.techTurns), d.techGoal))
	}
}

// advisorWidth is the advisor box: the title and closing rules, and the width
// every line inside them is wrapped to. BRE draws its advisors as bare prose with
// no box; IB frames them like its menus so a report reads as one screen.
const advisorWidth = 76

// advisorTitle is the advisor's label on the Advisors menu, reused as the box
// title so the two always agree.
func advisorTitle(d advisorDomain) string {
	return [...]string{advisorCivilian: "Civilian", advisorEconomic: "Economic",
		advisorMilitary: "Military", advisorTechnology: "Technology"}[d]
}

// forceTable lays the Military advisor's unit counts out the way Empire Status
// does, with its own row code: a Military label, then [count Unit] cells,
// three to a line. The counts include forces away on attacks and are shortened
// to k and m, both as the original's report has them (#239).
func forceTable(s session.Session, p *game.Empire, away game.AttackForce) []string {
	label, indent := statusRowPrefix(s, "Military")
	var cells []statusItem
	for _, g := range []*game.Good{game.Trooper, game.Jet, game.Turret, game.Tank, game.Bomber, game.Carrier} {
		n := *g.Count(p)
		if g.Force != nil {
			n += *g.Force(&away)
		}
		if n > 0 {
			cells = append(cells, statusCell(numfmt.Short(n), tr(s, g.Plural)))
		}
	}
	const lead = "    "
	if len(cells) == 0 {
		return []string{lead + label + tr(s, "None")}
	}
	return statusRows(lead+label, lead+indent, cells, statusMilitaryPerLine)
}

// wrapTerms word-wraps an advisor line to width and hangs it: first leads the
// first line, cont every line after, and paint colors the text between. Only
// what shows is counted: the {braces} that mark a key term take no column, and a
// braced term is never split across two lines, since hiTerms can only color a
// term whose braces share a line.
func wrapTerms(text string, width int, first, cont string, paint func(string) string) string {
	var words []string
	depth := 0
	start := 0
	for i, r := range text {
		switch r {
		case '{':
			depth++
		case '}':
			depth--
		case ' ':
			if depth == 0 {
				words = append(words, text[start:i])
				start = i + 1
			}
		}
	}
	words = append(words, text[start:])
	shown := func(w string) int { return len([]rune(w)) - strings.Count(w, "{") - strings.Count(w, "}") }
	var lines []string
	var cur string
	n := 0
	for _, w := range words {
		if w == "" {
			continue
		}
		if n > 0 && n+1+shown(w) > width {
			lines = append(lines, cur)
			cur, n = "", 0
		}
		if n > 0 {
			cur += " "
			n++
		}
		cur += w
		n += shown(w)
	}
	lines = append(lines, cur)
	for i, l := range lines {
		lead := cont
		if i == 0 {
			lead = first
		}
		lines[i] = lead + paint(l)
	}
	return strings.Join(lines, "\n")
}

// renderAdvisor prints one advisor's report in a box: the greeting, the figures,
// then any advice, each part set apart by a blank line. Split from the menu loop
// so tests can render an advisor without a pause.
func renderAdvisor(s session.Session, w *ctx, d advisorDomain) {
	data := gatherAdvisorData(w)
	fmt.Fprintf(s, "\n%s\n", titleRule(ansi.FgMagenta, tr(s, advisorTitle(d)), advisorWidth))
	greet := func(t string) string { return ansi.FgBrightCyan + t + ansi.Reset }
	fmt.Fprintln(s, wrapTerms(advisorGreeting(s, d), advisorWidth-2, "  ", "  ", greet))
	// Body text is regular/off-white (37); the figures are the only bright things
	// on the line — bright-white (97) or yellow (93) per the line's Hi — so they
	// pop, the way BRE's advisors read (docs/dev/bre-screens.md). Without the dim
	// base, bright-white figures would blend into a terminal's default-white text.
	base := ansi.FgWhite
	body := func(line advisorLine, text string) string {
		return base + hiNumsReset(hiTerms(text, line.Emph, base), line.Hi, base) + ansi.Reset
	}
	// Every wrapped line hangs its continuation under the text, so a sentence
	// that runs onto a second line is not read as the next one.
	hang := func(line advisorLine, first string) {
		fmt.Fprintln(s, wrapTerms(line.Text, advisorWidth-4, first, "    ", func(t string) string { return body(line, t) }))
	}
	lines := advisorReport(s, data, d)
	fmt.Fprint(s, "\n")
	firstFact := true
	for _, line := range lines {
		if line.Advice || line.Note {
			continue
		}
		if line.Break && !firstFact {
			fmt.Fprint(s, "\n")
		}
		firstFact = false
		if line.Raw {
			// Empire Status's own cells, colored as they are there.
			fmt.Fprintf(s, "%s%s%s\n", ansi.FgWhite, line.Text, ansi.Reset)
			continue
		}
		hang(line, "    ")
	}
	marker := ansi.FgBrightMagenta + "»" + ansi.Reset + " "
	first := true
	for _, line := range lines {
		if !line.Advice {
			continue
		}
		if first {
			fmt.Fprint(s, "\n")
			first = false
		}
		// "  » " is four columns, the same as the hang, so every line of the
		// advice starts at one column.
		hang(line, "  "+marker)
	}
	for _, line := range lines {
		if !line.Note {
			continue
		}
		// BRE's own shape: a blank line, "NOTE:" in bright cyan, and the body
		// in cyan hanging under the label.
		fmt.Fprint(s, "\n")
		label := "  " + ansi.FgBrightCyan + "NOTE:" + ansi.Reset + " "
		cyan := func(t string) string { return ansi.FgCyan + t + ansi.Reset }
		fmt.Fprintln(s, wrapTerms(line.Text, advisorWidth-10, label, "        ", cyan))
	}
	fmt.Fprintln(s, closingRule(ansi.FgMagenta, advisorWidth))
}

// advisorsMenu is BRE's four-advisor submenu: pick an advisor to hear that
// domain's counsel, or 0 to leave. Shared by the System menu's "Visit Advisors"
// action and the Buy Regions "(*) Advisors" entry.
func advisorsMenu(s session.Session, w *ctx) {
	// item colors match BRE's Advisors menu (docs/dev/bre-screens.md): magenta
	// parens, a bright-magenta key, a white label.
	item := func(n int, label string) {
		fmt.Fprintf(s, "  %s(%s%d%s)%s %s%s%s\n",
			ansi.FgMagenta, ansi.FgBrightMagenta, n, ansi.FgMagenta, ansi.Reset,
			ansi.FgWhite, tr(s, label), ansi.Reset)
	}
	for {
		// BRE frames this menu with a magenta bracketed rule ("──[Advisors]──"),
		// not IB's lightbar (docs/dev/bre-screens.md).
		fmt.Fprintf(s, "\n%s\n", titleRule(ansi.FgMagenta, tr(s, "Advisors"), len([]rune(rule))))
		for d := advisorCivilian; d <= advisorTechnology; d++ {
			item(int(d), advisorTitle(d))
		}
		item(0, "Quit")
		fmt.Fprintln(s, closingRule(ansi.FgMagenta, len([]rune(rule))))
		n := ChoiceQuit(s, int(advisorTechnology))
		if n < 1 {
			return
		}
		renderAdvisor(s, w, advisorDomain(n))
		pause(s)
	}
}

// visitAdvisors is the System menu's "Visit Advisors" action.
func visitAdvisors(s session.Session, w *ctx) Result {
	advisorsMenu(s, w)
	return Stay
}
