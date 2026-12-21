package game

import (
	"errors"
	"math"
	"time"
)

// turn.go — the turn and the day: what committing a turn does, what daily
// maintenance runs through, and the economy step that charges a realm for what
// it holds.

// PlayTurn processes one turn for a single empire: its economy runs, and
// its turn/protection counters tick down. Idle empires (whose owner never
// plays) never call this, so they stagnate. Industry production
// (manufacture) is a turn-start step, run alongside CollectIncome by the
// caller, not here.
func (w *World) PlayTurn(e *Empire, today string) {
	// A played turn awards a flat 213 (binary-verified; see ScorePerTurn). Nothing
	// in the economy touches Score — no riot or spoilage ding.
	e.Score += ScorePerTurn
	e.TurnsPlayed++      // lifetime count; the HeadQuarters price rises with it
	w.maybePirateRaid(e) // ~1-in-5-turns pirate raid; notice surfaces next turn's income (#21)
	w.advanceTech(e)     // Technology bonus builds up a little each turn (not instant)
	w.processEconomy(e)
	if e.Score < 0 {
		e.Score = 0
	}
	if e.HQ > 0 && e.HQ < 100 {
		e.HQ += w.rules().HQ.BuildPerTurn
		if e.HQ > 100 {
			e.HQ = 100
		}
	}
	// Advance this empire's price walk for next turn (#30). Done after the turn's
	// buys so the price stays stable within the turn (shown == charged), and keyed
	// on the still-current TurnsLeft so each turn's step is distinct.
	w.stepPrices(e)
	if e.TurnsLeft > 0 {
		e.TurnsLeft--
	}
	if e.Protection > 0 {
		e.Protection--
	}
	// Clear the per-turn region-buy budget so the next turn starts fresh. The human
	// menu flow already zeroes this at turn start (gameflow), but aiPlay drives its
	// turns straight through PlayTurn — without this the AI's cap accumulates across
	// the day and strands it at MaxRegions total instead of MaxRegions per turn.
	e.RegionsBoughtThisTurn = 0
	e.TurnProgress = TurnProgress{} // turn committed: the next turn starts with a clean slate (#10)
	e.LastPlayed = today
	w.spreadWaste(e)
	// The random event is the LAST thing a turn does, as it is in the original:
	// process_end_of_turn tail-calls resolve_random_game_event once the turn is
	// otherwise finished, so the notice surfaces on the next play.
	maybeRandomEvent(w, e)
	// The crown's own end-of-turn roll, from the same place (#219). Unlike the
	// random event this is planet-wide: it is rolled by whoever is playing and
	// paid to everyone.
	w.maybeCrownHandout()
}

// MaintReport summarizes what a DailyMaintenance call did, so the login flow and
// the sysop -maint command can tell the player/operator whether maintenance ran.
// Days is how many game days it advanced (0 when already current for today).
// NotStarted is set when the configured Game Start Date has not arrived yet.
type MaintReport struct {
	Days       int
	NotStarted bool
	Frozen     bool // the league is frozen; no day was run (ibbs_freeze.go)
	// Steps names each stage the run actually performed, in the order it ran
	// them, for the front-end to print one per line — the way the original
	// reports its own daily maintenance. A stage that had nothing to do adds no
	// line, so the list is a record of what happened rather than a fixed menu.
	// English, as every engine-authored string is; the front-end translates.
	Steps []string
}

// step records a stage of daily maintenance for the caller's report.
func (r *MaintReport) step(name string) { r.Steps = append(r.Steps, name) }

// dedupeSteps keeps the first occurrence of each stage. Catching several days
// up runs the same stages once per day, and a report that said "Restocking the
// food market" five times would describe the implementation rather than what
// happened; Days already says how many days ran.
func (r *MaintReport) dedupeSteps() {
	seen := make(map[string]bool, len(r.Steps))
	kept := r.Steps[:0]
	for _, s := range r.Steps {
		if !seen[s] {
			seen[s] = true
			kept = append(kept, s)
		}
	}
	r.Steps = kept
}

// DailyMaintenance brings the world up to today, running one full day of
// maintenance for each calendar day that has passed since the game clock last
// moved. A board nobody logged into for four days catches all four up on the
// next login, so LastMaintDate is the real date again once this returns.
//
// The clock CANNOT be allowed to lag. It dates every packet a board files
// (Packet.Date), so a board a few days behind reports its scores and news to
// the league under a day the rest of the league has already passed, and the gap
// only ever grows: this ran at most one day per call, so a night the board was
// down cost a day that nothing gave back. A league game advances whether or not
// anyone on a given board plays, and no scheduled task is needed for that —
// every login takes this path (internal/play).
//
// Catching up is a real simulation of those days, not a jump in the calendar:
// the AI barons take their turns, land and turns accrue, investments mature.
// What a returning player does NOT meet is several days of news at once, since
// each day's rollNews rolls the day before it out of view.
//
// A board dormant longer than MaxCatchUpDays simulates that many days and then
// snaps the clock to today, so a world untouched for a year cannot hold a
// caller's login (and every other node's, behind the same flock) simulating
// three hundred days.
//
// It is idempotent within a real day (LastMaintRun), so several callers logging
// in on the same day run it once between them. The first call on a brand-new
// world just records the date. Returns a MaintReport summarizing what it did.
func (w *World) DailyMaintenance(today string) MaintReport {
	// Before the configured Game Start Date, players may sign up but not play,
	// and the game does not advance. Pin the clock to today so it doesn't catch
	// up when the start date arrives.
	if !w.Config.GameStarted(today) {
		w.LastMaintDate = today
		return MaintReport{NotStarted: true}
	}
	// A frozen league runs no day. The thaw moves the clock on by the frozen
	// days, so they are skipped rather than caught up (ibbs_freeze.go).
	if w.Frozen {
		return MaintReport{Frozen: true}
	}
	// Spy reports age by the clock rather than the game day, so every pass
	// prunes them, including the ones below that run no day.
	w.pruneSpyDatabase(timeNow())
	// The first maintenance that runs with the game underway is the day it began.
	if w.StartedDate == "" {
		w.StartedDate = today
	}
	if w.LastMaintDate == "" {
		// First maintenance of a fresh game: play the AI barons' opening turns (they
		// were seeded with a full day's TurnsLeft) so the first human to log in meets
		// developed rivals, not static starting-state realms. Without this the AIs
		// sit idle until the next calendar day's maintenance.
		w.aiPlay(today)
		w.LastMaintDate = today
		return MaintReport{}
	}
	// LastMaintRun is the real date this last ran; LastMaintDate is the game
	// clock, which this call is about to bring level with it.
	if w.LastMaintRun == today || w.LastMaintDate >= today {
		w.removeDeadHusks()
		return MaintReport{}
	}
	var rep MaintReport
	for w.LastMaintDate < today {
		if MaxCatchUpDays > 0 && rep.Days >= MaxCatchUpDays {
			break
		}
		rep.Days++
		w.advanceOneDay(today, &rep)
	}
	w.LastMaintRun = today
	// Only reachable under a cap. The days beyond it are lost, but the clock is
	// not, or the board would go on filing packets under a stale date.
	if w.LastMaintDate < today {
		w.LastMaintDate = today
	}
	rep.dedupeSteps()
	// Sweep stale husks even when no day rolled over (e.g. a same-day -maint on
	// an already-current world), so past-day dead realms don't linger. A realm
	// that died today (DiedDay == GameDay) is kept by removeDeadHusks.
	w.removeDeadHusks()
	return rep
}

// advanceOneDay runs one game day of maintenance and steps the clock to the
// next date. Called once per day being caught up; see DailyMaintenance.
func (w *World) advanceOneDay(today string, rep *MaintReport) {
	w.releaseTradeDeals()
	{
		rep.step("Paying out trading market sales")
		w.settleMarketProceeds()                   // "Depositing trading market money" — pay sellers at day-end (#17)
		w.FoodMarketSupply = FoodMarketDailySupply // refill the food market for the new day (#19)
		rep.step("Restocking the food market")
		for _, e := range w.Empires {
			if e.Alive {
				e.LandAvailable += w.Config.LandPerDay // Daily Land Creation
				e.TurnsLeft = w.Config.TurnsPerDay
				// Fresh day: every per-day attack allotment resets.
				e.AttacksToday = 0
				e.LocalAttacksToday = 0
				e.GroupAttacksToday = 0
				e.TerrorOpsToday = 0
				e.BombingOpsToday = 0
				e.MissileUsedToday = nil // the three missiles clear together, as BRE clears them
				e.CovertOpsToday = nil
				e.RefundTaken = false
				e.LotteryTaken = false
				e.TurnProgress = TurnProgress{} // abandon any turn left uncommitted at rollover (#10)
			}
		}
		rep.step("Granting new land and refreshing turns")
		// Every covert agent sent out yesterday lands now, before anyone plays —
		// BRE's run_daily_maintenance drains the queue the same way. Ahead
		// of aiPlay so an AI's own operations wait a day exactly as a player's
		// do, rather than resolving inside the run that queued them.
		if len(w.CovertQueue) > 0 {
			rep.step("Resolving covert operations")
		}
		w.resolveCovertQueue()
		if len(w.Empires) > w.HumanCount() {
			rep.step("Playing the computer barons' turns")
		}
		// Before the day's turns, so a realm plays with the figures its Free Trade
		// partners left it. Silent, as in the original — no news, no recap line.
		w.freeTradeContagion()
		w.aiPlay(w.LastMaintDate)
		// Pirate raids are per-turn now (maybePirateRaid in PlayTurn), not a daily
		// sweep — so they land randomly across turns (~1-in-5) instead of clustering
		// on the day's first turn (#21).
		for _, e := range w.Empires {
			if e.Owner == "" {
				e.Events = nil
			}
		}
		for _, e := range w.Empires {
			if e.Alive && (e.landless() || e.People <= 0) {
				w.Kill(e)
			}
		}
		rep.step("Checking for fallen realms")
		// The AI turns above are played under the ending date, so their news
		// stays on that day. What follows (the Gooie's siege, a realm fading
		// away, the bank's new rate) happens at the rollover, so it is held back
		// and posted on the new day's page below.
		ending := w.NewsToday
		w.NewsToday = nil
		// The planet's own weapon goes off to war by itself once construction has
		// run (#114), and any weapon squatting here takes its daily bite (#112).
		if w.Annihilator != nil || len(w.Incoming) > 0 {
			rep.step("Resolving Gooie Kablooie operations")
		}
		w.LaunchDueAnnihilator()
		w.TickAnnihilator()
		w.RetireSpentAnnihilator()
		w.GameDay++
		// Sweep out husks whose death is now in the past so dead barons (AI
		// included) don't linger on the scoreboard or in the world. A realm
		// that died today (DiedDay == GameDay before the increment above) is
		// removed on this pass; the owner rebuilds on a later login.
		w.removeDeadHusks()
		// A caller who created a realm and never played a turn is erased; they may
		// start fresh whenever they next log in.
		before := len(w.Empires)
		w.removeUnplayedEmpires(today)
		w.removeIdleEmpires(today)   // abandoned realms fade out (#83)
		w.abandonOrphanAnnihilator() // and a weapon nobody is left to fund goes too
		if len(w.Empires) < before {
			rep.step("Clearing away abandoned realms")
		}
		for _, e := range w.Empires {
			if e.Alive {
				// Paid a share per turn, so every turn of the day reports the
				// same figure, which is how BRE shows it (cap/eots-ibbs-01.cap:
				// 14,699,020 on all ten turns of one day).
				w.matureInvestments(e, w.GameDay)
				w.matureLoans(e)
			}
		}
		rep.step("Settling investments and loans")
		w.expireSpyGuys() // a watcher's stay is a day shorter, silently (SpyGuy)
		w.expireThreats() // and what he warned of drops off the list once it is long past
		w.adjustInvestRate()
		rep.step("Setting the bank's rate")
		// Roll FIRST, then open the new day. Everything posted since the last
		// run belongs to the day that is ending; the Planetary Master line and
		// the Queen's proclamation are the new day's, and in the original they
		// are the first items under the Daily Bulletin box. Posting them before
		// the roll put them straight into YESTERDAY and left Today's News empty
		// every single day — which is what "No planetary bulletins." was.
		rollover := w.NewsToday
		w.NewsToday = ending
		w.rollNews()
		w.postMasterNews()
		w.postProclamationNews()
		w.NewsToday = append(w.NewsToday, rollover...)
		rep.step("Writing the daily news bulletin")
		if w.Config.GameLength > 0 && w.GameDay >= w.Config.GameLength {
			rep.step("Crowning the Planetary Master")
			w.endGame()
		}
		if next := w.nextDate(w.LastMaintDate); next != w.LastMaintDate {
			w.LastMaintDate = next
		} else {
			w.LastMaintDate = today // malformed date; snap to today rather than stall
		}
	}
}

// rollNews snapshots the day's planet totals into BulletinToday (rolling the
// previous snapshot into BulletinYesterday, with Change the per-field delta)
// and rolls NewsToday into NewsYesterday. advanceOneDay holds back the news its
// own run posts, so what rolls here is only what was posted before that run.
func (w *World) rollNews() {
	newTotals := planetTotals(w)
	prev := w.BulletinToday
	w.BulletinYesterday = w.BulletinToday
	w.BulletinToday = DailyBulletin{
		Totals: newTotals,
		Change: PlanetTotals{
			Population: newTotals.Population - prev.Totals.Population,
			Regions:    newTotals.Regions - prev.Totals.Regions,
			NetWorth:   newTotals.NetWorth - prev.Totals.NetWorth,
		},
	}
	w.NewsYesterday = w.NewsToday
	w.NewsToday = nil
}

func (w *World) nextDate(d string) string {
	t, err := time.Parse("2006-01-02", d)
	if err != nil {
		return d
	}
	return t.AddDate(0, 0, 1).Format("2006-01-02")
}

// DateForDay renders the calendar date of GameDay `day` as MM/DD/YYYY, the way
// BRE shows investment-maturity and loan-due dates. It is computed from Today and
// the current GameDay, so day == GameDay is today and future days project forward.
func (w *World) DateForDay(day int) string {
	t, err := time.Parse("2006-01-02", w.Today)
	if err != nil {
		return ""
	}
	return t.AddDate(0, 0, day-w.GameDay).Format("01/02/2006")
}

// popCapacity is the carrying capacity migration pulls the population toward.
// BINARY-VERIFIED against BRE's end-of-turn routine (BRE.OVR 0xD08A-0xD213):
//
//	capacity = Σ(regions × PopCap) × support/90 × 10/max(3, tax) + 50
//
// converted from BRE's population unit to IB's by PopBREUnitScale.
//
// Three factors move it, which is what makes migration a lever rather than a
// clock: WHAT you own (urban housing dwarfs everything else), how POPULAR you
// are, and how hard you TAX — the last two multiplicatively, so a heavily taxed
// realm with poor support has a fraction of the capacity its land could hold.
// Selling urban land or losing support lowers the capacity and people then
// drain away toward it, rather than via a separate housing-loss hit.
func (w *World) popCapacity(e *Empire) int {
	rows := w.regionsOf(e)
	var cap int64
	for _, g := range RegionTypes {
		cap += int64(*g.Count(&e.Regions)) * int64(rows[g].PopCap) // Waste's weight is zero
	}
	// The weights are BRE's, one unit to a million; IB counts twenty people to
	// that unit. Convert before the divisions rather than after, so the capacity
	// keeps its granularity instead of rounding in steps of twenty.
	cap *= PopBREUnitScale
	cap = cap * int64(e.Support) / PopCapSupportDivisor
	tax := e.Tax
	if tax < PopCapTaxFloor {
		tax = PopCapTaxFloor
	}
	return fitInt(cap*PopCapTaxNumerator/int64(tax) + PopCapBase*PopBREUnitScale)
}

// ErrAlreadySpecialized is returned when a realm's industry is already
// committed. The choice is permanent, so a second attempt keeps the first.
var ErrAlreadySpecialized = errors.New("Your industry is already specialized.")

// Specialize commits e's industry to one military good, permanently.
func (w *World) Specialize(e *Empire, g *Good) error {
	if e.Specialized != "" {
		return ErrAlreadySpecialized
	}
	e.Specialized = g.Plural
	return nil
}

// riotWeight is how many of RiotChanceDenom's draws raise a riot at this tax
// rate: tax² above RiotTaxFloor, none at or below it (see processEconomy).
func riotWeight(tax int) int {
	if tax <= RiotTaxFloor {
		return 0
	}
	return tax * tax
}

// RiotChancePct is the chance of a riot each turn at this tax rate, in whole
// percent, for a screen that quotes it. It is the roll's own weight.
func RiotChancePct(tax int) int {
	return min(riotWeight(tax)*100/RiotChanceDenom, 100)
}

// savingsInterest is one turn's interest on a bank balance: bank × rate / 1000 /
// turnsPerDay, rounded half up. BINARY-VERIFIED (process_end_of_turn, BRE.OVR
// unit 0xbdc6 +0x16be): BRE takes Round() of that quotient in Turbo Pascal
// reals, so 199 gold at 5.0% over ten turns earns 1 where truncation gave 0.
// The integer form matched the Real48 arithmetic on 200,000 sampled balances,
// rates and turn counts, exact halves included. int64: the product overflows
// int32 on a 32-bit build.
func savingsInterest(bank int64, rate int, turnsPerDay int64) int64 {
	d := 1000 * turnsPerDay
	return (2*bank*int64(rate) + d) / (2 * d)
}

// bankEndOfTurn runs the end-of-turn banking: the auto-deposit, then the
// turn's savings interest. It returns the interest a full bank could not hold,
// which the caller pays into gold in hand. TurnStartOverflowAhead runs it on a
// copy to predict the spill.
func (w *World) bankEndOfTurn(e *Empire) int64 {
	// "Deposit gold at End of Turn" is banked HERE, ahead of the interest, so the
	// turn's takings earn on the turn they were made rather than sitting idle
	// until the next one. It ran in the menu flow after PlayTurn until 2026-08-25,
	// which meant the deposit always missed that turn's interest. It stays behind
	// the pirate raid at the top of PlayTurn — banking early must not become a way
	// to keep gold out of the raiders' reach. Only a caller's realm has menu
	// preferences; the AI manages its own treasury.
	if e.Owner != "" && e.Prefs.DepositEndTurn && e.Gold > 0 {
		_ = w.Deposit(e, e.Gold)
	}
	interest := savingsInterest(e.Bank, w.Config.InterestRate, w.turnsPerDay())
	e.Bank += interest
	// Reported at the start of the next turn (#216), so it has to survive the
	// save between the two door runs.
	e.LastInterest = interest
	// A bank sitting at the cap pays its interest into the treasury rather than
	// having it destroyed: the cap limits what one purse holds, and a full purse
	// is no reason to burn the earnings. Gold has the same cap, so a baron whose
	// hand is full too still loses the overflow when processEconomy credits it.
	// BINARY-VERIFIED: process_end_of_turn +0x1722 banks only what fits under
	// 2,000,000,000 and adds the rest to gold in hand (+0x66, the field run_bank
	// prints as "gold in hand").
	over := max(0, e.Bank-w.MoneyCap())
	e.Bank -= over
	return over
}

func (w *World) processEconomy(e *Empire) {
	// Savings interest (BRE-faithful, config-help verified): the Interest Rate knob
	// is "the interest the bank gives in 10 days", so config/10 is the DAILY rate
	// (shown in View Bank Rates: config 50 → 5.0%/day). BRE credits it "at the end
	// of each turn", so per turn it is the daily rate spread across the day's turns:
	// interest = Bank × (InterestRate/10)/100 / TurnsPerDay = Bank × InterestRate /
	// (1000 × TurnsPerDay), ROUNDED to the nearest gold (savingsInterest).
	//
	// The whole balance earns. IB used to stop paying interest above 1.6 billion,
	// a figure that came from a player guide and turned out to be in neither
	// binary; the money cap is the only ceiling the bank has.
	if over := w.bankEndOfTurn(e); over > 0 {
		w.creditGold(e, over, say("bank interest"))
	}

	// Food growth was already credited at turn start (GrowFood); here we only
	// consume and then spoil. (Was `Food += FoodGrown - consumed`, which grew the
	// food at turn end where it couldn't be sold and always spoiled.)
	// Feeding the realm, and what going short costs (see morale.go): popular
	// support for the people's shortfall, military morale for the army's, and a
	// civil war when the people got under two thirds of their need. Both penalties
	// are pending, as BRE files them (see PendingSupportPenalty).
	// Only when the food stage did not already settle it. A baron answers the two
	// prompts and the food leaves the granary there (FeedGiven), as it does in the
	// original; the AI and a turn that never reached the stage are fed here.
	if !e.TurnProgress.Fed {
		w.feed(e)
	}
	// Likewise the civil-unrest step, which the human turn runs before its menus.
	if !e.TurnProgress.UnrestResolved {
		w.ResolveCivilUnrest(e)
	}

	// Food spoilage (BRE-verified by driving the original, 2026-07-16): FoodSpoilPct
	// (5%) of the ENTIRE stored food spoils each turn — floor(0.05 × food).
	// Technology decreases it (via tf). Food escrowed on the Trading Market counts
	// toward the total, so listing food doesn't dodge spoilage — only attacks
	// (#17); the same sum is what BRE's decay block tests against FoodSpoilFloor,
	// below which nothing rots at all. Spoilage comes out of the food in hand first,
	// then the listing.
	listedFood := w.MarketForSale(e.Name, "Food")
	if total := e.Food + listedFood; total > FoodSpoilFloor {
		spoiled := techLower(total*FoodSpoilPct/100, e.TechDecayFactor())
		e.LastSpoiled = spoiled
		fromStock := spoiled
		if fromStock > e.Food {
			fromStock = e.Food
		}
		e.Food -= fromStock
		w.spoilListedFood(e.Name, spoiled-fromStock)
	} else {
		e.LastSpoiled = 0
	}

	// Riots and popular support come first, as they open BRE's end-of-turn
	// routine: a riot's people are gone before migration measures the realm, and
	// migration's capacity reads the support this update leaves.
	w.endOfTurnSupport(e)

	// Migration: the population moves a slice of the way toward its carrying
	// capacity each turn. BINARY-VERIFIED shape (BRE.OVR 0xD219-0xD3CC); see
	// popCapacity for the capacity itself and docs/mechanics-reference.md for
	// the whole model.
	e.LastPopGrowth = 0
	capacity := w.popCapacity(e)
	// A percentage of the HEADROOM, not of the population, so a realm far below
	// capacity fills fast and one near it barely moves.
	growth := pctOf(capacity-e.People, w.rng.Intn(PopMoveJitter)+PopMoveMinPct)
	if growth < 0 {
		// Leaving is faster than arriving, and taxes drive it: a shrinking realm
		// loses people in proportion to the root of its tax rate.
		growth = -int(math.Sqrt(float64(e.Tax)) * float64(-growth) / PopDeclineTaxDivisor)
	}
	// Churn, so an empire sitting exactly at capacity still moves a little.
	growth += w.rng.Intn(max(1, capacity/PopChurnUpDivisor)) - w.rng.Intn(max(1, capacity/PopChurnDownDivisor))
	if e.Tax > PopPunitiveTaxRate {
		// Above a punitive rate people leave on top of everything else, whether
		// the realm was growing or shrinking.
		cut := pctOf(growth, PopPunitiveTaxPct)
		if cut < 0 {
			cut = -cut
		}
		growth -= cut
	}
	if ceiling := e.People / PopGrowthCeilingDivisor; growth > ceiling {
		growth = ceiling // no realm more than half again as big in one turn
	}
	if e.People+growth < 0 {
		growth = -e.People
	}
	if growth != 0 {
		e.People += growth
		e.LastPopGrowth = growth
	}

	// An unpopular realm makes the planet news whether or not it rioted this
	// turn, tested on the support the update above left (BRE.OVR 0xD5A3). It
	// costs nothing beyond the embarrassment. This is the only riot news there
	// is: write_riot_news has no other caller, so a tax riot itself makes none.
	if e.Support < LowSupportNewsCeil && w.rng.Intn(LowSupportNewsOdds) == 0 {
		w.postRiotNews(e)
	}

	if e.Gold > w.MoneyCap() {
		e.Gold = w.MoneyCap()
	}
	if e.Bank > w.MoneyCap() {
		e.Bank = w.MoneyCap()
	}
}

// endOfTurnSupport is the head of BRE's end-of-turn routine (process_end_of_turn,
// BRE.OVR 0xCE97-0xCFFF), verified against the disassembly and reproduced
// exactly by a live capture. A riot fires iff tax > RiotTaxFloor AND
// tax² >= Random(10000) — quadratic, so 1.4% a turn at 12% tax but 15% at 39% —
// and costs People/15 people and Tax/3 support, which BRE adds to the pending
// support penalty rather than applying. Then ONE update:
//
//	Support = clamp(Support − pending − (Tax−30)/10, 0, 100)
//
// where pending is everything the turn filed — the maintenance, crown-tax and
// food shortfalls less any support the baron paid for, plus the riot. Only
// after it do the two follow-on rules test the result: support under
// MoraleDrainSupport drains morale by the shortfall, and a rate under
// LowTaxBonusBelow buys back (LowTaxBonusBelow − Tax) while support is under
// LowTaxSupportCeil. IB applied the pending penalty after both until
// 2026-09-25, which let a paid-down penalty dodge the drain and the bonus test
// the wrong figure.
func (w *World) endOfTurnSupport(e *Empire) {
	e.LastRiot = false
	// The weight is zero at or below the floor, and the draw is skipped there.
	if rw := riotWeight(e.Tax); rw > 0 && rw >= w.rng.Intn(RiotChanceDenom) {
		e.LastRiot = true
		e.PendingSupportPenalty += e.Tax / RiotSupportDivisor
		e.People -= e.People / RiotPeopleDivisor
	}
	e.adjustSupport(-e.PendingSupportPenalty - (e.Tax-SupportTaxNeutral)/SupportTaxDivisor)
	e.PendingSupportPenalty = 0
	if e.Support < MoraleDrainSupport {
		e.adjustMorale(-(MoraleDrainSupport - e.Support))
	}
	// Taxing very lightly buys back support, but only while the realm is unhappy.
	if e.Tax < LowTaxBonusBelow && e.Support < LowTaxSupportCeil {
		e.adjustSupport(LowTaxBonusBelow - e.Tax)
	}
}
