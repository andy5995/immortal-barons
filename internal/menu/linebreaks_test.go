package menu

import (
	"strings"
	"testing"
)

// A menu's "Choice>" prompt sits straight under its closing rule or footer, with
// no blank line above it (#5).
func TestMenuPromptHasNoBlankLineAbove(t *testing.T) {
	menus := BuildMenus()
	f, _, err := run(t, "0", menus.Game)
	if err != nil {
		t.Fatal(err)
	}
	rows := plainLines(f.out.String())
	prompts := 0
	for i, r := range rows {
		if strings.HasPrefix(r, "> ") && i > 0 {
			prompts++
			if strings.TrimSpace(rows[i-1]) == "" {
				t.Errorf("blank line above the prompt %q:\n%s", r, strings.Join(rows, "\n"))
			}
		}
	}
	if prompts == 0 {
		t.Fatalf("never reached a prompt; output:\n%s", f.out.String())
	}
}

// After a Paused bar the next screen starts on the very next row. The opening
// menu's header used to lead with a blank line of its own (#5).
func TestHeaderFollowsPausedBarWithoutBlankLine(t *testing.T) {
	menus := BuildMenus()
	// 'g' opens Game Setup, whose pauses return to the opening menu and its header.
	f, _, err := run(t, "g  0", menus.Game)
	if err != nil {
		t.Fatal(err)
	}
	rows := plainLines(f.out.String())
	// Game Setup lays out its own pages with blank rows between sections; only
	// the header that follows its LAST Paused bar is under test here.
	last := -1
	for i, r := range rows {
		if strings.Contains(r, "Paused") {
			last = i
		}
	}
	seen := last >= 0 && last+1 < len(rows)
	if seen && strings.TrimSpace(rows[last+1]) == "" {
		t.Errorf("blank line directly under the Paused bar (row %d):\n%s", last, strings.Join(rows, "\n"))
	}
	if !seen {
		t.Fatal("no Paused bar in the output; the script no longer reaches the screen under test")
	}
}

// One blank line separates the echoed "Quit" of a sub-menu from the title rule of
// the menu it returns to (#5).
func TestQuitFromSubMenuLeavesOneBlankLine(t *testing.T) {
	menus := BuildMenus()
	f, _, err := run(t, "v00", menus.Spending) // into Visit Bank, Quit, Quit
	if err != nil {
		t.Fatal(err)
	}
	rows := plainLines(f.out.String())
	quits := 0
	for i, r := range rows {
		if strings.HasPrefix(r, "> Quit") {
			quits++
			if quits == 1 && i+2 < len(rows) { // the Bank's Quit; the second one ends the run
				if strings.TrimSpace(rows[i+1]) != "" || strings.TrimSpace(rows[i+2]) == "" {
					t.Errorf("want exactly one blank row under the Bank's Quit, got %q then %q", rows[i+1], rows[i+2])
				}
			}
		}
	}
	if quits < 2 {
		t.Fatalf("expected two Quit prompts, saw %d:\n%s", quits, strings.Join(rows, "\n"))
	}
}

// The Buy Regions list runs straight into "Your choice?"; a purchase line sits
// directly under the quantity prompt, unindented, with one blank before the next
// "Your choice?" (#5).
func TestBuyRegionsSpacing(t *testing.T) {
	menus := BuildMenus()
	f, w, _ := run(t, "6c1\r0", menus.Spending) // the script ends mid-menu: an EOF is expected
	if w.Player().Regions.Coastal == 0 {
		t.Skip("the purchase did not happen; nothing to measure")
	}
	rows := plainLines(f.out.String())
	var first, bought = -1, -1
	for i, r := range rows {
		if first < 0 && strings.HasPrefix(r, "Your choice?") {
			first = i
		}
		if strings.HasSuffix(r, "Coastal regions purchased.") {
			bought = i
		}
	}
	if first < 1 || bought < 0 {
		t.Fatalf("did not reach the screens under test:\n%s", strings.Join(rows, "\n"))
	}
	if strings.TrimSpace(rows[first-1]) == "" {
		t.Errorf("blank line above the first Your choice?:\n%s", strings.Join(rows, "\n"))
	}
	if strings.HasPrefix(rows[bought], " ") {
		t.Errorf("purchase line is indented: %q", rows[bought])
	}
	if strings.TrimSpace(rows[bought-1]) == "" {
		t.Errorf("blank line above the purchase line:\n%s", strings.Join(rows, "\n"))
	}
	if strings.TrimSpace(rows[bought+1]) != "" || !strings.HasPrefix(rows[bought+2], "Your choice?") {
		t.Errorf("want one blank then Your choice? under the purchase line, got %q / %q", rows[bought+1], rows[bought+2])
	}
}
