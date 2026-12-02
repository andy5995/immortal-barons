//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package mod

import (
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"sync"
	"syscall"
)

// workerSelfLimit has the worker limit itself before it reads a script: its
// data segment, which Go's heap lives in, to limit plus room for the runtime
// (RLIMIT_DATA counts every private writable mapping on Linux since 4.7).
// macOS does not enforce it, so the heap watchdog is the limit there. A limit
// that cannot be set is ignored: the watchdog still holds.
func workerSelfLimit(limit uint64) {
	if runtime.GOOS == "darwin" {
		return
	}
	n := limit + workerRuntimeRoom
	var r syscall.Rlimit
	setLimit(&r.Cur, n)
	setLimit(&r.Max, n)
	syscall.Setrlimit(syscall.RLIMIT_DATA, &r)
}

// workerRuntimeRoom is what the Go runtime maps beyond the script's own
// memory. RLIMIT_DATA counts address space, not memory in use: on a cgo build
// an idle worker maps about 70 MiB of it (the heap index, the binary's data)
// before its thread stacks, while using under 20 MiB. workerPinStack keeps
// each thread's stack small, so this holds however many threads load starts.
const workerRuntimeRoom = 128 << 20

// workerThreadStack is the stack limit a worker runs under. With cgo, every
// thread gets a pthread stack the size of RLIMIT_STACK, which counts against
// RLIMIT_DATA. Inherited from the BBS, 8 MiB each left a new worker unable to
// start a thread under load, and 32 MiB failed even with 256 MiB of room
// (#383). Go code runs on its own goroutine stacks, not these.
const workerThreadStack = 1 << 20

// workerStackEnv marks a worker that has set its stack limit and started
// again, so it does not do it twice.
const workerStackEnv = "IB_SCRIPT_STACK_SET"

// workerPinStack lowers the worker's stack limit to workerThreadStack. The C
// library reads it once, when the process starts, so the worker starts itself
// again under it. If either step fails the worker goes on as it is.
func workerPinStack() {
	if runtime.GOOS == "darwin" || os.Getenv(workerStackEnv) != "" {
		return
	}
	var r syscall.Rlimit
	if syscall.Getrlimit(syscall.RLIMIT_STACK, &r) != nil {
		return
	}
	var want uint64 = workerThreadStack
	if uint64(r.Cur) <= want && uint64(r.Max) >= want {
		return
	}
	setLimit(&r.Cur, min(want, uint64(r.Max)))
	if syscall.Setrlimit(syscall.RLIMIT_STACK, &r) != nil {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	syscall.Exec(exe, os.Args, append(os.Environ(), workerStackEnv+"=1"))
}

var cpuExitOnce sync.Once

// workerArmCPU gives the worker CPU seconds for one request on top of what it
// has used, so a process left running for a game that is gone is stopped. The
// game's own timeout comes first, and it kills the worker. The system signals
// SIGXCPU at the soft limit, which the Go runtime ignores unless asked for it,
// so the worker asks and exits.
func workerArmCPU() {
	cpuExitOnce.Do(func() {
		c := make(chan os.Signal, 1)
		signal.Notify(c, syscall.SIGXCPU)
		go func() {
			<-c
			os.Exit(4)
		}()
	})
	var ru syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &ru) != nil {
		return
	}
	used := uint64(ru.Utime.Sec) + uint64(ru.Stime.Sec)
	var r syscall.Rlimit
	if syscall.Getrlimit(syscall.RLIMIT_CPU, &r) != nil {
		return
	}
	setLimit(&r.Cur, used+workerCPUBackstop) // the hard limit stays as it is
	syscall.Setrlimit(syscall.RLIMIT_CPU, &r)
}

// attachLimits is the game's side of the worker's limits: none are needed from
// outside on these systems, the worker sets its own.
func attachLimits(cmd *exec.Cmd, limit uint64) (func(), error) { return nil, nil }

// setLimit stores v in a Rlimit field, which is int64 on some systems and
// uint64 on others.
func setLimit[T ~int64 | ~uint64](p *T, v uint64) { *p = T(v) }
