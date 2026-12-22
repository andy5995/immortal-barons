package game

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// ai_league.go — the league test baron: a computer baron for a board in an
// inter-BBS league, so a test run carries real cross-board traffic (#429). It
// exists only for tests; IB_RIG_BARONS is the one thing that seeds it.
//
// It has an Owner, which an ordinary baron does not. Everything between boards
// names a realm by its owner (a strike's contributors, a bid's escrow, the
// realms a board exports), so a baron with none would never get its forces back.
// Holding a handle, it takes the same path a caller's realm does, and that path
// is what is under test. LeagueAI is what says no caller is behind it.

// IsAI reports whether the computer plays this realm: an ordinary baron, which
// has no owner, or a league test baron, which has one of its own.
func (e *Empire) IsAI() bool { return e.Owner == "" || e.LeagueAI }

// ErrNotLeagueBoard refuses league test barons on a stand-alone board, where
// there is nobody for them to act against.
var ErrNotLeagueBoard = errors.New("league test barons need a board in an inter-BBS league")

// AddLeagueAIEmpires founds up to n league test barons and returns how many it
// added. AddAIEmpires goes on refusing a league board, so nothing that seeds
// ordinary barons can reach this by accident.
//
// The handle carries the board's name: the league's duplicate-user check would
// otherwise lock out a baron as one caller playing on several boards.
func (w *World) AddLeagueAIEmpires(n int) (int, error) {
	if !w.Config.IBBS {
		return 0, ErrNotLeagueBoard
	}
	used := w.empireNames()
	start := w.Config
	start.StartingRegions = AILeagueStartRegions
	added := 0
	for num := 1; added < n; num++ {
		owner := OwnerKey(fmt.Sprintf("test baron %d of %s", num, w.Config.BoardID))
		if w.FindByOwner(owner) != nil {
			continue
		}
		slot := w.freeSlot()
		name, ok := w.newAIName(used)
		if slot == 0 || !ok {
			break
		}
		used[strings.ToLower(name)] = true
		e := w.newEmpire(name, owner, start, w.GameDay)
		e.Slot, e.LeagueAI, e.Protection = slot, true, 0
		e.AIProfile = aiProfiles[added%len(aiProfiles)]
		e.AISkill = AISkillSharp
		e.Prefs.DepositEndTurn = false // it manages its own treasury, as every baron does
		e.Gold = AILeagueStartGold
		e.Troopers, e.Jets, e.Carriers = AILeagueStartTroopers, AILeagueStartJets, CarriersToLift(AILeagueStartJets)
		e.Turrets, e.Tanks, e.Bombers = AILeagueStartTurrets, AILeagueStartTanks, AILeagueStartBombers
		e.Agents = AILeagueStartAgents
		w.insertEmpire(e)
		added++
	}
	return added, nil
}

// aiLeagueFund is the gold a league test baron holds back from its spending for
// the interplanetary step, as aiMissileFund does for a missile.
func (w *World) aiLeagueFund(e *Empire) int64 {
	if !e.LeagueAI {
		return 0
	}
	return max(0, min(e.Gold-w.aiReserve(e), AILeagueWarChest))
}

// aiLeagueOp is one kind of interplanetary action. run is given the round, which
// goes up by one each time the baron has been through every kind, and uses it to
// take the next variant and the next target. A nil error means it acted.
type aiLeagueOp struct {
	name string
	run  func(w *World, e *Empire, boards []string, round int) error
}

// aiLeagueOps is what a league test baron rotates through, one a turn. A Gooie
// Kablooie is left out: a planet builds one at a time, and the rig's gooie run
// covers it.
var aiLeagueOps = []aiLeagueOp{
	{"individual attack", (*World).aiLeagueStrike},
	{"terrorist op", (*World).aiLeagueTerror},
	{"trade bid", (*World).aiLeagueBid},
	{"special operation", (*World).aiLeagueSpecial},
	{"group attack", (*World).aiLeagueGroup},
	{"trade deal", (*World).aiLeagueDeal},
	{"message", (*World).aiLeagueMessage},
	{"SpyGuy", (*World).aiLeagueSpyGuy},
}

// errAILeagueIdle is an op with nothing to act on this turn.
var errAILeagueIdle = errors.New("nothing to act on")

// aiLeagueTurn is a league test baron's InterPlanetary step. It takes one action
// by rotation, never by chance, so a run of known length covers every kind.
//
// Most of the menu needs a turn played first that day, so the day's first turn
// is skipped here too. The menu also keeps a realm in New Realm Protection from
// acting, and offers only planets it holds scores for.
//
// Land won on another planet is placed first, on any turn: it comes home untyped,
// into the pool only a player's region picker would otherwise empty.
func (w *World) aiLeagueTurn(e *Empire) {
	if !e.LeagueAI {
		return
	}
	w.aiPlaceSpoils(e, e.PendingRegions)
	if e.Protection > 0 || w.TurnOfDay(e) < 2 {
		return
	}
	boards := w.ScoredBoards()
	if len(boards) == 0 {
		return
	}
	w.aiLeagueOffice(e, boards)
	w.aiLeagueStock(e)
	n := len(aiLeagueOps)
	op := aiLeagueOps[(e.TurnsPlayed+e.Slot)%n]
	// Realms on one planet start their rounds apart, so together they reach
	// every variant sooner.
	round := e.TurnsPlayed/n + e.Slot*AILeagueRoundStep
	if err := op.run(w, e, boards, round); err != nil {
		w.aiLog(e, "%s not sent: %v", op.name, err)
		return
	}
	w.aiLog(e, "%s sent (round %d)", op.name, round)
}

// aiLeagueOffice keeps the planet's trade open. The barons all vote for the
// first of them living, and whoever holds the office marks every planet it has
// filed nothing about as Allied, since a bid is taken only between allied
// planets.
func (w *World) aiLeagueOffice(e *Empire, boards []string) {
	if v := w.FindByOwner(e.CoordinatorVote); v == nil || !v.Alive {
		for _, c := range w.Empires {
			if c.LeagueAI && c.Alive {
				w.VoteCoordinator(e, c.Owner)
				break
			}
		}
	}
	if w.BBSCoordinator() != e {
		return
	}
	for _, b := range boards {
		if w.PlanetRelationWith(b) == PlanetNone {
			w.SetPlanetRelationWith(b, PlanetAllied)
			w.aiLog(e, "marks %s Allied", b)
		}
	}
}

// aiLeagueStock keeps turrets on the market for other planets to bid on, at the
// shop's price so no baron here buys them first (aiShopMarket wants a discount).
func (w *World) aiLeagueStock(e *Empire) {
	if w.MarketForSale(e.Name, Turret.Singular) > 0 {
		return
	}
	if err := w.SetMarketListing(e, Turret.Singular, min(e.Turrets, AILeagueListTurrets), w.UnitPrice(e, Turret)); err != nil {
		w.aiLog(e, "listing turrets refused: %v", err)
	}
}

// aiLeagueTarget is the realm to act on: the round picks the planet, then the
// realm among those its last scores did not show in protection.
func (w *World) aiLeagueTarget(boards []string, round int) (board, realm string, err error) {
	board = boards[round%len(boards)]
	var open []string
	for _, b := range w.RemoteBoards {
		if b.BoardID != board {
			continue
		}
		for _, s := range b.Scores {
			if !s.Protected {
				open = append(open, s.Empire)
			}
		}
	}
	if len(open) == 0 {
		return "", "", errAILeagueIdle
	}
	return board, open[aiLeagueLap(boards, round)%len(open)], nil
}

// aiLeagueLap goes up by one each time the rounds have been through every
// planet. A choice between an even number of variants goes by the lap: by the
// round, two planets would each only ever get half of them.
func aiLeagueLap(boards []string, round int) int { return round / len(boards) }

// aiLeagueForce is the share of the army one interplanetary attack takes.
func aiLeagueForce(e *Empire) (AttackForce, error) {
	f := FullForce(e).perType(func(n int) int { return int(pctOf(int64(n), AILeagueForcePct)) })
	if f.Empty() {
		return f, errAILeagueIdle
	}
	return f, nil
}

func (w *World) aiLeagueStrike(e *Empire, boards []string, round int) error {
	board, realm, err := w.aiLeagueTarget(boards, round)
	if err != nil {
		return err
	}
	f, err := aiLeagueForce(e)
	if err != nil {
		return err
	}
	kinds := []AttackKind{QuickStrike, NormalAttack, ExtendedBattle}
	_, err = w.CreateIndividualAttack(e, board, realm, kinds[round%len(kinds)], f)
	return err
}

// aiLeagueGroup joins a party another realm has standing, or else forms one:
// against one realm and against the whole planet by turns.
func (w *World) aiLeagueGroup(e *Empire, boards []string, round int) error {
	f, err := aiLeagueForce(e)
	if err != nil {
		return err
	}
	for _, g := range w.GroupAttacks {
		in := slices.ContainsFunc(g.Contributors, func(c Contribution) bool { return c.Owner == e.Owner })
		if !in && !g.Due(timeNow(), w.GameDay) {
			return w.JoinGroupAttack(e, g.ID, f)
		}
	}
	board, realm, err := w.aiLeagueTarget(boards, round)
	if err != nil {
		return err
	}
	if aiLeagueLap(boards, round)%2 == 1 {
		realm = ""
	}
	_, err = w.CreateGroupAttack(e, board, realm, GroupAttackHoursMin, f)
	return err
}

func (w *World) aiLeagueTerror(e *Empire, boards []string, round int) error {
	board, realm, err := w.aiLeagueTarget(boards, round)
	if err != nil {
		return err
	}
	op := TerrorOpSpy + TerrorOpType(round%int(TerrorOpSabotageHQ))
	_, err = w.SendTerror(e, board, realm, AILeagueTerrorAgents, op)
	return err
}

func (w *World) aiLeagueSpecial(e *Empire, boards []string, round int) error {
	board, realm, err := w.aiLeagueTarget(boards, round)
	if err != nil {
		return err
	}
	ops := []SpecialOp{OpBombFood, OpNuclear, OpBombMarket, OpChemical, OpBombRoutes, OpSabre, OpUndermine}
	ops = slices.DeleteFunc(ops, func(op SpecialOp) bool { return w.specialOpDisabled(op) != nil })
	if len(ops) == 0 {
		return errAILeagueIdle
	}
	op := ops[round%len(ops)]
	if op.TargetsPlanet() {
		return w.SendBombingRuns(e, board, op, 1)
	}
	return w.SendSpecialOp(e, board, realm, op, round%(SabreDialMax+1))
}

// aiLeagueDeal ships a small mixed basket, one of every kind of cargo.
func (w *World) aiLeagueDeal(e *Empire, boards []string, round int) error {
	board, realm, err := w.aiLeagueTarget(boards, round)
	if err != nil {
		return err
	}
	return w.SendIPTradeDeal(e, board, realm, TradeBasket{
		Troopers: AILeagueDealUnits, Turrets: AILeagueDealUnits, Tanks: AILeagueDealUnits,
		Food: AILeagueDealUnits, Gold: AILeagueDealUnits,
	})
}

func (w *World) aiLeagueBid(e *Empire, _ []string, round int) error {
	allied := w.AlliedMarketBoards()
	if len(allied) == 0 {
		return ErrNotAllied
	}
	board := allied[round%len(allied)]
	offers := w.RemoteMarket(board)
	if len(offers) == 0 {
		return errAILeagueIdle
	}
	o := offers[round/len(allied)%len(offers)]
	_, err := w.SendTradeBid(e, board, o.Realm, o.Good, min(o.Qty, AILeagueBidUnits), o.Price)
	return err
}

// aiLeagueMessage writes by each form of address the IP Messages menu has. The
// text names the sender and the day, so a message read in a test says what sent
// it.
func (w *World) aiLeagueMessage(e *Empire, boards []string, round int) error {
	board, realm, err := w.aiLeagueTarget(boards, round)
	if err != nil {
		return err
	}
	body := fmt.Sprintf("Test message from %s, day %d.", e.Name, w.GameDay)
	switch aiLeagueLap(boards, round) % 4 {
	case 0:
		w.SendIPMessageToBarons(e, board, []string{realm}, body)
	case 1:
		w.SendIPMessage(e, []string{board}, false, body)
	case 2:
		w.SendIPMessage(e, []string{board}, true, body)
	default:
		w.SendIPMessage(e, boards, false, body)
	}
	return nil
}

func (w *World) aiLeagueSpyGuy(e *Empire, boards []string, round int) error {
	return w.SendSpyGuy(e, boards[round%len(boards)], 1+round%AILeagueSpyGuyDays)
}
