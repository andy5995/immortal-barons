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
//	IB_RIG_REMOVE=HANDLE               remove the realm, as abdicating does
//	IB_RIG_ATTACK=HANDLE:BOARD:TARGET  launch a Normal Attack of 500,000 troopers and 5,000 tanks
//	IB_RIG_GROUP=HANDLE:BOARD:TARGET[:JOINER...]
//	                                   form a group strike leaving in 12 hours, the
//	                                   same force from HANDLE and each JOINER on this board
//	IB_RIG_TERROR=HANDLE:BOARD:TARGET:OP
//	                                   send 5 agents on terror op OP (1 = Send Spy … 9 = Sabotage HQ)
//	IB_RIG_SPYGUY=HANDLE:BOARD:DAYS    post a SpyGuy on BOARD for DAYS days
//	IB_RIG_GOOIE=HANDLE:BOARD[:fund|:scrap]
//	                                   start a Gooie Kablooie aimed at BOARD; "fund"
//	                                   also pays for it (the realm is given the gold),
//	                                   "scrap" instead dismantles this board's weapon
//	                                   (HANDLE is made Coordinator to do it; BOARD is ignored)
//	IB_RIG_THREATS=1                   print what is aimed at this planet and how long
//	                                   each of our SpyGuys has left, as JSON
//	IB_RIG_BARONS=N                    seed N league test barons, which the computer plays
//	                                   and which act against the other planets every day
//	                                   (internal/game/ai_league.go)
//	IB_RIG_TRAFFIC=1                   print every strike, bid and deal this board has out,
//	                                   how the latest ones ended, and what each test baron
//	                                   has received, as JSON
//	IB_RIG_STATUS=HANDLE               print the realm's strikes in flight (and group
//	                                   strikes not yet left), how each one ended, and
//	                                   its events, troopers and unplaced land, as JSON

var rigHookVars = []string{"IB_RIG_REALM", "IB_RIG_REMOVE", "IB_RIG_ATTACK", "IB_RIG_GROUP", "IB_RIG_TERROR", "IB_RIG_SPYGUY", "IB_RIG_GOOIE", "IB_RIG_THREATS", "IB_RIG_BARONS", "IB_RIG_TRAFFIC", "IB_RIG_STATUS"}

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
	lock, err := store.LockGame(cfg, true)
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
	case "IB_RIG_REMOVE":
		e := w.FindByOwner(value)
		if e == nil {
			return fmt.Errorf("no realm for %q", value)
		}
		w.RemoveEmpire(e)
		if err := store.Save(w, cfg); err != nil {
			return err
		}
		fmt.Printf("%s's realm %q removed from %s\n", value, e.Name, cfg.BoardID)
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
	case "IB_RIG_SPYGUY":
		if len(f) != 3 {
			return fmt.Errorf("want HANDLE:BOARD:DAYS, not %q", value)
		}
		e := w.FindByOwner(f[0])
		if e == nil {
			return fmt.Errorf("no realm for %q", f[0])
		}
		days, err := strconv.Atoi(f[2])
		if err != nil {
			return fmt.Errorf("DAYS must be a number, not %q", f[2])
		}
		if err := w.SendSpyGuy(e, f[1], days); err != nil {
			return err
		}
		if err := store.Save(w, cfg); err != nil {
			return err
		}
		fmt.Printf("%s posted a SpyGuy on %s for %d days\n", f[0], f[1], days)
	case "IB_RIG_GOOIE":
		if len(f) < 2 || len(f) > 3 || (len(f) == 3 && f[2] != "fund" && f[2] != "scrap") {
			return fmt.Errorf("want HANDLE:BOARD[:fund|:scrap], not %q", value)
		}
		e := w.FindByOwner(f[0])
		if e == nil {
			return fmt.Errorf("no realm for %q", f[0])
		}
		switch {
		case len(f) == 3 && f[2] == "scrap":
			// Only the Coordinator may dismantle a weapon, so the realm votes
			// itself into the office first; a rig board has no other voters.
			w.VoteCoordinator(e, e.Owner)
			if err := w.DismantleAnnihilatorByCoordinator(e); err != nil {
				return err
			}
		default:
			if w.Annihilator == nil {
				if err := w.StartAnnihilator(e, f[1]); err != nil {
					return err
				}
			}
			// fund: the realm is given the gold, as "rich" gives an army. A weapon
			// already paid for is left as it is.
			if rest := w.Annihilator.CostMillion - w.Annihilator.PaidMillion; len(f) == 3 && rest > 0 {
				e.Gold = 1 << 60
				if _, err := w.FundAnnihilator(e, rest); err != nil {
					return err
				}
			}
		}
		if err := store.Save(w, cfg); err != nil {
			return err
		}
		fmt.Printf("%s: Gooie Kablooie %s\n", f[0], strings.Join(f[1:], " "))
	case "IB_RIG_THREATS":
		type row struct {
			From  string `json:"from"`
			Kind  string `json:"kind"`
			At    string `json:"at"`
			Heard string `json:"heard"`
			Watch int    `json:"watch_days"`
		}
		out := struct {
			Threats []row `json:"threats"`
			// WatchersHere is the stay left of each watcher posted ON this board.
			WatchersHere map[string]int `json:"watchers_here"`
			// WatchedFor is the stay left of each of this board's own watchers.
			WatchedFor map[string]int `json:"watched_for"`
		}{Threats: []row{}, WatchersHere: map[string]int{}, WatchedFor: map[string]int{}}
		for b, d := range w.SpyGuys {
			out.WatchersHere[b] = d
		}
		for b, p := range w.SpyGuysSent {
			out.WatchedFor[b] = p.Days
		}
		for _, t := range w.Threats {
			out.Threats = append(out.Threats, row{t.FromBoard, t.Kind, t.At, game.ThreatAt(w.HeardAt(t)), w.WatchDays(t.FromBoard)})
		}
		return json.NewEncoder(os.Stdout).Encode(out)
	case "IB_RIG_BARONS":
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > game.PlanetSlots {
			return fmt.Errorf("want a whole number from 1 to %d, not %q", game.PlanetSlots, value)
		}
		added, err := w.AddLeagueAIEmpires(n)
		if err != nil {
			return err
		}
		if added < n {
			return fmt.Errorf("the planet has room for %d of the %d barons; none were added", added, n)
		}
		if err := store.Save(w, cfg); err != nil {
			return err
		}
		fmt.Printf("%d league test baron(s) added to %s\n", added, cfg.BoardID)
	case "IB_RIG_TRAFFIC":
		return json.NewEncoder(os.Stdout).Encode(rigTraffic(w))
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
			Troopers int      `json:"troopers"`
			Pending  int      `json:"pending"` // regions won and not yet placed
		}{GameDay: w.GameDay, Ends: []end{}, Troopers: e.Troopers, Pending: e.PendingRegions}
		for _, s := range w.InFlight {
			if s.SentBy(e) {
				st.InFlight++
			}
		}
		for _, g := range w.GroupAttacks {
			for _, c := range g.Contributors {
				if c.From(e) {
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

// rigItem is one strike, bid or deal, out or ended.
type rigItem struct {
	ID    int    `json:"id"`
	Kind  string `json:"kind"`
	Board string `json:"board"`
	Day   int    `json:"day"` // the game day it left, or ended
	Op    string `json:"op,omitempty"`
	Timer bool   `json:"timer"`
}

type rigBaron struct {
	Name   string   `json:"name"`
	Alive  bool     `json:"alive"`
	Mail   int      `json:"mail"`    // messages held from other planets
	Land   int      `json:"pending"` // regions won and not yet placed
	Events []string `json:"events"`
}

type rigTrafficReport struct {
	GameDay int `json:"game_day"`
	// LastID is the newest ID given out. Every ID from 1 to it is a group attack
	// still forming, an item in flight, or an item that ended.
	LastID   int            `json:"last_id"`
	Forming  []int          `json:"forming"`
	InFlight []rigItem      `json:"in_flight"`
	Ends     []rigItem      `json:"ends"` // the latest only (World.StrikeEnds is bounded)
	Watchers map[string]int `json:"watchers_here"`
	Barons   []rigBaron     `json:"barons"`
}

// rigTraffic gathers what IB_RIG_TRAFFIC prints. Op names the variant of a kind
// that has several, so a run can show that each one crossed.
func rigTraffic(w *game.World) rigTrafficReport {
	out := rigTrafficReport{GameDay: w.GameDay, LastID: w.NextAttackID,
		Forming: []int{}, InFlight: []rigItem{}, Ends: []rigItem{}, Barons: []rigBaron{}, Watchers: w.SpyGuys}
	for _, g := range w.GroupAttacks {
		out.Forming = append(out.Forming, g.ID)
	}
	for _, s := range w.InFlight {
		it := rigItem{ID: s.ID, Kind: s.Kind, Board: s.TargetBoard, Day: s.LaunchedDay}
		switch {
		case s.Kind == "terror":
			it.Op = s.TerrorOp.String()
		case s.Kind == "special":
			it.Op = game.SpecialOpLabel(s.Op)
		case s.Whole:
			it.Op = "group, whole planet"
		case s.Group && len(s.Contributors) > 1:
			it.Op = "group, joined"
		case s.Group:
			it.Op = "group"
		}
		out.InFlight = append(out.InFlight, it)
	}
	for _, e := range w.StrikeEnds {
		out.Ends = append(out.Ends, rigItem{ID: e.ID, Kind: e.Kind, Board: e.TargetBoard, Day: e.Day, Timer: e.Timer})
	}
	for _, e := range w.Empires {
		if !e.LeagueAI {
			continue
		}
		b := rigBaron{Name: e.Name, Alive: e.Alive, Land: e.PendingRegions, Events: []string{}}
		for _, m := range e.Mail {
			if m.FromBoard != "" && m.FromBoard != w.Config.BoardID && !m.Sent {
				b.Mail++
			}
		}
		for _, ev := range e.Events {
			b.Events = append(b.Events, ev.Text)
		}
		out.Barons = append(out.Barons, b)
	}
	return out
}
