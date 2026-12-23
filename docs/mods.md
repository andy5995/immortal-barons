# Mods

This page is for the BBS operator (the sysop). Players do not need to read it.

**Mods with scripts run code on your machine. Read the
[warning under Scripts](#scripts) before you install one.** The language gives a
script no access to files, the network or other programs, so the realistic harm
is to the game's availability (memory, CPU, a hang), not to your files. The
limits that contain it were written by an LLM (Claude) and no human security
expert has reviewed them. Install only mods whose scripts you trust or have read.

A mod changes some of the numbers the game plays by. Without mods, the game
plays the standard Immortal Barons rules. A game with a mod is a
different game, and the Game Setup screen lists every mod in play with its
description and option values, so players can see that.

On a stand-alone board, you choose mods for the next reset. In a
[league](#in-a-league), the Coordinator chooses them, and `-league-reset` or
`-league-mods` sends them to every board. Member boards play the copy in that
order and do not need mod folders of their own. A mod with scripts plays only on a board whose sysop
has set `AcceptLeagueScripts Yes` in `bbs.cfg`; see
[Command-line options and settings](#command-line-options-and-settings).

A complete [example mod](examples/mods/example/) uses most of what a mod can
do, with comments in each file.

## Command-line options and settings

- `-init-mod <dir>`: create an empty mod, with a `mod.toml` and a
  `values.toml`, then exit. `<dir>` is a name, which is created in the `mods`
  folder of the data directory, or a path. It refuses a folder that already
  exists. See [Making a mod](#making-a-mod).
- `-check-mod <dir>`: check one mod on its own, with the limits a reset uses,
  print what it changes, then exit. `<dir>` is a name in the `mods` folder or a
  path. See [Checking a mod](#checking-a-mod).
- `-sim-mod <dir>`: play the mod against the base game in throwaway worlds of
  computer barons and print how they differ, then exit. It takes `-sim-days`,
  `-sim-seeds`, `-sim-realms`, `-sim-csv <file>` and `-mod-option <id>=<value>`.
  See [Testing how a mod plays](#testing-how-a-mod-plays).
- `-print-base-mod`: print every value a mod can change, as the game sets it
  without mods, in the form of a `values.toml`, then exit. The `[hq]`,
  `[combat]`, `[missiles]`, `[sdi]`, `[pirates]`, `[regions.<id>]` and
  `[attacks.<kind>.<side>]` sections are included. Copy the sections you want
  into your mod and change them.
- `-reset`: start a new game after the settings editor. The editor starts from
  the default settings, which turn no mods on, so pick them again on its Mods
  page each time. See [Turning mods on](#turning-mods-on).
- `-reset-from-config`: start a new game with the mods that `config.json` lists
  under `Mods`, with their `ModOptions`. See [Turning mods on](#turning-mods-on).
- `-reload-mods`: put the mods `config.json` lists into the game in progress,
  and print what changed. Use it to turn a mod on or off without a new game. A
  league board refuses it; the Coordinator uses `-league-mods`. An edit to a
  mod's folder needs no reload; see
  [Testing a mod](#testing-a-mod).
- `-league-reset <YYYY-MM-DD>`: the Coordinator resets every board in the
  league, and the order carries the mods in the Coordinator's `config.json`.
  See [In a league](#in-a-league).
- `-league-mods`: the Coordinator puts the mods in its `config.json` into the
  league's current game on every board, without a reset. Since v0.3.2. See
  [Changing the league's mods during a game](#changing-the-leagues-mods-during-a-game).
- `AcceptLeagueScripts Yes` in `bbs.cfg`: lets a board play a league mod that
  carries scripts. The default is `no`. See [In a league](#in-a-league) and
  [`AcceptLeagueScripts`](bbs-cfg.md#acceptleaguescripts).

The [Command Reference](command-reference.md) lists these with every other
option.

## What a mod can change

A mod can change the figures of each of the six military units, the
HeadQuarters, what the Attack Rewards and Attack Damage levels mean, the
missiles' prices, the SDI program, the figures of each region type, and the
pirates. The
[Mod Reference](mod-reference.md) lists every key with what it means and its
limits. The units are `trooper`, `jet`, `turret`, `bomber`, `tank` and
`carrier`; their keys are under
[Units](mod-reference.md#units).

Without mods, a trooper is 1 on attack and defense, a jet 2 on attack, a
turret 2 on defense and a tank 3.5 on both; bombers and carriers are 0. Rules
that belong to a unit stay in force under a mod: only jets that carriers can
move go into an attack, every unit the realm holds defends (jets included,
whether or not a carrier could move them), and a HeadQuarters raises the
strength of each unit with an `hq_bonus`, which without mods is the tank alone,
to 4.5/3.5 of its `offense` and `defense` when finished. Technology and morale scale the
total as usual. Pirate raids use the figures of the [`[pirates]`](#pirates)
section, and the help an alliance sends its own, which `values.toml` does not
change.

The Maintenance Costs setting still applies to a mod's `upkeep`: None charges
nothing, Low a quarter of it and High four times it.

### HeadQuarters

The HeadQuarters is one building per realm, so its figures are one `[hq]`
section in `values.toml`, not one per unit. The strength it adds to units is
each unit's `hq_bonus`. Every key is optional; see
[HeadQuarters](mod-reference.md#headquarters) for the keys.

For example, a HeadQuarters that is cheap and quick to build:

```toml
[hq]
price_base = 1000
price_per_turn = 10
build_per_turn = 10
```

What interplanetary play does to a HeadQuarters is not changed by a mod: the
interplanetary battle's own tank figures, the share a winning invasion takes,
and what a Sabotage HQ agent takes. League mods use those same figures.

### Combat

The sysop chooses an Attack Rewards level and an Attack Damage level, each
None, Low, Medium or High. The `[combat]` section in `values.toml` redefines
what each level means, and the sysop still chooses the level. Every key is
optional; see [Combat](mod-reference.md#combat) for the keys and limits.

- `capture_none`, `capture_low`, `capture_medium` and `capture_high` are the
  percent of the defender's regions a winning same-planet attack takes, by
  Attack Rewards. `ip_capture_*` are the same for an interplanetary attack,
  which has its own ladder in the base game.
- `retreat_*` are the percent of its own force a side loses in a same-planet
  battle before it breaks off, by Attack Damage.
- `capture_floor` is the fewest regions a winning same-planet attack takes.
- `score_win` and `score_crush` are the score for each region captured, in an
  ordinary win and in a total conquest.

Each level has its own key, so a mod that wants "5 points more than the base"
writes each base value plus 5; `-print-base-mod` shows the base values. For
example, a game where a High reward takes a third of a realm and a win pays
more:

```toml
[combat]
capture_high = 33
score_win = 100
```

What an interplanetary battle loses stays the attack type's own rate, rescaled
by the Attack Damage level, and an interplanetary attack's minimum capture
stays 10 regions. A mod does not change either.

### Missiles

*Since v0.3.1.*

The `[missiles]` section sets what each missile costs and how often it fails.
The `nuclear_*`, `chemical_*` and `biological_*` keys are for missiles fired on
the same planet. The `ip_nuclear_*` and `ip_chemical_*` keys are for missiles
sent to another planet. What a missile does when it lands is set in
`[attacks]`. See [Missiles](mod-reference.md#missiles) for the keys and limits.

- The `*_price_per_*` keys are the gold a missile costs for each region,
  million people or trooper the target holds. A missile priced by more than one
  count costs the sum.
- A missile fails `*_misfire_chance` times in `*_misfire_out_of`. The gold is
  spent, the target is untouched, both realms are told, and the news of the
  planet that fired it reports the failure.

In the base game a same-planet missile never fails, and a missile sent to
another planet fails 1 time in 10. This example makes the same-planet nuclear
missile fail 1 time in 5 and cost a fifth less:

```toml
[missiles]
nuclear_price_per_region = 2834
nuclear_misfire_chance = 1
nuclear_misfire_out_of = 5
```

The S3-Sabre is not changed by these keys.

### SDI

*Since v0.3.2.*

The `[sdi]` section sets the figures of the SDI program, the shield against
attacks and missiles from another planet. Every key is optional; see
[SDI](mod-reference.md#sdi) for the keys and limits.

- `upkeep_pct` is what a realm pays each turn to keep the program, as a percent
  of the gold already in it.
- `allowance_pct`, `allowance_min` and `allowance_max` set how much gold a realm
  may add in one turn. `funding_step` is the amount it goes in by.
- `strength_land_divisor` and `strength_max` set how much strength the gold
  buys. A higher divisor makes every percent of strength cost more.
- `jet_reduction`, `bomber_reduction` and `missile_intercept` are what a program
  at 100% strength does to an attack's jets, to its bombers and to a missile. A
  program at half strength does half of each.

This example makes a program that is quicker to build, costs more to keep, and
stops three missiles in four at full strength:

```toml
[sdi]
upkeep_pct = 6
allowance_pct = 40
missile_intercept = 75
```

`missile_intercept` covers the S3-Sabre too. In a league the figures are in
force on the board that is attacked, and every board plays the same mods. The
help the game shows players describes the base figures.

### Pirates

The `[pirates]` section in `values.toml` changes the pirates' numbers. Every key
is optional, and all are whole numbers except `names`; see
[Pirates](mod-reference.md#pirates) for the keys and limits.

- `raid_chance_*` and `raid_regions_per_step` set how often a realm is raided:
  a roll of `raid_chance_out_of` faces lands when it is at most the realm's
  regions divided by `raid_regions_per_step`, plus `raid_chance_base`, held to
  `raid_chance_cap`. A [pirate script](#pirate-raids) replaces this roll.
- `raid_take_divisor`, `raid_take_cap` and `raid_take_cap_jitter` set how much
  one raid carries off, `raid_keep_multiple` how many times that the faction
  banks, and `raid_land_max` the regions it is granted.
- `cap_*` are the most a faction holds of each thing, and `seed_*` what each
  faction starts a game with. The starting hoard takes effect at a reset.
- `attacker_loss_*` and `defender_loss_*` are the percent each side loses when a
  player attacks a faction, and `reclaim_divisor_main` and
  `reclaim_divisor_armour` set what a win takes back.
- `names` is the nine faction names, in slot order. They are shown on screens
  and in the news; colors and rules go by slot. Each must be text a CP437 door
  can show.

`-print-base-mod` shows the base values. For example, rarer and smaller raids by
renamed factions:

```toml
[pirates]
raid_chance_cap = 3
raid_take_divisor = 100
names = ["Reavers", "Corsairs", "Wreckers", "Marauders", "Brigands",
         "Buccaneers", "Raiders", "Smugglers", "Privateers"]
```

Pirate figures are in force on the board that resolves the raid or the attack,
and every board in a league plays the same mods, so a league needs nothing more.

### Regions

Each region type has its own `[regions.<id>]` section in `values.toml`. The
types are `coastal`, `mountain`, `desert`, `river`, `agricultural`, `urban`,
`industrial`, `technology` and `waste`. Every key is optional, and every type
takes every key: the base game has only rivers fish and only Industrial regions
pay idle gold, but a mod may give a desert food or an urban region gold, and the
game works it out the same way. All figures are whole numbers. The keys and
their limits are under [Regions](mod-reference.md#regions).

Gold is `(gold_base + draw) x gold_share percent`, scaled by popular support for
the `support_share` part of it, then raised by gold technology. Idle gold is not
raised by technology.

Waste is ruined land: it may change only the keys the reference marks, and
every other key must stay 0.

Since v0.3.2, waste may set `spread`, which every other type must leave at 0.
It makes waste grow. At the end of each turn, that percent of the realm's waste
count, rounded down, is how many of its other regions become waste. The End of
Turn Statistics say how many. With the example below, a realm with 1,000 waste
regions loses 10 other regions each turn, and a realm with fewer than 100 loses
none.

```toml
[regions.waste]
spread = 1
```

A type that pays gold or food a
mod gave it gets its own line in the turn report, and the advisors and the
turn report name whichever types the mod has boosting production, doing
research or building units.

For example, deserts that can be farmed a little, and cheaper land to keep:

```toml
[regions.desert]
food_base = 150
food_rate = 100

[regions.agricultural]
upkeep = 600
```

To see every value a mod can change, as the game sets it without mods, use
[`-print-base-mod`](#command-line-options-and-settings).

### Attack effects

What a missile does is set by a table of effects, one for each kind of attack:
`nuclear`, `chemical`, `biological`, `conventional.won`, `conventional.lost`,
`ip.attack.won`, `ip.attack.lost`, `ip.nuclear`, `ip.chemical` and one for each
part of the S3-Sabre's dial: `sabre.intelligence`, `sabre.people`,
`sabre.military_bases`, `sabre.airbases`, `sabre.regions` and `sabre.food`.
Each kind has two tables.
`[attacks.<kind>.target]` is what the attack does to the realm it hits.
`[attacks.<kind>.attacker]` is what it does back to the realm that fired it.
The base game has nothing in the attacker tables.

The battle of a same-planet attack does not change here: its losses, its capture
of regions and its score are as before, unless the [`[combat]`](#combat)
section changes them. The two `conventional` kinds add to it,
`conventional.won` when the attacker wins and `conventional.lost` when the
attacker is repelled. They are empty in the base game. The sections are written
as `[attacks.conventional.won.target]` and so on. Regions that
`conventional.won` captures count as captured by the battle: they are in its
report, its score and the regions the winner types. A realm left with no
people, or with no land by anything but a won same-planet attack, falls at the
next daily check and not at once.

The `ip.attack.won` and `ip.attack.lost` kinds add to an interplanetary attack
of any type, Group Attack included, that fought a battle. The resolver's battle,
capture and losses do not change. The `target` table runs on the defending board
after the battle, and a `capture_regions` there is carried home with the battle's own
regions and split among the contributors. Each contributor's report gives its
own share of what the table took, as it does for the battle's kills. The
`attacker` table runs on the attacker's board when the result comes home, on
each realm of that board that contributed, as if it had attacked alone. It
cannot use `capture_regions`, because the target is on another board. Its unit
capture is the exception, and runs on the defending board (see below).

The `ip.nuclear`, `ip.chemical` and `sabre` kinds are missiles that arrive from
another board. The `target` table runs on the board the missile lands on, and
the regions its `capture_regions` takes go home to the realm that fired. The
`attacker` table runs on that realm's board when the result comes home, and only
for a missile that landed. It cannot use `capture_regions`, because the target
is on another board.

Since v0.3.2, these missiles may use `capture_regions` and an `attacker` table.
An older version of the game refuses a mod that sets either.

A result can arrive after the board stopped waiting for it. The regions and the
`attacker` table are applied then all the same. If the realm that fired is gone,
the regions are lost and nothing else happens.

Whether a missile gets through is not part of the table: the
[`[missiles]`](#missiles) section sets its misfires and [`[sdi]`](#sdi) its
chance of being shot down. What stays built in is the garrison roll, where the
Sabre's dial lands, its backfire and the score. Every board in a league plays
the same mods.

Apart from those limits, any kind may use any effect, except that only the four battle kinds (`conventional.won`, `conventional.lost`, `ip.attack.won` and `ip.attack.lost`) can capture units. The effects are `waste`, `destroy` and
`capture_regions` (a percent of the regions, never taking waste; all three
percents are of the regions held before the attack), `people`, one `kill_<unit>` for each
unit, `food`, `morale`, `support` and `hq`. In the attacker table, `capture_regions`
gives the target that share of the attacker's regions. Captured regions arrive
untyped for a player, who chooses the types at the start of the next turn, and
as coastal regions for an AI baron.

### Capturing units

`capture_<unit>` takes a percent of that military unit (`capture_trooper`,
`capture_jet`, `capture_turret`, `capture_bomber`, `capture_tank`,
`capture_carrier`), and `capture_random` takes a percent of all the surviving
units together, drawn at random across the types. A unit left unset is never
captured. In a `target` table the attacker takes the units. In an `attacker`
table the target takes them, so a defender who repels an attack can keep some
of the attacker's tanks:

```toml
[attacks.conventional.lost.attacker]
capture_tank = 10
```

The percent is of the units still alive after the kills in the same table, so a
unit a `kill_<unit>` destroyed cannot also be captured. What the percent is of:

- From an attacker, the survivors of the force it sent. Units it held back are
  safe. An attack never sends turrets, and only an interplanetary attack sends
  carriers, so an attacker table cannot capture turrets, or carriers on a
  same-planet attack.
- From a defender, the survivors among the units that stood in the defense:
  troopers, jets, turrets and tanks. `capture_from_stock = 1` in a `target`
  table widens that to the defender's whole remaining stock, bombers and
  carriers included. It is not allowed in an `attacker` table.
- From an ally that sent troops to the defense, the same percent of the part of
  its detachment that survived, never its stock.

A kind may capture in both tables. The `target` table runs first. On an
interplanetary win or a repelled strike, the units the `target` table captures
come home with the result and are shared among the contributors like regions.
An `attacker` table's capture on an interplanetary kind is made on the
defending board: the arriving force's survivors lose the units before they go
home, and the defending realms keep them.

A percent is a whole number, or `[pct, up, down]` for a percent that varies:
`pct + Random(up) - Random(down)`. The base nuclear strike is `waste = [7, 3, 3]`.
`morale` and `support` are the part that is kept, as `[num, den]`. `[3, 4]`
keeps three quarters, and `[1, 1]` keeps all of it. `hq` is points of
HeadQuarters completion, not percent. The limits are under
[Attacks](mod-reference.md#attacks).

A strike's report names what the target lost. If a mod sets any effect the
usual report is built around to zero, the report lists what the target lost
instead.

For example, a nuclear strike that also destroys a fifth of the turrets and
leaves a little fallout on the realm that fired it:

```toml
[attacks.nuclear.target]
kill_turret = 20

[attacks.nuclear.attacker]
people = [1, 2, 0]
```

## Making a mod

A mod is a folder under `mods` in the data directory. The folder's name is the
mod's name. It may use lowercase letters, digits, `-` and `_`, and must start
with a letter or digit.

[`-init-mod`](#command-line-options-and-settings) creates a new, empty mod to
start from:

```
immortal-barons -init-mod cheap-tanks
```

It writes a `mod.toml` with the name, a first version, the current `mod_api`
and the MIT license, and a `values.toml` that changes nothing yet. Add the
license's text as a `LICENSE` file before you share the mod.

```
data/
  mods/
    cheap-tanks/
      mod.toml
      values.toml
```

`mod.toml` describes the mod. `name`, `version`, `mod_api` and `license` are
required:

```toml
name = "cheap-tanks"
version = "1.0"
mod_api = "1.2"             # the mod format this mod was written for
license = "CC-BY-4.0"       # an SPDX identifier, https://spdx.org/licenses/
label = "Cheap Tanks"       # shown on the Game Setup screen; blank shows the name
description = "Tanks cost less to buy, build and keep."  # at most 320 characters
```

`version` is the mod's own version, for its author to change as they like.
`license` says how others may use and share the mod; [`-check-mod`](#checking-a-mod) prints it.

Put the license's full text in the mod folder too, in one file named `LICENSE`,
`LICENCE`, `COPYING` or `UNLICENSE`, with `.txt`, `.md` or no extension, in any
case. Immortal Barons is under the MIT license, so choose
a license that is compatible with it. It must also let others copy and share
the mod: a league's Coordinator sends the mod, license file included, to every
board in the league.
`mod_api` is the version of the mod format the game reads; see
[Mod format versions](#mod-format-versions).

`values.toml` holds the changes, one section per unit, plus `[hq]`,
`[combat]`, `[missiles]`, `[sdi]`, `[pirates]`, one section per region type and
the `[attacks.<kind>.<side>]` sections. List only what changes:

```toml
[units.tank]
build_cost = 250  # the standard build cost is 500
upkeep = 0.3
price_low = 500
price_high = 900
```

Both files are [TOML](https://toml.io/). Lines starting with `#` are comments.

The game reads a mod strictly. A key it does not know, a unit it does not know,
or any file in the folder other than `mod.toml`, `values.toml`, `pirates.star`,
the region scripts in a `regions` folder, a license file and a `README`,
`README.md` or `README.txt` (in any case) is an error. The game does not read a
README, so it is not sent to a league and changing it does not change the mod.
Since v0.3.2, the game also skips files an editor leaves in the folder: hidden
files (names starting with `.`), backups ending in `~`, and names that start
and end with `#`.

The mod folder may be a link to a folder kept elsewhere, such as a copy under
version control.

## Options

A mod can let the sysop choose a few values when a game starts. Put the choices
in `[options.<id>]` tables in `mod.toml`. [`-init-mod`](#command-line-options-and-settings)
writes a commented example. The fields of a table are under
[Options](mod-reference.md#options).

For example:

```toml
[options.tank_cost]
type = "number"
label = "Tank cost"
description = "Production points to build one tank"  # at most 75 characters
default = 500
min = 1
max = 1000

[options.fast_start]
type = "bool"
label = "Fast start"
description = "Use the cheap starting values"
default = false
```

A number option can stand in for a figure in `values.toml`:

```toml
[units.tank]
build_cost = { option = "tank_cost" }
```

A bool option selects a section whose name begins with `when`:

```toml
[when.fast_start.units.tank]
build_cost = 400
```

That section applies only when the bool is True. It is read after the plain
values, so it overrides them. A section whose bool is False is still checked
against the limits, so the mod is refused now rather than when the option is
turned on. A script reads either kind with `option("<id>")`:
a number is a whole number, and a bool is `True` or `False`. A chosen number
still has to pass the figure's normal limit in the [Mod Reference](mod-reference.md).

The sysop makes the choices on the Mods page of either settings editor, or in
`config.json` under `ModOptions`. A game keeps its choices until the next
reset, and a league reset carries them to every board.

## Player preferences

A mod can let each player choose for their own realm. Declare the choices in
`[prefs.<id>]` tables in `mod.toml`; each has a `label`, an optional
`description` and a `default` of `true` or `false`. A mod may declare 8 at
most and all the mods in a game 23 together, which a reset refuses naming the
mods. A label may be 40 characters and a description 200. The fields are under
[Player preferences](mod-reference.md#player-preferences).

```toml
[prefs.fierce]
label = "Fiercer pirate raids"
description = "Pirates raid you every turn."
default = false
```

Each mod in play adds a row for every preference to the player's Preferences
menu, after the built-in rows, with Yes or No in the same column. The label and
description are shown as written and are not translated. A player who has made
no choice gets the `default`; a new default affects only players who have not
chosen.

Only scripts read a preference, because the rules are the same for every realm
and a player's choice cannot select a `values.toml` section. In `raid` and
`region`, `realm.pref("<id>")` is `True` or `False` for the realm being asked
about. A script sees only its own mod's preferences, and an id the mod does not
declare is an error like any other failing script. A choice takes effect on the
next call. This `pirates.star` raids a realm that opted in:

```python
def raid(realm, factions):
    if realm.pref("fierce") and realm.jets > 0:
        return [{"faction": 1, "take": "jets"}]
    return []
```

The choices are kept on the board where the realm plays and never sent to
another board. A new game starts with none, and a mod that is no longer in play
has its choices ignored. [`-check-mod`](#checking-a-mod) lists the preferences.

## Scripts

**Warning: a script is code, and it runs on your machine.**
[Starlark](https://github.com/bazelbuild/starlark) is not a low-level
language. It is a small Python-like language made to be embedded safely (it was
written for Bazel's build files). It has no pointers or direct memory access,
and no file, network or program access unless the host game provides it.
Immortal Barons provides none. So a hostile script cannot read or change files
on your system. What it can try is to harm the availability of the game: use
up memory, use up CPU, or hang.

To contain that, the game runs scripts in a separate worker process (a copy of
the game's own program) with limits on its time and memory, and stops the
worker if a script goes past them. A script that fails this way is an ordinary
failed script. The limits are described under
[What every script may do](#what-every-script-may-do), with the gaps that
remain. The worker has the same user rights as the game: it is a way to stop a
bad script from taking the game down, not a security boundary against a bug in
Go or in the Starlark interpreter. The limits were written by an LLM (Claude),
and no human security expert has reviewed them. Only install mods whose scripts
you trust or have read. In a league, `AcceptLeagueScripts` is off by default for
this reason.

A mod may also hold scripts: `pirates.star`, which decides pirate raids, and a
`regions` folder with a script for each region type the mod changes, which
decides what that type does realm by realm. They are written in
[Starlark](https://github.com/bazelbuild/starlark), a small language that looks
like Python.

Scripts follow the same rule as `values.toml`: when two mods in the list have
the same script, the later mod's is used and the earlier one's does not run.
The settings editor's mod list names each script that does not run this way.
Which mods work together, and in what order, is for the people who make them
to say; the game only applies them in the order they are listed.

### Pirate raids

`pirates.star` must define `raid(realm, factions)`. Each turn a realm plays, after
the usual checks (pirates are on, the realm is out of protection), the game
calls `raid` instead of rolling for a raid itself.

`realm` is the realm that is playing, and `factions` is a list of the pirate
factions. The fields of each are under
[`raid`](mod-reference.md#pirate-script).

`raid` returns a list of raids, or `[]` for none:

```python
def raid(realm, factions):
    if realm.jets < 10000 or rand(5) != 0:
        return []
    return [{"faction": 1, "take": "jets", "market": False}]
```

`take` and `market` are described in the reference. A realm may get up to 10
raids in one turn. Unless it says otherwise, each raid takes as much as a normal
raid would, and grants the faction regions the same way. A raid may name a
`share`, the percent of a normal take it carries off, and `land`, the regions it
grants: `{"faction": 1, "take": "gold", "share": 0, "land": 10}` takes nothing
and still grows the faction. Out-of-range figures count as a failed script. The built-in functions `rand`, `day` and
`option` are listed under
[Built-in functions](mod-reference.md#built-in-functions).

If the script fails in a turn, because of an error, by running out of steps,
or by returning a raid the game does not allow, that realm's turn uses the
normal pirate raid instead. The game writes the reason to its error output,
naming the mod: once for each different reason, up to five, each time the
game runs.

### Region figures

A script for one region type goes in the mod's `regions` folder, named for the
type: `regions/desert.star`, `regions/coastal.star`, and so on for any of the
nine types listed under [Regions](#regions). A mod has a script only for the
types it changes:

```
data/
  mods/
    farmland/
      mod.toml
      regions/
        desert.star
```

Each script must define `region(realm, row)`. It changes the type's figures
for one realm at a time, so a realm's land can do more or less depending on
the realm: a bonus for small realms, deserts that farm only once a realm has
played a hundred turns.

`realm` is the realm whose land is asked about, and `row` holds the type's
figures as every realm plays them, the base game's with `values.toml` applied,
by the keys of [Regions](mod-reference.md#regions): `row.food_base`. Their
fields are under
[`region`](mod-reference.md#region-script).

`region` returns the figures it changes for this realm, or `{}` to change
nothing. A key it leaves out keeps its value in `row`:

```python
def region(realm, row):
    if realm.turns_played < 100:
        return {}
    return {"food_base": row.food_base + 150, "food_rate": 100}
```

The answers must stay inside the [limits](mod-reference.md#regions), and a script for waste
may change only the keys waste may change in `values.toml`.

The game asks for a realm's figures whenever it needs them: for the turn, but
also for each screen that shows a projection, such as the income a realm can
expect. So a region script has no `rand()` or `day()`: it must give the same
answer each time it is asked the same question, or a screen would show one
figure and the turn pay another. Gold is left out of `realm` for the same
reason, since it changes during a turn.

The other fields of `realm` change between turns, so a projection holds for
the realm as it stands. A script that reads `turns_played`, `people` or
`support` can pay next turn a figure this turn's screen did not show: in the
example above, the screen on turn 99 shows the deserts' figures without the
bonus, and turn 100 pays them with it.

If a script fails, because of an error, by running out of steps, or by
returning a figure outside its limits, that realm plays the type's figures
from `row` unchanged. The game writes the reason to its error output, naming
the mod and the script: once for each different reason, up to five, each time
the game runs.

### What every script may do

A script cannot read files, the clock, or other scripts (`load` is not
available). `while` loops and recursion are not allowed, and neither are
`if` and `for` at the top level of the file: put them inside a function. Each
call to `raid` or `region` may run for at most 1,000,000 steps, and so may the
top level of the file when it loads.

The game runs scripts in a worker process, which is started when the first
script is needed and kept for later calls. It gets no data directory, nothing
of the game's environment, and none of the game's input or output: on a door
that is the caller's connection. A few workers may run at once (as many as the
machine has cores, up to four). The limits are these:

- **Time.** A call may take at most 3 seconds, counting from when the request
  is sent. At that point the game kills the worker. The call fails, and the
  next call starts a new worker. Calls running in other workers are not
  affected. This holds on every system.
- **Memory.** A worker may use about 256 MiB. Linux and the BSDs enforce this
  on the worker (a data size limit), and Windows does it with a job object. On
  macOS no such limit applies, so the worker watches its own heap every few
  milliseconds and ends itself over the limit; one operation that allocates
  more than that at once can get through. A worker that goes over is killed,
  the call fails, and the next call starts a new worker. Unlike a timeout, it
  does not count toward skipping the script. The Linux limit is the one that
  has been tested; the BSD and Windows ones have not been run.
- **CPU.** Apart from the time limit, a worker that is somehow left running is
  stopped by the system after 10 CPU seconds on systems that support it.
- **Steps.** A call, or the top level of the file, may run at most 1,000,000
  steps, as before.
- **Files.** A file in a mod may hold at most 262,144 bytes, and a mod at most
  64 files. This includes a mod that arrives in a league's reset order. The
  mods a game lists may hold at most 4 MiB of files together, since a league
  reset carries them all in one packet. A link
  in a mod folder must lead to a regular file inside the folder, and a file with
  more than one hard link is refused.

If a worker cannot be started at all, the game says so once in its error
output, mods with scripts load, and each script call fails; the game plays its
built-in rules where a script fails. It does not run the script inside the
game instead.

Known gaps, which these limits do not close:

- **A script that hangs costs three timeouts before it is skipped.** Each one
  takes up to the time limit and a new worker. After 3 timeouts in a row, the
  game skips that script, and only that script, for 24 hours: the built-in
  rules play where it would have run. A run that succeeds in between starts the
  count again. Other failures (an error, too many steps) are not counted, so a
  script that fails quickly on every call is not skipped.
  Each caller on a door is a separate process, so the skip is kept in
  `script-skips.json` in the data directory, beside `world.json`. The error
  output says when a script is skipped, naming it and when the skip ends, and
  then once for each later process that finds it skipped. **Delete
  `script-skips.json` to run the script again at once.** The script is a new one
  to the game, and is not skipped, if the mod's files or its option values
  change. The file is safe to delete or lose at any time; the worst case is that
  the next session waits out the timeouts again. `-check-mod` and `-sim-mod` do
  not read or write it.
- **Memory is limited per worker, not for all of them together.** Four workers
  can each use their limit at once.
- **macOS has no system memory limit,** and the check there is a sample, as
  above.
- **The worker is not a sandbox.** It runs with the game's user rights. What
  keeps a script from files and the network is that Starlark has no way to
  reach them. A flaw in Go or in the Starlark interpreter that let a script do
  more would not be contained by the worker. None is known.
- **The limits are untested on some systems:** the BSDs and Windows, as above.

A script keeps nothing from one call to the next. Values set at the top level
of the file are frozen once it has loaded: `raid` and `region` can read a list
or dict made there, but changing it is an error.

Install only scripts you trust or have read. The limits above are there to
stop mistakes and most abuse, and they have not been reviewed by a human security
expert.

[`-check-mod`](#checking-a-mod) loads each script and checks that it defines `raid` or `region`
with two parameters. It cannot check what they return, because that depends on
the game. Watch the error output once the game has played some turns.

## Mod format versions

`mod_api` in `mod.toml` says which version of the mod format a mod was written
for, as `"major.minor"`. The mod format is the folder's layout, the keys
`values.toml` may set and what each one means, and what a script is given and
may return. This version of the game reads `mod_api = "1.2"`, and
[`-init-mod`](#making-a-mod) writes it into a new mod. A whole number, such as
`mod_api = 1`, is the major alone, read as `"1.0"`.

The minor goes up in a release that adds something to the format, such as a
key `values.toml` may set or a field a script may read. The reference marks
each addition with the release that added it. A game refuses a mod written for
a later minor than it reads, and says it needs a newer version of the game. A
mod written for an earlier minor still loads.

The major goes up when a later version of the game changes the format in a way
that could make a mod that worked before fail to load or run. A change in how a
mod plays leaves the major alone. Either way the ChangeLog says what changed.
The game then refuses a mod written for another major before the game starts,
and names the mod.

These numbers are the mod format's, not the game's: a patch release of the
game can raise the minor.

## Checking a mod

```
immortal-barons -check-mod cheap-tanks
```

[`-check-mod`](#command-line-options-and-settings) takes a name or the path to
any mod folder, such as `-check-mod ~/my-mods/cheap-tanks`. It lists
every value the mod changes. It also lists the options and shows any choice from
`config.json` that differs from the default:

```
Cheap Tanks 1.0 (029923dee3137351): OK
Tanks cost less to buy, build and keep.
License: CC-BY-4.0
Options:
  Tank cost: number, default 500, from 1 to 1000
  Fast start: bool, default False
Options changed from their defaults:
  Tank cost: 500 -> 250
Changes from the base game:
  tank.build_cost: 500 -> 250
  tank.upkeep: 0.6 -> 0.3
  tank.price_low: 1125 -> 500
  tank.price_high: 2250 -> 900
```

## Turning mods on

Mods change only when a new game starts. On a stand-alone board, turn them on
in the settings editor that [`-reset`](#command-line-options-and-settings) opens,
on its Mods page, or list them in `config.json` under `Mods` and run
[`-reset-from-config`](#command-line-options-and-settings):

```json
"Mods": ["cheap-tanks"],
"ModOptions": {"cheap-tanks": {"tank_cost": 250}}
```

`ModOptions` is by mod name, then option ID. Leave out an ID to use its
default. The Mods page has an options row for the mods in play, so the settings
editors set the same values. `-check-mod` shows the choices it reads from
`config.json`.

When two mods change the same value, the one later in the list wins. The reset
checks the combined values against the limits, so two mods that each pass
`-check-mod` can still be refused together.

`-reset-from-config` uses the list in `config.json` as it stands. The Mods page refuses a mod that will not load,
alone or with the mods already on, and the reset prints the mods it applied.

A game keeps the mods it started with until the next reset, unless you change
them with `-reload-mods`, or `-league-mods` in a league:

- Changing `Mods` or `ModOptions` in `config.json` affects only the next
  `-reset-from-config`.
- The game saves the chosen option values with each mod when it starts.
- [`-reload-mods`](#command-line-options-and-settings) is the one exception on
  a stand-alone board: it puts the mods `config.json` lists into the game in
  progress. A league board refuses it; see [In a league](#in-a-league).

Since v0.3.2, a stand-alone board plays each mod as its folder is now. If you
edit a mod's folder during a game, the game in progress uses the new values
from then on, and writes a line to the error output saying so. The realms, the
land and the market prices stay as they are.
Check the change with [`-check-mod`](#command-line-options-and-settings) first:
the rules of a game people are playing change with it.

- A mod that no longer loads stops the game until you fix it, or until you
  remove it from `config.json` and run `-reload-mods`. The error is on the
  caller's screen and in the error output (stderr), which under a BBS goes to
  the sysop's log.
- If an option was left at its default, the game plays the new default.
- If the edit removes an option, or no longer allows the value chosen for it,
  the game plays the option's default and writes a warning to the error output.
- If you delete a mod's folder, the game plays the copy it saved and writes a
  warning to the error output.

A league board plays the copy the Coordinator sent, so a folder there changes
nothing.

## In a league

The Coordinator chooses the mods for every board. Put the names in the
Coordinator's `config.json` under `Mods`, then run
[`-league-reset <date>`](#command-line-options-and-settings). The
signed reset order carries every file of each mod and the Coordinator's option
choices, so member boards do not need their own copies. The command prints the
mods it is carrying.

Member boards leave `Mods` out of their own `config.json`. On their next
`-planetary` run, they check the files against the hashes in the order and play
those mods. The mods must load together and pass the same limits as on a
stand-alone reset. A board that cannot load them does not reset. Its
`-planetary` run prints the reason and records it in `planetary.log`. The
board keeps the order and tries it again on each later `-planetary` run. Once
the board can play the mods, that order starts the new game, with its original
date and mods. The Coordinator does not need to reset the league again.

A board that joins after the reset, or loses its data and starts again, gets
the mods the same way. The Coordinator sends it the order, with the mods the
league plays now, on the first `-planetary` run that holds its packets. The board installs the mods without
resetting, so its realms keep playing. A value a mod sets only when a realm is
founded reaches only realms founded after that, and the market prices set when
the game began stay as they are.

Every packet a board sends carries a fingerprint of the league's rules, with
each mod's hash and chosen option values included. If someone edits a board's
copy of a mod in `world.json`, the fingerprint changes and the other boards
hold its packets.

Scripts are another choice. A mod that carries `pirates.star` or a script in
`regions` runs only on a board whose sysop sets
[`AcceptLeagueScripts Yes`](#command-line-options-and-settings) in
`bbs.cfg`. The setting defaults to `no`. A board with the default refuses a
scripted reset and keeps the order. It resets at its first planetary run after
its sysop turns the setting on. If the board moves to another league first, the
order is discarded. Scripts run on that machine, and their limits have not been reviewed by a
human security expert (see [Scripts](#scripts)), so read them before you allow
them.

### Changing the league's mods during a game

*Since v0.3.2.*

The Coordinator can add, update or remove mods in the league's current game.
Change the mod's folder, or `Mods` and `ModOptions` in the Coordinator's
`config.json`, then run:

```
immortal-barons -league-mods -data /path/to/data
```

The Coordinator's board plays the listed mods at once, and the command prints
what changed. Each member board installs them on its next `-planetary` run. The
game goes on: realms, land and market prices stay as they are, and a value a mod
sets only when a realm is founded reaches only realms founded after that. The
list replaces every mod in play, so an empty `Mods` list turns them all off.

- The limits are those of a reset. The mods must load together, and a mod with
  scripts needs `AcceptLeagueScripts Yes` on each board.
- A board that cannot load the new mods keeps the ones it has and records the
  reason in `planetary.log`. It tries the new ones again on each later
  `-planetary` run.
- Packets written under the old mods are still applied for 7 days after the
  change. After that, the other boards hold the packets of a board that has not
  changed over.
- If a board is still on the old mods a day after the change, the Coordinator
  sends it the order again.
- A board that receives an older order after a newer one ignores the older one.
- The command is refused while the league is frozen.

## Testing a mod

Test a mod in a game of its own, in a separate data directory, so that nothing
in a real game changes. Start the game once:

```
immortal-barons -data ./mod-test -reset-from-config
```

`./mod-test/config.json` lists the mod under `Mods`, and the mod's folder is in
`./mod-test/mods`. Play it with `-local`:

```
immortal-barons -data ./mod-test -local
```

After you change the mod, play again. The game uses the mod as its folder is
now and keeps everything else: the realms, the land, and the market prices set
when the game started. A mod that will not load stops the game and prints the
error. Start a new game with `-reset-from-config` when you want to see the mod
from the start.

## Testing how a mod plays

```
immortal-barons -sim-mod cheap-tanks
```

[`-sim-mod`](#command-line-options-and-settings) plays the mod and the base
game side by side in throwaway worlds of computer barons, with the same seeds
and settings, and prints how they differ. It runs in memory: it reads the mod's folder
(for a bare name, it looks in the `mods` folder of the data directory), reads no
game and writes nothing except the CSV file you ask for. It takes a name or a
path, like `-check-mod`.

Each world plays `-sim-days` days (60) with `-sim-realms` barons (8). It runs
`-sim-seeds` seeds (8), because one run is one storyline and a property such as
"the leader runs away with the game" shows only across many.

Read the first table first. "What the mechanics did" counts, over the whole
run, the battles fought, the attacker's wins, the regions captured, the units a
capture took from each side, the units a battle's effects destroyed, the pirate
raids by spoil and what they took, and
how often a mod's script was asked and fell back to the built-in rules. Base and
mod are side by side, so it shows whether the mod does what you meant: a
`capture_tank` that never takes a tank, or a script that falls back every time,
shows here. A counter that is zero in both games is left out. Everything after
it shows how the AI plays the mod, which is a different question. The report
then reads the worlds at up to five points over the run and gives, for each figure, the mean
across the seeds for the base game and the mod, and the difference. A second
table gives the lowest and highest seed on the last day. The figures are the
realms still alive and the number eliminated, the leader's and the median
realm's net worth and regions, the ratio of the two net worths, gold in hand
and banked, and the total of each unit. `-sim-csv <file>` writes every figure,
spread included, as CSV for a spreadsheet, after `#` comment lines giving the
mod, its version and hash, the run's settings and every option's value. The
limits are 1000 seeds, 3650 days and 25 realms, the planet's slots.

Set an option for the run with `-mod-option <id>=<value>`, as often as needed.
A bool takes `true`, `false`, `on`, `off`, `yes` or `no`, and a number takes digits; an id
the mod does not declare, a value of the wrong type or a repeated id is an
error. The report header lists every option's value, defaults included. The
option flag works only with `-sim-mod`. To compare values of one option, run the
command once per value and give each its own `-sim-csv`.

A script that fails is reported under the tables, and the game falls back to the
built-in rules where it failed, as in a real game. The `ip.*` and `sabre.*`
attack kinds and the `ip_capture_*` shares need more than one board, and the AI
barons fire no missiles, so none of these is simulated; the report lists them
when the mod sets any.

The barons play by their own code and do not adapt to a mod. The report shows
what a change does mechanically, such as a cheap unit compounding a winner's
lead, and not how a person would use it. It is a first check before
play-testing, not a replacement for it.
