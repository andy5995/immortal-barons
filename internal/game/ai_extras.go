package game

// ai_extras.go — the parts of a player's turn the computer barons had no use
// for: the opening of the day's first sitting, specialization, SDI and selling
// agents. Each goes through the World call the menu uses, so a test run with
// barons exercises it.

// aiOpenDay is the AI's first sitting of the day, as showQueenRefund and
// showLottery run it for a player: the Queen's refund, then the lottery.
func (w *World) aiOpenDay(e *Empire) {
	if paid := w.TakeDailyRefund(e); paid > 0 {
		w.aiLog(e, "the Queen refunds %d gold", paid)
	}
	if !w.OpenLottery(e) || w.aiDraw(e, 101, 100) >= AILotteryPct || !w.BuyLotteryTicket(e) {
		return
	}
	ticket := make([]byte, LotteryLetters)
	for i := range ticket {
		ticket[i] = w.RandomLotteryLetter()
	}
	_, _, matches := w.DrawLottery(ticket)
	w.aiLog(e, "plays the lottery: %d matched, %d gold won", matches, w.PayLotteryPrize(e, matches))
}

// aiSpecialize commits the AI's industry, once, to the unit its personality
// builds most of, as soon as it has industry to commit.
func (w *World) aiSpecialize(e *Empire) {
	if e.Specialized != "" || e.Regions.Industrial == 0 {
		return
	}
	g := Turret
	switch e.aiProfile() {
	case AIProfileAggressor:
		g = Tank
	case AIProfileBalanced:
		g = Trooper
	}
	if err := w.Specialize(e, g); err == nil {
		w.aiLog(e, "specializes its industry in %s", g.Plural)
	}
}

// aiFundSDI puts a little gold into SDI now and then. It only matters against
// interplanetary missiles, which only a league test baron ever meets, so this is
// mostly coverage of the funding and its upkeep rather than a defense. A diplomat
// does it, since it is the realm that buys defense.
func (w *World) aiFundSDI(e *Empire) {
	if e.aiProfile() != AIProfileDiplomat || w.aiDraw(e, 102, 100) >= AISDIPct {
		return
	}
	if gold := pctOf(e.Gold-w.aiReserve(e), AISDIBudgetPct); gold > 0 {
		if level, err := w.FundSDI(e, gold); err == nil {
			w.aiLog(e, "funds SDI, now at %d", level)
		}
	}
}

// aiSellAgents sells agents past twice the AIAgentsPerRegion stockpile, which a
// realm that has lost land can be left holding, back down to the stockpile.
func (w *World) aiSellAgents(e *Empire) {
	keep := e.Land * AIAgentsPerRegion
	if e.Agents > 2*keep {
		w.SellAgents(e, e.Agents-keep)
	}
}
