package game

import (
	"fmt"
	"testing"
)

// A baron's share counts every detachment they have put into the strike, as the
// original's one slot per empire does: the capture that prompted this reported
// 6.06% for a join on top of jets committed earlier (cap/eots-ibbs-03.cap).
func TestGroupAttackShareCountsEveryDetachment(t *testing.T) {
	g := GroupAttack{Contributors: []Contribution{
		{Owner: "a", AttackForce: AttackForce{Troopers: 30_000}},
		{Owner: "b", AttackForce: AttackForce{Jets: 10_000}},
		{Owner: "b", AttackForce: AttackForce{Jets: 10_000}},
	}}
	// b: 40,000 of 70,000.
	if got := fmt.Sprintf("%.2f", g.SharePct("b")); got != "57.14" {
		t.Errorf("b's share = %s, want 57.14", got)
	}
	if got := fmt.Sprintf("%.2f", GroupAttack{}.SharePct("b")); got != "0.00" {
		t.Errorf("an empty strike = %s, want 0.00", got)
	}
}

// Jets on an interplanetary strike are capped by the carriers, a hundred to a
// carrier, and the carriers go with them. BINARY-VERIFIED against BRE's
// configure_attack_forces (BRE.OVR ovr_02b783 +0x138..+0x15b) and borne out by
// cap/eots-ibbs-02.cap: 10,536,803 jets and 104,398 carriers offer 10,439,800.
// Creating a party is exercised here; joining one and an individual strike
// commit through the same commitForce.
func TestIPAttackJetsNeedCarriers(t *testing.T) {
	cfg := DefaultConfig()
	cfg.IBBS, cfg.BoardID = true, "boardA"
	w := NewWorldSeed(cfg, 1)
	e := w.AddHuman("l", "Leader")
	e.Regions = RegionMix{Desert: 5000}
	e.Jets, e.Carriers, e.Gold = 10_000, 5, 1_000_000

	if _, err := w.CreateGroupAttack(e, "boardB", "Victim", GroupAttackHoursMin, AttackForce{Jets: 501}); err != ErrJetsNeedCarriers {
		t.Fatalf("501 jets on 5 carriers: err = %v, want ErrJetsNeedCarriers", err)
	}
	if e.Jets != 10_000 || e.Gold != 1_000_000 || len(w.GroupAttacks) != 0 {
		t.Fatalf("a refused strike changed something: jets %d, gold %d, parties %d", e.Jets, e.Gold, len(w.GroupAttacks))
	}
	if _, err := w.CreateGroupAttack(e, "boardB", "Victim", GroupAttackHoursMin, AttackForce{Jets: 500}); err != nil {
		t.Fatalf("500 jets on 5 carriers: %v", err)
	}
	if e.Jets != 9_500 || e.Carriers != 0 || w.GroupAttacks[0].Contributors[0].Carriers != 5 {
		t.Errorf("after sending 500 jets: jets %d, carriers %d home and %d away; want 9500, 0 and 5",
			e.Jets, e.Carriers, w.GroupAttacks[0].Contributors[0].Carriers)
	}
}

// The carriers come home with the survivors of a strike that landed, and all of
// them with a force that gave up waiting.
func TestIPAttackCarriersComeHome(t *testing.T) {
	wA, wB, attacker, _ := twoBoards(t)
	attacker.Jets, attacker.Carriers = 50_000, 600
	if _, err := wA.CreateIndividualAttack(attacker, "boardB", "Victim", NormalAttack, AttackForce{Troopers: 500_000, Jets: 50_000}); err != nil {
		t.Fatalf("CreateIndividualAttack: %v", err)
	}
	if attacker.Carriers != 100 {
		t.Fatalf("carriers home after sending 50,000 jets: %d, want 100", attacker.Carriers)
	}
	result := wB.receive(wA.Outbox[0])
	sent := wA.InFlight[0].Contributors[0].AttackForce
	back := result.Results[0].Survivors[0].AttackForce
	if back.Carriers != back.Jets*sent.Carriers/sent.Jets {
		t.Errorf("%d of %d jets came back with %d of %d carriers; want the same share",
			back.Jets, sent.Jets, back.Carriers, sent.Carriers)
	}
	wA.receive(result)
	if attacker.Carriers != 100+back.Carriers {
		t.Errorf("carriers after the return: %d, want %d", attacker.Carriers, 100+back.Carriers)
	}

	w := NewWorldSeed(DefaultConfig(), 1)
	w.Config.LostForcesDays = 3
	w.GameDay = 10
	e := w.AddHuman("baron-a", "Iron Coast")
	e.Carriers = 0
	w.InFlight = []InFlightStrike{{ID: 1, Kind: "attack", TargetBoard: "Far BBS", TargetEmpire: "Salt Marsh",
		Contributors: []Contribution{{Owner: "baron-a", AttackForce: AttackForce{Jets: 1_000, Carriers: 10}}}}}
	if got := w.ReturnLostForces(nil); got != 1 {
		t.Fatalf("recovered %d, want 1", got)
	}
	if e.Carriers != 10 {
		t.Errorf("a lost force brought home %d carriers, want 10", e.Carriers)
	}
}
