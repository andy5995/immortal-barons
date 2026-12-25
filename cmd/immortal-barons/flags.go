package main

import (
	"flag"

	"github.com/andy5995/immortal-barons/internal/i18n"
	"github.com/andy5995/immortal-barons/internal/modsim"
	"github.com/andy5995/immortal-barons/internal/store"
)

// opts holds every command-line flag. They are gathered in one place because
// there are three dozen of them and main's job is to dispatch on them, not to
// declare them — the declarations had made up most of the function.
//
// The fields are the pointers flag returns, so they are only valid after
// flag.Parse.
type opts struct {
	local           *bool
	name            *string
	dropPath        *string
	setDrop         *bool
	dataDir         *string
	maint           *bool
	planetary       *bool
	full            *bool
	detailed        *bool
	leagueConfig    *bool
	genCoordKey     *bool
	coordPub        *string
	genBoardKey     *bool
	leagueReset     *string
	leagueMods      *bool
	leagueFreeze    *string
	leagueThaw      *bool
	leagueProtect   *string
	leagueUnprotect *string
	leagueCheck     *bool
	leagueRoutes    *bool
	ftnStatus       *bool
	lastPacket      *bool
	bbsInfo         *bool
	playerList      *bool
	players         *bool
	reset           *bool
	boardID         *string
	inboundDir      *string
	outboundDir     *string
	importBoardCfg  *string
	ibbsReset       *bool
	resetFromConfig *bool
	spectate        *int
	simMod          *string
	simDays         *int
	simSeeds        *int
	simRealms       *int
	simCSV          *string
	modOptions      *modOptionFlag
	dump            *bool
	checkMod        *string
	initMod         *string
	printBaseMod    *bool
	reloadMods      *bool
	dupeCheck       *string
	utf8            *bool
	cp437           *bool
	asciiOut        *bool
	noANSI          *bool
	version         *bool
	// help and helpShort take -help and -h away from the flag package's built-in
	// special case (flag.go parseOne), which calls flag.Usage for them. flag.Usage
	// is the SHORT form now, so the full list needs a flag of its own to reach.
	help      *bool
	helpShort *bool
}

// defineFlags registers every flag and returns the pointers. preDoor is the
// door config peeked before parsing, so the -dropfile help can name the format
// already configured; lang is the environment's locale, since there is no
// player context this early.
func defineFlags(lang string, preDoor store.DoorConfig) *opts {
	return &opts{
		local:           flag.Bool("local", false, i18n.T(lang, "play in your own terminal, not as a BBS door")),
		name:            flag.String("name", defaultName(), i18n.T(lang, "play as `<name>` (only used with -local)")),
		dropPath:        flag.String("dropfile", "", dropfileUsage(lang, preDoor.DropfileFormat)),
		setDrop:         flag.Bool("set-dropfile", false, i18n.T(lang, "choose which drop file format your BBS writes, save it, then exit")),
		dataDir:         flag.String("data", "./data", i18n.T(lang, "the folder `<dir>` that holds the game data")),
		maint:           flag.Bool("maint", false, i18n.T(lang, "run the daily maintenance, then exit. On a league board it also runs the inter-BBS step, as -planetary does")),
		planetary:       flag.Bool("planetary", false, i18n.T(lang, "run the inter-BBS step: take in what the mailer brought, read incoming packets, run group attacks, write outgoing packets and hand them to the mailer, then exit")),
		full:            flag.Bool("full", false, i18n.T(lang, "run the full cycle: read inbound packets, play a turn, write outbound packets, then exit")),
		detailed:        flag.Bool("detailed", false, i18n.T(lang, "show each packet as it is read and written (use with -maint, -full or -planetary)")),
		leagueConfig:    flag.Bool("league-config", false, i18n.T(lang, "send this board's league settings to the whole league (node #1 only), then exit")),
		genCoordKey:     flag.Bool("gen-coord-key", false, i18n.T(lang, "create this league's Coordinator key, print the public half to give the other boards, then exit (node #1 only)")),
		coordPub:        flag.String("coord-key", "", i18n.T(lang, "record the league Coordinator's public key `<key>` (the value -gen-coord-key printed), then exit")),
		genBoardKey:     flag.Bool("gen-board-key", false, i18n.T(lang, "create this board's packet-signing key, print the public half to send to the League Coordinator, then exit")),
		leagueReset:     flag.String("league-reset", "", i18n.T(lang, "reset every board in the league, starting a new game on `<YYYY-MM-DD>` (node #1 only), then exit")),
		leagueMods:      flag.Bool("league-mods", false, i18n.T(lang, "put the mods config.json lists into the league's current game on every board, without starting a new one (node #1 only), then exit")),
		leagueFreeze:    flag.String("league-freeze", "", i18n.T(lang, "freeze the whole league for an update so every board's packets can drain; callers are shown `\"<string>\"` (node #1 only), then exit")),
		leagueThaw:      flag.Bool("league-thaw", false, i18n.T(lang, "end a league freeze and let play resume on every board (node #1 only), then exit")),
		leagueProtect:   flag.String("league-protect", "", i18n.T(lang, "place one realm under protection for a number of game days, given as `\"<planet>:<realm>:<days>\"` (node #1 only), then exit")),
		leagueUnprotect: flag.String("league-unprotect", "", i18n.T(lang, "take off the protection -league-protect gave a realm, given as `\"<planet>:<realm>\"` (node #1 only), then exit")),
		leagueCheck:     flag.Bool("league-check", false, i18n.T(lang, "check this board's league setup — roster, board name, packet directories, keys — and report everything wrong at once, then exit")),
		leagueRoutes:    flag.Bool("league-routes", false, i18n.T(lang, "print which board each planet's packets are handed to, and the directory they are written in, then exit")),
		ftnStatus:       flag.Bool("ftn-status", false, i18n.T(lang, "report what the FTN transport's spools are holding and why, changing nothing, then exit")),
		lastPacket:      flag.Bool("lastpacket", false, i18n.T(lang, "write LASTPACKET.LST — when a packet from each other board was last processed here, then exit")),
		bbsInfo:         flag.Bool("bbsinfo", false, i18n.T(lang, "write BBSINFO.LST — every board, when it was last heard from, and the version it runs, then exit")),
		playerList:      flag.Bool("playerlist", false, i18n.T(lang, "write PLAYERLIST.LST — every realm on every board (League Coordinator only), then exit")),
		players:         flag.Bool("players", false, i18n.T(lang, "list the players and change a caller's name, rename their realm, or remove it, then exit")),
		reset:           flag.Bool("reset", false, i18n.T(lang, "start a new game: change the settings, then clear all empires and rebuild the world (the old world is saved first)")),
		boardID:         flag.String("board-id", "", i18n.T(lang, "this board's name in the league, `\"<name>\"`, for -ibbs-reset. Giving it skips the settings editor, for a member board that takes its rules from the Coordinator")),
		inboundDir:      flag.String("game-inbound", "", i18n.T(lang, "the game's own directory `<dir>` of packets waiting to be applied, for -ibbs-reset (default \"inbound\", under the data directory)")),
		outboundDir:     flag.String("game-outbound", "", i18n.T(lang, "the game's own directory `<dir>` of packets written for the other boards, for -ibbs-reset (default \"outbound\", under the data directory)")),
		importBoardCfg:  flag.String("import-bbs-cfg", "", i18n.T(lang, "take this board's name, league number, mailer and FTN directories from an original Barren Realms Elite BBS.CFG `<file>`, for -ibbs-reset")),
		ibbsReset:       flag.Bool("ibbs-reset", false, i18n.T(lang, "start a new game as a board in an inter-BBS league: like -reset, but the settings editor also asks the league settings")),
		resetFromConfig: flag.Bool("reset-from-config", false, i18n.T(lang, "start a new game from the current config.json without the editor: clear all empires and rebuild the world (the old world is saved first)")),
		spectate:        flag.Int("spectate", 0, i18n.T(lang, "play the game forward `<n>` days of computer-baron turns, printing a per-day summary and final standings, then exit (a balance probe). ADVANCES AND SAVES the game, so it asks first and refuses on a game that has human realms")),
		simMod:          flag.String("sim-mod", "", i18n.T(lang, "play the mod `<dir>` against the base game in throwaway worlds of computer barons, with the same seeds, print how the two differ, then exit. Nothing is read from or written to a game. <dir> is a folder, or a name in the data directory's mods folder")),
		simDays:         flag.Int("sim-days", modsim.DefaultDays, i18n.T(lang, "with -sim-mod, play each world `<n>` days")),
		simSeeds:        flag.Int("sim-seeds", modsim.DefaultSeeds, i18n.T(lang, "with -sim-mod, play `<n>` seeds; one run is one storyline")),
		simRealms:       flag.Int("sim-realms", modsim.DefaultRealms, i18n.T(lang, "with -sim-mod, start each world with `<n>` computer barons")),
		simCSV:          flag.String("sim-csv", "", i18n.T(lang, "with -sim-mod, also write every figure to the CSV `<file>`, for a spreadsheet")),
		modOptions:      modOptionVar(lang),
		initMod:         flag.String("init-mod", "", i18n.T(lang, "create an empty mod in `<dir>`, with a mod.toml and a values.toml, then exit. <dir> is a folder, or a name, which is created in the data directory's mods folder")),
		checkMod:        flag.String("check-mod", "", i18n.T(lang, "check the mod `<dir>` on its own, with the limits a reset uses, print what it changes, then exit. <dir> is a folder, or a mod's name in the data directory's mods folder")),
		reloadMods:      flag.Bool("reload-mods", false, i18n.T(lang, "play the mods config.json lists in the current game without starting a new one, then exit")),
		printBaseMod:    flag.Bool("print-base-mod", false, i18n.T(lang, "print every value a mod can change, as the base game sets it, in the form of a values.toml, then exit")),
		dump:            flag.Bool("dump", false, i18n.T(lang, "print the normalized game world as JSON, then exit (after load-time migration; for scripts and balance checks)")),
		dupeCheck:       flag.String("dupe-check", "", i18n.T(lang, "force Dupe Checking `on|off` for this run only, for testing a league lockout. Nothing is saved: the sysop's setting is left as it is")),
		utf8:            flag.Bool("utf8", false, i18n.T(lang, "force UTF-8 output (needed for non-English languages; -local detects this from your locale)")),
		cp437:           flag.Bool("cp437", false, i18n.T(lang, "force CP437 output (the door default; overrides the -local locale detection)")),
		asciiOut:        flag.Bool("ascii", false, i18n.T(lang, "force plain 7-bit ASCII output, for a terminal that is neither CP437 nor UTF-8 (box rules and accents degrade to ASCII look-alikes)")),
		noANSI:          flag.Bool("no-ansi", false, i18n.T(lang, "send plain text with no ANSI escapes, as a terminal that cannot render them gets (for testing that path on a terminal that can)")),
		version:         flag.Bool("version", false, i18n.T(lang, "print the version, then exit")),
		help:            flag.Bool("help", false, i18n.T(lang, "print every option, grouped by who needs it, then exit")),
		helpShort:       flag.Bool("h", false, i18n.T(lang, "print every option, grouped by who needs it, then exit")),
	}
}

// explicitMode reports whether a flag naming a mode was given. Only the default
// door front-end takes a positional argument (a dropfile path when -dropfile is
// not given), so a stray word alongside any of these is a mistake rather than
// something to ignore.
func (o *opts) explicitMode() bool {
	return *o.maint || *o.planetary || *o.full || *o.leagueConfig || *o.leagueRoutes || *o.ftnStatus ||
		*o.leagueCheck || *o.reset || *o.resetFromConfig || *o.ibbsReset ||
		*o.lastPacket || *o.bbsInfo || *o.playerList || *o.players ||
		*o.dump || *o.checkMod != "" || *o.initMod != "" || *o.printBaseMod || *o.reloadMods || *o.spectate > 0 || *o.simMod != "" || *o.local || *o.setDrop ||
		*o.leagueReset != "" || *o.leagueMods || *o.leagueFreeze != "" || *o.leagueThaw || *o.leagueProtect != "" || *o.leagueUnprotect != "" ||
		*o.genCoordKey || *o.genBoardKey || *o.coordPub != ""
}
