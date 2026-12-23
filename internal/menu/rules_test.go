package menu

import (
	"strings"
	"testing"

	"github.com/andy5995/immortal-barons/internal/ansi"
)

// A box's rules are exactly its width at every size, down to one with no room
// to fade, and a title wider than the box overhangs it.
func TestBoxRulesKeepTheirWidth(t *testing.T) {
	for width := 0; width <= 80; width++ {
		if got := visibleLen(closingRule(ansi.FgBrightCyan, width)); got != max(width, 1) {
			t.Errorf("closing rule at %d is %d columns", width, got)
		}
		for n := 1; n <= 40; n++ {
			got := visibleLen(titleRule(ansi.FgBrightCyan, strings.Repeat("x", n), width))
			if want := max(width, n+2); got != want {
				t.Errorf("title of %d in a box of %d draws %d columns, want %d", n, width, got, want)
			}
		}
	}
}
