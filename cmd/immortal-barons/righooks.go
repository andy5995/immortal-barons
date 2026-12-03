package main

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/store"
)

// righooks.go — the IB_RIG_* development hooks the Docker rig (docker/rig)
// seeds and reads its boards with.
//
// The game has no way to found a realm or launch an interplanetary strike
// without driving its menus through a terminal, which is slow and loses keys.
// These do it through the same store and World calls the menus end in, on the
// same shelf as IB_ADD_AI: no flag, no config field, no line in the manual.
// Each one does its job and exits. Values are colon-separated, so a handle or
// realm name with a colon in it cannot be given here.
//
//	IB_RIG_REALM=HANDLE:REALM[:rich]   found a realm (rich: an army, agents and gold to strike with)
//	IB_RIG_ATTACK=HANDLE:BOARD:TARGET  launch a Normal Attack of 500,000 troopers and 5,000 tanks
//	IB_RIG_GROUP=HANDLE:BOARD:TARGET[:JOINER...]
//	                                   form a group strike leaving in 12 hours, the
//	                                   same force from HANDLE and each JOINER on this board
//	IB_RIG_TERROR=HANDLE:BOARD:TARGET:OP
//	                                   send 5 agents on terror op OP (1 = Send Spy … 9 = Sabotage HQ)
//	IB_RIG_STATUS=HANDLE               print the realm's strikes in flight (and group
//	                                   strikes not yet left), how each one ended, and
//	                                   its events, as JSON

var rigHookVars = []string{"IB_RIG_REALM", "IB_RIG_ATTACK", "IB_RIG_GROUP", "IB_RIG_TERROR", "IB_RIG_STATUS"}

// rigForce is what every rig strike commits, per realm.
var rigForce = game.AttackForce{Troopers: 500_000, Tanks: 5000}

// rigHookRequested returns the one rig hook that is set, if any. Two at once
// exit: which one ran would otherwise depend on the order checked here.
func rigHookRequested() (name, value string, ok bool) {
	for _, v := range rigHookVars {
		if s := os.Getenv(v); s != "" {
			if ok {
				fmt.Fprintf(os.Stderr, "immortal-barons: %s and %s are both set; set one rig hook at a time\n", name, v)
				os.Exit(2)
			}
			name, value, ok = v, s, true
		}
	}
	return name, value, ok
}

func runRigHook(cfg game.Config, name, value string) error {
	f := strings.Split(value, ":")
	lock, err := store.Lock(cfg, true)
	if err != nil {
		return err
	}
	defer lock.Release()
	w, err := store.Load(cfg)
	if err != nil {
		return err
	}
	switch name {
	case "IB_RIG_REALM":
		if len(f) < 2 || len(f) > 3 || (len(f) == 3 && f[2] != "rich") {
			return fmt.Errorf("want HANDLE:REALM or HANDLE:REALM:rich, not %q", value)
		}
		if w.FindByOwner(f[0]) != nil {
			return fmt.Errorf("%q already has a realm", f[0])
		}
		if w.RealmNameTaken(f[1]) {
			return fmt.Errorf("the realm name %q is taken", f[1])
		}
		e := w.AddHuman(f[0], f[1])
		if e == nil {
			return fmt.Errorf("could not found %q for %q", f[1], f[0])
		}
		e.Protection = 0
		e.LastPlayed = game.Today()
		if len(f) == 3 {
			e.Troopers, e.Tanks, e.Gold, e.Agents = 1_000_000, 10_000, 10_000_000, 1000
		}
		if err := store.Save(w, cfg); err != nil {
			return err
		}
		fmt.Printf("realm %q founded for %s on %s\n", f[1], f[0], cfg.BoardID)
	case "IB_RIG_ATTACK":
		if len(f) != 3 {
			return fmt.Errorf("want HANDLE:BOARD:TARGET, not %q", value)
		}
		e := w.FindByOwner(f[0])
		if e == nil {
			return fmt.Errorf("no realm for %q", f[0])
		}
		if _, err := w.CreateIndividualAttack(e, f[1], f[2], game.NormalAttack, rigForce); err != nil {
			return err
		}
		if err := store.Save(w, cfg); err != nil {
			return err
		}
		fmt.Printf("%s launched on %s / %s\n", f[0], f[1], f[2])
	case "IB_RIG_GROUP":
		if len(f) < 3 {
			return fmt.Errorf("want HANDLE:BOARD:TARGET[:JOINER...], not %q", value)
		}
		e := w.FindByOwner(f[0])
		if e == nil {
			return fmt.Errorf("no realm for %q", f[0])
		}
		g, err := w.CreateGroupAttack(e, f[1], f[2], game.GroupAttackHoursMin, rigForce)
		if err != nil {
			return err
		}
		for _, h := range f[3:] {
			j := w.FindByOwner(h)
			if j == nil {
				return fmt.Errorf("no realm for %q", h)
			}
			if err := w.JoinGroupAttack(j, g.ID, rigForce); err != nil {
				return fmt.Errorf("%s joining: %w", h, err)
			}
		}
		if err := store.Save(w, cfg); err != nil {
			return err
		}
		fmt.Printf("%s formed a group strike on %s / %s with %d joiner(s)\n", f[0], f[1], f[2], len(f)-3)
	case "IB_RIG_TERROR":
		if len(f) != 4 {
			return fmt.Errorf("want HANDLE:BOARD:TARGET:OP, not %q", value)
		}
		e := w.FindByOwner(f[0])
		if e == nil {
			return fmt.Errorf("no realm for %q", f[0])
		}
		op, err := strconv.Atoi(f[3])
		if err != nil || op < int(game.TerrorOpSpy) || op > int(game.TerrorOpSabotageHQ) {
			return fmt.Errorf("OP must be %d to %d, not %q", game.TerrorOpSpy, game.TerrorOpSabotageHQ, f[3])
		}
		if _, err := w.SendTerror(e, f[1], f[2], 5, game.TerrorOpType(op)); err != nil {
			return err
		}
		if err := store.Save(w, cfg); err != nil {
			return err
		}
		fmt.Printf("%s sent %s on %s / %s\n", f[0], game.TerrorOpType(op), f[1], f[2])
	case "IB_RIG_STATUS":
		e := w.FindByOwner(value)
		if e == nil {
			return fmt.Errorf("no realm for %q", value)
		}
		type end struct {
			TargetBoard string `json:"target_board"`
			Kind        string `json:"kind"`
			Day         int    `json:"day"`
			Timer       bool   `json:"timer"`
		}
		st := struct {
			GameDay  int      `json:"game_day"`
			InFlight int      `json:"in_flight"`
			Ends     []end    `json:"ends"`
			Events   []string `json:"events"`
		}{GameDay: w.GameDay, Ends: []end{}}
		for _, s := range w.InFlight {
			if ownsStrike(s, e.Owner) {
				st.InFlight++
			}
		}
		for _, g := range w.GroupAttacks {
			for _, c := range g.Contributors {
				if c.Owner == e.Owner {
					st.InFlight++
					break
				}
			}
		}
		// How each of this realm's strikes ended: by its result, or by the
		// lost-forces timer (World.StrikeEnds).
		for _, se := range w.StrikeEnds {
			if slices.Contains(se.Owners, e.Owner) {
				st.Ends = append(st.Ends, end{se.TargetBoard, se.Kind, se.Day, se.Timer})
			}
		}
		for _, ev := range e.Events {
			st.Events = append(st.Events, ev.Text)
		}
		return json.NewEncoder(os.Stdout).Encode(st)
	}
	return nil
}

// ownsStrike reports whether handle sent s or committed forces to it, so a
// realm's count is its own strikes and not every one this board has out.
func ownsStrike(s game.InFlightStrike, handle string) bool {
	if s.Owner == handle {
		return true
	}
	for _, c := range s.Contributors {
		if c.Owner == handle {
			return true
		}
	}
	return false
}
