# Inter-BBS Leagues

This guide is for a sysop connecting their board to other boards, so barons on
different systems share one planet. It assumes the game already runs on your
board — [Door Setup](door-setup.md) covers that.

There are two ways to run a league:

- **The boards move the packets themselves**, over FidoNet, a shared folder or
  any transport you choose, and one sysop is the League Coordinator. Read
  [How a league works](#how-a-league-works) and
  [Joining a league](#joining-a-league-member-boards) in order; the rest is
  reference. [Example: a two-board league](#example-a-two-board-league-step-by-step)
  and [Example: Synchronet](#example-synchronet) are complete setups.
- **A [nova-hub](https://github.com/lime-red/nova-hub) carries the packets**,
  and each board runs nova-client. The hub's operator is the League
  Coordinator. See [Example: a league on nova-hub](#example-a-league-on-nova-hub).

## How a league works

A league is a group of boards whose players compete against each other.

Two different roles are called "coordinator", and the rest of this guide keeps
them apart:

- **League Coordinator** — the sysop of board number 1. This person keeps the
  node list, hands it out to the other boards, and sets the league's rules.
- **BBS Coordinator** — a *player* your board elects. Players vote in the
  System menu, and the player with the most votes gets the Coordinator menu.
  Votes can change at any time.

Set the board up with `-ibbs-reset` instead of `-reset`:

```
immortal-barons -ibbs-reset -data /path/to/data
```

It works like `-reset` — the settings editor, then a fresh world — but the
editor also shows the league settings, which a stand-alone board is never shown.
They appear on the **Caps & Node** page, but you set them in `bbs.cfg`,
described below; the editor only shows them:

- **Board ID** — a short unique name for your board (your "planet").
- **League Number** — the number your Coordinator picked for this league, 1 to
  999. **A board playing in a league needs one**, so ask for it before you
  start; the transport refuses to run while it is 0. A packet is only ignored
  when the two numbers are set and differ, so a board left at 0 takes every
  league's packets as its own and has its own taken everywhere in turn. Once
  both sides are set, two leagues can share an inbound directory: each game
  ignores the other's packets, and marks its own files `L042-`.
- **Bulletin Dir** — where the game writes its own bulletin files for your BBS
  and your website to show: the scoreboard, the news, a World Report of every
  battle fought anywhere in the league, and the league's rankings. Three
  more settings go with it — **BBS Name**, **Board URL** and **Bulletin URL** —
  and [Bulletin Files](bulletins.md) covers all four.
- **GameInbound** — the game's own directory of packets from other boards,
  waiting to be applied. On a board using the game's [FTN
  transport](ftn-transport.md) keep it private: the transport unwraps into it
  from the mailer's directory, which is `IncomingFileDir`. On a board that moves
  packets some other way, it is where that transport leaves them.
- **GameOutbound** — the game's own directory of packets written for other
  boards. On an FTN board keep it private too; the transport hands its contents
  to the mailer. Otherwise pick the directory whose **whole contents your mailer
  sends** to that link. Mailers often call this a *file box*.

  **It is usually not your mailer's main outbound directory.** That one holds
  the mailer's own queue: it sends the files a control file names, and it never
  looks for anything else. A game packet left there is not named anywhere, so it
  stays where it is and nothing reports an error. Your mailer's own
  documentation will say which directory it sends whole.

  To check it: run `-planetary`, look for a `.brp` file in the directory, then
  poll the other board. If the file goes, the directory is right. If it stays,
  it is a queue and you need the other one.

Board ID, League Number and the two directories are read from **`bbs.cfg`** in
your data directory, a plain text file you write yourself. The game never writes
it, so nothing you do in the game — a reset included — can undo an edit you made
there. See below.

The **World Report delay** on the same page is a league rule you change in the
editor. It is how many game days pass before a battle is listed in the World
Report: 3 by default, 10 at most, and 0 lists battles at once. The Coordinator's
setting is sent to every board.

The **Minimum travel time**, also on that page, is the least time that a
round trip to another board takes. It is in minutes: 0 by default, which means
no minimum, and 720 (twelve hours) at most. The Coordinator's setting is sent to
every board. Set it when your mail is so fast that a planet can be attacked many
times before its players log in.

- Everything takes at least half of it each way. With 60 minutes, an attack
  lands after at least 30, and the forces are away for at least an hour.
- It covers everything one board sends another: attacks, results, trades,
  messages and the Coordinator's settings. A league freeze and thaw do not wait.
- It counts from when the packet was sent. A packet that has already spent its
  half in the mail does not wait.
- A packet is applied on the first `-planetary` run after its time is up. A
  board that runs `-planetary` every 15 minutes can add up to 15 minutes.
- Packets from one board are applied in the order it sent them. A packet whose
  time is up still waits for an earlier one from the same board.
- Until then the packet file stays in `GameInbound`, and the run report counts it
  as "still traveling". Do not delete it.

The **Weapons** page has a switch for each missile and each bombing operation,
all on by default. These are league rules too. Nuclear Missiles and Chemical
Missiles cover both the missiles fired on a player's own planet and the ones
sent to other planets. If a missile or bombing operation arrives after your
board has switched it off, it does nothing, and its sender is told it was
refused.

A league has no name of its own: the number identifies it, and the board that
coordinates it is the other half of the answer. Both are on Game Setup, so a
player can see which league they are in and who set its rules.

The two directories are relative to your data directory, so the defaults
`inbound` and `outbound` need no editing on most boards. Give a full path
instead if your transport drops packets somewhere else.

A reset creates them for you, and warns if either still holds packets from the
game it just cleared — the next `-planetary` run would apply those to the new
game, so delete them first.

On Windows a full path means one with a drive letter (`C:\bbs\inbound`) or a
UNC share (`\\server\bbs\inbound`). A path that only starts with a backslash,
like `\bbs\inbound`, is not a full path, and is read as being inside your data
directory.

Ask your League Coordinator for the node list and add it to your data directory
as **`ibnodes.dat`** (see the format below).

## Joining a league (member boards)

A member board's sysop does not set the league rules — the Coordinator does, and
they arrive over the wire. What a member has to do is get on the wire, then
create the game.

**Run a tagged release, not a snapshot, and move between releases when the rest
of the league does.** A snapshot is rebuilt on every push and the old one is not
kept, so boards that download hours apart cannot be brought onto the same build
even deliberately. That is a league-breaking problem rather than an
inconvenience: a change to what boards send each other leaves the two sides
unable to verify one another, with nothing misconfigured to find. See
[Download](download.md).

**Tell the League Coordinator what you want your board called** — that is your
choice, not theirs. They add it to the roster and give it a node number.

**Then you need five things back from them:**

| What | Why |
|---|---|
| Your node number, and your name exactly as they recorded it | The game matches boards by name, so the spelling and spacing in the roster are what your Board ID has to be. |
| The `ibnodes.dat` file | The league roster. Put it in your data directory. |
| The Coordinator's key | One line, from their `-gen-coord-key`. Without it your board refuses league orders. |
| The league number | A number from 1 to 999, theirs to pick. Your board will not run its transport without it, and a packet stamped with the wrong one is ignored. |
| The mailer details for your uplink | Their address, host and port, and the session password. This is your BBS's business, not the game's. |

**All five arrive by hand — email, a message on their board, a download.** None
of it can come over the league's own link, because that link does not exist yet:
the mailer details are what build it, and the key is what proves a packet came
from the Coordinator, so a key that arrived in a packet would prove nothing. It
is a public key, so there is no harm in it traveling in the clear; it lets your
board *check* the Coordinator's orders, not issue them.

After that first hand-off the roster keeps itself current: the Coordinator
broadcasts it, and a board updates its own copy when a signed roster arrives.
The key is a one-time exchange, unless the league changes Coordinator.

**Then, in this order:**

1. **Set up the mail link and test it.** Your BBS and your mailer, not the game.
   Do not go on until a poll connects.
2. **Put `ibnodes.dat` in your data directory**, and record the Coordinator's
   key:

    ```
    immortal-barons -coord-key THEIR_KEY -data /path/to/data
    ```

3. **Create the game.** One command, no settings editor — the rules are not
   yours to choose:

    ```
    immortal-barons -ibbs-reset -board-id "Your Board" \
      -game-inbound inbound \
      -game-outbound outbound \
      -data /path/to/data
    ```

    Quote the board name if it has spaces. `-game-inbound` is where packets
    wait to be applied; `-game-outbound` is where the game leaves packets for
    the transport. Both may be left out to use `inbound` and `outbound` inside
    the data directory. With FTN, keep those defaults private and add the
    mailer-facing lines described in [FTN Transport](ftn-transport.md) to
    `bbs.cfg` instead.

    The command does not write `bbs.cfg` — it ends by printing the file for you
    to save, filled in from the flags you gave. Change its `LeagueNumber 0`
    line to your Coordinator's [league number](bbs-cfg.md#leaguenumber); the
    command has no flag for it, and the transport will not run without one:

    ```
    LeagueNumber 900
    ```

    **Converting a board that already plays BRE?** Point the command at your old
    `BBS.CFG` instead and it takes the board name, incoming-files directory and
    league number from it, printing what it read and the `bbs.cfg` to save:

    ```
    immortal-barons -ibbs-reset \
      -import-bbs-cfg /path/to/bre/BBS.CFG \
      -data /path/to/data
    ```

    It leaves behind the three lines the game has no use for — your name, your
    node address, and your mailer — and does **not** read your netmail directory
    as the outbound directory. BRE puts `.MSG` files there; the game writes
    packets, which are not the same thing.

4. **Create your board's own signing key**, and send the line it prints to the
    Coordinator:

    ```
    immortal-barons -gen-board-key -data /path/to/data
    ```

    They add it to your roster entry, so the other boards can tell your packets
    from ones that only claim to be yours. See "Signing packets" below. You can
    join a league without this and add it later.

5. **Run the inter-BBS step once:**

    ```
    immortal-barons -planetary -data /path/to/data
    ```

    Until the Coordinator's settings packet arrives, your board is running
    default rules. Turns per day and the rest will change when it lands, so do
    not be alarmed at the first `Game Setup` screen, and do not let players on
    before it.

6. **Put `-maint` on a schedule**, and let your callers in. It runs the
   inter-BBS step as well as the day's maintenance. Scheduling `-planetary`
   alone leaves the game day stuck whenever nobody plays.

Step 3 does not need the Coordinator's rules to have arrived, so 2 and 3 can
happen in either order — the keys are kept in their own files and a reset does
not disturb them. The Coordinator's key must be recorded before step 5, though,
or the settings packet is refused as unsigned.

## Your board's own settings: `bbs.cfg`

Everything that describes *this* board rather than the game lives in `bbs.cfg`
in your data directory. It is plain text, one setting per line, and you can edit
it in anything:

```
BoardID       Avalon
LeagueNumber  900
GameInbound   inbound
GameOutbound  outbound
Lottery       yes
PirateNews    yes
OnFault       mail -s "IB fault" sysop@example.net <<< "$IB_FAULTS"
```

Every setting, with the values it takes and its default, is in the [bbs.cfg
Reference](bbs-cfg.md).

[`Lottery`](bbs-cfg.md#lottery) and [`PirateNews`](bbs-cfg.md#piratenews) are
the odd ones out: they are rules rather than addresses, and they are here
because the original keeps the same questions in each installation's own file.
Set `Lottery` to `no` and this board never offers the Queen's lottery; set
`PirateNews` to `no` and pirate raids stop being written up in the planet news,
though they go on happening and the raider is still told how theirs went. Boards in one league may answer these differently, so a league
that wants everyone on the same footing has to agree them between themselves.

[`AcceptLeagueScripts`](bbs-cfg.md#acceptleaguescripts) is each sysop's own
choice. A league reset can carry mods with scripts, and the scripts run on this
machine. The default is `no`, so a board with no line refuses a scripted reset
until its sysop sets the line to `Yes`. See [Mods](mods.md#in-a-league).

## Being told when the league stops moving

The game cannot raise an alarm by itself. A board is a server, usually headless
and often reached only over ssh, so there is no desktop to put a window on and
nobody watching a screen when a packet is refused at four in the morning. What
every board does have is whatever already runs the planetary step on a timer, and
that is where the alarm belongs.

**A planetary run exits non-zero when it meets a fault it has not reported
before** — a packet refused, quarantined, or held, whether for a format this
build cannot read or for a ruleset that is not the league's.

- `cron` mails the output of a job that fails.
- `systemd` marks the unit failed and will run an `OnFailure=` unit.
- Windows Task Scheduler records the result.

Nothing new has to be installed for any of that.

Only a **new** fault ends the run non-zero. A fault that persists is still
reported on every run, in the run's own output and in `planetary.log`, but a
board that has been unreachable for a week must not fail its timer every fifteen
minutes: an alarm that fires forever is one nobody reads by the second day.

**The count is on Game Setup too**, for the operator who does not read scheduler
mail: one line, `Transport faults   4 faults since 2026-08-23 — see
planetary.log`, and nothing at all on a board with nothing wrong. It counts the
new faults each run found, so it measures how much is wrong rather than how often
the step runs.

**Your players get the other half of it.** Someone addressing a planet nothing
has come back from in over three days is told so at the planet prompt, before the
turn is spent — `Nothing has come from Nite Eyes BBS in 5 days; anything sent
there may be waiting a while.` It is a warning, not a refusal: a packet posted
into a quiet link still arrives when the link comes back. Nobody is told about
the board's health in general, and nothing goes into the news: one fault must not
become a line in every player's recap for as long as it lasts.

For anything the scheduler cannot do — a push to your phone, a message in a chat
room — `bbs.cfg` takes one command, [`OnFault`](bbs-cfg.md#onfault):

```
OnFault  ntfy publish mybbs "$IB_FAULTS"
```

It runs after such a run, once, with:

- the faults in `$IB_FAULTS`; on a Unix board the faults are also the command's
  first argument
- the board's name in `$IB_BOARD`
- its data directory in `$IB_DATA`

It is your shell's line, so a
pipeline works, and anything at all can be on the other end of it — `mail`,
`curl` to a webhook, `notify-send`, `wall`. It is given 30 seconds and then
abandoned, and if it fails the run says so and carries on: the hook is the
alarm, not the work.

These settings sit apart from `config.json` because `config.json` holds the
league's rules, and those are overwritten when the Coordinator's settings packet
arrives. The game reads `bbs.cfg` and never writes it, so nothing — not the
Coordinator, not a reset — changes what you put there. The settings editor shows
Board ID, League Number and the two directories but will not change them, and
says so.

A board that forwards packets for its neighbors adds a line per neighbor —
see "Routing" below.

## The node list: `ibnodes.dat`

The node list names every board in the league. It uses the same simple layout
as the original BRE `BRNODES.DAT`. Each board is six lines, and a blank line
separates boards:

A board name has no length limit worth worrying about: the parser caps it at 512
bytes and says so in `-league-check` if it ever cuts one, which is a guard
against a malformed file rather than a rule for you. The cap is deliberately far
above any real name — packets are routed by board NAME when they carry no node
number, so a cut a real roster could reach would let two boards answer to each
other's mail. Fitting a long name to a screen column is done when the column is
drawn, where it cannot affect delivery.

Keep names under about 27 characters if you want them to sit whole everywhere.
A longer one is shown cut with an ellipsis on each screen that has a column for
it:

- the planet list
- Travel Times
- InterBBS Scores
- Game Setup
- the Daily Bulletin masthead
- an allied market's title
- the score and peer reports

```
1
Avalon
1:363/277
Orlando
FL
USA

2
Pier 7
1:106/477
Houston
TX
USA
```

The six lines are:

1. node number
2. board (planet) name
3. network address
4. city
5. state or province
6. country

Board number 1 is the League Coordinator.

**A node number is 1 to 255.** The number goes into the name of every packet
file that board sends, and those names have to stay short enough to carry over
FTN. A board numbered outside the range is skipped, and `-league-check` names
it.

All six lines must have something on them. A blank line is what separates one
board from the next, so a board written with an empty field is read as a broken
entry and skipped. Only the first three matter to the game; put anything you
like in the last three.

A board may also carry a **seventh line**: its packet-signing key, described
under "Signing packets" below. The line is optional, and a roster written
without it is read exactly as before, so keys can be added to a league that is
already running, one board at a time.

```
2
Pier 7
1:106/477
Houston
TX
USA
4e1b9c07a3f25d81c6b40e9fa27d3358e1c0b7429dd6a85f3b1e64c0927af8d3
```

## Signing packets

A packet names the board it came from, but that name is only text in a file.
Signing lets the other boards check it.

Each board creates its own key once:

```
immortal-barons -gen-board-key -data /path/to/data
```

This writes the private half to `board.key` in your data directory and prints
the public half on a line of its own. Keep `board.key` secret: anyone holding it
can send packets as your board.

Send that key to your League Coordinator. They add it as the seventh line of
your board's roster entry, with the key on it and nothing else, then broadcast
the roster to everyone. A seventh line holding anything but the 64-character key
refuses every packet from that board until it is corrected, and `-league-check`
names the entry.

Once the roster carries a key for a board, every packet claiming to come from it
is checked, and one that does not match is refused, with a line in your
`planetary.log` naming the board. Until then, packets from that board are
applied unchecked. That is where every league starts, and it is why adding keys
is worth doing.

Do not create a second key on a board that already has one. Every packet it
sends will fail on the other boards until the Coordinator publishes the
replacement.

This key answers "which board sent this packet". The Coordinator's key, under
"Joining a league" above, answers a different question: "is this really a league
order". A league uses both.

## Routing: one link instead of nineteen

A league of twenty boards where every board links to every other one costs each
sysop nineteen links to configure, and one board joining costs all twenty an
edit. So the Coordinator can arrange the league as a tree instead, and every
board works out from the roster which neighbor to hand a packet to.

The Coordinator writes the tree into the node list, on each board's **first
line**: the board's own number, the word `HOST`, and the numbers it forwards
for. Board 2 collecting boards 3, 5, 7 and 8 begins its entry with:

```
2 HOST 3 5 7 8
```

For this shape —

```
                    1
              /           \
             2             4
          / | | \        / | \
         3  5 7  8      6  9  11
                              |
                             10
```

— the first lines across the whole roster are `1 HOST 2 4`, `2 HOST 3 5 7 8`,
`4 HOST 6 9 11`, `11 HOST 10`, and a bare number for everyone else. A board that
hosts nobody carries no routing information at all.

Board 3 then links only to board 2. Everything it sends, wherever it is
addressed, goes to board 2, and board 2 passes it on. When a board joins, the
Coordinator edits one roster and broadcasts it, and only the new board's uplink
touches its own setup.

### A relay board

A board that only carries packets and has no players, such as the copy of the
game a [nova-hub](https://github.com/lime-red/nova-hub) runs as node 1, ends its
first line with the word `RELAY`:

```
1 HOST 2 3 4 RELAY
```

Players then see that board only in Travel Times. It is left out of the planet
list, the scores, the diplomacy chart and every list a player picks a planet
from, and the board itself refuses new realms. Packets reach it and pass
through it as before.

Check what your board makes of the roster it has:

```
immortal-barons -league-routes -data /path/to/data
```

It prints every planet, the board your packets for it are handed to, and the
directory they are written in.

### A board that hosts others

A board forwarding for its neighbors has a separate link to each of them, and a
mailer usually wants each link's files in its own directory. Add a
[`GameOutbound`](bbs-cfg.md#gameoutbound) line to `bbs.cfg` for each, giving
the neighbor's node number and the directory:

```
GameOutbound 3  /home/bbs/filebox/league_node3
GameOutbound 5  /home/bbs/filebox/league_node5
```

Anything with no line of its own goes to the plain **GameOutbound**, which is
what a board's link to its own uplink should be. A board that hosts nobody
needs none of this. A board using the FTN transport sets its per-neighbor
handoff with `Link` lines instead; see [Per-peer
links](ftn-transport.md#per-peer-links).

## How packets move (you choose the schedule)

The game never moves files between boards. It only reads and writes packet
files in its inbound and outbound directories. Moving the files between boards
is your job, and you choose how often it happens. With the [FTN
transport](ftn-transport.md) the game does that part too, but only through the
mailer's own directories: its packet directories stay private.

On a league board, the command to put on a timer is:

```
immortal-barons -maint -data /path/to/data
```

Besides the daily maintenance, every run does the inter-BBS step: it applies
each packet in your inbound directory and writes new packets to your outbound
directory. With the FTN transport set up it also unwraps what the mailer brought
first and hands the new packets to the mailer after. Only the first run of a day
advances the game day, so running it often does not add game days. `-planetary`
runs the inter-BBS step alone, without the daily maintenance.

A common setup:

1. A caller plays the game.
2. After the caller exits, or on a schedule you pick, run `-maint`, which
   includes this step.
3. Your transport carries each file from your outbound side to the destination
   (over FidoNet, a sync tool, scp, a shared mount — whatever you use). For FTN,
   the game's transport wraps it on the way out and unwraps it on the way in.
4. The next `-maint` run on that board reads and applies those files.

### Safe handoff for a plain file transport

The FTN transport already performs the safe handoff described in its own
guide. If you write a filebox copier, sync job, or other transport, use the
final `.brp` name as the ready signal:

1. At the receiving board, copy the packet to a non-`.brp` temporary name on
   the same filesystem as its game inbound directory.
2. Finish and close that temporary file.
3. If the final name already exists, compare the bytes. Discard an identical
   duplicate; preserve and report different bytes instead of overwriting them.
4. Rename the temporary file atomically to the final `.brp` name. After that
   rename, the game owns the file and the transport must not alter or delete it.

Match the extension in any case. The game reads `.brp` and `.BRP` alike, and a
ZIP bundle from a peer with [`Bundled`](bbs-cfg.md#bundled) on arrives as
`.BRP`, so a script that matches only `*.brp` on Linux never passes it on.

Do not run `cp`, `scp`, FTP, or a sync tool directly against the final `.brp`
name: `-planetary` could otherwise open it while it is only partly written. For
example, upload with a `.tmp` suffix and perform the final rename on the
receiving machine. The game already uses the same temp-then-rename rule when it
publishes outbound packets, so a transport may safely treat every final `.brp`
there as complete. Multiple copies of the transport must serialize with one
another or atomically claim each outbound file under a non-`.brp` name before
sending it.

The filesystem must make a same-directory rename atomically visible to both
the transport and the game. If a network mount cannot promise that, stage and
publish through a process on the receiving machine, or schedule delivery and
`-planetary` so they never overlap. A packet younger than five minutes that
still fails to parse is left for the next run, but that grace period is only a
recovery measure—not permission to expose partial files.

The exact ownership and collision rules are in the
[developer packet-format reference](dev/ibbs-packet-format.md#generic-file-handoff-contract-191).

In a small league every board links to every other one, and that is the default
until your Coordinator says otherwise. A large league routes instead — see
"Routing" above.

A league with no routing asks two things of your transport, and a broadcast —
scores, the roster, a ruleset change, a league reset — needs both:

- **Something that copies one packet to every board.** A shared directory or
  mount does this by being shared. A mailer queue does not: a binkp file box and
  an FTN file attach are both per-node, so one packet left in the queue reaches
  one board. The game's FTN transport is the piece that fans it out — see
  "Optional FTN handoff" below.
- **A link to every board those copies name.** A copy addressed to a board your
  mailer has no session with stays in the queue and is retried until you notice.

If your boards all dial one hub, that is a star, and the roster should say so
with `HOST` lines. A star described as a mesh sends every broadcast to the hub's
one neighbor, and the Coordinator is the last to find out, because its own
view stays complete.

Run it as often as you like. More often means shorter travel times between
planets. The in-game "Travel Times" screen shows players the average round trip
to each planet, so they know how fast operations move. If short travel times hurt
the game, the League Coordinator can set a [minimum travel
time](#how-a-league-works).

### If you are coming from Barren Realms Elite

BRE hands each packet to your mailer. It writes the packet to its own
`\OUTBOUND` directory, then drops a `.msg` wrapper in your netmail directory so
the mailer knows to attach the file and send it, and it reads what arrives
straight out of the mailer's incoming files directory.

Immortal Barons does the same when you give it the same three answers: the
mailer's incoming files directory, the netmail directory, and the mailer. They
are the `IncomingFileDir`, `OutgoingNetmailDir` and `Mailer` lines of the [FTN
transport](ftn-transport.md), and `-maint`, `-planetary` and `-full` then
unwrap and hand off around the planetary step, as `BRE PLANETARY` and `BRE
FULL` do. `-ibbs-reset -import-bbs-cfg` fills them in from your old `BBS.CFG`.

Leave them out and the game stops one step earlier: it writes the packet to
`GameOutbound` and leaves it there. Watch for `.brp` files in that directory;
that is the equivalent of seeing the `.msg` appear. This means:

- **A league needs no mailer at all.** Two boards on one machine sharing a
  directory is a working league, and so is a pair of boards syncing a folder
  between them.
- **Any transport works**, including ones written long after BRE was.
- **FTN is optional**: boards using another transport keep `.msg` files and
  mailer settings entirely out of the path.

The rest of the mapping:

| Barren Realms Elite | Immortal Barons |
|---|---|
| `BBS.CFG`, seven lines by position | `bbs.cfg`, one keyword per line |
| Line 1, sysop name | nothing — the wrapper is from `Immortal Barons` |
| Line 2, BBS name | [`BoardID`](bbs-cfg.md#boardid) |
| Line 3, node address | `ibnodes.dat`, where the transport reads it |
| Line 4, incoming files | [`IncomingFileDir`](bbs-cfg.md#incomingfiledir) |
| Line 5, netmail directory | [`OutgoingNetmailDir`](bbs-cfg.md#outgoingnetmaildir) |
| Line 6, league number | [`LeagueNumber`](bbs-cfg.md#leaguenumber) |
| Line 7, mailer | [`Mailer`](bbs-cfg.md#mailer), with the same seven names |
| `\OUTBOUND`, fixed | [`GameOutbound`](bbs-cfg.md#gameoutbound), and you choose the path |
| (none: BRE reads line 4 directly) | [`GameInbound`](bbs-cfg.md#gameinbound), the game's own inbound |
| `ROUTE.CFG` | the roster's `HOST` entries, plus [`Link`](bbs-cfg.md#link) lines |
| `BRNODES.DAT` | `ibnodes.dat` |
| `BRE PLANETARY` | `immortal-barons -planetary` |

The keywords are there because a file read by position gives no warning when a
line is missing: every value below the gap moves up one and is read as the wrong
setting.

## When packets stop arriving

[Inter-BBS Troubleshooting](inter-bbs-troubleshooting.md) is the guide for a
league that has stopped moving:

- what each counter in a `-planetary` run report means
- what the game's log records
- what to do about held, quarantined and refused packets
- the checks a League Coordinator has that a member board does not

## Optional FTN handoff

The game carries its packets over an FTN mail system itself when `bbs.cfg`
names the mailer's directories. It groups a fixed outbound snapshot into one
opaque ZIP bundle per next hop and hands each peer off through stored-message
file attach, direct obox, or BSO/FLO. On receive it validates and removes that
wrapper, delivers local packets, and routes transit without changing the signed
game-packet bytes. This all happens inside `-maint`, `-planetary` and `-full`:

```
immortal-barons -maint -data /path/to/data
```

It is optional. A board whose mailer or tosser drops `.brp` files straight into
`GameInbound` keeps working without it, and that is a supported way to run. It
reads a ZIP bundle too: the same modes unwrap one found in `GameInbound`. A
board on an older release cannot, so no peer may enable `Bundled` until every
board it sends to is on v0.2.0 or later — see [Plain packets for boards that
cannot read a
bundle](ftn-transport.md#plain-packets-for-boards-that-cannot-read-a-bundle).

A minimal attach setup on Synchronet adds three lines to `bbs.cfg`:

```
IncomingFileDir /sbbs/fido/inbound
OutgoingNetmailDir      /sbbs/fido/netmail
Mailer          Binkley
```

- **OutgoingNetmailDir** is where your tosser picks up Type-2 `.msg` netmail. On
  Synchronet read it from `scfg` → Networks → FidoNet EchoMail and NetMail →
  **NetMail Directory**, and check **Allow File Attachments** on that screen
  too; with it off, the wrapper is written and then ignored. Not every BBS has
  such a directory: [Mystic](https://www.mysticbbs.com/) keeps its own message
  bases, so reach a Mystic board with an `Obox` or `BSO` link instead.
- **Mailer** is `Binkley` for a Binkley-style mailer, including BinkIT, the one
  shipped with Synchronet. The full list and what each does are in the
  [bbs.cfg Reference](bbs-cfg.md#mailer).

**Writing the netmail is not sending it.** The game leaves a `.msg` in the
netmail directory and stops. What carries it is whatever already carries your
netmail. On [Synchronet](https://www.synchro.net/) that is two more steps:
SBBSecho packs the message and its attachment into the outbound, then the
mailer carries it.

```
sbbsecho                          # pack the .msg and its attachment
jsexec -c ctrl exec/binkit.js     # scan the outbound and send
```

Your board still needs its own schedule, but not because a poll cannot collect:
BinkIT hands over whatever is queued for an authenticated caller, so the other
board's poll does carry your packets away. What it cannot do is run the two
steps above. Until they have run there is nothing in the outbound to collect,
and both boards' mailer logs look perfectly healthy while the league moves one
way. A `.msg` left in the netmail directory means the game did its part and the
mail system has not run.

The transport gets this board's address and every destination address from
`ibnodes.dat`. Use complete `zone:net/node` addresses there; a point may add
`.point`. It follows the roster's `HOST` tree to choose the next hop. For the
common arrangement where every member sends through node 1, node 1 hosts every
other board:

```
1 HOST 2 3 4 5
```

[FTN Transport](ftn-transport.md) is the complete reference:

- every setting
- the per-peer `Link` modes
- mixed-link examples
- event schedules
- 8.3 aliases
- the attach Subject's byte limit
- the mesh warning
- crash recovery
- directory-by-directory troubleshooting

## League-wide rules (Coordinator only)

The League Coordinator sets the rules that must match across the whole league:

- turns per day
- protection turns
- game length
- land market and daily land
- interest and investment rates
- tax and region and player limits
- buy-military mode
- the cost, damage, and reward levels
- the league policies — whether barons on one board may attack each other,
  whether such a battle scores, and whether a caller found playing on two
  boards is locked out

Set them in the Coordinator's own `config.json`, then broadcast them to every
board:

```
immortal-barons -league-config -data /path/to/data
```

This writes a settings packet to your outbound directory. Each member board
adopts the settings on its next `-planetary` run. A member accepts them only
when the packet comes from node 1 *and* carries the Coordinator's signature, so
no other board can change the league rules.

The Coordinator's own `-planetary` run sends the same settings, so a board that
was down for a broadcast, or joined the league after it, is brought into line on
the next exchange rather than playing its own numbers for the rest of the
game. `-league-config` is for pushing a change out immediately.

### League bulletins

Bulletins the whole league reads are yours to write. Put them in
`data/bull/league` on your own board, one file per bulletin, `.txt` or `.ans`
and up to 64 KB each, 16 MB in all. A file over either limit is not sent. The
first line of each file is the title players see. If one of the files cannot be
read, the run reports it and sends no bulletins until it is fixed, so the other
boards keep the ones they have.

Every `-planetary` run sends the whole folder to every board, signed with your
Coordinator key. The other sysops do nothing: on their own next `-planetary`
run the game saves the files into their `data/bull/league`, makes that folder
if they have none, and deletes any bulletin you have taken out. A board that
joins the league late gets them all on its next run.

Members cannot write league bulletins. A file a member's sysop puts in that
folder is removed by your next broadcast, so their own bulletins belong in
`data/bull/local`.

A new or changed bulletin appears in each board's news, with its title.

### Resetting the league

The Coordinator can restart the whole league on a chosen date:

```
immortal-barons -league-reset 2026-09-01 -data /path/to/data
```

The date is `YYYY-MM-DD`. This resets the Coordinator's own board straight away
and sends a signed order that each member carries out on its next `-planetary`
run. Every board keeps the files that identify it in the league — its roster,
its keys, `bbs.cfg` and its packet ledger — and starts a fresh world from its
settings, so nobody re-does the setup.

The order carries the mods in the Coordinator's `config.json`, with every file
each mod needs. Member boards install them from the order; they leave `Mods`
out of their own config. A mod with scripts needs
[`AcceptLeagueScripts Yes`](bbs-cfg.md#acceptleaguescripts) on each member
board. A board that cannot load the mods does not reset. Its `-planetary` run
prints the reason and records it in `planetary.log`. See
[Mods](mods.md#in-a-league).

To change the mods without a new game, run `-league-mods` instead; see
[Changing the league's mods during a
game](mods.md#changing-the-leagues-mods-during-a-game).

Nothing schedules this. Run it when you decide the game is over. A Game
Length setting ends each board's game on that board's own count of days, so
boards can end on different days.

### Freezing the league for an update

Some releases change the packet format, and every board has to switch to them
together: a packet still on its way when its reader upgrades is held and never
read. So the Coordinator freezes the league **before anyone installs the new
release**, the Coordinator included, and everything in flight can arrive:

```
immortal-barons -league-freeze "Updating. Please check back in 2-48 hours." -data /path/to/data
```

Each board freezes on its next `-planetary` run. While the league is frozen:

- callers see the splash screen, a line saying the league is paused, and your
  message, and nobody can play;
- the game day does not advance, and every deadline counted in real time
  (group attacks, a Gooie Kablooie, a trade deal's expiry) is moved on by the
  length of the freeze when it ends;
- each board applies what reaches it, without waiting for the minimum travel
  time, and passes on what it relays, but sends nothing of its own. What its
  game produces waits until the thaw. The Coordinator can still send league
  settings and roster changes; a league reset or a change of the league's mods
  is refused until the thaw, and so is `-reset` on any board.

Keep `-maint` or `-planetary` running on its schedule on every board: the runs
are what deliver the last packets, and what later carry the thaw.

A frozen board tells the Coordinator when it last received anything. On the
Coordinator's board, `-league-check` lists every board with the time it went
quiet, or "no report yet", and the version it is running. When every board has
been quiet for a full exchange round, nothing is left in flight. Now every board
installs the new release, the Coordinator first. A board that updates reports
again on its next run, so `-league-check` shows which boards have the new
version. A board that updates before the Coordinator does is reported to the
Coordinator's sysop as "being held" for a newer protocol: that board has
updated, and it appears in `-league-check` once the Coordinator has. Then the
Coordinator ends the freeze:

```
immortal-barons -league-thaw -data /path/to/data
```

### Protecting a realm

The League Coordinator can place one realm on any board under protection for a
number of game days:

```
immortal-barons -league-protect "2:Asgard:3" -data /path/to/data
```

This protects the realm Asgard on node 2 for 3 game days. The planet can be a
roster number or a name, and the realm a name or its letter.

While the protection lasts:

- nobody can attack the realm, and it cannot attack, trade or run covert
  operations;
- a strike, operation or trade deal that was already on its way to the realm
  comes home whole. The sender gets the gold back too, and is told why;
- a trade offer from a neighbor comes home at once, and a covert agent when the
  day turns, each with its gold;
- the player cannot end it from the System menu.

Two things are not stopped. Goods the realm already has on its market stay for
sale, and what it sent before the order carries on.

The protection ends by itself. Each daily maintenance on the realm's board counts
one day, so 1 day lasts until that board's next maintenance. A new
`-league-protect` replaces the days that are left. To end the protection sooner:

```
immortal-barons -league-unprotect "2:Asgard" -data /path/to/data
```

The order reaches the other board in a packet, and that board answers. The answer
is printed by the `-planetary` run that receives it, and is kept in
`planetary.log`. It says what was done, or why nothing was:

- the realm is already under New Realm Protection, which this command neither
  adds to nor ends;
- the realm was not under your protection, so there was nothing to end;
- the board has no living realm of that name.

If the league has a minimum travel time, the order and the answer each wait for
half of it. If no answer comes after that, the order was lost on the way. Run the
command again.

A realm on the Coordinator's own board is settled at once. Both commands are
refused while the league is frozen.

### League reports

`-lastpacket`, `-bbsinfo` and `-playerlist` each write a `.LST` report into the
data directory, built from what packets have already told this board. None of
them changes the game. They are what you reach for when a board goes quiet —
[Inter-BBS Troubleshooting](inter-bbs-troubleshooting.md#finding-the-board-that-went-quiet)
says which answers what, and [Command Reference](command-reference.md) has the
detail.

The [Sysop Panel](sysop-panel.md) shows the `-bbsinfo` list, the strikes still
waiting on an answer and the held packets in one window, and runs these
commands for you.

## Example: a two-board league, step by step

This is a worked example of setting up a league from nothing. It uses two
boards on one machine, both running **Mystic BBS**, with Mystic's own binkp
mailer moving the packets. The addresses are made up: nothing here touches
FidoNet or any other real network.

Another BBS package, or another mailer, changes the details but not the shape.
The game only reads and writes files in two directories; everything else is
your BBS and your mailer.

The two boards in the example:

| | first board | second board |
|---|---|---|
| Install | `~/a-mystic` | `~/b-mystic` |
| Board ID (planet) | `Alpha BBS` | `Bravo BBS` |
| Node number | 1 (League Coordinator) | 2 |
| Network address | `99:1/1` | `99:1/2` |
| binkp port | 24554 | 24555 |

### Step 1 — choose the names and addresses

Settle these before touching anything, because they appear in three places: the
game's Board ID, the game's node list, and your BBS's mail configuration. The
Board ID is fixed when you create the game, and it must match the node list
exactly.

Node 1 is the League Coordinator. The network addresses belong to your mailer,
not to the game — the game never opens a connection, so it never uses them. Two
boards on one machine need different binkp ports; 24554 is the standard one.

**Pick a zone your BBS does not already carry.** Zone 99 is used here. Zones 1
to 6 are FidoNet's, and most mailers ship a domain that claims them, so a
private league placed in zone 1 either collides with a real feed or has to be
given zone 1 by taking it away from FidoNet — which breaks the feed of anyone
who later adds one.

### Step 2 — give each board its own network address

In Mystic: `mystic -cfg`, then **Networking → Echomail Addresses**. Add an
address on each board:

| | first board | second board |
|---|---|---|
| Zone / Net / Node / Point | 99 / 1 / 1 / 0 | 99 / 1 / 2 / 0 |
| Domain | `iblocal` | `iblocal` |
| Primary | Yes | Yes |

The domain is the name of your network and must be the same on both boards. Add
your address on an empty row: the first row is a reserved placeholder, and
Mystic only lets you edit its description.

### Step 3 — point each board at the other

In Mystic: **Networking → Echomail Nodes**. The list starts empty; press `/`
for the command list, then **Insert**. Each board gets one entry, for the board
it connects to:

| Field | on the first board | on the second board |
|---|---|---|
| Address | `99:1/2` | `99:1/1` |
| Domain | `iblocal` | `iblocal` |
| Session type | BinkP | BinkP |
| binkp hostname | `127.0.0.1:24555` | `127.0.0.1:24554` |
| binkp password | the same on both | the same on both |
| Use filebox | Yes | Yes |
| Active | Yes | Yes |

Mystic spreads these over several pages: the address, domain and session type
are on page 1, and the hostname and password are on the BINKP page, which takes
the host and port together as `host:port`. Watch the title bar — it shows the
address and domain you have entered so far, so `0:0/0@` means page 1 is still
empty.

The port is the one this board **dials**, so it is the other board's port. The
password must match on both sides. Leave the archive, export, crash and size
settings alone: no echomail is flowing here, only files.

Set **Use Filebox** to Yes and let Mystic generate the default path. A filebox
is a directory whose contents your BBS hands to that node at the next session,
and it is how the game's packets travel. Mystic names it after the network and
the node's address, so the first board gets
`~/a-mystic/filebox/iblocal_z99n1n2` — its outbox for the second board — and the
second board gets `~/b-mystic/filebox/iblocal_z99n1n1`. Note both paths: a later
step points the game's outbound directory at them.

A larger league does not mean more of these. Boards route through the League
Coordinator, so a member board configures one link — its uplink — and mail for
every other board goes out over it.

### Step 4 — let each board answer

So far each board knows how to dial the other. Now each needs to listen. In
Mystic: **Servers → BINKP**.

| | first board | second board |
|---|---|---|
| Server | active | active |
| Port | 24554 | 24555 |

A board listens on its **own** port, which is the port the other board dials.
Then run Mystic's server on both boards (`./mis server`) and leave them
running. Each writes to `logs/mis.log` in its own install; check there that the
binkp server bound its port and did not report the address as already in use.

### Step 5 — prove the link

From the first board, poll the second:

```
./mis poll 99:1/2
```

Then the other way round, from the second board:

```
./mis poll 99:1/1
```

**Test both directions.** They use different settings, so one working says
nothing about the other.

`./mis poll LIST` shows the nodes it knows about. A session that connects and
finishes with nothing to transfer is the result you want: it means the address,
the port and the password all agree.

Read the log rather than the last line: "Polled 1 systems" is printed whether
the session worked or not. A wrong port reports **"Authorization failed"**,
which sounds like a password problem but is not — nothing answered, so there was
nothing to authorize. The line above it names the port it dialed, and that is
the one to check against the other board's binkp server.

### Step 6 — create the two games

The Coordinator's board sets the league rules, so it is the one that opens the
settings editor:

```
immortal-barons -ibbs-reset -data /path/to/coordinator/data
```

The editor shows the Board ID and the two packet directories but does not set
them, so save a `bbs.cfg` in the Coordinator's data directory first. Give full
paths: `~` is not expanded in this file.

```
BoardID       Alpha BBS
LeagueNumber  900
GameInbound   /home/you/a-mystic/echomail/in
GameOutbound  /home/you/a-mystic/filebox/iblocal_z99n1n2
```

`GameInbound` is your BBS's FTN inbound, which the game reads directly in this
file-drop setup; `GameOutbound` is the filebox for the other board, from step 3.

The member board takes no editor at all — its rules arrive from the Coordinator:

```
immortal-barons -ibbs-reset -board-id "Bravo BBS" \
  -game-inbound ~/b-mystic/echomail/in \
  -game-outbound ~/b-mystic/filebox/iblocal_z99n1n1 \
  -data /path/to/member/data
```

Quote a board name that has spaces in it. The command prints a `bbs.cfg` rather
than writing one: save it in the member's data directory and add the same
`LeagueNumber 900`.

### Step 7 — the roster and the key

Write `ibnodes.dat` once and put a copy in **both** data directories. The names
must match the Board IDs exactly:

```
1
Alpha BBS
99:1/1
Local
XX
USA

2
Bravo BBS
99:1/2
Local
XX
USA
```

Then create the Coordinator's key on the first board, and record the public half
on the second:

```
immortal-barons -gen-coord-key -data /path/to/coordinator/data
immortal-barons -coord-key THE_KEY_IT_PRINTED -data /path/to/member/data
```

Without the key the member board refuses the Coordinator's orders, and the
league rules never arrive.

This example stops there, which is enough to play. To have each board sign its
own packets as well, run `-gen-board-key` on both and add the 64-character key
it prints as a seventh line in that board's roster entry. See "Signing packets"
above.

### Step 8 — the first exchange

From the Coordinator's board, broadcast the rules, carry them over, and apply
them:

```
immortal-barons -league-config -data /path/to/coordinator/data
cd ~/a-mystic
./mis poll 99:1/2
immortal-barons -planetary -data /path/to/member/data
```

Watch the packet as it goes: it appears in the filebox, then in the other
board's inbound, then disappears as the game reads it. The member board's news
should then say **"The League Coordinator updated the league settings."** If
instead the member board's `planetary.log` says a packet "claimed to carry
League Coordinator orders and was refused", the rest of that line names the
check that failed — seven different situations refuse a packet ([Inter-BBS
Troubleshooting](inter-bbs-troubleshooting.md#refused-packets) has all seven and
which side fixes each). Run `-league-check` on both boards before changing
anything.

One fault it cannot see: a key that is well-formed but simply the wrong one.
If both boards pass the check and orders are still refused, compare the two
`coord.pub` files character for character. A public key is safe to send in the
clear.

### Step 9 — put it on a schedule

You should not have to run this by hand every day. Each board needs one job on
a timer, doing the two steps in order:

```
immortal-barons -maint -data /path/to/data
cd /path/to/bbs
./mis poll 99:1/2
```

The game step reads and writes packet files; the mail step carries them. The
game never moves a file between boards, and your mailer knows nothing about the
game, so both have to run. The order matters: polling before the game has
written its outbox sends the packets from the run before.

Run it from your BBS's own event scheduler if it has one. If it has none, use
whatever schedules jobs on your system: `cron` or a systemd timer on Unix, Task
Scheduler on Windows. How often is up to you. Every exchange is a round trip,
and the Travel Times screen in the game reports how long your players actually
wait. A league whose boards poll each hour
plays very differently from one that polls at 3am. Every 15 minutes is a good
start for a league.

It is safe to run while callers are playing. It waits only for a save that is
already in progress, never for a caller to leave. Running it often does not add
game days: the day advances at most once per date, and the other runs only move
packets.

**The timer is not optional.** The `-maint` command runs the inter-BBS step as
well, but the maintenance a caller's login starts does not, so a board with
callers and nothing scheduled exchanges no packets at all. The poll is yours
either way: the game cannot do it for you.

## Example: a league on nova-hub

[nova-hub](https://github.com/lime-red/nova-hub) is a server that carries
inter-BBS packets over HTTPS. Each member board runs
[nova-client](https://github.com/lime-red/nova-client), which uploads the
packets the game wrote, downloads the ones addressed to the board, and runs
`-maint`. No mailer and no FTN setup is needed on either side.

The hub runs its own copy of the game as node 1, so **the hub's operator is
the League Coordinator**, and the hub's game signs the league's rules and
roster. Nobody plays on that copy: its roster line is a
[relay](#a-relay-board), so players see it only in Travel Times. The hub
routes every packet itself, so the roster has no `HOST` lines.

### A member board's side

From the hub's operator you need:

- your client ID and client secret
- your BBS index, which is also your node number
- the league number
- your board's name exactly as the hub recorded it

You do **not** need `ibnodes.dat` or the Coordinator's key from them.
nova-client downloads both and puts them in your data directory.

1. **Start from an empty data directory.** nova-client installs
   `ibnodes.dat` and `coord.pub` only when the file is missing. A data
   directory copied from another league keeps that league's roster and key,
   and never joins this one.
2. **Create the game**, as in step 3 of
   [Joining a league](#joining-a-league-member-boards):

    ```
    immortal-barons -ibbs-reset -board-id "Your Board" -data /path/to/ib_016
    ```

    Save the `bbs.cfg` it prints, and change its `LeagueNumber 0` line to the
    league's number:

    ```
    LeagueNumber 16
    ```

3. **Create your board key** and send the line it prints to the hub's
   operator:

    ```
    immortal-barons -gen-board-key -data /path/to/ib_016
    ```

4. **Add the league to nova-client's `config.toml`.** `runner = "native"`
   runs the game directly, never under dosemu:

    ```toml
    [leagues.IB.016]
    enabled = true
    bbs_index = 2
    runner = "native"
    game_folder = "/path/to/ib_016"
    inbound_dir = "/path/to/ib_016/inbound"
    outbound_dir = "/path/to/ib_016/outbound"
    game_command = "/path/to/immortal-barons"
    maintenance_args = "-maint -data /path/to/ib_016"
    ```

    `game_folder` is the data directory. `inbound_dir` and `outbound_dir`
    must be the directories your `bbs.cfg` names as `GameInbound` and
    `GameOutbound`: by default, `inbound` and `outbound` inside it.
5. **Check the setup, then run one sync:**

    ```
    ../.venv/bin/python client.py --validate
    ../.venv/bin/python client.py --test-connection
    ../.venv/bin/python client.py --verbose
    ```

    The PowerShell client on Windows has the same options; see nova-client's
    README.
6. **Run the client as a daemon** (`daemon.py`, or the systemd unit or
   Scheduled Task nova-client provides). It runs `-maint` on its own
   schedule and whenever packets arrive, so the game needs no timer of its
   own.

A sync uploads first, then downloads, then runs the game. A packet the game
writes therefore leaves on the next sync.

**Your first packets are held, and stay held.** They were written under the
default rules, before the Coordinator's rules reached your board, so the
other boards never apply them. They expire after
[`HeldPacketDays`](bbs-cfg.md#heldpacketdays). While a
held packet is reported, `-maint` exits with status 1, and the client logs
the run as failed. Packets written after the rules arrived apply normally.
See [Inter-BBS Troubleshooting](inter-bbs-troubleshooting.md) for reading
what a board held and why.

**An upload refused with `403`** almost always means the `bbs_index` in
nova-client's config does not match the BBS index the hub gave you.

### The hub's side

Installing the hub is covered in nova-hub's
[setup guide](https://github.com/lime-red/nova-hub/blob/main/docs/SETUP_GUIDE.md).
The steps below are what is specific to Immortal Barons.

1. In the hub's `config.toml`, set `bbs_index = "01"` under `[hub]`. An
   Immortal Barons league needs the hub at node 1.
2. Make a game image from the Immortal Barons release your league runs, and
   add it on the hub's Game Images page:

    ```
    .venv/bin/python make_golden.py ib /path/to/immortal-barons --version vX.Y.Z
    ```

3. Register each member board under Admin → Clients. The **BBS Name** you
   enter there is the name the roster gives that board, and the member's
   `BoardID` must match it exactly. Send each sysop their client ID and
   client secret.
4. Under Leagues → New League, pick the league number, game type Immortal
   Barons, and the image.
5. On the league's Game Reset page, choose the rules and perform the first
   reset. This is where the league's rules are set; the hub's game signs them
   and sends them to every board.
6. Enable the league, add each member with its **BBS index**, and Generate
   Nodelist. The BBS index is that board's node number in the game.
7. When a member sends you the key from `-gen-board-key`, edit that member
   on the league page and enter it as its **Signing Key**, so the other boards
   can check its packets (see [Signing packets](#signing-packets)).

The Coordinator's other jobs are buttons in the hub's console. Freeze league
and Thaw league are on the league page. Changing the rules without a reset,
and resetting the league, are on its Game reset page. They run the commands
under
[League-wide rules](#league-wide-rules-coordinator-only) for you.

## Example: Synchronet

The steps under "Joining a league (member boards)" are the game's side. This
section is Synchronet's side — where each setting lives, and what carries the
packets. It assumes BinkIT is already running your other mail. The complete
current configuration, including the other link types, is in [FTN
Transport](ftn-transport.md).

This example hands the packets straight to BinkIT's outbound. That is the right
way on Synchronet: SBBSecho has nothing to add to a bundle, and every step you
remove is one that cannot break.

Paths below are the Linux defaults. On Windows they are `C:\SBBS\...`, the
program is `immortal-barons.exe`, and the script in the last step is a `.bat`
file.

### Your league address

In `scfg` → Networks → FidoNet EchoMail and NetMail:

- **System Addresses** — add the address the Coordinator assigned you. Leave
  your existing addresses alone.

Nothing else on that screen matters here. With the BSO link below the game
writes no netmail.

### A domain for the league

In `echocfg` → **Domains**, add one:

```
Name    xleague
Zones   777
```

The other three fields can stay empty. The domain keeps the league's zone from
being read as part of a network you already carry. Any name will do; use the
same one everywhere below.

**Work out the outbound directory now**, because `bbs.cfg` needs the exact
path. Synchronet starts from **Outbound Root** on the domain, or from
SBBSecho's own **Outbound** when that field is empty, and then adds the zone in
hexadecimal as a suffix on the directory name. Zone 777 is `309`, so an
outbound of `/sbbs/fido/outbound` makes the league's directory
`/sbbs/fido/outbound.309`. The suffix is added whenever the domain differs from
your main one, even if the zone numbers happen to match.

### The Coordinator as a linked node

In `echocfg` → **Linked Nodes**, add the Coordinator's address with the domain
on it — `777:777/1@xleague`. Set **Session Password** to the one they gave
you. **Host** and **Port** are one level down, under **BinkP Settings...**,
along with **Poll** — which only calls when you have nothing waiting to send,
since pending files call out on their own.

Prove the link before you configure the game:

```
jsexec -c /sbbs/ctrl /sbbs/exec/binkit.js -l 777:777/1@xleague
```

Check the host it dials and that authentication succeeds.

Once the game side is set up too, `immortal-barons -league-check` should come
back with no FAIL lines.

### Point the game at the two directories

Add two lines to `bbs.cfg` in the game's data directory:

```
IncomingFileDir /sbbs/fido/inbound
Link 1          BSO /sbbs/fido/outbound.309 Normal
```

`IncomingFileDir` is where BinkIT drops what it receives. The `Link` line is the
outbound directory you worked out above, and node 1 is the Coordinator's
number on the roster.

The game writes the bundle and a flow file naming its full path, so the
Subject byte limit of an attach (see [Keeping attach subjects
short](ftn-transport.md#keeping-attach-subjects-short)) does not apply to a
Synchronet board and the game's data directory can sit wherever you like.

### The two steps, in order

```
immortal-barons -maint -data /sbbs/xtrn/imb/data
jsexec -c /sbbs/ctrl /sbbs/exec/binkit.js
```

The game unwraps what BinkIT delivered, applies it, writes its own private JSON
`.brp` files, then coalesces them into one 8.3 transport bundle per next hop,
puts it in the outbound directory, and adds a line for it to the flow file
BinkIT reads. BinkIT sends the bundle and deletes it. At the far side, that
board's game unwraps it. Wherever a file stops is the step that did not run.

Judge a run by whether the outbound emptied, not by BinkIT's last line: a
session that transferred everything can still end on a complaint about files
pending acknowledgment.

Put those two lines in a shell script and give it a lock, so the door's
clean-up and the timed event cannot run it at once:

```
#!/bin/sh
exec 9>/sbbs/xtrn/imb/data/planetary.lock
flock -n 9 || { echo "planetary: skipped, an earlier run still holds the lock" >&2; exit 0; }
...the two commands...
```

The script reports a skip. A run that hangs keeps the lock, so every later run
is skipped, and without that line nothing shows that the step has stopped.

Then set it as the door's **Clean-up Command Line** in `scfg` → External
Programs → Online Programs, and add a timed event that runs it every 15
minutes or so. It carries your other networks' mail too, since BinkIT is
system-wide.

On Windows there is no `flock`; run the batch file from the timed event alone
and leave the clean-up command line empty.
