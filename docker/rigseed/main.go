// Command rigseed changes and reads a board's world for the Docker rig
// (docker). It is not part of the game and is not built into any release.
//
// Why it exists: the game offers no way to found a realm or launch an
// interplanetary strike without driving the menus through a pseudo-terminal,
// which is slow and loses keys. internal/leaguetest does both through the real
// store and World methods; this is the same thing as a command, so a shell
// script can seed boards that real mailers then connect.
//
//	rigseed realm  -data DIR -handle H -realm R [-rich]
//	rigseed attack -data DIR -handle H -board B -target T
//	rigseed status -data DIR -handle H
//
// It honors IB_CLOCK_OFFSET like the game does, because a helper that loads
// the world on a different clock from the board is refused by the clock guard.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/store"
)

func die(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "rigseed: "+format+"\n", a...)
	os.Exit(1)
}

func main() {
	if len(os.Args) < 2 {
		die("usage: rigseed realm|attack|status -data DIR ...")
	}
	sub := os.Args[1]
	fs := flag.NewFlagSet(sub, flag.ExitOnError)
	data := fs.String("data", "", "board data directory")
	handle := fs.String("handle", "", "caller handle (realm owner)")
	realm := fs.String("realm", "", "realm name")
	rich := fs.Bool("rich", false, "give the realm an army and gold to strike with")
	board := fs.String("board", "", "target board name")
	target := fs.String("target", "", "target realm name")
	fs.Parse(os.Args[2:])
	if *data == "" || *handle == "" {
		die("-data and -handle are required")
	}

	if off := os.Getenv("IB_CLOCK_OFFSET"); off != "" {
		d, err := time.ParseDuration(off)
		if err != nil {
			die("IB_CLOCK_OFFSET: %v", err)
		}
		game.SetClockOffset(d)
	}

	cfg, err := store.LoadConfig(*data)
	if err != nil {
		die("config: %v", err)
	}
	lock, err := store.Lock(cfg, true)
	if err != nil {
		die("lock: %v", err)
	}
	defer lock.Release()
	w, err := store.Load(cfg)
	if err != nil {
		die("load: %v", err)
	}

	switch sub {
	case "realm":
		if *realm == "" {
			die("-realm is required")
		}
		e := w.AddHuman(*handle, *realm)
		if e == nil {
			die("AddHuman(%q, %q) refused", *handle, *realm)
		}
		e.Protection = 0
		e.LastPlayed = game.Today()
		if *rich {
			e.Troopers, e.Tanks, e.Gold = 1_000_000, 10_000, 10_000_000
		}
		if err := store.Save(w, cfg); err != nil {
			die("save: %v", err)
		}
		fmt.Printf("realm %q founded for %s on %s\n", *realm, *handle, cfg.BoardID)
	case "attack":
		e := w.FindByOwner(*handle)
		if e == nil {
			die("no realm for %q", *handle)
		}
		force := game.AttackForce{Troopers: 500_000, Tanks: 5000}
		if _, err := w.CreateIndividualAttack(e, *board, *target, game.NormalAttack, force); err != nil {
			die("attack: %v", err)
		}
		if err := store.Save(w, cfg); err != nil {
			die("save: %v", err)
		}
		fmt.Printf("%s launched on %s / %s\n", *handle, *board, *target)
	case "status":
		e := w.FindByOwner(*handle)
		if e == nil {
			die("no realm for %q", *handle)
		}
		st := struct {
			GameDay  int      `json:"game_day"`
			InFlight int      `json:"in_flight"`
			Events   []string `json:"events"`
		}{GameDay: w.GameDay}
		for _, f := range w.InFlight {
			if ownsStrike(f, *handle) {
				st.InFlight++
			}
		}
		for _, ev := range e.Events {
			st.Events = append(st.Events, ev.Text)
		}
		json.NewEncoder(os.Stdout).Encode(st)
	default:
		die("unknown command %q", sub)
	}
}

// ownsStrike reports whether handle sent f or committed forces to it, so a
// realm's count is its own strikes and not every one this board has out.
func ownsStrike(f game.InFlightStrike, handle string) bool {
	if f.Owner == handle {
		return true
	}
	for _, c := range f.Contributors {
		if c.Owner == handle {
			return true
		}
	}
	return false
}
