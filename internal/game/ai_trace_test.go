package game

import (
	"bytes"
	"strings"
	"testing"
)

// With a writer set, an AI turn logs what each step changed, under its turn.
func TestAITraceLogsWhatAStepChanged(t *testing.T) {
	var buf bytes.Buffer
	AITrace = &buf
	defer func() { AITrace = nil }()
	w := NewWorldSeed(DefaultConfig(), 1)
	if w.AddAIEmpires(1) != 1 {
		t.Fatal("no AI baron seeded")
	}
	e := w.AIEmpires()[0]
	e.TurnsLeft = 1

	w.aiPlay("2026-12-18")

	want := e.Name + "  turn 1: turn start: gold +"
	if !strings.Contains(buf.String(), want) {
		t.Errorf("trace has no %q line:\n%s", want, buf.String())
	}
	if strings.Contains(buf.String(), "turn 2:") {
		t.Errorf("a line from the one turn played is numbered 2:\n%s", buf.String())
	}
}
