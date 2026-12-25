package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/andy5995/immortal-barons/internal/ftn"
	"github.com/andy5995/immortal-barons/internal/game"
	"github.com/andy5995/immortal-barons/internal/mod"
	"github.com/andy5995/immortal-barons/internal/store"
	"github.com/andy5995/immortal-barons/internal/textwrap"
)

// runLeagueReset is the Coordinator resetting the whole league:
// this board resets, and a signed order goes out for every other board to do the
// same on its next planetary run.
func runLeagueReset(cfg game.Config, date string) error {
	var carried []game.ModRef
	return runCoordinatorOrder(cfg, "-league-reset",
		func(w *game.World) error {
			rules, refs, err := mod.Resolve(cfg.DataDir, cfg.Mods, cfg.ModOptions)
			if err != nil {
				return fmt.Errorf("the league reset was not declared: %w", err)
			}
			carried = refs
			return w.DeclareLeagueReset(date, "", rules, refs)
		},
		func(w *game.World) {
			fmt.Printf("League reset declared, starting %s, carrying %s, and the order is on its way to the other boards.\n",
				date, modNames(carried))
			noteLeagueScripts(carried)
		})
}

// noteLeagueScripts tells the Coordinator which of the mods just sent have
// scripts, since a board that does not accept them refuses the whole order.
func noteLeagueScripts(refs []game.ModRef) {
	scripted := slices.DeleteFunc(slices.Clone(refs), func(r game.ModRef) bool { return !mod.HasScripts(r) })
	if len(scripted) > 0 {
		fmt.Printf("Mods with scripts: %s. A board without AcceptLeagueScripts Yes in its bbs.cfg refuses this order and keeps the game and mods it has.\n", modNames(scripted))
	}
}

// modNames lists mods for a sysop.
func modNames(refs []game.ModRef) string {
	if len(refs) == 0 {
		return "no mods"
	}
	names := make([]string, 0, len(refs))
	for _, ref := range refs {
		names = append(names, ref.DisplayName())
	}
	return strings.Join(names, ", ")
}

// runLeagueMods is the Coordinator putting the mods config.json lists into the
// league's game in progress: this board plays them at once, and a signed order
// goes out for every other board to do the same on its next planetary run.
func runLeagueMods(cfg game.Config) error {
	var changes []string
	return runCoordinatorOrder(cfg, "-league-mods",
		func(w *game.World) (err error) {
			changes, err = store.UpdateLeagueMods(w, cfg)
			return err
		},
		func(w *game.World) {
			fmt.Printf("The league now plays %s, and the order is on its way to the other boards.\n", modNames(w.Mods))
			noteLeagueScripts(w.Mods)
			if len(changes) == 0 {
				fmt.Println("No values changed on this board.")
				return
			}
			fmt.Println("Changes:")
			for _, c := range changes {
				fmt.Println("  " + c)
			}
		})
}

// runCoordinatorOrder carries out one of the Coordinator's league orders on
// this board and sends it: order changes the world and queues the signed
// packet, the planetary step writes it, and the mailer is handed it at once so
// it does not wait for the next scheduled run. done reports what was ordered.
//
// It runs the planetary step, so it is refused on the same terms as -planetary:
// with no league number it would take every league's packets, and settings
// under old names are refused only for a league board. And it holds the world
// lock from the load to the save, as -maint does: a door node saving in between
// would put back the world the order replaced, after the signed order had gone
// out, and the next order would then reuse its serial and be dropped
// everywhere as a replay.
func runCoordinatorOrder(cfg game.Config, name string, order func(*game.World) error, done func(*game.World)) error {
	if cfg.InterBBSEnabled() {
		if err := store.CheckLeagueNumber(cfg); err != nil {
			return err
		}
		if err := checkTransportSettings(cfg); err != nil {
			return err
		}
	}
	lock, err := store.LockGame(cfg, true)
	if err != nil {
		return err
	}
	w, err := store.Load(cfg)
	if err != nil {
		lock.Release()
		return err
	}
	if err := order(w); err != nil {
		lock.Release()
		return err
	}
	run, err := store.RunPlanetary(w, cfg.Inbound(), cfg.Outbound(), false, func() error {
		return store.Save(w, cfg)
	})
	lock.Release()
	if err != nil {
		return err
	}
	reportPlanetary(cfg, run)
	if cfg.InterBBSEnabled() {
		run.NewFaults = append(run.NewFaults, handoff(cfg, true, os.Stdout)...)
	}
	done(w)
	// The planetary step above records what it met as reported, so the alarm is
	// raised here or never: a later -planetary would not raise it again.
	return reportFaults(cfg, run, name)
}

// runLeagueFreeze is the Coordinator freezing the league for an update, or
// thawing it: this board changes at once, and a signed order goes out for every
// other board to do the same on its next planetary run.
func runLeagueFreeze(cfg game.Config, frozen bool, message string) error {
	name := "-league-thaw"
	if frozen {
		name = "-league-freeze"
	}
	return runCoordinatorOrder(cfg, name,
		func(w *game.World) error { return w.DeclareLeagueFreeze(frozen, message) },
		func(*game.World) {
			if frozen {
				fmt.Println("League frozen, and the order is on its way to the other boards.")
				fmt.Println("-league-check lists each board's quiet report as it arrives.")
			} else {
				fmt.Println("League thawed, and the order is on its way to the other boards.")
			}
		})
}

// runLeagueProtect is the Coordinator placing one realm under protection.
func runLeagueProtect(cfg game.Config, arg string) error {
	i := strings.LastIndex(arg, ":")
	if i < 0 || !strings.Contains(arg[:i], ":") {
		return errors.New(`give the realm and the days as "<planet>:<realm>:<days>"`)
	}
	days, err := strconv.Atoi(strings.TrimSpace(arg[i+1:]))
	if err != nil || days < 1 {
		return game.ErrProtectDays
	}
	return orderProtection(cfg, "-league-protect", arg[:i], days)
}

// runLeagueUnprotect is the Coordinator taking that protection off again.
func runLeagueUnprotect(cfg game.Config, arg string) error {
	if !strings.Contains(arg, ":") {
		return errors.New(`give the realm as "<planet>:<realm>"`)
	}
	return orderProtection(cfg, "-league-unprotect", arg, 0)
}

// orderProtection sends the order for the realm target names, as
// "<planet>:<realm>" with the planet by roster number or name. Only the first
// colon divides them, since a realm name may hold one.
func orderProtection(cfg game.Config, name, target string, days int) error {
	planet, realm, _ := strings.Cut(target, ":")
	planet = strings.TrimSpace(planet)
	var answer *game.ProtectAnswer
	return runCoordinatorOrder(cfg, name,
		func(w *game.World) (err error) {
			node := w.NodeNumber(planet)
			if n, convErr := strconv.Atoi(planet); node == 0 && convErr == nil {
				node = n
			}
			if node != 0 {
				planet = w.NodeName(node)
			}
			answer, err = w.DeclareProtection(node, realm, days)
			return err
		},
		func(*game.World) {
			if answer != nil {
				fmt.Println(answer.Summary(planet))
				return
			}
			fmt.Printf("The order is on its way to %s. A -planetary run here reports its answer when it arrives.\n", planet)
		})
}

// runLeagueReport writes one of the original's sysop report files into the data
// directory and says where it went. They are pure reads over what inbound
// packets already told this board, so none of them touches the world.
func runLeagueReport(cfg game.Config, which string) error {
	w, err := store.Load(cfg)
	if err != nil {
		return err
	}
	var name, body string
	switch which {
	case "lastpacket":
		name, body = "LASTPACKET.LST", w.LastPacketReport()
	case "bbsinfo":
		name, body = "BBSINFO.LST", w.BBSInfoReport()
	case "playerlist":
		// The original restricts this one to the League Coordinator: it is the
		// whole league's player roll, not this board's business to publish.
		if !w.IsLeagueCoordinator() {
			return errors.New("only the League Coordinator (node 1) may write the league player list")
		}
		name, body = "PLAYERLIST.LST", w.PlayerListReport()
	default:
		return fmt.Errorf("unknown report %q", which)
	}
	path := filepath.Join(cfg.DataDir, name)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		return err
	}
	fmt.Printf("Wrote %s\n", path)
	return nil
}

// runLeagueCheck prints every league setup item at once and reports whether
// all of them are usable. A sysop joining a league gets a handful of settings
// exactly right or a transport run fails three steps from the cause (#154).
func runLeagueCheck(cfg game.Config) bool {
	// Printed whole rather than as a check line: it carries lines to paste, and
	// the check column would wrap them.
	if err := checkTransportSettings(cfg); err != nil {
		fmt.Println(err)
		return false
	}
	allOK := true
	for _, c := range store.Checkup(cfg) {
		mark := "ok  "
		if !c.OK {
			mark, allOK = "FAIL", false
		}
		prefix := fmt.Sprintf("%s  %-20s", mark, c.Name)
		fmt.Println(prefix + textwrap.Wrap(c.Detail, textwrap.Console, strings.Repeat(" ", len(prefix))))
	}
	for _, c := range slices.Concat(modChecks(cfg), spoolChecks(cfg), freezeChecks(cfg)) {
		mark := "ok  "
		if !c.OK {
			mark, allOK = "FAIL", false
		}
		prefix := fmt.Sprintf("%s  %-20s", mark, c.Name)
		fmt.Println(prefix + textwrap.Wrap(c.Detail, textwrap.Console, strings.Repeat(" ", len(prefix))))
	}
	if !allOK {
		fmt.Println("\nFix the FAIL lines above; see the Door Setup guide for what each one wants.")
	}
	return allOK
}

// modChecks reports a Coordinator whose game plays mods that no order it holds
// carries: a board that joins now is held over its mods and never gets them.
func modChecks(cfg game.Config) []store.Check {
	w, err := store.Load(cfg)
	if err != nil || !w.IsLeagueCoordinator() || len(w.Mods) == 0 || w.CanOfferLeagueMods() {
		return nil
	}
	return []store.Check{{Name: "League mods", OK: false,
		Detail: "this board's game plays mods, but it holds no league order that carries them, so a board that joins the league cannot receive them. Run -league-mods, which sends the mods listed under Mods in config.json to every board and keeps the order; check that list first, since the game then plays only those mods"}}
}

// freezeChecks reports a league freeze: that this board is frozen, and on the
// Coordinator's board each board's quiet report, so the Coordinator can see
// when the league has drained and the upgrade can be announced. Waiting is not
// a fault, so none of these fails.
func freezeChecks(cfg game.Config) []store.Check {
	w, err := store.Load(cfg)
	if err != nil || !w.Frozen {
		return nil
	}
	checks := []store.Check{{Name: "League frozen", OK: true,
		Detail: "since " + game.Recorded(w.FrozenAt) + "; callers are shown: " + w.FreezeMessage}}
	if !w.IsLeagueCoordinator() {
		return checks
	}
	for _, p := range w.LeaguePlanets() {
		detail := p.Name + ": no report yet"
		if stamp, ok := w.QuietBoards[p.Name]; ok {
			detail = p.Name + ": quiet since " + stamp
		}
		// The version of the last packet applied from that board: a board
		// updated while frozen sends a fresh quiet report, so this shows who
		// has installed the release before the thaw.
		version := w.BoardVersion[p.Name]
		if p.Name == w.Config.BoardID {
			version = game.VersionString()
		}
		if version != "" {
			detail += ", running " + version
		}
		checks = append(checks, store.Check{Name: "Quiet report", OK: true, Detail: detail})
	}
	return checks
}

// unclaimedChecksShown caps how many unclaimed packets are named one by one.
const unclaimedChecksShown = 3

// spoolChecks reports the FTN transport's own backlog, when there is one to
// report. It answers here because the run that met a failure is long gone by
// the time a sysop asks why a board has gone quiet, and this is the command they are told to reach for (#228). A
// board with no transport spool has nothing to say and says nothing.
func spoolChecks(cfg game.Config) []store.Check {
	status, err := ftn.Status(cfg.DataDir)
	if err != nil {
		return []store.Check{{Name: "FTN spool", OK: false, Detail: err.Error()}}
	}
	var checks []store.Check
	for _, peer := range status.Peers {
		detail := fmt.Sprintf("%d snapshot(s) for %s, %s without progress",
			peer.Snapshots, peer.Name, peer.Oldest.Round(time.Minute))
		if peer.LastError != "" {
			detail += "; last failure: " + peer.LastError
		}
		// Waiting is not a setup fault: a peer can be legitimately offline for
		// days. It is reported so a sysop can see how long, not marked wrong.
		checks = append(checks, store.Check{Name: "Outbound waiting", OK: true, Detail: detail})
	}
	for _, receipt := range status.Inbound {
		checks = append(checks, store.Check{Name: "Inbound pending", OK: true,
			Detail: fmt.Sprintf("%s, %s: %s", receipt.ID, receipt.Age.Round(time.Minute), receipt.Reason)})
	}
	for _, dir := range status.Unreadable {
		checks = append(checks, store.Check{Name: "Unreadable journal", OK: false,
			Detail: dir + " — neither retry state nor quarantine, and nothing will retry it"})
	}
	// Unlike a waiting peer, this one IS a fault: a packet nothing has claimed
	// is in neither spool, so no other check here counts it, and -league-check
	// reporting clean while bundles rot in the inbound is what #236 is about.
	// Named individually up to a point, then counted: #236's own report has
	// thirty bundles collecting, and a line each would bury every other check
	// on this screen. They are sorted oldest first, so the ones shown are the
	// ones worth acting on; -ftn-status lists the rest.
	for i, waiting := range status.Unclaimed {
		if i == unclaimedChecksShown {
			checks = append(checks, store.Check{Name: "Unclaimed packets", OK: false,
				Detail: fmt.Sprintf("%d more; -ftn-status lists them all",
					len(status.Unclaimed)-unclaimedChecksShown)})
			break
		}
		checks = append(checks, store.Check{Name: "Unclaimed packet", OK: false,
			Detail: fmt.Sprintf("%s, %s: %s", filepath.Base(waiting.Path),
				waiting.Age.Round(time.Minute), waiting.Where())})
	}
	if status.SetAside > 0 {
		checks = append(checks, store.Check{Name: "Set-aside packets", OK: true,
			Detail: fmt.Sprintf("%d in the transport's bad folder; nothing retries them", status.SetAside)})
	}
	return checks
}

// runLeagueRoutes reports where this board sends each planet's packets — BRE's
// "BRE TEST", whose whole job is letting a sysop see the routing the roster
// gives them before they wonder why nothing arrives.
func runLeagueRoutes(cfg game.Config) error {
	if err := checkTransportSettings(cfg); err != nil {
		return err
	}
	w, err := store.Load(cfg)
	if err != nil {
		return err
	}
	planets := w.LeaguePlanets()
	if len(planets) == 0 {
		fmt.Printf("No league roster loaded (%s). Every packet goes straight to the board it names, in %s\n",
			filepath.Join(cfg.DataDir, store.NodeListFile), cfg.Outbound())
		return nil
	}
	fmt.Printf("This board: %s (node %d), league %s\n", cfg.BoardID, w.NodeNumber(cfg.BoardID), leagueLabel(cfg.LeagueNumber))
	if !w.Routed() {
		broadcastDir := cfg.Outbound()
		others := 0
		var elsewhere []string
		for _, p := range planets {
			if p.Name == cfg.BoardID {
				continue
			}
			others++
			// A Link line is the sysop saying this neighbor's files go in a
			// directory of its own, which is what a per-node queue needs. An
			// unaddressed broadcast is never written to one of those.
			if dir, ok := cfg.OutboundLink(w.NodeNumber(p.Name)); ok && dir != broadcastDir {
				elsewhere = append(elsewhere, p.Name)
			}
		}
		boards := fmt.Sprintf("the other %d boards", others)
		if others == 1 {
			boards = "the one other board"
		}
		// A league without HOST lines is a legitimate setup, so this is a
		// description and not a FAIL: only the sysop knows whether the
		// transport copies one file to everybody. Saying it here is what a
		// three-board rig needed four exchange cycles to notice (#168).
		fmt.Println(textwrap.Wrap(fmt.Sprintf("The roster carries no HOST routing, so this board links to every other one. "+
			"A broadcast is written unaddressed to %s, and your transport has to copy that one file to %s. "+
			"A per-node queue, such as a binkp file box or an FTN file attach, delivers it to one board unless a "+
			"connector in front of it fans the file out. See \"How packets move\" in the Inter-BBS guide.",
			broadcastDir, boards), textwrap.Console, ""))
		if len(elsewhere) > 0 {
			body := fmt.Sprintf("%s are handed packets in directories of their own, and a broadcast is written "+
				"to none of them. Nothing this board writes carries one to them unless something copies it out of %s.",
				strings.Join(elsewhere, ", "), broadcastDir)
			if len(elsewhere) == 1 {
				body = fmt.Sprintf("%s is handed packets in a directory of its own, and a broadcast is not written "+
					"there. Nothing this board writes carries one to it unless something copies it out of %s.",
					elsewhere[0], broadcastDir)
			}
			const prefix = "warning: "
			fmt.Print(prefix, textwrap.Wrap(body, textwrap.Console-len(prefix), strings.Repeat(" ", len(prefix))), "\n")
		}
	}
	fmt.Printf("\n%-24s %-24s %s\n", "PLANET", "HANDED TO", "WRITTEN IN")
	for _, p := range planets {
		if p.Name == cfg.BoardID {
			continue
		}
		hop := w.NextHop(p.Name)
		dir, ok := cfg.OutboundLink(w.NodeNumber(hop))
		if !ok {
			dir = cfg.Outbound()
		}
		mark := ""
		if p.Relay {
			mark = "  (relay)"
		}
		fmt.Printf("%-24s %-24s %s%s\n", p.Name, hop, dir, mark)
	}
	return nil
}

// leagueLabel names the league for a sysop. The number is the whole of it: it
// is what routes, and it is what tells two leagues sharing an inbound directory
// apart.
func leagueLabel(n int) string {
	if n <= 0 {
		return "(number not set)"
	}
	return fmt.Sprintf("#%d", n)
}

// runLeagueConfig broadcasts this board's league rules (turns, protection,
// game length) to the league. Only the League Coordinator (node #1 in the
// roster) may author it; member boards adopt it on their next PLANETARY run.
func runLeagueConfig(cfg game.Config) error {
	if err := checkTransportSettings(cfg); err != nil {
		return err
	}
	lock, err := store.LockGame(cfg, true)
	if err != nil {
		return err
	}
	defer lock.Release()
	w, err := store.Load(cfg)
	if err != nil {
		return err
	}
	if !w.IsLeagueCoordinator() {
		return fmt.Errorf("this board (%q) is not the League Coordinator (node #1 in %s)", cfg.BoardID, store.NodeListFile)
	}
	w.ExportLeagueConfig()
	if _, err := store.SendOutbox(w, cfg.Outbound(), false, func() error {
		return store.Save(w, cfg)
	}); err != nil {
		return err
	}
	// A routed league writes one copy per member, each to its own link, so
	// naming the default directory would name where most of them did not go.
	where := cfg.Outbound()
	if len(cfg.OutboundDirs) > 0 {
		where = "every board in the league"
	}
	fmt.Printf("Broadcast league config (turns/day=%d, protection=%d, length=%d) to %s\n",
		cfg.TurnsPerDay, cfg.ProtectionTurns, cfg.GameLength, where)
	return nil
}

// leagueSetup is the per-board half of a league reset (-ibbs-reset): the
// settings no Coordinator can broadcast, because they name this board and its
// own directories. A nil *leagueSetup means a stand-alone board. Naming the
// board on the command line skips the settings editor, so a member sysop sets
// up in one command and takes the ruleset from the Coordinator's next
// broadcast.
type leagueSetup struct {
	BoardID    string
	Inbound    string
	Outbound   string
	ImportPath string // an original BRE BBS.CFG to take this board's identity from
	// FTNLines are the transport's bbs.cfg lines the import produced. They are
	// not game.Config fields -- the transport reads its own lines -- so they
	// ride here to be printed with the rest of the file.
	FTNLines []string
}

// importBoardConfig takes what an original BRE BBS.CFG can tell us into cfg.
// A sysop converting a league they already run has typed all of this once
// already, and the node numbers and directories are exactly what is tedious to
// re-enter correctly.
//
// Lines 4, 5 and 7 -- the mailer's incoming file directory, the netmail
// directory and the mailer -- become the FTN transport's IncomingFileDir,
// OutgoingNetmailDir and Mailer, returned as bbs.cfg lines because they are the
// transport's settings rather than the game's. The original reads its packets
// straight out of line 4, so that directory is NOT the game's own inbound: the
// transport unwraps from it into GameInbound. Two lines are left behind: the
// sysop's name, which IB does not use, and the FTN address, which lives in the
// league roster. Values are copied byte for byte, so a DOS path keeps its
// backslashes.
//
// Returns the board name it read, so the caller can treat an imported name the
// same as one given with -board-id.
func importBoardConfig(path string, cfg *game.Config) (string, []string, error) {
	bc, err := store.ParseBoardConfig(path)
	if err != nil {
		return "", nil, err
	}
	var took, lines []string
	if bc.PlanetName != "" {
		cfg.BoardID = bc.PlanetName
		took = append(took, fmt.Sprintf("board name %q", bc.PlanetName))
	}
	if bc.IncomingFileDir != "" {
		lines = append(lines, "IncomingFileDir "+bc.IncomingFileDir)
		took = append(took, "incoming file directory "+bc.IncomingFileDir)
	}
	if bc.OutgoingNetmailDir != "" {
		lines = append(lines, "OutgoingNetmailDir "+bc.OutgoingNetmailDir)
		took = append(took, "netmail directory "+bc.OutgoingNetmailDir)
	}
	if bc.Mailer != "" {
		// Refused rather than skipped: a mailer this does not know is a line
		// out of place as often as a real name, and the sysop has to look.
		m, ok := ftn.CanonicalMailer(bc.Mailer)
		if !ok {
			return "", nil, fmt.Errorf("%s: line 7 reads %q, which is not a mailer the original accepts", path, bc.Mailer)
		}
		lines = append(lines, "Mailer "+m)
		took = append(took, "mailer "+m)
	}
	if bc.League > 0 {
		cfg.LeagueNumber = bc.League
		took = append(took, fmt.Sprintf("league number %d", bc.League))
	}
	if len(took) == 0 {
		return "", nil, fmt.Errorf("%s holds none of the settings this reads", path)
	}
	// Printed rather than assumed: the file is positional, so a line out of
	// place produces a plausible-looking wrong answer, and the sysop is the only
	// one who can tell.
	fmt.Printf("From %s: %s\n", path, strings.Join(took, ", "))
	return bc.PlanetName, lines, nil
}

// runGenCoordKey creates this league's Coordinator key and prints the line the
// other boards run to record its public half.
func runGenCoordKey(cfg game.Config) {
	pub, err := store.GenerateCoordKey(cfg.DataDir)
	if err != nil {
		if os.IsExist(err) {
			fmt.Fprintln(os.Stderr, "immortal-barons -gen-coord-key: this board already has a Coordinator key. Delete", filepath.Join(cfg.DataDir, store.CoordKeyFile), "only if you mean to lock every other board out.")
		} else {
			fmt.Fprintln(os.Stderr, "immortal-barons -gen-coord-key:", err)
		}
		os.Exit(1)
	}
	fmt.Println("Coordinator key created. Give every other board in the league this line:")
	fmt.Println()
	fmt.Println("    immortal-barons -coord-key", pub)
	fmt.Println()
	fmt.Println("Keep", filepath.Join(cfg.DataDir, store.CoordKeyFile), "secret. Copying it is how coordinatorship is handed on.")
}

// runGenBoardKey creates this board's packet-signing key and prints the public
// half for the League Coordinator to put on the roster.
func runGenBoardKey(cfg game.Config) {
	pub, err := store.GenerateBoardKey(cfg.DataDir)
	if err != nil {
		if os.IsExist(err) {
			fmt.Fprintln(os.Stderr, "immortal-barons -gen-board-key: this board already has a signing key. Replacing it makes every packet this board sends fail its neighbors' checks until the Coordinator publishes the new one, so delete", filepath.Join(cfg.DataDir, store.BoardKeyFile), "only if you mean to do that.")
		} else {
			fmt.Fprintln(os.Stderr, "immortal-barons -gen-board-key:", err)
		}
		os.Exit(1)
	}
	// The key is printed alone, with the board named in the prose around it
	// rather than on the same line. It goes on the roster's seventh line by
	// itself, and a line carrying anything else fails to decode — which
	// leaves that board unchecked instead of reporting an error, so the
	// output must not invite pasting a board name along with it.
	fmt.Printf("Board signing key created for %s.\n", cfg.BoardID)
	fmt.Println()
	fmt.Println("Send your League Coordinator this key:")
	fmt.Println()
	fmt.Println("   ", pub)
	fmt.Println()
	fmt.Println("They add it to this board's entry in the league roster, as a seventh line")
	fmt.Println("with the key on it and nothing else. The roster is signed and broadcast, so")
	fmt.Println("every board can then check that a packet naming yours really came from it.")
	fmt.Println("Keep", filepath.Join(cfg.DataDir, store.BoardKeyFile), "secret; anyone holding it can send packets as this board.")
}
