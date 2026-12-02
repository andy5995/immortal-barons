package play

import (
	"testing"

	"github.com/andy5995/immortal-barons/internal/game"
)

// A relay board refuses new realms: one played there would sit on a planet no
// other board lists.
func TestRelayBoardRefusesNewRealms(t *testing.T) {
	w := game.NewWorld(game.Config{BoardID: "Hub"})
	if got := joinRefusal(w, "newbie", "en"); got != "" {
		t.Fatalf("an ordinary board refused a newcomer: %q", got)
	}
	w.LeagueNodes = []game.LeagueNode{{Number: 1, Name: "Hub", Relay: true}, {Number: 2, Name: "Alpha"}}
	if joinRefusal(w, "newbie", "en") == "" {
		t.Error("a relay board let a newcomer found a realm")
	}
}
