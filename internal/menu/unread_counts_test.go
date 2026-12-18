package menu

import (
	"strings"
	"testing"

	"github.com/andy5995/immortal-barons/internal/game"
)

// The items leading to waiting mail, Event Log entries and terror-op reports
// carry how many wait behind them. A sent copy and mail this session passed
// over are not waiting, and mail stays out of the System Menu total.
func TestItemsLeadingToUnreadReportsCarryCounts(t *testing.T) {
	w := newWorld()
	menus := BuildMenus()

	f := &fakeSession{}
	draw(f, w, menus.Spending)
	if out := stripANSI(f.out.String()); !strings.Contains(out, "System Menu") || strings.Contains(out, "System Menu (") {
		t.Fatalf("a count with nothing unread:\n%s", out)
	}

	ignored := game.Message{From: "Rome", Body: "passed over"}
	w.With(func() {
		w.World.Config.IBBS = true
		p := w.Player()
		p.Events = []game.Event{{Text: "one"}, {Text: "two"}}
		p.TerrorReports = []game.Event{{Text: "Demoralize against Victim"}}
		p.Mail = []game.Message{{From: "Rome", Body: "hello"}, ignored, {To: "Rome", Body: "mine", Sent: true}}
	})
	w.ignoreMail(ignored)

	cases := []struct {
		menu *Menu
		want []string
	}{
		{menus.Spending, []string{"System Menu (3)"}},
		{menus.System, []string{"Messages (3)", "Terrorist Ops (1)"}},
		{menus.Game, []string{"Messages (3)"}},
		{menus.Messages, []string{"Read Messages (1)", "Event Log (2)"}},
	}
	for _, c := range cases {
		f = &fakeSession{}
		draw(f, w, c.menu)
		out := stripANSI(f.out.String())
		for _, want := range c.want {
			if !strings.Contains(out, want) {
				t.Errorf("%s: want %q:\n%s", c.menu.Title, want, out)
			}
		}
	}
}
