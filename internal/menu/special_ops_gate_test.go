package menu

import (
	"strings"
	"testing"

	"github.com/andy5995/immortal-barons/internal/game"
)

// The sysop's three special-attack switches take their operations off the
// menus — and off the RIGHT menus. BINARY-VERIFIED reach: each byte has exactly
// two testers in BRE, the editor that sets it and one menu that reads it, and
// none of them is a local menu. Missile Ops governs Special Operations, not the
// Attack menu's own WMDs; Bombing Ops governs Special Operations, not Bomb
// Enemy Targets on the Covert menu.
func TestSpecialOpSwitchesHideTheirOperations(t *testing.T) {
	cases := []struct {
		name   string
		set    func(w *ctx)
		menu   func(m *Menus) *Menu
		key    rune
		label  string
		hidden bool
	}{
		{"missiles off hides Nuclear Assault", func(w *ctx) { w.Config.MissileOps = false },
			func(m *Menus) *Menu { return m.IPSpecial }, '5', "Nuclear Assault", true},
		{"missiles on keeps Nuclear Assault", func(w *ctx) { w.Config.MissileOps = true },
			func(m *Menus) *Menu { return m.IPSpecial }, '5', "Nuclear Assault", false},
		{"missiles off leaves the LOCAL Nuclear Attack alone", func(w *ctx) { w.Config.MissileOps = false },
			func(m *Menus) *Menu { return m.Attack }, 'N', "Nuclear Attack", false},
		{"bombing off hides Bomb Food Market", func(w *ctx) { w.Config.BombingOps = false },
			func(m *Menus) *Menu { return m.IPSpecial }, '1', "Bomb Food Market", true},
		// A spent daily allowance takes the four bombing ops off the menu
		// (BRE.OVR ovr_029088 +0xe3f..+0xe50), and the missiles stay.
		{"a spent bombing allowance hides Bomb Trade Routes", func(w *ctx) {
			w.Config.MaxBombingOps = 2
			w.Player().BombingOpsToday = 2
		}, func(m *Menus) *Menu { return m.IPSpecial }, '3', "Bomb Trade Routes", true},
		{"a spent bombing allowance leaves Chemical Bombing", func(w *ctx) {
			w.Config.MaxBombingOps = 2
			w.Player().BombingOpsToday = 2
		}, func(m *Menus) *Menu { return m.IPSpecial }, '6', "Chemical Bombing", false},
		{"a bombing op left keeps Undermine Investments", func(w *ctx) {
			w.Config.MaxBombingOps = 2
			w.Player().BombingOpsToday = 1
		}, func(m *Menus) *Menu { return m.IPSpecial }, '4', "Undermine Investments", false},
		// The S3-Sabre is drawn only while Sabre Handling is not None
		// (ovr_029088 +0xf84..+0xf8e).
		{"Sabre Handling None hides the S3-Sabre", func(w *ctx) { w.Config.SabreHandling = game.SabreNone },
			func(m *Menus) *Menu { return m.IPSpecial }, '7', "S3-Sabre", true},
		{"Sabre Handling Random keeps the S3-Sabre", func(w *ctx) { w.Config.SabreHandling = game.SabreRandom },
			func(m *Menus) *Menu { return m.IPSpecial }, '7', "S3-Sabre", false},
		// A weapon's own switch covers both menus that offer it, and only that
		// weapon (#362).
		{"nuclear off hides Nuclear Assault", func(w *ctx) { w.Config.WeaponsOff.Nuclear = true },
			func(m *Menus) *Menu { return m.IPSpecial }, '5', "Nuclear Assault", true},
		{"nuclear off hides the local Nuclear Attack", func(w *ctx) { w.Config.WeaponsOff.Nuclear = true },
			func(m *Menus) *Menu { return m.Attack }, 'N', "Nuclear Attack", true},
		{"nuclear off leaves Chemical Attack", func(w *ctx) { w.Config.WeaponsOff.Nuclear = true },
			func(m *Menus) *Menu { return m.Attack }, 'C', "Chemical Attack", false},
		{"chemical off hides Chemical Bombing", func(w *ctx) { w.Config.WeaponsOff.Chemical = true },
			func(m *Menus) *Menu { return m.IPSpecial }, '6', "Chemical Bombing", true},
		{"chemical off hides the local Chemical Attack", func(w *ctx) { w.Config.WeaponsOff.Chemical = true },
			func(m *Menus) *Menu { return m.Attack }, 'C', "Chemical Attack", true},
		{"biological off hides Biological Attack", func(w *ctx) { w.Config.WeaponsOff.Biological = true },
			func(m *Menus) *Menu { return m.Attack }, 'B', "Biological Attack", true},
		{"food market off hides Bomb Food Market", func(w *ctx) { w.Config.WeaponsOff.BombFood = true },
			func(m *Menus) *Menu { return m.IPSpecial }, '1', "Bomb Food Market", true},
		{"food market off leaves Bomb Trading Market", func(w *ctx) { w.Config.WeaponsOff.BombFood = true },
			func(m *Menus) *Menu { return m.IPSpecial }, '2', "Bomb Trading Market", false},
		{"trading market off hides Bomb Trading Market", func(w *ctx) { w.Config.WeaponsOff.BombMarket = true },
			func(m *Menus) *Menu { return m.IPSpecial }, '2', "Bomb Trading Market", true},
		{"trade routes off hides Bomb Trade Routes", func(w *ctx) { w.Config.WeaponsOff.BombRoutes = true },
			func(m *Menus) *Menu { return m.IPSpecial }, '3', "Bomb Trade Routes", true},
		{"undermine off hides Undermine Investments", func(w *ctx) { w.Config.WeaponsOff.Undermine = true },
			func(m *Menus) *Menu { return m.IPSpecial }, '4', "Undermine Investments", true},
		{"annihilator off hides its entry", func(w *ctx) { w.Config.GooieKablooie = false },
			func(m *Menus) *Menu { return m.InterPlanetary }, '9', "Gooie Kablooie Ops", true},
		{"annihilator on keeps its entry", func(w *ctx) { w.Config.GooieKablooie = true },
			func(m *Menus) *Menu { return m.InterPlanetary }, '9', "Gooie Kablooie Ops", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld()
			tc.set(w)
			m := tc.menu(BuildMenus())

			f := &fakeSession{keys: []rune("0\r ")}
			if err := Run(f, w, m); err != nil {
				t.Fatalf("Run: %v", err)
			}
			shown := strings.Contains(f.out.String(), tc.label)
			if shown == tc.hidden {
				t.Errorf("%q drawn = %v, want %v:\n%s", tc.label, shown, !tc.hidden, f.out.String())
			}
			// A hidden item's hotkey must be inert too, not merely undrawn.
			if got := m.byKey(tc.key, w); (got == nil) != tc.hidden {
				t.Errorf("byKey(%q) reachable = %v, want %v", tc.key, got != nil, !tc.hidden)
			}
		})
	}
}

// Bomb Enemy Targets stands on neither switch. BRE tests the Bombing Ops byte in
// one place, run_bombing_operations_menu (Special Operations), and the local
// Covert menu is not it — the switch is about what may be sent to another board.
func TestBombEnemyTargetsIsNotGatedByBombingOps(t *testing.T) {
	w := newWorld()
	covert := BuildMenus().Covert
	for _, on := range []bool{true, false} {
		w.Config.BombingOps, w.Config.MissileOps = on, !on
		if covert.byKey('7', w) == nil {
			t.Errorf("Bomb Enemy Targets vanished with Bombing Ops = %v", on)
		}
	}
}

// With Local Attacks off, BRE's Attack Menu collapses to the pirate and
// alliance entries — captured live (docs/dev/bre-screens.md, "Attack Menu
// (InterBBS, local attacks OFF)").
func TestLocalAttacksOffCollapsesTheAttackMenu(t *testing.T) {
	w := newWorld()
	w.Config.IBBS = true
	w.Config.LocalAttacks = false
	w.Player().Protection = 0
	attack := BuildMenus().Attack

	f := &fakeSession{keys: []rune("0\r ")}
	if err := Run(f, w, attack); err != nil {
		t.Fatalf("Run: %v", err)
	}
	out := f.out.String()
	for _, gone := range []string{"Regular Attack", "Nuclear Attack", "Chemical Attack", "Biological Attack"} {
		if strings.Contains(out, gone) {
			t.Errorf("%q survived Local Attacks = Disabled:\n%s", gone, out)
		}
	}
	for _, kept := range []string{"Attack Pirates", "Alliance Strength"} {
		if !strings.Contains(out, kept) {
			t.Errorf("%q should still be on the menu:\n%s", kept, out)
		}
	}
	if attack.byKey('R', w) != nil {
		t.Error("the Regular Attack hotkey still works with local attacks off")
	}

	// A stand-alone board keeps every entry whatever the switch says.
	w.Config.IBBS = false
	if attack.byKey('R', w) == nil {
		t.Error("a stand-alone board should always allow a Regular Attack")
	}
}
