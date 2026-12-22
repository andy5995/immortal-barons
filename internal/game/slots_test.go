package game

import (
	"strconv"
	"strings"
	"testing"
)

// A realm's letter is its identity for the whole game, so a neighbor falling
// and being swept must not renumber it. Before slots the letter was the empire's
// position in the Empires slice, and a removal moved every realm below the gap
// up one — the key that mailed a realm yesterday reached a different one today.
func TestSlotLetterSurvivesANeighboursRemoval(t *testing.T) {
	cfg := DefaultConfig()
	w := NewWorldSeed(cfg, 1)
	first := w.AddHuman("a", "Alpha")
	second := w.AddHuman("b", "Bravo")
	third := w.AddHuman("c", "Charlie")

	// Golden literals: slot 1 is A, and the third realm founded is C.
	if got := w.EmpireLetter(first); got != "A" {
		t.Fatalf("first realm lettered %q, want A", got)
	}
	if got := w.EmpireLetter(third); got != "C" {
		t.Fatalf("third realm lettered %q, want C", got)
	}

	w.RemoveEmpire(second)

	if got := w.EmpireLetter(third); got != "C" {
		t.Errorf("after B was removed the third realm is lettered %q, want C — a letter must not move", got)
	}
	if got := w.EmpireLetter(first); got != "A" {
		t.Errorf("after B was removed the first realm is lettered %q, want A", got)
	}
}

// A planet holds 25 realms and no more: BRE keeps a fixed 25-entry array and
// addresses each entry by the letter that indexes it, so a 26th realm could be
// named by nobody (#144).
func TestPlanetHoldsTwentyFiveRealms(t *testing.T) {
	cfg := DefaultConfig()
	w := NewWorldSeed(cfg, 1)

	for i := 0; i < 25; i++ {
		if e := w.AddHuman(handleFor(i), realmFor(i)); e == nil {
			t.Fatalf("realm %d of 25 was refused a slot", i+1)
		}
	}
	if !w.PlanetFull() {
		t.Fatal("PlanetFull() = false with 25 realms")
	}
	if e := w.AddHuman("surplus", "Surplusia"); e != nil {
		t.Fatalf("a 26th realm was created in slot %d; the planet holds 25", e.Slot)
	}
	if len(w.Empires) != 25 {
		t.Errorf("world holds %d empires, want 25", len(w.Empires))
	}
	if !w.BoardFull() {
		t.Error("BoardFull() = false on a full planet")
	}
	// Every letter A..Y is used exactly once, and none strays past Y into the
	// Z the pickers reserve for "All".
	seen := map[string]bool{}
	for _, e := range w.Empires {
		l := e.Letter()
		if l < "A" || l > "Y" {
			t.Errorf("realm %q lettered %q, outside A..Y", e.Name, l)
		}
		if seen[l] {
			t.Errorf("two realms answer to %q", l)
		}
		seen[l] = true
	}
}

// Max Players Per BBS counts callers only, so it never bounded the roster the
// pickers letter: computer barons sit in the same slice with no owner. 0 used to
// mean "unlimited" and bounded nothing at all. Both now stop at the slots.
func TestBaronsAndCallersShareThePlanetsSlots(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxPlayers = 0 // "no cap of my own"
	w := NewWorldSeed(cfg, 1)

	if got := w.AddAIEmpires(20); got != 20 {
		t.Fatalf("seeded %d barons, want 20", got)
	}
	for i := 0; i < 5; i++ {
		if e := w.AddHuman(handleFor(i), realmFor(i)); e == nil {
			t.Fatalf("caller %d was refused a slot with %d free", i+1, 5-i)
		}
	}
	if e := w.AddHuman("surplus", "Surplusia"); e != nil {
		t.Fatalf("20 barons plus 6 callers is 26 realms; the sixth caller took slot %d", e.Slot)
	}
}

// A slot freed by a prune is available again at once — otherwise a long-running
// board fills up for good — and its new occupant inherits nothing from the realm
// that held it. Everything a realm leaves behind keys on its NAME, and
// dropEmpires forgets all of it.
func TestFreedSlotIsReusedAndInheritsNothing(t *testing.T) {
	cfg := DefaultConfig()
	w := NewWorldSeed(cfg, 1)
	ally := w.AddHuman("ally", "Allyria")
	doomed := w.AddHuman("doomed", "Doomedia")
	for i := 0; i < 23; i++ { // fill the rest of the planet
		w.AddHuman(handleFor(i), realmFor(i))
	}
	if !w.PlanetFull() {
		t.Fatal("the planet should be full before a slot is freed")
	}
	w.ProposeTreaty(ally, doomed, fullDefenseAlliance)
	if !w.AcceptTreaty(doomed, ally.Name, fullDefenseAlliance) {
		t.Fatal("the pact under test was never formed")
	}
	doomed.Mail = append(doomed.Mail, Message{From: "Allyria", Body: "hold the line"})

	// Doomedia falls and daily maintenance sweeps the husk.
	doomed.Alive = false
	doomed.DiedDay = w.GameDay
	w.GameDay++
	w.removeDeadHusks()

	if w.PlanetFull() {
		t.Fatal("the freed slot did not come back")
	}
	heir := w.AddHuman("heir", "Heiria")
	if heir == nil {
		t.Fatal("no realm could be founded in the freed slot")
	}
	if heir.Slot != 2 {
		t.Errorf("the heir took slot %d, want 2 — the freed one", heir.Slot)
	}
	if len(heir.Mail) != 0 {
		t.Errorf("the heir inherited %d messages", len(heir.Mail))
	}
	if held := w.TreatiesBetween(ally, heir); len(held) != 0 {
		t.Errorf("the heir inherited its predecessor's pacts: %v", held)
	}
}

// EnsureSlots settles a world saved before realms had a slot, and runs on EVERY
// reload — so it must renumber nobody the second time.
func TestEnsureSlotsBackfillsOnceAndIsIdempotent(t *testing.T) {
	cfg := DefaultConfig()
	w := NewWorldSeed(cfg, 1)
	for i := 0; i < 4; i++ {
		w.AddHuman(handleFor(i), realmFor(i))
	}
	for _, e := range w.Empires { // as a pre-slot save loads: the field is absent
		e.Slot = 0
	}

	w.EnsureSlots()
	first := map[string]int{}
	for i, e := range w.Empires {
		if e.Slot != i+1 {
			t.Errorf("realm %d backfilled to slot %d, want %d (saved order)", i, e.Slot, i+1)
		}
		first[e.Name] = e.Slot
	}

	w.EnsureSlots()
	for _, e := range w.Empires {
		if e.Slot != first[e.Name] {
			t.Errorf("a second EnsureSlots moved %q from slot %d to %d", e.Name, first[e.Name], e.Slot)
		}
	}
}

// A world saved when nothing bounded the roster can hold more realms than the
// planet has slots. The surplus was addressable by nobody, which is the defect
// slots exist to end, so it is removed rather than left in place — and the
// callers keep their slots ahead of the computer barons.
func TestEnsureSlotsDropsAnOverFullWorldsSurplus(t *testing.T) {
	cfg := DefaultConfig()
	w := NewWorldSeed(cfg, 1)
	w.AddAIEmpires(24)
	late := w.AddHuman("late", "Lateland") // the 25th
	for _, e := range w.Empires {
		e.Slot = 0
	}
	// Two more realms than the planet holds, as an unbounded save could carry.
	w.Empires = append(w.Empires, w.newEmpire("Surplus One", "", w.Config, w.GameDay))
	w.Empires = append(w.Empires, w.newEmpire("Surplus Two", "", w.Config, w.GameDay))

	w.EnsureSlots()

	if len(w.Empires) != 25 {
		t.Fatalf("world holds %d realms after the migration, want 25", len(w.Empires))
	}
	if w.FindByOwner("late") == nil {
		t.Error("a caller's realm was dropped while computer barons kept their slots")
	}
	if late.Slot < 1 || late.Slot > 25 {
		t.Errorf("the caller's realm holds slot %d, outside 1..25", late.Slot)
	}
	seen := map[int]bool{}
	for _, e := range w.Empires {
		if e.Slot < 1 || e.Slot > 25 {
			t.Errorf("realm %q left with slot %d", e.Name, e.Slot)
		}
		if seen[e.Slot] {
			t.Errorf("slot %d is held twice", e.Slot)
		}
		seen[e.Slot] = true
	}
}

func handleFor(i int) string { return string(rune('a'+i)) + "handle" }
func realmFor(i int) string  { return "Realm" + string(rune('A'+i)) }

// Every realm list walks Empires as it stands, and BRE lists a planet in letter
// order. A freed A reused after B exists must still be listed first, and a
// world saved out of order is put back on load.
func TestEmpiresStayInLetterOrder(t *testing.T) {
	w := NewWorldSeed(DefaultConfig(), 1)
	first := w.AddHuman("a", "Alpha")
	w.AddHuman("b", "Bravo")
	w.RemoveEmpire(first)
	w.AddHuman("c", "Charlie")
	letters := func() (s string) {
		for _, e := range w.Empires {
			s += e.Letter()
		}
		return s
	}
	if got := letters(); got != "AB" {
		t.Errorf("after a reused slot the realms are listed %q, want AB", got)
	}

	w.Empires[0], w.Empires[1] = w.Empires[1], w.Empires[0]
	w.EnsureSlots()
	if got := letters(); got != "AB" {
		t.Errorf("EnsureSlots left a saved world listed %q, want AB", got)
	}
}

// Every screen that letters a far planet's realms reads LetteredScores, so this
// is the one place the letters a packet can carry are tried: good ones with
// gaps, none, bad ones and repeats, and more realms than a planet holds.
func TestLetteredScoresGivesEachRealmItsOwnLetter(t *testing.T) {
	for _, c := range []struct{ name, sent, want string }{
		{"gaps are kept", "B D E", "0B 1D 2E"},
		{"saved by an older release", "- - -", "0A 1B 2C"},
		{"one missing takes a free letter", "A - C", "0A 1B 2C"},
		{"the first claim on a letter wins", "B B A", "2A 0B 1C"},
		{"bad letters are ignored", "Z b AB ? Y", "0A 1B 2C 3D 4Y"},
		{"a full planet with a repeat", "A A C D E F G H I J K L M N O P Q R S T U V W X Y",
			"0A 1B 2C 3D 4E 5F 6G 7H 8I 9J 10K 11L 12M 13N 14O 15P 16Q 17R 18S 19T 20U 21V 22W 23X 24Y"},
		{"one realm too many", "- A B C D E F G H I J K L M N O P Q R S T U V W X Y",
			"1A 2B 3C 4D 5E 6F 7G 8H 9I 10J 11K 12L 13M 14N 15O 16P 17Q 18R 19S 20T 21U 22V 23W 24X 25Y 0"},
	} {
		var b RemoteBoard
		for i, l := range strings.Fields(c.sent) {
			b.Scores = append(b.Scores, RemoteScore{Empire: strconv.Itoa(i), Letter: strings.Trim(l, "-")})
		}
		first := b.Scores[0].Letter
		var got []string
		for _, s := range b.LetteredScores() {
			got = append(got, s.Empire+s.Letter)
		}
		if g := strings.Join(got, " "); g != c.want {
			t.Errorf("%s: %s, want %s", c.name, g, c.want)
		}
		if b.Scores[0].Letter != first {
			t.Errorf("%s: the stored scores were changed", c.name)
		}
	}
}
