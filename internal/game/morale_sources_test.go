package game

import "testing"

// Golden literals for the morale and support writers that the reference-routine
// tests only mirror through their own constants (attack_effects_test.go,
// attack_ref_test.go). Each row is in the spec's "What lowers them" table, with
// its BRE.OVR address; a retuned constant has to fail here.

// Breaking a pact by attacking divides support and morale by four, THEN
// multiplies by three (break_diplomatic_treaty, the write at BRE.OVR 0x1A881).
// 99 and 98 both become 72; multiplying first would give 74 and 73.
func TestBreachingATreatyCostsAQuarterDividingFirst(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	a := w.AddHuman("a", "Alpha")
	b := w.AddHuman("b", "Bravo")
	w.setRelation(a.Name, b.Name, freeTradeAgreement)
	a.Support, a.Morale = 99, 98
	b.Support, b.Morale = 100, 100

	if rel := w.BreachTreaty(a, b); rel == "" {
		t.Fatal("no pact was breached, so the test proves nothing")
	}
	if a.Support != 72 || a.Morale != 72 {
		t.Errorf("breaker: support %d morale %d, want 72, 72", a.Support, a.Morale)
	}
	if b.Support != 100 || b.Morale != 100 {
		t.Errorf("the victim of the breach paid for it: %d / %d", b.Support, b.Morale)
	}
}

// Chemical: morale x3/4 and support x2/3, both rounded (BRE.OVR 0x110AE,
// 0x11109). Biological: morale halved and truncated, support x2/3 rounded
// (0x115FE, 0x11645). 98 x 3/4 = 73.5 rounds to 74; 99 / 2 truncates to 49;
// 100 x 2/3 = 66.7 rounds to 67.
func TestWMDStrikesBreakMoraleAndSupport(t *testing.T) {
	for _, c := range []struct {
		name         string
		strike       func(w *World, a, d *Empire) (string, error)
		morale       int
		wantM, wantS int
	}{
		{"chemical", (*World).ChemicalStrike, 98, 74, 67},
		{"biological", (*World).BiologicalStrike, 99, 49, 67},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, a, d := strikeWorld(1, 200, 3_000_000, 50_000)
			d.SDIFunding = 0
			d.syncSDI()
			d.Morale, d.Support = c.morale, 100
			if _, err := c.strike(w, a, d); err != nil {
				t.Fatal(err)
			}
			if d.Morale != c.wantM || d.Support != c.wantS {
				t.Errorf("morale %d support %d, want %d, %d", d.Morale, d.Support, c.wantM, c.wantS)
			}
		})
	}
}

// A beaten attacker loses Random(5)+5 morale, floored at 0 (BRE.OVR 0x104AE).
// Over many seeds every value 5-9 appears and nothing else does.
func TestLosingAnAttackCostsTheAttackerMorale(t *testing.T) {
	seen := map[int]bool{}
	for seed := int64(1); seed <= 200; seed++ {
		w, a, d := strikeWorld(seed, 200, 3_000_000, 50_000)
		a.Troopers, a.Morale = 1, 100
		if _, captured := w.Attack(a, d, AttackForce{Troopers: 1}); captured != 0 {
			t.Fatalf("seed %d: one trooper beat 50,000, so the test proves nothing", seed)
		}
		lost := 100 - a.Morale
		if lost < 5 || lost > 9 {
			t.Fatalf("seed %d: attacker lost %d morale, want 5-9", seed, lost)
		}
		seen[lost] = true
	}
	for n := 5; n <= 9; n++ {
		if !seen[n] {
			t.Errorf("200 lost attacks never cost %d morale: %v", n, seen)
		}
	}

	w, a, d := strikeWorld(1, 200, 3_000_000, 50_000)
	a.Troopers, a.Morale = 1, 3
	w.Attack(a, d, AttackForce{Troopers: 1})
	if a.Morale != 0 {
		t.Errorf("morale 3 after a lost attack is %d, want floored at 0", a.Morale)
	}
}
