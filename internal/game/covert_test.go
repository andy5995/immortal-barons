package game

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// A spy that gets through reports on the target and costs nothing. No agent
// count guarantees this — BRE's roll ignores both sides' agents (see
// covertRoll) — so the test spies until one lands.
func TestSendSpySuccess(t *testing.T) {
	w, a, d := newAttackerAndTarget(t)
	a.Agents = 50
	d.Agents = 0

	for i := 0; i < 50; i++ {
		before := a.Agents
		report, err := w.SendSpy(a, d)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(report.English(), d.Name) {
			continue // caught; try again
		}
		if a.Agents != before {
			t.Errorf("a spy that got through cost an agent: %d, want %d", a.Agents, before)
		}
		return
	}
	t.Fatal("50 spies in a row were all caught; the roll is not landing near 55%")
}

// covertTries bounds the retry loops in this file. EVERY local covert op is now
// resolved by BRE's own roll, which neither realm's agent count moves
// (covertRoll), so a test that needs one branch has to ask repeatedly rather
// than stack agents. The worst case is Bribery at 32.5%: 60 tries miss them all
// about once in 10^10 runs.
const covertTries = 60

// covertTestAgents is what runCovertUntil restocks the attacker to between
// attempts. Every effect op now spends an agent when it is QUEUED and hands it
// back only if it lands, so a loop of sixty tries would otherwise run the
// attacker dry and start returning ErrNoAgents.
const covertTestAgents = 10_000

// runCovert runs one operation the way a day of play does, and returns what the
// attacker is told. An EFFECT op only queues at the menu, so its report is the
// line the drain files on the attacker's recap; the two INFO ops resolve at the
// menu, so theirs is the value returned there. Which of the two happened is read
// off the queue rather than from a list of op names, so an op that changes side
// is followed rather than silently mis-read.
func runCovert(t *testing.T, w *World, a *Empire, run func() (Msg, error)) string {
	t.Helper()
	report, err := run()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(w.CovertQueue) == 0 {
		return report.English()
	}
	before := len(a.Events)
	w.resolveCovertQueue()
	if len(a.Events) != before+1 {
		t.Fatalf("a queued operation should file one line on the attacker's recap, got %d", len(a.Events)-before)
	}
	return a.Events[len(a.Events)-1].Text
}

// runCovertUntil repeats run until want accepts its report and returns that
// report, clearing the attacker's per-turn slots and restocking its purse and
// agents between attempts so only the roll varies.
func runCovertUntil(t *testing.T, w *World, a *Empire, run func() (Msg, error), want func(report string) bool) string {
	t.Helper()
	for i := 0; i < covertTries; i++ {
		a.TurnProgress = TurnProgress{}
		a.Gold = 1_000_000_000
		a.Agents = covertTestAgents
		if report := runCovert(t, w, a, run); want(report) {
			return report
		}
	}
	t.Fatalf("%d attempts never reached the branch under test", covertTries)
	return ""
}

// caught reports whether a covert report is the one the attacker gets when the
// agent is taken.
func caught(report string) bool {
	return strings.Contains(report, " caught and publicly executed ")
}

// TestCovertRollIgnoresTheTargetAndScalesWithDifficulty pins the two things
// BRE's one covert roll does that read as bugs. Both terms of the comparison are
// drawn from the ATTACKER, so neither realm's agents move the odds; and each op
// divides the attacker's own term by its own difficulty figure. The three rates
// are golden literals off BRE's formula — 0.1 + 0.9/(1+k) for k of 1, 2 and 3 —
// not the constants, so a retune has to bring new evidence with it. Several
// seeds, since one seed is one trajectory.
func TestCovertRollIgnoresTheTargetAndScalesWithDifficulty(t *testing.T) {
	const trials = 4000
	rate := func(seed int64, op CovertOp, attackerAgents, targetAgents int) float64 {
		w := NewWorldSeed(DefaultConfig(), seed)
		a := w.AddHuman("alice", "Alethia")
		d := w.AddHuman("bob", "Bobland")
		a.Agents, d.Agents = attackerAgents, targetAgents
		won := 0
		for i := 0; i < trials; i++ {
			if w.covertRoll(a, d, op) {
				won++
			}
		}
		return float64(won) / trials
	}
	cases := []struct {
		op   CovertOp
		want float64
	}{
		{OpSendSpy, 0.550},          // divisor 1
		{OpDemoralizeForces, 0.400}, // divisor 2
		{OpBribery, 0.325},          // divisor 3
	}
	for _, seed := range []int64{1, 7, 99, 2026} {
		for _, tc := range cases {
			for _, stock := range []struct {
				name             string
				attacker, target int
			}{
				{"a million against one", 1_000_000, 1},
				{"a million against a million", 1_000_000, 1_000_000},
			} {
				got := rate(seed, tc.op, stock.attacker, stock.target)
				if got < tc.want-0.05 || got > tc.want+0.05 {
					t.Errorf("seed %d, %s, %s: success rate %.3f, want %.3f",
						seed, tc.op, stock.name, got, tc.want)
				}
			}
		}
	}
}

// Covert ops charge their BRE gold cost per op (on top of the agent risk), and
// an op the attacker can't afford does nothing.
func TestCovertOpChargesGold(t *testing.T) {
	w, a, d := newAttackerAndTarget(t)
	a.Agents = 50
	d.Agents = 0
	a.Gold = 10_000
	if _, err := w.SendSpy(a, d); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if a.Gold != 10_000-CostSendSpy {
		t.Errorf("Send Spy should charge %d gold: Gold = %d, want %d", CostSendSpy, a.Gold, 10_000-CostSendSpy)
	}
}

// Spy on Relations charges the price its menu shows, which BRE does not: the
// original's report_spy_result serves both info ops and subtracts the slot-'1'
// fee — Send Spy's 5,000 — whichever one called it (BRE.OVR 0x016E73), while its
// menu advertises 100,000. IB charges the advertised figure DELIBERATELY; this
// test locks that divergence so it is not "corrected" to 5,000 by a later
// reading of the binary. It passes against the code as it stands, by design.
func TestSpyOnRelationsChargesTheFeeItAdvertises(t *testing.T) {
	w, a, d := newAttackerAndTarget(t)
	a.Agents, d.Agents = 50, 0

	a.Gold = 99_999 // one gold under the advertised fee
	if _, err := w.SpyOnRelations(a, d); !errors.Is(err, ErrCantAfford) {
		t.Fatalf("expected ErrCantAfford below the advertised 100,000, got %v", err)
	}
	if a.Gold != 99_999 {
		t.Errorf("a refused op must charge nothing: gold %d, want 99999", a.Gold)
	}

	a.Gold = 100_000
	if _, err := w.SpyOnRelations(a, d); err != nil {
		t.Fatal(err)
	}
	if a.Gold != 0 {
		t.Errorf("Spy on Relations should take the 100,000 it advertises: gold %d, want 0", a.Gold)
	}
}

func TestCovertOpTooPoor(t *testing.T) {
	w, a, d := newAttackerAndTarget(t)
	a.Agents = 50
	a.Gold = CostBribery - 1 // can't cover Bribery's fee
	agentsBefore := a.Agents
	if _, err := w.Bribery(a, d); !errors.Is(err, ErrCantAfford) {
		t.Fatalf("expected ErrCantAfford when too poor, got %v", err)
	}
	if a.Gold != CostBribery-1 || a.Agents != agentsBefore {
		t.Error("a failed (unaffordable) op must charge no gold and lose no agent")
	}
}

// The effect ops are capped PER OPERATION per DAY, at Config.TurnsPerDay: the
// same ceiling BRE reaches with one try of each per turn, but spendable whenever
// the baron likes rather than one per visit to the menu. The info ops (Send Spy,
// Spy on Relations) are exempt entirely, and the allowance clears at daily
// maintenance rather than at turn end.
func TestCovertEffectOpCappedPerDayPerOperation(t *testing.T) {
	w, a, d := newAttackerAndTarget(t)
	a.Agents, d.Agents = 500, 0
	a.Gold = 100_000_000
	allowed := w.Config.TurnsPerDay

	// The whole day's Stir Revolts, run back to back inside one turn.
	for i := 0; i < allowed; i++ {
		if _, err := w.StirRevolts(a, d); err != nil {
			t.Fatalf("Stir Revolts %d of %d should work: %v", i+1, allowed, err)
		}
	}
	if _, err := w.StirRevolts(a, d); !errors.Is(err, ErrCovertCapReached) {
		t.Fatalf("Stir Revolts past the day's allowance should be capped, got %v", err)
	}
	// A different operation holds its own allowance, untouched by the one above.
	if _, err := w.SetUp(a, d); err != nil {
		t.Errorf("a different effect op holds its own allowance: %v", err)
	}
	if _, err := w.DemoralizeForces(a, d); err != nil {
		t.Errorf("a different effect op holds its own allowance: %v", err)
	}
	if _, err := w.SendSpy(a, d); err != nil {
		t.Errorf("Send Spy is an info op, exempt from the cap: %v", err)
	}
	if _, err := w.SendSpy(a, d); err != nil {
		t.Errorf("an info op is exempt however often it is run: %v", err)
	}
	if _, err := w.SpyOnRelations(a, d); err != nil {
		t.Errorf("Spy on Relations is an info op, exempt from the cap: %v", err)
	}
	// A new turn alone buys nothing back — the allowance is the day's.
	a.TurnProgress = TurnProgress{}
	if _, err := w.StirRevolts(a, d); !errors.Is(err, ErrCovertCapReached) {
		t.Errorf("a fresh turn should not refill the day's allowance, got %v", err)
	}
	w.LastMaintDate = "2026-01-01"
	w.DailyMaintenance("2026-01-02")
	a.Gold, a.Agents = 100_000_000, 500
	if _, err := w.StirRevolts(a, d); err != nil {
		t.Errorf("the allowance should refill at daily maintenance: %v", err)
	}
}

func TestSendSpyNoAgents(t *testing.T) {
	w, a, d := newAttackerAndTarget(t)
	a.Agents = 0

	_, err := w.SendSpy(a, d)
	if !errors.Is(err, ErrNoAgents) {
		t.Fatalf("expected ErrNoAgents, got %v", err)
	}
}

func TestSupportDissensionsSuccess(t *testing.T) {
	w, a, d := newAttackerAndTarget(t)
	a.Agents = 50
	d.Agents = 0
	d.Troopers = 1000
	beforeEvents := 0

	// A foiled attempt files a victim event of its own, so the count is taken
	// afresh for the attempt that lands.
	report := runCovertUntil(t, w, a, func() (Msg, error) {
		beforeEvents = len(d.Events)
		return w.SupportDissensions(a, d)
	}, func(r string) bool { return !caught(r) })
	if report == "" {
		t.Error("expected a non-empty attacker report")
	}
	// Golden band from the LOCAL resolver (BRE.OVR 0x04C178): the share that
	// flees is Random(10)+10-Random(10) percent, so 1-19% of 1,000 goes and
	// 810-990 remain. The flat tenth asserted here before was IB's own.
	if d.Troopers < 810 || d.Troopers > 990 {
		t.Errorf("expected 810-990 troopers remaining, got %d", d.Troopers)
	}
	if len(d.Events) != beforeEvents+1 {
		t.Fatalf("expected one victim event, got %d new", len(d.Events)-beforeEvents)
	}
}

func TestSupportDissensionsNoAgents(t *testing.T) {
	w, a, d := newAttackerAndTarget(t)
	a.Agents = 0

	_, err := w.SupportDissensions(a, d)
	if !errors.Is(err, ErrNoAgents) {
		t.Fatalf("expected ErrNoAgents, got %v", err)
	}
}

// A caught spy costs the agent and alerts the victim. Stacking agents cannot
// force the branch any more, so the test spies until one is caught.
func TestSendSpyFailure(t *testing.T) {
	w, a, d := newAttackerAndTarget(t)
	a.Agents = 50
	d.Agents = 1000000

	for i := 0; i < 50; i++ {
		before, beforeEvents := a.Agents, len(d.Events)
		report, err := w.SendSpy(a, d)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !caught(report.English()) {
			continue // got through; try again
		}
		if a.Agents != before-1 {
			t.Errorf("caught spy: attacker has %d agents, want %d", a.Agents, before-1)
		}
		if len(d.Events) != beforeEvents+1 {
			t.Fatalf("caught spy raised %d victim events, want 1", len(d.Events)-beforeEvents)
		}
		return
	}
	t.Fatal("50 spies in a row all got through; the roll is not landing near 55%")
}

// A caught agent is lost and the victim is alerted. No fixture can force the
// branch — the roll ignores both realms' agents — so the op runs until one is
// foiled, and the assertions are made against that attempt.
func TestSupportDissensionsFailure(t *testing.T) {
	w, a, d := newAttackerAndTarget(t)
	a.Agents = 50
	d.Agents = 1000000
	d.Troopers = 1000

	agentsBefore, eventsBefore := 0, 0
	runCovertUntil(t, w, a, func() (Msg, error) {
		// An attempt that LANDS takes troopers, so the victim is restocked
		// before each one and the assertions below read the foiled attempt.
		d.Troopers = 1000
		agentsBefore, eventsBefore = a.Agents, len(d.Events)
		return w.SupportDissensions(a, d)
	}, caught)

	if d.Troopers != 1000 {
		t.Errorf("expected troopers unchanged at 1000, got %d", d.Troopers)
	}
	if a.Agents != agentsBefore-1 {
		t.Errorf("expected attacker to lose the caught agent, got %d agents, want %d", a.Agents, agentsBefore-1)
	}
	if len(d.Events) != eventsBefore+1 {
		t.Fatalf("expected one victim event, got %d new", len(d.Events)-eventsBefore)
	}
}

func TestStirRevoltsLowersSupport(t *testing.T) {
	w, a, d := newAttackerAndTarget(t)
	a.Agents, d.Agents, d.Support = 50, 0, 100
	runCovertUntil(t, w, a, func() (Msg, error) { return w.StirRevolts(a, d) },
		func(r string) bool { return !caught(r) })
	// Golden band from the LOCAL resolver (BRE.OVR 0x04C00C): support loses
	// Random(4)+5 POINTS, so 92-95 of 100. The x11/13 scaling asserted here
	// before came from the inter-BBS packet resolver, a different op table.
	if d.Support < 92 || d.Support > 95 {
		t.Errorf("expected support 92-95, got %d", d.Support)
	}
}

func TestCovertOpNeedsAnAgent(t *testing.T) {
	w, a, d := newAttackerAndTarget(t)
	a.Agents = 0
	if _, err := w.DemoralizeForces(a, d); !errors.Is(err, ErrNoAgents) {
		t.Errorf("expected ErrNoAgents, got %v", err)
	}
}

func TestDemoralizeForcesLowersMorale(t *testing.T) {
	w, a, d := newAttackerAndTarget(t)
	a.Agents, d.Agents, d.Morale = 50, 0, 100
	runCovertUntil(t, w, a, func() (Msg, error) { return w.DemoralizeForces(a, d) },
		func(r string) bool { return !caught(r) })
	// Golden band from the LOCAL resolver (BRE.OVR 0x04C2BD): morale loses
	// Random(5)+5 POINTS, so 91-95 of 100. The x6/7 scaling asserted here before
	// came from the inter-BBS packet resolver, a different op table.
	if d.Morale < 91 || d.Morale > 95 {
		t.Errorf("expected morale 91-95, got %d", d.Morale)
	}
}

// Both stats stop at CovertStatFloor however often they are ground at
// (BRE.OVR 0x04C02F for support, 0x04C2E0 for morale). Golden literal 5.
func TestCovertOpsFloorMoraleAndSupport(t *testing.T) {
	w, a, d := newAttackerAndTarget(t)
	a.Agents, d.Agents = 50, 0
	d.Morale, d.Support = 6, 6
	// Twice the passes the deterministic version needed: only about half of them
	// land now, and both stats have to be ground all the way down.
	for i := 0; i < 60; i++ {
		// A foiled attempt costs an agent, and about half of these are foiled.
		a.Gold, a.Agents = 10_000_000, 50
		a.CovertOpsToday = nil
		if _, err := w.DemoralizeForces(a, d); err != nil {
			t.Fatal(err)
		}
		a.CovertOpsToday = nil
		if _, err := w.StirRevolts(a, d); err != nil {
			t.Fatal(err)
		}
		w.resolveCovertQueue() // both agents land at the day's maintenance
	}
	if d.Morale != 5 || d.Support != 5 {
		t.Errorf("expected both stats held at 5, got morale %d support %d", d.Morale, d.Support)
	}
}

// BRE's local Bomb Enemy Targets picks ONE of six holdings at random and takes a
// slice of it. The six bands are golden literals from the resolver's own dispatch
// (BRE.OVR 0x04C39E, 0x04C427, 0x04C4B0, 0x04C539, 0x04C5C2, 0x04C64B), and over
// many strikes every one of the six has to be reached — a table wired to the
// wrong field would leave a holding untouched forever.
func TestBombEnemyTargetsHitsEverySlotInBand(t *testing.T) {
	bands := map[string][2]int{
		"People": {5, 14}, "Troopers": {5, 9}, "Agents": {5, 9},
		"Tanks": {5, 7}, "Jets": {5, 7}, "Food": {20, 89},
	}
	seen := map[string]bool{}
	for seed := int64(1); seed <= 3; seed++ {
		w := NewWorldSeed(DefaultConfig(), seed)
		a := w.AddHuman("a", "Alpha")
		d := w.AddHuman("d", "Delta")
		pastProtection(w)
		for i := 0; i < 200; i++ {
			a.Gold, a.Agents = 10_000_000, 10_000_000
			a.CovertOpsToday = nil
			d.Agents, d.People, d.Troopers = 100_000, 100_000, 100_000
			d.Tanks, d.Jets, d.Food = 100_000, 100_000, 100_000
			before := map[string]int{
				"People": d.People, "Troopers": d.Troopers, "Agents": d.Agents,
				"Tanks": d.Tanks, "Jets": d.Jets, "Food": d.Food,
			}
			if _, err := w.BombEnemyTargets(a, d); err != nil {
				t.Fatal(err)
			}
			w.resolveCovertQueue() // the agent only bombs at maintenance
			after := map[string]int{
				"People": d.People, "Troopers": d.Troopers, "Agents": d.Agents,
				"Tanks": d.Tanks, "Jets": d.Jets, "Food": d.Food,
			}
			hits := 0
			for name, was := range before {
				if after[name] == was {
					continue
				}
				hits++
				seen[name] = true
				lost, band := was-after[name], bands[name]
				if pct := lost * 100 / was; pct < band[0] || pct > band[1] {
					t.Fatalf("seed %d: %s lost %d%% of %d, want %d-%d%%", seed, name, pct, was, band[0], band[1])
				}
			}
			if hits > 1 {
				t.Fatalf("seed %d: one strike damaged %d holdings, want at most 1", seed, hits)
			}
		}
	}
	for name := range bands {
		if !seen[name] {
			t.Errorf("600 strikes never picked %s — is the six-slot table wired to it?", name)
		}
	}
}

func TestSetUpVoidsAlliance(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	a := w.AddHuman("a", "Alpha")
	a.Gold = 10_000_000 // afford covert op fees
	a.Agents = 1_000_000
	a.Protection = 0
	d := w.AddHuman("d", "Delta")
	d.Agents = 0
	partner := w.AddHuman("p", "PartnerLand")
	w.ProposeTreaty(d, partner, "Full Defense Alliance")
	w.AcceptTreaty(partner, d.Name, "Full Defense Alliance")

	// Set Up rolls once against each court, so it lands about 30% of the time.
	report := runCovertUntil(t, w, a, func() (Msg, error) { return w.SetUp(a, d) },
		func(r string) bool { return !caught(r) })
	if !strings.Contains(report, partner.Name) {
		t.Errorf("expected report to name the tricked ally %q, got %q", partner.Name, report)
	}
	if w.HasTreaty(d, partner, "Full Defense Alliance") {
		t.Error("expected the Full Defense Alliance to be voided")
	}
}

// Expose Enemy Ops shields against ONE realm — the one your bribed agent sits
// inside — and blocks nine of its attempts in ten rather than all of them
// (BRE.OVR 0x01701B writes the expiry per pair; 0x04BA48 reads it and lets one
// attempt in ten through). Both golden literals here are BRE's, not IB's: the
// exposed realm lands about 1 op in 20 (a tenth of the 55% an easy op would
// otherwise make), and an unexposed one is untouched at 55%.
func TestExposeEnemyOpsShieldsAgainstOneRealmOnly(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	a := w.AddHuman("a", "Alpha")
	a.Gold, a.Agents, a.Protection = 100_000_000, 1_000_000, 0
	exposed := w.AddHuman("d", "Delta")
	other := w.AddHuman("o", "Omega")
	exposed.Agents, other.Agents = 1_000_000, 1_000_000

	// The shield needs a bribed agent already inside the realm it shields
	// against; without one there is nothing to aim it at.
	if _, err := w.ExposeEnemyOps(a, exposed); !errors.Is(err, ErrNoBribedAgent) {
		t.Fatalf("expected ErrNoBribedAgent with no agent inside %s, got %v", exposed.Name, err)
	}
	a.Bribed = append(a.Bribed, exposed.Name)

	goldBefore, agentsBefore := a.Gold, a.Agents
	if _, err := w.ExposeEnemyOps(a, exposed); err != nil {
		t.Fatal(err)
	}
	// It spends no agent and takes no allowance: BRE's menu dispatches it
	// before it reaches either.
	if a.Agents != agentsBefore {
		t.Errorf("Expose Enemy Ops should spend no agent, %d -> %d", agentsBefore, a.Agents)
	}
	if a.Gold != goldBefore-CostExposeEnemyOps {
		t.Errorf("gold %d, want %d", a.Gold, goldBefore-CostExposeEnemyOps)
	}
	if len(a.CovertOpsToday) != 0 {
		t.Errorf("Expose Enemy Ops should take no allowance, got %v", a.CovertOpsToday)
	}

	const trials = 4000
	rate := func(from *Empire) float64 {
		won := 0
		for i := 0; i < trials; i++ {
			if w.covertRoll(from, a, OpSupportDissensions) {
				won++
			}
		}
		return float64(won) / trials
	}
	if got := rate(exposed); got < 0.02 || got > 0.09 {
		t.Errorf("the exposed realm landed %.3f of its ops, want near 0.055", got)
	}
	if got := rate(other); got < 0.50 || got > 0.60 {
		t.Errorf("an unexposed realm landed %.3f of its ops, want near 0.55 — the shield is not per realm", got)
	}
}

// bombRoutesFixture builds an attacker, a victim, the victim's trade partner and
// a realm the victim holds Protective Trade with, on the given seed. The
// attacker's covert roll is made certain (all the agents against none) so what
// varies is the strike's own dice, not whether the agent got in.
func bombRoutesFixture(t *testing.T, seed int64) (w *World, a, d, partner, guarded *Empire) {
	t.Helper()
	w = NewWorldSeed(DefaultConfig(), seed)
	a = w.AddHuman("a", "Alpha")
	a.Gold = 10_000_000
	a.Agents = 1_000_000
	d = w.AddHuman("d", "Delta")
	d.Agents = 0
	partner = w.AddHuman("p", "PartnerLand")
	partner.Agents = 0
	guarded = w.AddHuman("g", "GuardedLand")
	guarded.Agents = 0
	pastProtection(w)
	return w, a, d, partner, guarded
}

// pact puts ttype between two realms through the offer/accept path.
func pact(t *testing.T, w *World, from, to *Empire, ttype string) {
	t.Helper()
	w.ProposeTreaty(from, to, ttype)
	if !w.AcceptTreaty(to, from.Name, ttype) {
		t.Fatalf("AcceptTreaty %s between %s and %s failed", ttype, from.Name, to.Name)
	}
}

// bombDealQty is the round quantity every good in a test deal carries, so the
// 91-95% a bombed deal keeps is the golden 910-950.
const bombDealQty = 1000

// bombRoutesTrials is how many strikes a test throws at a standing deal. Each
// has a 1-in-9 chance of reaching it (a 1-in-3 landing roll and a 1-in-3 per-deal
// roll), so 200 leaves a miss at about 4e-11 — the tests below assert what
// happens when a strike lands, not that any single one does.
const bombRoutesTrials = 200

// pendingDeal records a deal from `from` on `to` directly. SendTradeDeal's pact,
// carrier and escrow requirements would put a second relation between the
// parties, which is the one thing these tests are measuring.
func pendingDeal(from, to *Empire) {
	to.TradeDeals = append(to.TradeDeals, TradeDeal{
		From:   from.Name,
		Send:   TradeBasket{Troopers: bombDealQty, Food: bombDealQty, Gold: bombDealQty},
		Demand: TradeBasket{Tanks: bombDealQty},
	})
}

// dealUntouched reports whether a deal pendingDeal recorded still carries
// everything it was given.
func dealUntouched(deal TradeDeal) bool {
	return deal.Send == (TradeBasket{Troopers: bombDealQty, Food: bombDealQty, Gold: bombDealQty}) &&
		deal.Demand == (TradeBasket{Tanks: bombDealQty})
}

// bombRoutes runs one Bomb Trade Routes strike through the helper the
// interplanetary op calls, skipping the fee so a test can repeat it. The
// fixture's deals all involve d, so the planet-wide strike is a strike on d.
func bombRoutes(w *World, _ *Empire) {
	if w.bombingLands() {
		w.bombRoutesEffect()
	}
}

// The Protective Trade guard belongs to the DEAL being bombed, not to the
// attacker: a deal whose own two parties hold the pact survives a strike from an
// unrelated third realm, while an unguarded deal standing beside it on the same
// realm is wrecked (BRE.OVR 0x051077). Both halves are properties rather than one
// trajectory, so several seeds.
func TestBombTradeRoutesSparesTheDealsOwnProtectivePartners(t *testing.T) {
	for seed := int64(1); seed <= 5; seed++ {
		w, _, d, partner, guarded := bombRoutesFixture(t, seed)
		pact(t, w, d, guarded, "Protective Trade")
		pendingDeal(guarded, d) // index 0: its own two parties hold the pact
		pendingDeal(partner, d) // index 1: its parties hold nothing

		wrecked := false
		for i := 0; i < bombRoutesTrials; i++ {
			bombRoutes(w, d)
			if !dealUntouched(d.TradeDeals[0]) {
				t.Fatalf("seed %d: a deal between Protective Trade partners was bombed", seed)
			}
			if !dealUntouched(d.TradeDeals[1]) {
				wrecked = true
			}
		}
		if !wrecked {
			t.Errorf("seed %d: %d strikes never touched the unguarded deal", seed, bombRoutesTrials)
		}
	}
}

// A deal waiting on a realm that has since died is still in transit: the
// original's walker reads every record with no alive test, and the goods go
// home to the sender when the husk is removed, so a strike still reaches them.
func TestBombTradeRoutesReachesADeadRealmsPendingDeals(t *testing.T) {
	for seed := int64(1); seed <= 5; seed++ {
		w, _, d, partner, _ := bombRoutesFixture(t, seed)
		pendingDeal(partner, d)
		w.Kill(d)
		wrecked := false
		for i := 0; i < bombRoutesTrials && !wrecked; i++ {
			bombRoutes(w, d)
			wrecked = !dealUntouched(d.TradeDeals[0])
		}
		if !wrecked {
			t.Errorf("seed %d: %d strikes never touched a deal waiting on a dead realm", seed, bombRoutesTrials)
		}
	}
}

// The attacker's own relations are never read. A realm holding Protective Trade
// with the VICTIM still wrecks a deal whose own two parties hold nothing, and the
// strike is neither refused nor refunded. Standing treaties are no longer touched
// at all — the op damages deals in transit, not the agreements behind them.
func TestBombTradeRoutesIgnoresTheAttackersOwnPact(t *testing.T) {
	for seed := int64(1); seed <= 5; seed++ {
		w, a, d, partner, _ := bombRoutesFixture(t, seed)
		pact(t, w, d, partner, "Free Trade Agreement")
		pact(t, w, a, d, "Protective Trade")
		pendingDeal(partner, d)

		wrecked := false
		for i := 0; i < bombRoutesTrials; i++ {
			bombRoutes(w, d)
			if !dealUntouched(d.TradeDeals[0]) {
				wrecked = true
			}
		}
		if !wrecked {
			t.Errorf("seed %d: the attacker's own pact shielded a deal it is not a party to", seed)
		}
		if !w.HasTreaty(d, partner, "Free Trade Agreement") {
			t.Errorf("seed %d: the op should damage deals, not sever standing agreements", seed)
		}
	}
}

// A bombed deal loses 5-9% of every good it is sending, gold included, and
// keeps the rest; what it demands back is not in transit and is untouched
// (BRE.OVR 0x051077 subtracts trunc(qty / 100 x pct) from the send basket at
// +0x0a only). The band is asserted as the golden 910-950 out of 1,000 rather
// than through the constants, so a retune fails here. One percentage serves
// the whole run (drawn at resolve_received_bombing +0x2bd), so every good in
// the deal is left with the same figure.
func TestBombTradeRoutesTakesFiveToNinePercent(t *testing.T) {
	for seed := int64(1); seed <= 5; seed++ {
		w, _, d, partner, _ := bombRoutesFixture(t, seed)
		landed := 0
		for i := 0; i < bombRoutesTrials; i++ {
			d.TradeDeals = nil
			pendingDeal(partner, d)
			bombRoutes(w, d)
			deal := d.TradeDeals[0]
			if dealUntouched(deal) {
				continue
			}
			landed++
			if deal.Demand != (TradeBasket{Tanks: bombDealQty}) {
				t.Fatalf("seed %d: the demand basket was bombed: %+v", seed, deal.Demand)
			}
			left := deal.Send.Troopers
			if left < 910 || left > 950 {
				t.Fatalf("seed %d: expected 910-950 of %d left after a strike, got %d", seed, bombDealQty, left)
			}
			if deal.Send.Food != left || deal.Send.Gold != left {
				t.Fatalf("seed %d: one strike left different shares: %+v", seed, deal.Send)
			}
		}
		if landed == 0 {
			t.Errorf("seed %d: %d strikes landed on nothing", seed, bombRoutesTrials)
		}
	}
}

// The share is subtracted, Trunc(qty x pct / 100), so the loss rounds down and
// what is kept rounds up. Golden figures, not the constants.
func TestBombDealBasketSubtractsTheShare(t *testing.T) {
	b := TradeBasket{Troopers: 999, Jets: 19, Gold: 1_000_000, Carriers: 1}
	bombDealBasket(&b, 9)
	want := TradeBasket{Troopers: 999 - 89, Jets: 19 - 1, Gold: 910_000, Carriers: 1}
	if b != want {
		t.Errorf("after a 9%% strike: got %+v, want %+v", b, want)
	}
}

// Two strikes in three come to nothing before a single deal is looked at
// (BRE.OVR 0x04a09a), on top of the one-in-three each deal has of escaping. With
// one deal standing that is 1 strike in 9 landing, against the 1 in 3 it would be
// with no void roll. A rate is a property of the dice, not of a seed, so it is
// measured over many trials on several seeds.
func TestBombTradeRoutesVoidsTwoStrikesInThree(t *testing.T) {
	const trials = 900
	for seed := int64(1); seed <= 3; seed++ {
		w, _, d, partner, _ := bombRoutesFixture(t, seed)
		landed := 0
		for i := 0; i < trials; i++ {
			d.TradeDeals = nil
			pendingDeal(partner, d)
			bombRoutes(w, d)
			if !dealUntouched(d.TradeDeals[0]) {
				landed++
			}
		}
		// A strike lands 1 in 3 and a landed strike hits a deal 2 in 3, so 2 in 9
		// of 900 is 200, with a standard deviation of 12.5. IB used to hit only 1
		// deal in 3 (1 in 9, about 100), which this range rules out.
		if landed < 150 || landed > 250 {
			t.Errorf("seed %d: %d of %d strikes landed, expected about 200 (2 in 9)", seed, landed, trials)
		}
	}
}

// BRE's market bombing reads no relation at all, so Protective Trade between
// attacker and victim does not shield a listing. The loss is asserted as the
// exact computed figure at a fixed share, which stays deterministic across seeds.
func TestBombTradingMarketIsNotGatedByAnyRelation(t *testing.T) {
	for seed := int64(1); seed <= 5; seed++ {
		w, a, d, _, _ := bombRoutesFixture(t, seed)
		pact(t, w, a, d, "Protective Trade")
		d.Tanks = 20
		if err := w.SetMarketListing(d, "Tank", 20, 1000); err != nil {
			t.Fatalf("seed %d: list: %v", seed, err)
		}
		w.bombMarketPosition(d, 7)
		if got := w.MarketForSale(d.Name, "Tank"); got != 18 {
			t.Errorf("seed %d: expected 18 tanks left after a 7%% strike, got %d", seed, got)
		}
	}
}

func TestUndermineInvestmentsReducesPrincipal(t *testing.T) {
	w, _, d := newAttackerAndTarget(t)
	d.Investments = []Investment{{Amount: 1000, Return: 1100, MaturesDay: w.GameDay + 3}}
	if lost := w.undermineEffect(d, 2); lost != 22 {
		t.Errorf("expected 22 of the return destroyed, got %d", lost)
	}
	if d.Investments[0].Amount != 980 {
		t.Errorf("expected 980 principal remaining, got %d", d.Investments[0].Amount)
	}
}

// BINARY-VERIFIED: a caught agent gives the attacker away; an operation that
// succeeds does not (BRE.OVR 0x016d67 for the local spy report, 0x04a96b and
// 0x04a09a for the two interplanetary paths). The whole family has to carry it,
// so this walks every covert op rather than the one that was changed first — a
// sibling left on the old wording would still pass a single-op test.
func TestFoiledCovertOpsNameTheAttacker(t *testing.T) {
	ops := []struct {
		name string
		run  func(*World, *Empire, *Empire) (Msg, error)
	}{
		{"SendSpy", (*World).SendSpy},
		{"SupportDissensions", (*World).SupportDissensions},
		{"DemoralizeForces", (*World).DemoralizeForces},
		{"SetUp", (*World).SetUp},
		{"SpyOnRelations", (*World).SpyOnRelations},
		{"Bribery", (*World).Bribery},
		{"StirRevolts", (*World).StirRevolts},
		{"BombEnemyTargets", (*World).BombEnemyTargets},
	}
	for _, op := range ops {
		w, a, d := newAttackerAndTarget(t)
		a.Gold, a.Agents = 1_000_000_000, 10_000
		// Exposing the attacker turns nine rolls in ten, so the foiled branch
		// comes up quickly; nothing can force it outright.
		d.ExposedFrom = map[string]int{a.Name: w.GameDay + ExposeOpsShieldDays}
		before := 0

		runCovertUntil(t, w, a, func() (Msg, error) {
			// A Bribery that lands would refuse the next attempt outright, and
			// would double a's odds from then on.
			a.Bribed = nil
			before = len(d.Events)
			return op.run(w, a, d)
		}, caught)

		if len(d.Events) != before+1 {
			t.Fatalf("%s: filed %d victim events, want 1", op.name, len(d.Events)-before)
		}
		if text := d.Events[before].Text; !strings.Contains(text, a.Name) {
			t.Errorf("%s: foiled event does not name the attacker %q: %q", op.name, a.Name, text)
		}
	}
}

// The other half of the same rule: an operation that lands leaves the target
// guessing. Naming the attacker there would make Expose Enemy Ops and Bribery
// pointless, since the name is the only thing they buy.
func TestSuccessfulCovertOpsStayAnonymous(t *testing.T) {
	w, a, d := newAttackerAndTarget(t)
	a.Gold, a.Agents = 1_000_000_000, 1_000
	d.Agents = 0
	before := 0

	runCovertUntil(t, w, a, func() (Msg, error) {
		d.Troopers, before = 10_000, len(d.Events)
		return w.SupportDissensions(a, d)
	}, func(r string) bool { return !caught(r) })

	if d.Troopers == 10_000 {
		t.Fatal("the op did not land, so this proves nothing about a success")
	}
	if len(d.Events) != before+1 {
		t.Fatalf("filed %d victim events, want 1", len(d.Events)-before)
	}
	if text := d.Events[before].Text; strings.Contains(text, a.Name) {
		t.Errorf("a successful covert op named the attacker: %q", text)
	}
}

// A strike that cuts into a trade deal tells both of its parties, naming the
// other and the share lost (an IB addition; BRE writes only the planet news).
// A deal the strike spared tells nobody. Several seeds, since which deals are
// hit is rolled.
func TestBombTradeRoutesTellsBothPartiesToADealItHit(t *testing.T) {
	for seed := int64(1); seed <= 5; seed++ {
		w, _, d, partner, guarded := bombRoutesFixture(t, seed)
		pact(t, w, d, guarded, "Protective Trade")
		pendingDeal(guarded, d) // spared every time: its parties hold the pact
		pendingDeal(partner, d)
		for _, e := range []*Empire{d, partner, guarded} {
			e.Events = nil
		}
		for i := 0; i < bombRoutesTrials && dealUntouched(d.TradeDeals[1]); i++ {
			w.bombRoutesEffect()
		}
		if dealUntouched(d.TradeDeals[1]) {
			t.Fatalf("seed %d: no strike reached the unguarded deal", seed)
		}
		lost := 100 - 100*d.TradeDeals[1].Send.Gold/bombDealQty
		want := fmt.Sprintf("%d%%", lost)
		if n := len(partner.Events); n != 1 || !strings.Contains(partner.Events[0].Text, "your trade deal to Delta") ||
			!strings.Contains(partner.Events[0].Text, want) {
			t.Errorf("seed %d: sender's events %+v, want one naming Delta and %s", seed, partner.Events, want)
		}
		if n := len(d.Events); n != 1 || !strings.Contains(d.Events[0].Text, "PartnerLand's trade deal to you") ||
			!strings.Contains(d.Events[0].Text, want) {
			t.Errorf("seed %d: recipient's events %+v, want one naming PartnerLand and %s", seed, d.Events, want)
		}
		if len(guarded.Events) != 0 {
			t.Errorf("seed %d: the spared deal's sender was told: %+v", seed, guarded.Events)
		}
	}
}

// A local Send Spy that gets in files its figures in the Spy Database for the
// realm that sent it and nobody else; intel from another planet stays shared.
func TestLocalSpyReportIsPrivateToTheSpier(t *testing.T) {
	w, a, d := newAttackerAndTarget(t)
	a.Agents = covertTries
	w.SpyDatabase = []SpyEntry{{SpyReport: SpyReport{Board: "Nova Hub", Empire: "Remote"}}}
	for i := 0; i < covertTries && len(w.SpyDatabase) == 1; i++ {
		if _, err := w.SendSpy(a, d); err != nil {
			t.Fatal(err)
		}
	}
	if len(w.SpyDatabase) != 2 {
		t.Fatalf("no spy got in, or one filed more than one report: %d entries", len(w.SpyDatabase))
	}
	r := w.SpyDatabase[1]
	if r.By != a.Name || r.Empire != d.Name || r.Land != d.Land {
		t.Errorf("filed %+v, want %s's figures bought by %s", r, d.Name, a.Name)
	}
	if got := w.SpyReportsFor(a); len(got) != 2 {
		t.Errorf("the spier reads %d reports, want its own and the remote one", len(got))
	}
	if got := w.SpyReportsFor(d); len(got) != 1 || got[0].Empire != "Remote" {
		t.Errorf("another realm reads %+v, want only the remote report", got)
	}
}

// One baron's spies cannot push another's private reports on the same realm out.
func TestSpyDatabasePrunesLocalReportsPerSpier(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	now := timeNow()
	entry := func(by string) SpyEntry {
		return SpyEntry{SpyReport: SpyReport{Empire: "Target"}, Filed: now, By: by}
	}
	w.SpyDatabase = []SpyEntry{entry("First")}
	for range SpyReportsPerRealm + 2 {
		w.SpyDatabase = append(w.SpyDatabase, entry("Second"))
	}
	w.pruneSpyDatabase(now)
	first, second := 0, 0
	for _, r := range w.SpyDatabase {
		switch r.By {
		case "First":
			first++
		case "Second":
			second++
		}
	}
	if first != 1 || second != SpyReportsPerRealm {
		t.Errorf("kept %d of First's and %d of Second's, want 1 and %d", first, second, SpyReportsPerRealm)
	}
}

// A local report follows its buyer and its subject through a rename, and goes
// when either realm is deleted, so a later realm taking the name reads nothing.
func TestLocalSpyReportsFollowRenameAndRemoval(t *testing.T) {
	w, a, d := newAttackerAndTarget(t)
	remote := SpyEntry{SpyReport: SpyReport{Board: "Nova Hub", Empire: d.Name}}
	w.SpyDatabase = []SpyEntry{
		{SpyReport: SpyReport{Empire: d.Name}, By: a.Name},
		remote,
	}
	oldTarget := d.Name
	if err := w.RenameEmpire(a, "Renamed"); err != nil {
		t.Fatal(err)
	}
	if err := w.RenameEmpire(d, "Retitled"); err != nil {
		t.Fatal(err)
	}
	if got := w.SpyReportsFor(a); len(got) != 2 || got[0].By != "Renamed" || got[0].Empire != "Retitled" {
		t.Fatalf("after the renames the buyer reads %+v", got)
	}
	if w.SpyDatabase[1].Empire != oldTarget {
		t.Errorf("a rename here rewrote another planet's realm: %+v", w.SpyDatabase[1])
	}
	w.RemoveEmpire(a)
	if len(w.SpyDatabase) != 1 || w.SpyDatabase[0].By != "" {
		t.Errorf("removing the buyer left %+v, want only the remote report", w.SpyDatabase)
	}
}

// A shared report on another planet's realm goes when that planet's roster
// stops listing it, follows it through a rename, and leaves other planets'
// reports and local ones alone.
func TestRemoteSpyReportsFollowTheRoster(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	w.SpyDatabase = []SpyEntry{
		{SpyReport: SpyReport{Board: "Bravo", Empire: "Charlie"}},
		{SpyReport: SpyReport{Board: "Bravo", Empire: "Delta"}},
		{SpyReport: SpyReport{Board: "Bravo", Empire: "Echo"}},
		{SpyReport: SpyReport{Board: "Golf", Empire: "Charlie"}},
		{SpyReport: SpyReport{Empire: "Charlie"}, By: "Local"},
	}
	w.ImportBoard(RemoteBoard{BoardID: "Bravo", Scores: []RemoteScore{
		{Empire: "Delta"},
		{Empire: "Foxtrot", FormerName: "Echo"},
	}})
	var got []string
	for _, r := range w.SpyDatabase {
		got = append(got, r.Board+"/"+r.Empire+"/"+r.By)
	}
	want := []string{"Bravo/Delta/", "Bravo/Foxtrot/", "Golf/Charlie/", "/Charlie/Local"}
	if !slices.Equal(got, want) {
		t.Errorf("Spy Database holds %q, want %q", got, want)
	}
}

// A score packet that arrives behind a later one from its board leaves the Spy
// Database alone, even on the same game date (#322).
func TestLateScorePacketKeepsSpyReports(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	w.ApplyPacket(Packet{FromBoard: "Bravo", Seq: 9, Date: "2026-10-01", Scores: []RemoteScore{{Empire: "Golf"}}})
	w.SpyDatabase = []SpyEntry{{SpyReport: SpyReport{Board: "Bravo", Empire: "Golf"}}}
	w.ApplyPacket(Packet{FromBoard: "Bravo", Seq: 8, Date: "2026-10-01", Scores: []RemoteScore{{Empire: "Hotel"}}})
	if len(w.SpyDatabase) != 1 {
		t.Errorf("a late packet left %d reports, want the 1 on Golf", len(w.SpyDatabase))
	}
}

// An effect op is refused under the caller's New Realm Protection and an info
// op is not, whoever calls: the rule was the covert menu's alone, so the
// computer barons ran effect ops from turn one.
func TestEffectOpsRefusedInProtection(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	a := w.AddHuman("a", "Alpha")
	a.Gold, a.Agents, a.Protection = 10_000_000, 10, 5
	d := w.AddHuman("d", "Delta")
	if _, err := w.StirRevolts(a, d); !errors.Is(err, ErrCovertInProtection) {
		t.Errorf("Stir Revolts in protection: err %v, want ErrCovertInProtection", err)
	}
	if _, err := w.SendSpy(a, d); err != nil {
		t.Errorf("Send Spy in protection: %v, want it allowed", err)
	}
}

// Sending an agent at a pact partner breaks the pact at the oath-breaker's
// price, whoever sends it.
func TestEffectOpBreaksAPact(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	a := w.AddHuman("a", "Alpha")
	a.Gold, a.Agents, a.Protection, a.Support = 10_000_000, 10, 0, 100
	d := w.AddHuman("d", "Delta")
	w.setRelation(a.Name, d.Name, tariffTradeAgreement)

	if _, err := w.StirRevolts(a, d); err != nil {
		t.Fatal(err)
	}
	if w.Relation(a, d) == tariffTradeAgreement || a.Support != 75 {
		t.Errorf("relation %q, support %d; want the pact broken and support 75", w.Relation(a, d), a.Support)
	}
}
