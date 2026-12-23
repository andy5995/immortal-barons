package game

import "testing"

// Directives come down with the realm that wrote them, and with no other (#344).
func TestDirectivesGoWithTheirAuthor(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	author := w.AddHuman("alice", "Khanate")
	other := w.AddHuman("bob", "Rival")
	w.Directives = &Message{From: "Khanate", Body: "Hold the line."}

	w.RemoveEmpire(other)
	if w.Directives == nil {
		t.Fatal("removing another realm took the directives down")
	}
	w.Abdicate(author)
	w.GameDay++
	w.removeDeadHusks()
	if w.Directives != nil {
		t.Errorf("directives outlived their author: %+v", w.Directives)
	}
}
