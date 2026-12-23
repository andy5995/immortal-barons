# Mod system: decisions and invariants

`docs/mods.md` and the generated `docs/mod-reference.md` are the user
contract: every key, limit, file and command. The code is how each part works. This page holds what neither states as a rule:
the decisions behind the mod system and the invariants a change must keep. The
design came out of discussion #202 and PR #350. Read this before changing how
mods are read, applied, checked or sent.

## Where a mod's values live

- **The base game is the rules in `Rules`, built from the `balance*.go`
  constants.** A mod changes a copy (`game.BaseRules`), never the constants.
  The binary-verified constants stay the fidelity contract for an unmodded
  game, and `-print-base-mod` shows them.
- **Rules belong to the `World`, not to package variables.** Tests of the mod
  loader change rules for one world without touching any other test running in
  parallel, and one world plays one mod set.
- **Every key is named in one table** (`unitFields`, `hqFields`,
  `game.CombatFields`, `game.RegionFields`, `game.AttackFields`). Reading, `-check-mod`, `-print-base-mod` and `Diff` all
  go through it, so a key cannot be readable in one place and missing in
  another.
- **Every figure has limits tighter than its type**, chosen so the engine's
  arithmetic stays safe on the 32-bit door builds. A figure times a region or
  unit count is worked in `int64` (or `big.Int`), and a total saturates rather
  than wraps (`fitInt`). Money stays `int64` all the way to `creditGold`, which
  records what its cap discards. A new key needs a limit chosen this way, and a
  `GOARCH=386` test when it multiplies a count.

## Attack effects

- **One effect set, two sides.** Every kind of attack has a `target` set and an
  `attacker` set of the same effects (`game.EffectSet`), applied target first,
  each in the fixed order of `AttackFields`. That order and the rule that a
  `Roll` draws a random number only when its `up` or `down` is above 0 are part
  of the contract (`capture_random` too: its draw is made only when it is set): they decide every later draw. A mod that sets nothing draws
  nothing, so the base game is draw-for-draw the original (the equivalence test
  keeps the original routines as references).
- **Rounding is not a key.** Whether morale is rounded or truncated is a fixed
  property of the kind (`attackKinds`), because the original's two missiles
  differ and the binary-verified figures depend on it.
- **A kind is a dotted name, so a section's depth varies.** `[attacks.nuclear.target]`
  is kind `nuclear`; a kind with cases later is `conventional.won`. The reader
  walks the nested tables down to `target` or `attacker` (`attackSections`).
- **An option reference stands for a flat percent.** An array holds plain
  numbers. The TOML decoder reports every key under `[attacks]` as undecoded
  because the tables are read as `any`, so `decodeTOML` skips that subtree and
  `applyAttacks` reports anything unknown itself.

## Options

- **The manifest declares the option IDs a mod accepts.** An ID uses the same
  name rule as a mod folder. Only `bool` and `number` exist. A number needs a
  default from `min` to `max`; a bool's default is `true` or `false`. The reader checks
  all of this before it compiles a script.
- **One set of chosen values, carried everywhere.** `Config.ModOptions` holds
  what the next reset will use, by mod name and option ID. A reset records the
  values in each `ModRef.Options`, which travels in the world, the packet and
  the league reset order. A missing ID means the declaration's default. This
  keeps a reader that has only the config, only the world or only the order on
  the same value.
- **Options enter through the same resolver as written figures.** A number
  used by `values.toml` is checked against its own range and then against the
  key's normal limit. A bool selects a `when` section after the plain values
  have been read. A script gets the chosen value through `option()`, and its
  compiled copy is keyed by the values, so two games with different choices do
  not share a script instance.
- **Screens read a mod with the game's choices, not with defaults.**
  `ReadWithOptions` and `ManifestFromRef` let the editors, `-check-mod` and
  Game Setup show the values in force. A screen that only reads never writes
  to the world.
- **Chosen values are part of the ruleset fingerprint.** Two boards with
  different options hold each other's packets, as they do with different mod
  hashes. Adding a new option does not raise `mod_api`'s major; changing what an
  existing ID means does.

## Player preferences

- **A preference is read by scripts only.** Rules are world-wide, so a
  player's choice cannot select a `values.toml` section; `realm.pref(id)` in
  `raid` and `region` is the whole surface. Adding it did not raise `mod_api`'s major:
  it is a new manifest table and a new field of `realm`.
- **Stored per realm, as an explicit choice only.** `Empire.ModPrefs` is keyed
  `<mod>/<id>` and `omitempty`. A missing key means the manifest's default,
  which the mod package resolves, so the game package holds no mod logic and an
  old save loads unchanged. A mod that is no longer in play leaves keys nobody
  reads; a reset clears them with the empires.
- **Never transmitted.** No packet carries an `Empire`, so there is no
  `game.Protocol` change and a remote board never sees a player's choice. The
  declarations ride in the manifest, which the mod's hash already covers.
- **The views carry the choices as one comparable string.** `RegionView` is a
  cache key, so `ModPrefs` is part of it and a toggle cannot return a stale
  answer. A script is given only its own mod's keys. Reading one draws no
  random number.
- **The menu adds rows through the engine** (`Menu.Extra`), after the built-in
  toggles and sharing their column. Mod text goes through the same escape
  filter as every other mod label, and a toggle is the only write.

## When a mod changes

- **A stand-alone board plays each mod as its folder stands now (#434).** An
  edit reaches the game in progress at its next load, and the save keeps the
  new copy. A folder that no longer loads stops the game with the error; a
  folder that is gone leaves the saved copy playing, with a warning. What an
  edit does to a game in progress is the author's and the sysop's to judge.
- **A league board's rules change only on the Coordinator's order**, at a reset
  or with `-league-mods`. It plays the copy the Coordinator sent, so every board
  plays the same rules.
- **`-reload-mods` changes which mods a game plays.** It puts the mods
  `config.json` lists into a game in progress. It is refused on a league
  board.

## Versions

- **`version` is the author's**, for them to change as they like.
- **`mod_api` is the mod format's**, and every mod must give it, as
  `"major.minor"` or a whole number for the major alone. It covers the folder
  layout, the `values.toml` keys and what each one means, and what a script is
  given and returns. Raise the major (`mod.ModAPI`) for a breaking change, one
  that could make a mod that worked before fail to load or run. A change in how
  a mod plays raises nothing. Either way, say in the ChangeLog what changed.
  Raise the minor once in a release that adds anything: a key, a script field,
  a wider limit, a file name the folder may hold. `TestModAPIMinorFollowsSince` enforces this for what the `since`
  table records; a folder rule is not in that table, so raise the minor for one
  by hand. One exception: the caps on the descriptions of a mod (320
  characters) and of its options (75), in v0.3.2, left the major at 1, since
  no mods existed outside this repository yet. A limit like that is checked
  where a mod's folder is read, not on a copy saved in a world or a league
  order, so a game already playing a mod that breaks it still loads. The game
  refuses a mod for another major, or a later minor, by name before play. It
  checks `mod_api` before any file name is checked or any file
  decoded, so a mod for a newer game is never refused as an unknown key or
  file. The minor is the mod format's, not the game's: a patch release can
  raise it.

## Scripts

- **Starlark, run in a worker process the OS can limit.** The threat model is
  a sysop who installs a mod, or accepts a league's, without reading its
  scripts. Starlark has no file, network, exec or clock access and the only
  names IB adds are `rand`, `day`, `option` and a realm's `pref`, so the harm
  left is to availability: CPU, memory, a hang. Starlark has no allocation
  accounting, and an in-process limit cannot stop a built-in stuck in Go. An
  earlier version rewrote the script's parse tree to size-check operators and
  abandoned a stuck goroutine; it made scripts behave unlike plain Starlark,
  could not stop everything, and switched all scripts off for the process after
  one stuck run. It was removed for this.
  - **The worker** is the game's own executable, started with
    `IB_SCRIPT_WORKER=1`. `init()` in `internal/mod` (`worker.go`) takes over
    before `main`, so every binary and test binary that imports the package is
    its own worker with nothing to wire; the parent finds itself with
    `os.Executable()`. The game talks to it in JSON lines over pipes made by
    `exec.Cmd`. The worker's stdin and stdout are those pipes, never the
    game's (on a door they are the caller), its stderr goes to a 2 KB buffer
    that names the cause when it dies, its environment is two variables, and it
    is given no data directory. It `os.Stdout = os.Stderr` first, so a stray
    write cannot corrupt the conversation. On Unix the game marks every descriptor
    from 3 up close-on-exec before it starts one (`protectInheritedFDs`): Go
    sets the flag on what it opens, but one the BBS passed down may lack it.
    Windows needs nothing, since `exec.Cmd` passes only the standard handles.
  - **Protocol** (`wireMsg`): `compile` (script id, kind, file name, source,
    option values) and `call` (id, the view, the mod's preference defaults) from
    the game; `result` from the worker. The worker holds compiled globals, the
    game never holds a Starlark value, and keeps only sources, so a new worker
    is sent `compile` again before its first call of a script (`worker.ensure`).
    `rand(n)` inside `raid()` sends a `rand` request mid-call and the game answers
    from `PirateView.Rand`, so the world's generator is drawn in the order the
    script asks, as before (`TestRandRoundTripsInOrder`,
    `TestScriptGameReplaysForASeed`). `day()` and a realm's preferences travel
    in the view. The orders and the region row are read into Go values in the
    worker and sent as JSON.
  - **Limits.** *Time* is the game's: `ScriptTimeout` (3 s) from sending a
    request, then `Process.Kill`. The call fails, the worker is dropped, and
    the next call starts a new one and recompiles. Starting a worker is not
    charged to a script: a new worker sends `ready` first, and the game waits
    for it under `WorkerStartTimeout` (30 s), a failure there being an
    ordinary failed call rather than a timeout (#399). Once a worker has run
    out that wait, every later start in the process fails at once, since the
    breaker does not count a failed start. There is no global switch, but
    a per-script circuit breaker (below).
    *Memory* (`ScriptMemory`, 256 MiB): on Linux and the BSDs the worker sets
    its own `RLIMIT_DATA` to that plus 128 MiB before it reads anything (on
    Linux it counts private writable mappings: Go's heap, but also reserved
    address space, about 70 MiB in an idle worker, and on a cgo build a
    pthread stack per thread the size of `RLIMIT_STACK`; a single 1 GB string
    dies of `cannot allocate memory`). First it lowers its `RLIMIT_STACK` to
    1 MiB and starts itself again, since the C library reads it only at
    start: with an inherited 8 MiB, a new worker under load could not start a
    thread, and 32 MiB failed even with 256 MiB of room (#383). On Windows the
    game puts it in a Job Object with a process memory limit and
    kill-on-close; on macOS the system
    enforces neither, so the worker's own watchdog (`workerWatchdog`, heap
    objects sampled every 5 ms, a collection before it decides, `os.Exit(3)`)
    is the limit. The watchdog runs everywhere (a test turns the system limit off
    to prove it). `RLIMIT_AS` was not used: the race detector and the Go runtime
    reserve address space that it counts. Under the race detector (tests only)
    the system limit is skipped for the same reason (`race_on.go`). *CPU*:
    before each request the worker sets `RLIMIT_CPU` soft to what it has used
    plus 10 s, and exits on the `SIGXCPU` that follows (the Go runtime ignores
    it unless asked), so a worker left running by a dead game stops; the parent's pipe
    closing ends an idle one. *Steps*: `ScriptSteps` stays in the worker.
  - **Pool.** Workers are made on demand, as many as `GOMAXPROCS` up to four
    (`workerPoolMax`), one call in flight on each; a goroutine that finds all
    busy waits. A single worker behind a mutex would have made one slow script
    block every other and a kill fail the calls queued behind it; separate
    processes make a kill touch one call. Each can hold `ScriptMemory`, so four
    is the cap on that, too.
  - **No worker is not in-process.** If `os.Executable()` or the start fails,
    `validate` warns once and the mod loads; every call of its scripts fails
    with the reason and the game plays its built-in rules.
    `TestNoWorkerMeansAClearFailureNotAnInProcessRun`.
  - **Pinned surface and language options.** `scriptFileOptions` is
    `syntax.FileOptions{}`: no `while`, recursion, `set`, global reassignment
    or top-level `if`/`for`, and `load()` is refused. `print` is discarded.
    `TestScriptSurfaceIsPinned` fails when the predeclared names or Starlark's
    own universe gain one.
  - **Mod files**: at most `MaxModFileSize` (256 KiB) each and `MaxModFiles`
    (64), and `MaxModSetSize` (4 MiB) for every mod a game lists, together
    (`Resolve`), which keeps a league reset under `store.MaxPacketSize`;
    the first two apply on the folder reader, a saved copy and a league order alike
    (`checkFileSet`). The folder reader follows a link only to a regular file
    inside the mod folder, opens it with `O_NOFOLLOW`, checks the file it
    opened (`Fstat`: regular, size, link count) and reads through a limit;
    a file with more than one hard link is refused, since a hard link to,
    say, `/etc/passwd` would otherwise ride a league's reset order to every
    board (`files_unix.go`, and `files_windows.go`, which reads the count from
    the open handle; Windows has no `O_NOFOLLOW`, so there the folder walk's
    link check is the only one).
  - **Text**: everything a script or mod chose that reaches stderr or a log goes
    through `clean`, which writes control characters and Unicode format
    characters (bidi overrides among them) as `\uXXXX`. An error names a script's
    value by its type, or by a string cut to 40 characters and cleaned (`show`).
    The worker's reply is cleaned and cut again by the game, and so is its
    stderr. Manifest and option text is refused if it holds one, and
    `ManifestFromRef` holds a saved copy to the same checks.
  - **Cost.** About 28 us a call over the pipe, 32 us with one `rand` round
    trip (`BenchmarkWorkerRegionCall`, `BenchmarkWorkerRaidWithDraws`);
    100 scripted turns of a one-realm world took 9.5 ms against 3.3 ms in
    process. Region answers are cached, so a screen pays once per view.
  - **Circuit breaker** (`scriptRef.record`, workerhost.go). A timeout costs a
    caller the whole timeout, and the game asks again for every realm and turn.
    After `ScriptTimeoutsToSkip` timeouts in a row of one script, keyed by mod
    name, hash and compiled script id (which covers the option values),
    `callWorker` refuses it at once with `errScriptSkipped`, with no worker
    started, and the game uses the built-in rules there. Only a timeout counts;
    a success resets the streak, any other failure leaves it.
    Each door session and maintenance run is its own process, so a skip is also
    written to `script-skips.json` beside `world.json` (`state.go`) and holds
    for `ScriptSkipHold` (24 h). It is not in the World: screens read the world
    through `World.Read`, which may not write. `mod.SetStateDir` names the
    directory; `store.loadMods` calls it, so a program that only checks or
    simulates a mod (`-check-mod`, `-sim-mod`) keeps its breaker in memory and
    writes nothing. Writes are temp file plus rename in the same directory,
    after a fresh read so other processes' entries are kept; the last writer
    wins, which at worst makes one session pay its timeouts again. A file that
    cannot be read, is not JSON, or is over 64 KiB is treated as empty, and
    at most 256 entries are kept, newest first; expired entries are dropped
    on every write. A changed mod or option is a different key, so its old
    entry just never matches. One warning is written when a script trips, with
    when it ends, and one short line per process that finds it skipped.
    `warnScript` ignores the skipped error. Other scripts are unaffected.
  - **Residual risk.** (1) A script that hangs costs `ScriptTimeoutsToSkip` (3) timeouts
    before the breaker skips it. (2) Memory is per
    worker; four can each use their limit. (3) macOS has no system limit, and the
    watchdog samples, so one large allocation can pass it. (4) The BSD and Windows
    limits are written to the platform's documentation and have not been run.
    (5) The worker has the game's user rights; it contains a script, it is not
    a boundary against a flaw in Go or the interpreter. (6) The code that
    limits scripts was written by an LLM and has had no review by a human
    security expert; the user docs say so.
- **A region script must answer the same question the same way.** It gets no
  `rand()` and no `day()` builtin, and `realm` carries no gold, because a screen
  asks for a projection and the turn asks again when it pays. What the view does
  carry (`turns_played`, `people`, `support`) changes between turns, so a
  projection holds for the realm as it stands, not for next turn.
- **A script's globals are frozen once its top level has run.** It keeps
  nothing between calls.
- **A failing script falls back to the type's row (regions) or the built-in raid
  (pirates)**, and each different failure is reported once per run, up to
  `ScriptWarnings`.

## Leagues

A stand-alone board's sysop chooses its mods. In a league the Coordinator
chooses them, and members install nothing.

- **The Coordinator's `-league-reset` order carries every file of every mod**,
  and the Coordinator's signature covers it. A member rebuilds its rules from
  those files with the same reader and limits a stand-alone reset uses
  (`mod.LoadForLeague`, installed as `game.LoadLeagueMods`).
- **A member that cannot play the order's mods does not reset**, and tells its
  sysop why. The refused order is kept on the world (`PendingLeagueReset`) and
  retried at the start of every planetary run: once the sysop makes the mods
  playable, that order resets the board with its original date and mods. Its
  old game is held apart by the ruleset check until then. A reset under other
  rules would feed a different game into everyone else's. The order is kept
  through any reset of the board's own, and discarded once the board is in
  another league (a different league number or Coordinator key).
- **`-league-mods` changes the mods of the game in progress (#425).** It may
  add, update or remove mods, as `-reload-mods` does on a stand-alone board, and
  founding values reach only realms founded later.
  - **It is the reset order, sent again with new mods.** `LeagueReset` names a
    game (`Game`) and the mods that game plays (`Mods`, numbered by
    `ModsSerial`). A board already in that game installs the mods. A board that
    missed the reset carries it out with the new mods, so it never needs mods
    the Coordinator has since corrected. The Coordinator keeps the one current
    order (`LeagueResetOrder`) and sends it to late joiners.
  - **Only a higher number is taken.** Orders compare by `Game`, then
    `ModsSerial`. A board records the serial even when the mods are the ones it
    plays, and a refused order counts as well, so an older order arriving late
    never undoes a newer one. The serial is kept in the packet ledger beside
    `LeagueGame`, since a board's own end of game changes neither.
  - **A refused order waits in `PendingLeagueReset`**, like a refused reset, and
    is tried at the start of every planetary run.
  - **Packets in flight ride the ruleset grace.** Every ruleset replaced in the
    last `RulesetGraceDays` is kept (`PastRulesets`), since a Coordinator who
    corrects a mod soon after sending it replaces two inside a week.
  - **The grace hides a board that never got the order**, since nothing holds
    its packets. The Coordinator sends the order again to a board still writing
    under replaced mods a day after the change (`offerModsAgain`).
  - **Refused while the league is frozen**, or the grace would run out while
    boards are down for an update.
- **Scripts run on a member only when its sysop allows it** (`AcceptLeagueScripts`
  in `bbs.cfg`, off by default). The check must come before anything compiles a
  script, since compiling runs its top level.
- **The ruleset fingerprint includes each mod's name and hash**, and every
  packet carries it. With no mods it is the settings' fingerprint unchanged. A
  member stamps the hash of the copy it actually plays, so a copy edited in
  `world.json` is held like any other difference in rules. This catches a
  misconfigured board, not a lying one: a modified binary can state any
  fingerprint.
- **Mod files are not scrubbed** in an arriving packet, because their tabs and
  newlines are part of what the hash covers. Every other field of a mod
  reference is scrubbed like the rest of the packet, and the mod reader refuses
  a control character in each manifest field it shows.
- **The pirate figures are `Rules.PirateFigures`, read where a raid or an
  attack on a faction resolves (#351).** A raid hits a realm on its own board
  under that board's rules and every board in a league plays the same mods,
  so no pirate figure travels in a packet: a `PirateHit` is a notice on the
  victim's own board, and the factions live in each board's own world. The
  binary-verified constants of `balance_pirates.go` remain the base values, and
  `-print-base-mod` prints them. Two limits are not about size: the loss
  minimum plus its jitter stays at 101 so a side never loses more than it
  holds, and the raid retry is not a key because a retry chance of 1 in 1 would
  never end. A scripted raid's `share` and `land` ride the worker's JSON reply
  as optional pointers; the parent checks them again in `askPirateBrain`,
  since a worker's reply is not trusted. Names are display only, checked like
  other mod text (no control or format characters, 20 characters) and held to
  exactly nine, distinct.
- **Arriving missiles, the S3-Sabre and interplanetary attacks are moddable;
  the rest of interplanetary play is not.** An arriving missile resolves on
  the target's board under that board's rules, and every board in a league
  plays the same mods (the ruleset fingerprint holds a packet from a board
  whose rules differ), so the kinds `ip.nuclear`, `ip.chemical` and `sabre.*`
  read the attack table. The Target set runs where the missile lands. What
  concerns the realm that fired travels home in `AttackResult.Missile` (#422):
  the regions captured, and the kind that landed, since only the target's board
  knows which row an S3-Sabre hit. `missileComesHome` credits the regions as
  untyped land and runs that kind's Attacker set on the firer, as
  `homeAttackEffects` does for an attack; `Rules.Validate` refuses only a
  `capture_regions` in the Attacker set, whose target is on another board. The
  home board ignores a kind the missile it sent cannot land as. It credits the
  regions whatever its own rules say by then, since `-league-mods` may have
  replaced the mod in between and the target has lost the land; the Attacker set
  is the home board's own at that moment.
  A missile that was stopped or backfired carries nothing. A result that comes
  after the lost-forces timer (#392) is applied in full, blowback included, since
  the missile landed all the same; one whose firer is gone (#436) is applied to
  nobody. Still constant, with no key yet: the remote tank curve, the share of a
  HeadQuarters a winning invasion takes, and a Sabotage HQ agent's points.
  Bombing runs and terror ops are out of scope: they hit planets and markets,
  not a realm's effect set.
- **One pair of kinds, `ip.attack.won` and `ip.attack.lost`, serves every
  interplanetary attack** (Quick Strike, Normal Attack, Extended Battle and
  Group Attack). The resolver's battle, capture, losses and HQ share stay
  built in (`resolveRemoteAttack` is not moved into the table), except the
  capture share's level ladder, which `[combat]` sets; the sets add
  to them, and only when a battle was fought, never for NOT FOUND or
  PROTECTED. The Target set runs on the defending board in
  `resolveRemoteAttack`, after the built-in outcome, on each realm that stood.
  Its `capture_regions` is added to `LandTaken`, so it travels home and the existing
  spoils code splits it among the contributors; nobody on the defending board
  receives it. The Attacker set runs on the attacker's own board in
  `applyAttackResult`, picked by `res.Won`, on each contributor's realm there,
  in full, as if it had attacked alone; its `capture_regions` is refused by `Validate`
  because the target is on another board. The one exception is its unit
  capture (below), which runs on the defending board. Both halves read the local board's
  rules, which is safe because a league plays one mod set. What the target
  set took travels home as figures, `AttackResult.Extra` (an omitempty
  field, so a packet without it is byte-identical; it rides Protocol 8),
  and not as words, because the home board splits it among the contributors
  by the same share as their kills. Words could not be split.
- **Unit capture is the one attacker-set effect that runs on the defending
  board (#373).** `capture_<unit>` (a percent per military unit),
  `capture_random` and `capture_from_stock` are allowed on the four battle
  kinds only (`conventional.won/lost`, `ip.attack.won/lost`); `Validate`
  refuses them on every missile kind. A capture runs after the kills of the
  same set, so a unit a kill destroyed is not captured, and its base is the
  units still alive: the attacker's base is the survivors of the force it sent
  (never what it held back); a defender's is the units that stood in the
  defense (`defenseGoods`: troopers, jets, turrets, tanks), or with
  `capture_from_stock` in a target set its whole remaining stock; an ally's is
  the survivors of the 30% detachment it sent, never its stock, and
  `capture_from_stock` does not widen it. A percent is drawn once per unit and
  applied to every holding. `capture_random` takes its share of all the
  holdings' units together, spread across them by the normal approximation of
  the hypergeometric draw (one draw per holding, so cost does not follow the
  unit count); it is drawn only when set, so the base game makes no new draw.
  Interplanetary: the target set's captured units are `EffectLoss.Taken`
  (inside `AttackResult.Extra`) and are split among the contributors by
  `splitSpoils`, exactly, like the land. The attacker set cannot run at home,
  where the defenders' realms are not, so `remoteSeize` runs it on the
  defending board while the result is built: it takes from `res.Survivors`,
  gives the units to the defenders that stood (evenly, remainder to the
  first), and lists what it took in `AttackResult.Seized` so each contributor
  is told; `homeAttackEffects` leaves the unit keys out. The home board does
  not believe the packet for units: `capturedHome` credits only a unit its own
  rules let that kind capture, never below 0 and never past `MaxUnits`, and
  `seizedOf` holds the report's figure to what the contributor sent. Both
  fields are omitempty and ride Protocol 8. A `capture_turret` in an attacker
  set is refused, since no attack sends turrets, and so is a `capture_carrier`
  on a same-planet kind; an interplanetary strike's carriers go with its jets.
- **The combat levels are one table per figure, and an interplanetary capture
  resolves on the defending board (#359).** `[combat]` holds a percent for
  each Attack Rewards level (same-planet and interplanetary) and each Attack
  Damage level, the same-planet capture floor and the score per region
  (`game.CombatRules`). The sysop's level picks the figure, so a mod
  redefines a level and never reads which one is chosen; there is no offset
  key, because a per-level table already expresses one and can also reorder
  the levels. `resolveRemoteAttack` runs on the defending board and reads
  that board's rules and its own `Config.AttackRewards`, the same as the
  arriving missiles do. That is the right place because the ruleset
  fingerprint covers each mod's name, hash and chosen options, so a packet
  from a board playing other figures is held, and a league plays one mod set.
  Nothing new travels: the share is applied there and its result comes home
  as the existing `LandTaken`, so there is no protocol change. Still
  constant: an interplanetary battle's loss (the attack type's own rate
  rescaled by the Attack Damage level, which has no per-level table of its
  own) and the interplanetary floor of 10.
- **A game without mods sends the packets it would send if mods did not
  exist.** Data only a mod can cause goes in one omitempty struct on the record
  it belongs to (`AttackResult.Extra`, `AttackResult.Missile`), left out when the
  rules give it nothing to say. It gets no packet type of its own and starts no
  wait of its own. `TestAnUnmoddedMissileCarriesNoModData` holds the missiles to
  it.
- **The SDI's strength is never stored (#361).** `World.SDIStrength` works it out
  from the funding, the land and the rules each time it is read. A saved figure
  would be wrong after a reset, a mod edit or `-league-mods` until something
  happened to recompute it.
- **The gates, the dial and the caps stay built in.** The misfire, SDI and
  garrison rolls (though `[missiles]` and `[sdi]` set the odds of the first two),
  the Sabre's aim, jitter and backfire, and the score draw are
  not effects. The per-kind caps (`IPMissileRegionCap`, `IPMissilePeopleCap`)
  and how a row rounds (the Sabre truncates what is kept, and three of its
  rows keep the original's Real48 arithmetic while their figure is the base
  one) are fixed properties of the kind in `attackKinds`, because the
  binary-verified figures depend on them.

## Not moddable yet

- **The AI.** It is lowest priority (Andy, 2026-11-24).
- **New units, and the number of pirate factions.** Both are fixed in the save
  format and the packets.
