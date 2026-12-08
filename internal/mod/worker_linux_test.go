package mod

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A descriptor the BBS passed to the game, without close-on-exec, must not
// reach the worker.
func TestTheWorkerDoesNotInheritOtherDescriptors(t *testing.T) {
	lowerLimits(t)
	for range 4 {
		f, err := os.Open(os.DevNull)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
	}
	fd, err := syscall.Open(os.DevNull, syscall.O_RDONLY, 0) // inheritable
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(fd)

	out := filepath.Join(t.TempDir(), "fds")
	script := filepath.Join(t.TempDir(), "list.sh")
	// It says ready, as a worker does, or startWorker refuses it and the test fails.
	os.WriteFile(script, []byte("#!/bin/sh\n/bin/ls /proc/self/fd > "+out+"\necho '{\"op\":\"ready\"}'\n"), 0o755)
	list := func(start func() error, failed func(...any)) string {
		os.Remove(out)
		if err := start(); err != nil {
			failed(err)
		}
		for range 100 {
			if b, err := os.ReadFile(out); err == nil && len(b) > 0 {
				return " " + strings.ReplaceAll(string(b), "\n", " ")
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("the listing never appeared")
		return ""
	}
	mark := " " + strconv.Itoa(fd) + " "
	// The control: started the plain way, the child holds it.
	if got := list(func() error { return exec.Command(script).Run() }, t.Skip); !strings.Contains(got, mark) {
		t.Skipf("the control child did not inherit descriptor %d: %q", fd, got)
	}
	old := executable
	executable = func() (string, error) { return script, nil }
	defer func() { executable = old }()
	var w *worker
	got := list(func() error {
		var err error
		w, err = startWorker()
		return err
	}, t.Fatal)
	w.close()
	if strings.Contains(got, mark) {
		t.Errorf("the worker holds descriptor %d: %q", fd, got)
	}
}

// A worker that never says ready fails to start, which is not a timeout of the
// script, and every later start in the process fails at once instead of
// waiting again.
func TestAWorkerThatNeverStartsFailsFast(t *testing.T) {
	lowerLimits(t)
	limStart = 200 * time.Millisecond
	script := filepath.Join(t.TempDir(), "stuck.sh")
	os.WriteFile(script, []byte("#!/bin/sh\nexec sleep 30\n"), 0o755)
	old := executable
	executable = func() (string, error) { return script, nil }
	defer func() { executable = old }()
	_, err := startWorker()
	var te *timeoutError
	if !errors.Is(err, errNoWorker) || errors.As(err, &te) || !strings.Contains(err.Error(), "did not start") {
		t.Fatalf("first start: %v; want errNoWorker saying it did not start, not a timeout", err)
	}
	began := time.Now()
	if _, again := startWorker(); !errors.Is(again, errNoWorker) {
		t.Fatalf("second start: %v; want errNoWorker", again)
	} else if took := time.Since(began); took > limStart/2 {
		t.Errorf("the second start took %v; want it to fail at once", took)
	}
}
