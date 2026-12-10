package game

import "testing"

// The percentage-based terror ops take Base+Random(Spread) percent of one
// field. Golden bands from resolve_received_covert_operation (BRE.OVR
// 0x04a96b); see TerrorOpLosses. A field of 10,000 makes every percent exactly
// 100 units, so the band's both ends have to be seen — a Spread off by one
// either way would miss one end or overshoot it.
func TestTerrorPercentOpsTakeTheirBand(t *testing.T) {
	cases := []struct {
		op     TerrorOpType
		field  func(*Empire) *int
		lo, hi int // percent, inclusive
	}{
		{TerrorOpBombIntel, func(e *Empire) *int { return &e.Agents }, 2, 4},
		{TerrorOpDissensions, func(e *Empire) *int { return &e.Troopers }, 2, 4},
		{TerrorOpBombAirBases, func(e *Empire) *int { return &e.Jets }, 3, 7},
		{TerrorOpEmigrations, func(e *Empire) *int { return &e.People }, 4, 10},
		{TerrorOpBombFood, func(e *Empire) *int { return &e.Food }, 0, 29},
	}
	for _, c := range cases {
		t.Run(c.op.String(), func(t *testing.T) {
			w := NewWorldSeed(DefaultConfig(), 5)
			e := &Empire{}
			seen := map[int]bool{}
			for i := 0; i < 2000; i++ {
				*c.field(e) = 10_000
				landed := w.applyTerrorOp(c.op, e)
				pct := (10_000 - *c.field(e)) / 100
				if pct < c.lo || pct > c.hi {
					t.Fatalf("took %d%%, want %d-%d%%", pct, c.lo, c.hi)
				}
				if landed != (pct > 0) {
					t.Fatalf("reported landed=%v for a %d%% loss", landed, pct)
				}
				seen[pct] = true
			}
			if !seen[c.lo] || !seen[c.hi] {
				t.Errorf("2000 strikes never reached both ends of %d-%d%%: %v", c.lo, c.hi, seen)
			}
		})
	}
}

// Demoralize keeps 6/7 of morale and Propaganda 11/13 of support, truncated,
// per landed agent (BRE.OVR 0x4AC91 and 0x4AE61). Golden literals, compounded.
func TestTerrorMoraleAndSupportScaleEachAgent(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	e := &Empire{Morale: 100, Support: 100}
	for _, want := range []int{85, 72, 61, 52} {
		if !w.applyTerrorOp(TerrorOpDemoralize, e) {
			t.Fatal("demoralize reported no effect on a nonzero morale")
		}
		if e.Morale != want {
			t.Fatalf("morale %d, want %d", e.Morale, want)
		}
	}
	for _, want := range []int{84, 71, 60, 50} {
		if !w.applyTerrorOp(TerrorOpPropaganda, e) {
			t.Fatal("propaganda reported no effect on a nonzero support")
		}
		if e.Support != want {
			t.Fatalf("support %d, want %d", e.Support, want)
		}
	}
	// A stat already at zero cannot fall, and the op says so.
	e.Morale, e.Support = 0, 0
	if w.applyTerrorOp(TerrorOpDemoralize, e) || w.applyTerrorOp(TerrorOpPropaganda, e) {
		t.Error("an op that changed nothing reported landing")
	}
}

// Sabotage HQ is a flat 15 points per agent, floored at zero (+0x87C in
// resolve_received_covert_operation, BRE.OVR 0x04a96b).
func TestTerrorSabotageHQTakesFifteenPoints(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	e := &Empire{HQ: 40}
	for _, want := range []int{25, 10, 0} {
		if !w.applyTerrorOp(TerrorOpSabotageHQ, e) {
			t.Fatalf("sabotage at HQ %d reported no effect", e.HQ)
		}
		if e.HQ != want {
			t.Fatalf("HQ %d, want %d", e.HQ, want)
		}
	}
	if w.applyTerrorOp(TerrorOpSabotageHQ, e) {
		t.Error("sabotage of an HQ at zero reported landing")
	}
}

// The packet path applies the op once per agent that got through: a batch's
// damage compounds, and the count it reports is the count it applied. Checked
// on morale, whose per-agent step is exact.
func TestTerrorBatchAppliesOncePerLandedAgent(t *testing.T) {
	mostHits := 0
	for seed := int64(1); seed <= 20; seed++ {
		cfg := DefaultConfig()
		cfg.BoardID = "boardB"
		w := NewWorldSeed(cfg, seed)
		target := w.AddHuman("victim", "Victim")
		target.Protection, target.Agents, target.Morale = 0, 10_000, 100

		res := w.resolveRemoteTerror(RemoteTerror{
			ID: 1, FromBoard: "boardA", TargetEmpire: "Victim",
			Agents: 6, Op: TerrorOpDemoralize, Strength: 10_000,
		})

		mostHits = max(mostHits, res.Hit)
		want := 100
		for i := 0; i < res.Hit; i++ {
			want = want * 6 / 7
		}
		if target.Morale != want {
			t.Fatalf("seed %d: %d agents landed, morale %d, want %d", seed, res.Hit, target.Morale, want)
		}
		if res.Hit+res.Caught > 6 {
			t.Fatalf("seed %d: %d landed + %d caught exceeds the 6 sent", seed, res.Hit, res.Caught)
		}
	}
	// With no seed landing two agents, the compounding was never exercised.
	if mostHits < 2 {
		t.Fatalf("no seed landed more than %d agents, so the test proves nothing", mostHits)
	}
}
