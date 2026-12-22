package menu

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/andy5995/immortal-barons/internal/session"
)

// step is one exchange of a stepped script: wait for want to appear on the
// screen, then type keys. An empty want checks nothing. A script must either
// end the session itself (quit out of the root menu) or end on a step with
// empty keys, which asserts the screen it stops at and ends the session there:
// a session that asks for a key after the script is spent fails the test,
// since running dry is how a drifted script used to pass.
type step struct {
	want string
	keys string
}

// stepSession is a Session that plays a script of steps instead of a flat key
// string. Before it hands out the first key of a step it checks that the step's
// want has appeared in the output written since the previous step's last key,
// so a script
// that drifts out of step with the screens (a new prompt, a re-mapped hotkey)
// stops at the step where it drifted instead of running dry and ending the
// session cleanly. See runSteps.
type stepSession struct {
	steps   []step
	cur     int    // index of the step whose keys are being typed
	keys    []rune // keys of steps[cur] not yet handed out
	mark    int    // out offset when the previous step's last key went out
	out     bytes.Buffer
	err     error // the first drift, reported by runSteps once the session ends
	stopped bool  // the script ended on a step with no keys
}

func newStepSession(steps []step) *stepSession {
	return &stepSession{steps: steps, cur: -1}
}

func (s *stepSession) Write(p []byte) (int, error) { return s.out.Write(p) }

func (s *stepSession) ReadKey() (rune, error) {
	for len(s.keys) == 0 {
		if s.err != nil || s.stopped {
			return 0, io.EOF
		}
		next := s.cur + 1
		if next >= len(s.steps) {
			s.err = fmt.Errorf("the script ran out: the session asked for a key after step %d's keys. Screen since then:\n%s",
				s.cur+1, s.tail())
			return 0, io.EOF
		}
		if !s.reached(next) {
			s.err = s.drift(next, "the session asked for a key")
			return 0, io.EOF
		}
		s.cur = next
		s.keys = []rune(s.steps[next].keys)
		if len(s.keys) == 0 {
			if next != len(s.steps)-1 {
				s.err = fmt.Errorf("step %d (want %q): a step with no keys must be the last", next+1, s.steps[next].want)
			}
			s.stopped = true // an explicit stop: end the session here
		}
	}
	r := s.keys[0]
	s.keys = s.keys[1:]
	if len(s.keys) == 0 {
		// The next screen is what this key produces; text shown while the
		// step's earlier keys were typed must not satisfy the next step.
		s.mark = s.out.Len()
	}
	return r, nil
}

// screen is what has been written since the previous step's last key.
func (s *stepSession) screen() string { return stripANSI(s.out.String()[s.mark:]) }

func (s *stepSession) reached(i int) bool { return strings.Contains(s.screen(), s.steps[i].want) }

// tail is the end of the current screen, short enough to read in a failure.
func (s *stepSession) tail() string {
	scr := []rune(s.screen())
	const max = 1500
	if len(scr) > max {
		return "…" + string(scr[len(scr)-max:])
	}
	return string(scr)
}

func (s *stepSession) drift(i int, when string) error {
	scr := s.tail()
	since := "the start"
	if i > 0 {
		since = fmt.Sprintf("step %d's last key", i)
	}
	return fmt.Errorf("step %d (want %q, keys %q): %s, but %q is not on the screen. Screen since %s:\n%s",
		i+1, s.steps[i].want, s.steps[i].keys, when, s.steps[i].want, since, scr)
}

// finish checks the script once the session has ended: a trailing step with no
// keys is the final screen's assertion, and any other step left over means the
// session ended before the script reached it.
func (s *stepSession) finish() error {
	if s.err != nil {
		return s.err
	}
	if len(s.keys) > 0 {
		return fmt.Errorf("step %d (want %q, keys %q): the session ended with %q still untyped",
			s.cur+1, s.steps[s.cur].want, s.steps[s.cur].keys, string(s.keys))
	}
	next := s.cur + 1
	if next == len(s.steps)-1 && s.steps[next].keys == "" {
		if !s.reached(next) {
			return s.drift(next, "the session ended")
		}
		return nil
	}
	if next < len(s.steps) {
		return fmt.Errorf("step %d (want %q, keys %q): the session ended before reaching it",
			next+1, s.steps[next].want, s.steps[next].keys)
	}
	return nil
}

// runSteps runs root against w with a stepped script and fails the test at the
// first step whose text never appeared, or when steps are left over at the end.
// It returns the session for further assertions on the full output.
func runSteps(t *testing.T, w *ctx, root *Menu, steps ...step) *stepSession {
	t.Helper()
	s := newStepSession(steps)
	runErr := runEnding(s, w, root)
	if err := s.finish(); err != nil {
		t.Fatal(err)
	}
	// A script that stops on an empty-keys step ends Run with io.EOF.
	if runErr != nil && !errors.Is(runErr, io.EOF) {
		t.Fatalf("Run: %v", runErr)
	}
	return s
}

// runEnding is Run that also returns, rather than panics, when a line prompt
// meets the end of the script: prompt and its kin call session.End on io.EOF,
// and Run leaves that panic to its caller. Any other panic still propagates.
func runEnding(s *stepSession, w *ctx, root *Menu) (err error) {
	defer func() {
		if r := recover(); r != nil {
			e, ok := session.AsEnd(r)
			if !ok {
				panic(r)
			}
			err = e
		}
	}()
	return Run(s, w, root)
}

// The helper is only worth having if a drifted script fails, and fails at the
// step that drifted. Each case is a script that is wrong in one way.
func TestStepSessionReportsDrift(t *testing.T) {
	cases := []struct {
		name  string
		steps []step
		want  string // in the error
	}{
		{"wrong screen", []step{{"[Spending]", "0"}}, "step 1"},
		{"unreached step", []step{{"[Entry]", "0"}, {"[Entry]", "0"}}, "step 2"},
		{"untyped keys", []step{{"[Entry]", "0000"}}, "still untyped"},
		{"final screen missing", []step{{"[Entry]", "0"}, {"no such text", ""}}, "step 2"},
		{"stop screen missing", []step{{"[Entry]", "G"}, {"no such text", ""}}, "step 2"},
		{"ran dry", []step{{"[Entry]", "G"}}, "ran out"},
		{"empty keys mid-script", []step{{"[Entry]", ""}, {"[Entry]", "0"}}, "must be the last"},
		{"stale screen", []step{{"[Entry]", "G "}, {"Turns per day", " 0"}}, "step 2"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newStepSession(c.steps)
			_ = runEnding(s, newWorld(), BuildMenus().Game)
			err := s.finish()
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("want an error naming %q, got %v", c.want, err)
			}
		})
	}
}

// A line prompt ends the session by panicking on io.EOF; a script must still
// be able to stop at one, and a drift there must still be reported.
func TestStepSessionAtALinePrompt(t *testing.T) {
	m := &Menu{Title: "Probe", Items: []Item{
		{Key: 'A', Label: "Ask", Do: func(s session.Session, g *ctx) Result {
			prompt(s, "Your name?")
			return Stay
		}},
	}}
	runSteps(t, newWorld(), m, step{"[Probe]", "A"}, step{"Your name?", ""})

	s := newStepSession([]step{{"[Probe]", "A"}, {"no such text", "x\r"}})
	_ = runEnding(s, newWorld(), m)
	if err := s.finish(); err == nil || !strings.Contains(err.Error(), "step 2") {
		t.Fatalf("want a drift at step 2, got %v", err)
	}
}
