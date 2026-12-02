package game

import (
	"slices"
	"testing"
)

// A relay board stays where packets are addressed and Travel Times measures,
// and leaves every list a player picks a planet from.
func TestRelayBoardHiddenFromPlayers(t *testing.T) {
	w := NewWorld(Config{BoardID: "Alpha"})
	w.LeagueNodes = []LeagueNode{
		{Number: 1, Name: "Hub", Relay: true},
		{Number: 2, Name: "Alpha"},
		{Number: 3, Name: "Bravo"},
	}
	if got := w.KnownBoards(); !slices.Equal(got, []string{"Hub", "Bravo"}) {
		t.Errorf("KnownBoards = %v, want the relay kept", got)
	}
	if got := w.PlayerBoards(); !slices.Equal(got, []string{"Bravo"}) {
		t.Errorf("PlayerBoards = %v, want [Bravo]", got)
	}
	// A board marked RELAY after it had realms keeps them, and they must not
	// be offered as targets from a planet no list shows.
	w.ImportBoard(RemoteBoard{BoardID: "Hub", Scores: []RemoteScore{{Empire: "Old Realm"}}})
	w.ImportBoard(RemoteBoard{BoardID: "Bravo", Scores: []RemoteScore{{Empire: "Khanate"}}})
	if got := w.ScoredBoards(); !slices.Equal(got, []string{"Bravo"}) {
		t.Errorf("ScoredBoards = %v, want [Bravo]", got)
	}
}
