# Inter-BBS Troubleshooting

This is the guide for a league that has stopped moving. It is written for two
readers: a sysop whose board has gone quiet, and the League Coordinator, who has
a few checks and a few problems nobody else has. [Inter-BBS
Leagues](inter-bbs.md) covers the setup this assumes you already have.

Work in this order. Each step tells you whether the fault is in your half or
somewhere else, which is the question worth answering first.

1. `immortal-barons -league-check` — is this board's own setup sound?
2. The last `-planetary` run report — did packets arrive, and what happened to
   them?
3. `planetary.log` — what did earlier runs complain about? `packets.log` —
   did one particular packet arrive?
4. Your mailer or file transport — did anything reach the inbound directory at
   all? With the FTN transport, `-ftn-status` answers this without changing
   anything.

## Step 1: `-league-check`

```
immortal-barons -league-check -data /path/to/data
```

It reports every problem it can find at once rather than stopping at the first,
and exits non-zero when anything failed, so a timed event can run it and tell
you only when something is wrong.

The lines it prints, and what a FAIL on each one means:

| Check | A FAIL means |
|---|---|
| Inter-BBS play | this board plays alone; `-ibbs-reset` joins a league |
| League roster | `ibnodes.dat` is missing, unreadable, or lists no boards |
| Roster entries | a line in the roster is malformed; the message names which |
| Board name | not set, or not the name of any board on the roster |
| League number | outside the 1-999 the packet filenames can carry |
| GameInbound | it does not exist, or cannot be read |
| GameOutbound | it does not exist, or cannot be written to |
| Coordinator key | not recorded, or the file is not a key — league orders will be refused |
| Board signing key | `board.key` is there but unreadable, so packets go out unsigned |
| League mods | on the Coordinator's board only: its game plays mods, but it holds no order that carries them, so a board that joins cannot receive them. `-league-mods` sends them and keeps the order |

A board with no signing key at all is **ok**, not a failure: signing is optional,
and a league where nobody has run `-gen-board-key` works. What is not optional
is the Coordinator's public key on every member board — without it a board
cannot check that league orders came from the Coordinator, and refuses them.

When the FTN transport is in use, `-league-check` also reports its backlog,
because by the time anyone asks why a board went quiet the run that failed is
long gone. Those lines are the same ones `-ftn-status` prints; see [Using the
FTN transport](#using-the-ftn-transport-to-see-where-a-packet-stopped) below.

## Settings the game refuses or ignores

**`-maint` or `-planetary` stops with "uses setting names this version no longer
reads" or "ftn.cfg is no longer read".** The board was set up by an older
release. The message lists the lines to change, with the new names already
filled in. Put them in `bbs.cfg` and delete `ftn.cfg`; see [Upgrading from
`barons-ftn`](ftn-transport.md#upgrading-from-barons-ftn). Until then, a door
started with `-full` still lets callers play, but skips the league exchange.

**"unknown setting ... is ignored".** A line in `bbs.cfg` has a key the game
does not know, usually a spelling mistake. The setting keeps its default, which
can make a board go quiet without an error: a misspelled `GameInbound` makes the
game read the default `inbound` directory. The warning gives the line number and,
when one is close, the key you probably meant.

**"want Yes or No".** A yes/no setting such as `Lottery` or `PirateNews` has some
other value. It keeps its default until the value is `Yes` or `No`.

On a league board, these warnings print on every `-maint`, `-planetary`,
`-full`, `-ftn-status` and `-league-check` run.

## Step 2: read the run report

Every `-planetary` run prints what it did. The counters are the fastest
diagnosis in the game, so it is worth knowing what each one is telling you.

**Applied** is the only number that means the league is working. The rest say a
packet arrived and did not become part of your game.

A run that skipped anything names each reason:

| The report says | What happened | What to do |
|---|---|---|
| refused, not matching the sender's key | the packet claimed to be from a board whose roster key it does not match | see [Refused packets](#refused-packets) |
| could not be read at all | corrupt, truncated, or not a game packet | see [Quarantined packets](#quarantined-packets) |
| left in place, too new to trust as complete | the file is under five minutes old and may still be mid-transfer | nothing; the next run picks it up |
| still traveling, waiting out the league's minimum travel time | the League Coordinator has set a minimum travel time, and these packets were sent less than half of it ago | nothing; a later run applies them |
| held for a protocol this build does not read | the two boards are on different releases | see [Held packets](#held-packets) |
| already seen | a duplicate of a packet already applied, or one so far behind the sender's newest that it cannot be checked | nothing; this is the replay guard working |
| for another league | its league number is not yours | nothing, if you share an inbound directory with another league. Otherwise, check `LeagueNumber` in `bbs.cfg` on both boards |
| mesh copy | a copy addressed to somebody else, in a mesh setup | nothing |
| transport bundle(s) left for the next unwrap | a bundle in `GameInbound` that this run did not unwrap: another run held the transport lock, or the unwrap failed | nothing, if the next run unwraps it. If it stays, read the unwrap warning the run printed |

Three more lines appear when they apply:

- **Passed N packets on** is this board forwarding for a neighbor, which is
  routing working.
- **Returned N held packet(s) to the inbound queue** means held packets were
  checked again. It does not mean any of them applied; the run's held count
  says whether they were set aside again.
- **The League Coordinator's roster replaced this board's copy** means an order
  arrived and was accepted — the one line that tells a member board its
  Coordinator link is alive.

`-detailed` alongside `-planetary` shows each packet as it is read and written,
when a counter alone is not enough.

## Step 3: the game's log

Every `-planetary` run prints its transport faults when it finishes, and writes
the same lines to `planetary.log` in your data directory, each one stamped with
the date and time. Most sysops run the step from a scheduler, which throws
printed output away, so the file is usually the only copy you have. It keeps the
last 500 lines.

These are the faults it records:

- **A packet was destroyed.** Either no board of that name is on your roster, or
  it was passed from board to board 25 times and never reached anyone. The
  second one means a `HOST` line points back the way the packet came, so the
  route is a circle.
- **Nothing can be sent to a board.** Same cause, found before anything is
  written: that board is not on the roster, so this board has no route to it.
  Anything addressed there is discarded here.
- **A packet was refused.** The line says why. A packet that did not match the
  sending board's key, a board running an older release than the league
  requires, or Coordinator orders that failed one of the seven checks — those
  are the three, and the wording names which one.
- **Another board refused ours**, quoting that board's own reason.
- **Packets from a board are being held.** See [Held packets](#held-packets).
- **A packet could not be read and was quarantined.** See [Quarantined
  packets](#quarantined-packets).
- **The order a contested batch applied in**, whenever more than one board's
  packets arrived in the same run. See [When two boards disagree about what
  happened](#when-two-boards-disagree-about-what-happened).

### Tracing one lost packet

`packets.log`, beside `planetary.log`, has one line for every packet a run
writes and every packet it takes out of inbound. Each line gives the packet's
number, the board at the other end, what the packet carried, and, for a packet
written, its file name. The file is moved to `packets.log.1` when it reaches
1 MB, so the two together hold the last few days.

```
2026-10-28 01:10:16 UTC  out  #5012 to The Eclipse (1 attacks, 1 trade deals): L777-3-...
2026-10-28 01:20:41 UTC  in   #5012 from Nova Hub (1 attacks, 1 trade deals): applied
```

A packet number belongs to the board that wrote it. To trace a strike or trade
deal that never came back, find the `out` line on the sending board, then look
for the same number on the receiving board:

- **The number is there**, with what became of it: applied, held, or deleted
  and why.
- **The number is there, followed by "the run stopped before the world was
  saved".** The packets that run applied stay in inbound and the next run
  applies them.
- **The number is missing.** The packet never reached that board's inbound
  directory, so it was lost between the two games: in a mailer, a tosser, or a
  hub. If the league routes through a hub that runs the game, its log shows a
  `pass` line for each packet it passed on.

With the FTN transport the log has two more kinds of line, and they narrow a
missing packet down to one side. An `ftn  out` line names the attachment handed
to the mailer, the peer and the netmail it rides on, followed by the packet
files inside it, so the packet's file name from its `out` line leads to the
attachment name the mailer logs. An attachment planned by an older version lists
no packet files. An `ftn  in` line names each packet unwrapped and the file the
mailer delivered it in. Transport warnings, and a handoff that failed, are
written to `planetary.log`.

Boards also find lost answers on their own. Each packet lists which of the
receiving board's packets arrived at the board that wrote it, so a sender
learns a packet was lost when a later one is listed and it is not. A lost
strike result, trade fill or trade receipt is sent again, the same file, up to
two more times (an `out` line in `packets.log` saying "sent again"). Other
packets are not: a lost strike, bid or deal comes home by the lost-forces timer.
A board keeps a copy of every answer it writes for this, in `sent/` under the
data directory, for seven days. When an answer still has not arrived after the
second resend, the sender's run report says so once:

```
1 packet(s) to The Eclipse never arrived, even sent 2 more times (numbers 5012). A mailer or route between the two boards is losing them.
```

Trace that number as above. The link between the two boards is losing packets
that other traffic gets through, which points at that link's mailer or routing
rather than at either game.

A sender stops waiting for a packet seven days after it first sent it. If the
other board has sent packets since and none of them confirmed this one, the run
report says so:

```
1 packet(s) to The Eclipse were never confirmed as arrived within 7 days (numbers 5012), though packets from that board have arrived since.
```

This usually means a slow route: the packet and its resends took longer than
seven days to be confirmed. Compare the board's figure in Travel Times.

## Refused packets

A refusal is the one skip that always means something is wrong somewhere. There
are four kinds, and the log line says which.

**The sending board's key did not match.** The roster carries a public key for
that board, and the packet was not signed by the matching private half. Either
the sending board regenerated `board.key` without giving the Coordinator the new
line, or the roster entry was mistyped, or the packet is not from that board at
all. The fix is on the sending board and at the Coordinator, not here. A roster key
line that is not a key at all refuses the same way; `-league-check` names that
entry under "Roster entries".

**The board's name and node number are different boards.** The sysop notice
names both: the name the packet gave and the name this board's roster has for
its node. The sending board's Board ID must match its roster entry exactly,
case included. After a rename, its packets are held until this board has
the new roster.

A roster entry with **no key at all** is a different outcome: it is applied
unchecked. "Cannot check" and "failed the check" are deliberately kept apart —
every league starts with no keys, and a league that never adds them still works.

**The board runs a release older than the league requires.** The Coordinator has
set a minimum version, and that board is below it. The fix is an upgrade on the
sending board. A snapshot calls itself the coming release with `-dev` on the
end (`0.2.2-dev`) and counts as below that release, so a snapshot board fails a
minimum of `0.2.2` and passes one of `0.2.1`.

**Coordinator orders failed their check.** Seven situations refuse them. In the
order they are tested, with where each one is fixed:

| The reason | Where the fix is |
|---|---|
| this board is the League Coordinator and takes orders from no one | nowhere — a Coordinator does not take its own orders back |
| it came from node N, and only node 1 may issue orders | the sending board is not the Coordinator, or its roster node number is wrong |
| this board's roster names no node 1 | your roster is missing the Coordinator's entry |
| this board's Coordinator is X | you and the sender disagree about who the Coordinator is |
| no Coordinator key is recorded here | yours: run `-coord-key` with the key the Coordinator gave you |
| the sending board did not sign it | the Coordinator has no `coord.key`, so its orders go out unsigned |
| the signature did not match the key recorded here | the Coordinator's key changed and you still hold the old one |

## Held packets

A packet whose format this build cannot read is moved to the `held` folder in
your data directory instead of being refused. Refusing would destroy a roster
update, mail, or a returning strike that will be perfectly good once both boards
run the same release.

Every planetary run looks in that folder again and applies whatever it can now
read. Whether that ever happens depends on which side of the upgrade you are
on, and the difference matters:

- **You are behind.** The other board upgraded first, so its packets state a
  format newer than yours. Upgrading releases them: your next planetary run
  reads the folder, finds them readable, and applies the backlog with nobody
  doing anything. Leave the files alone.
- **You are ahead.** You upgraded first, so packets from boards still on the
  old release state a format older than yours. Those are held too, and your
  build will never speak that older format again — so they stay held even after
  the other boards upgrade, and never reach your game on their own.

The second case is the one to plan around, because the cost falls on whoever
upgrades first, which is the opposite of what you would expect. When a release
changes the packet format, the guide for that release says so. Agree a window
with your Coordinator and upgrade close together, so nothing spends long in
flight between two boards that disagree. A Coordinator can
[freeze the league](inter-bbs.md#freezing-the-league-for-an-update) first, so
that nothing is in flight at all.

While a board's packets are held for their format, forces, agents and bid gold
sent to it are not given back by the lost-forces timer: its answer may be among
the held files. The run says so, naming the board (`Lost-forces recovery is
paused for what was sent to …`). The wait resumes once that board's traffic
applies again, and anything still out five times its usual wait after it left
comes home regardless: day 16 at the default setting of 3.

A packet is also held when it was written under rules the league did not agree —
see "Boards playing by different rules" under [For the League
Coordinator](#for-the-league-coordinator). Whatever the reason, **a held packet
is deleted after 14 days**, or after the number of days set by
[`HeldPacketDays`](bbs-cfg.md#heldpacketdays). That is the timer the rest of
this guide means by the held-packet timer. The run that deletes held packets
names each file in its notices and in `planetary.log`.

## Quarantined packets

A file that cannot even be parsed — corrupt JSON, a truncated transfer, or a
foreign file dropped in the wrong directory — is moved to the `bad` folder
in your data directory instead of blocking the rest of the batch. Unlike
`held`, nothing here is expected to become readable later on its own:
planetary runs never look in `bad` again, and a repaired copy has to be
dropped back into your inbound directory by hand.

A file young enough that it might still be mid-transfer — a mailer that
writes straight to the final name rather than a temp-then-rename dance — is
left alone for five minutes before it is ever quarantined, so a run that
happens to land mid-write does not permanently lose a packet that would
have applied cleanly on the next one.

A second file quarantined under the same name (a mailer retrying a bad
transfer, say) is kept as its own numbered copy rather than overwriting the
first. If a neighbor's transport keeps redelivering one broken file
without limit, `bad` stops accepting new copies of it past roughly a
thousand and the planetary run's log says so — clearing the folder of
copies you have already looked at is a sysop task; nothing does it for you.

## Nothing in the log, and still nothing arriving

Then the packet never reached your inbound directory, and the fault is in the
half you own. Three things to check:

- The directory your mailer really writes to has to be the one the game reads:
  `IncomingFileDir` when the game's FTN transport unwraps for it, `GameInbound`
  when your transport drops packets straight in. If it names a different one,
  the game reads an empty directory and reports nothing, because an empty
  inbound is also what a quiet day looks like.
- Your mailer has to be running and linked. "Step 5 — prove the link" in the
  league guide polls each board from the other and reads the result properly;
  a session that connects and transfers nothing is the answer you want.
- If you hand packets to FidoNet, writing the netmail is not sending it. See
  [Optional FTN handoff](inter-bbs.md#optional-ftn-handoff) — a `.msg` still
  sitting in your netmail directory means the game did its part.

The in-game **Travel Times** screen is where players see this first. A planet
whose round trip stops moving is the same fault, seen from the other end.

## Using the FTN transport to see where a packet stopped

When the game's own FTN transport carries the league, it will tell you where in
the chain a packet is sitting. This matters because the game and the transport keep separate
directories on purpose: a packet the game has written is not a packet the mailer
has been given, and neither of those is a packet that has been sent.

### `-ftn-status` changes nothing

```
immortal-barons -ftn-status -data /path/to/data
```

Reach for this first: it reads the spool journals and prints what is unfinished,
for whom, for how long and why, without moving anything. `-league-check` prints
the same report.

Two of its answers decide who acts. An inbound receipt held by a **canonical-name
collision** is waiting on *your* decision and will wait forever without it; one
held **in transit for another board** is waiting on that peer, and names that
peer's last error. An **unreadable journal** is the one line here that is a
fault — nothing will ever retry it.

Read the counts carefully rather than as a backlog: ["What a healthy spool looks
like"](ftn-transport.md#what-a-healthy-spool-looks-like) explains why a growing
number of waiting snapshots is often a working transport with one unreachable
peer.

### Bundles collecting in the transport inbound

`.BRP` files pile up in an `IncomingFileDir` and never reach the game. The
transport has not stalled and its unwrap step is running. It reads those files
and passes over them on every run.

Both `-ftn-status` and the unwrap step say so. `-ftn-status` lists them under
**Unclaimed in the mailer's inbound**, and every `-planetary` or `-maint` run
prints a warning once a file has waited an hour. Anything younger is not reported: a bundle and its envelope can arrive in
either order, and an exchange runs on a schedule, so a file passed over once is
normal.

There are three causes, and the report tells you which one you have.

**The file is in an `IncomingFileDir` itself.** Look at it:

```
unzip -p /path/to/inbound/NNNNCCCC.BRP manifest.json
```

`"delivery": "attach"` is the case. An attach bundle is claimed only alongside
the `.msg` envelope that names it, and the unwrap step waits for that envelope
rather than opening the bundle on its own. If this board's mail system never
leaves a `.msg` file where the game reads them — Mystic tosses netmail into its own
message bases and leaves none — the envelope never appears and the wait never
ends.

The fix is on the sending board, which has to reach this one by `Obox` or `BSO`
instead. A peer with no `Link` line of its own sends `Attach`, so a sending
board with no `Link` lines at all produces exactly this.
[Per-peer links](ftn-transport.md#per-peer-links) has the modes and what each
one asks of the receiver.

**The file is in a directory `bbs.cfg` never names.** A mailer that keeps a
separate inbound for authenticated sessions delivers there instead, and a
board naming only the other one reads nothing from it while both sides report
a clean session. Give `bbs.cfg` an `IncomingFileDir` line for each — see
[Per-peer links](ftn-transport.md#per-peer-links) — and note that adding a
session password can move deliveries from one to the other.

**The file is in a subdirectory of an `IncomingFileDir`.** The report names
the subdirectory. The unwrap step reads each `IncomingFileDir` and nothing
below it, so no later run will take the file however long you wait.

A mailer keeps an unauthenticated session's files apart from the rest, and this
is where they go. Mystic uses `unsecure`. Give that directory its own
`IncomingFileDir` line so it is read from now on, and move the waiting files up
so the next run claims them. Checking the session password for that peer on both
boards stops new deliveries landing there.

### Netmail collecting in the outbound

`.msg` files pile up in `OutgoingNetmailDir` and the mailer never sends them.
Open one in a text editor and read the attachment path near the start of the
file. It must be a full path, such as `d:\sbbs\xtrn\ib\data\att\7PRK0001.BRP`.

A path such as `data\att\7PRK0001.BRP` is the cause. The mailer looks for that
file from its own directory, does not find it, and sends nothing. Older builds
wrote such paths when the game ran with the default `-data`; v0.2.0 and later
always write the full path. On an older build, an `AttachDir` line naming the
full path of the same directory fixes new messages.

Messages already queued keep their old path and are never sent. Remove them,
together with the `.BRP` files they name. They carry scores, rosters and
Travel Times probes that the next run sends again, but also any messages and
attacks queued at the time, which are lost.

### What a run tells you

`-maint`, `-planetary` and `-full` unwrap before the planetary step and hand
off after it. Both halves print warnings to standard error and a summary to
standard output, and both act, so a run is not the command to reach for while
you are still working out what is wrong.

- `Unwrapped N packet(s) from the mailer's inbound.` is the count that should
  be matched by the same run's **Applied**. If packets are unwrapped and the
  planetary step applies none, they were refused, held or quarantined, or they
  are still traveling and wait in `GameInbound` — read the run report and the
  log, above.
- `Queued <packet> for <next hop> (<address>) as <message>` names the file the
  transport handed over and to whom. That is the point where the packet stops
  being the game's problem and starts being your mailer's: if a queue line
  appeared and the far board never heard, the fault is downstream of the game.
- `FTN: N queued; M snapshot(s) still waiting on K peer(s)` is the line worth
  logging. An empty system and a stalled one both queue nothing, and this is the
  only place the difference shows.
- `FTN unwrap skipped` or `FTN handoff skipped` under `-full` means another run
  held the transport lock and was doing that half; nothing is lost.
- A handoff that fails leaves the packets in `GameOutbound` for the next run;
  the world was already saved. The first run to meet that failure ends non-zero
  and runs `OnFault`. Later runs print it with `(unchanged since it was
  reported)` and raise no alarm until it changes or clears and comes back.

A transport error is printed with the setting that fixes it, so the message
is worth reading in full rather than grepping for the first line — a refused
subject length runs past 700 bytes of explanation.

[FTN Transport](ftn-transport.md) has the table of where files accumulate and
what each location means, which is the next step when `-ftn-status` says a peer
is waiting and you need to know on what.

## Finding the board that went quiet

Three reports answer "who has stopped talking to us", built from what packets
have already told this board. None of them changes the game, and each writes a
`.LST` file into the data directory ([Command Reference](command-reference.md)
has the detail):

- `-lastpacket` — when each board was last heard from. A date that has stopped is
  the board to chase.
- `-bbsinfo` — the same, plus the release each board runs, marking any below a
  version the Coordinator requires. This is where a version refusal is confirmed
  from your side.
- `-playerlist` — every realm on every board, with realms that share a caller
  marked and any duplicate-checking lock shown. Coordinator only.

A board missing from these entirely was never heard from at all, which points at
the roster or the routing rather than at that board.

## A board that answers some of the time

A link that delivers, stops for a few days, then delivers again is harder to
read than one that has stopped for good.

**The first two signs of it are a PLAYER's, not a sysop's.** Travel Times is on
the InterPlanetary Operations menu and the returning-strike notices land on a
baron's own recap, so a sysop who does not play sees neither, and a player who
does cannot run any of the commands below. Which half of this section you can
act on depends on which you are; the rest of it is worth reading either way, so
a player knows what to report and a sysop knows what to ask for.

Travel Times marks any board whose last probe came home more than two days ago:

```
Nite Eyes BBS                 40 minutes  (2 days old)
```

The figure is an average of the round trips that finished. It freezes during an
outage rather than climbing, so a stopped link and a fast one print the same
number. The mark is what tells them apart. Only a probe coming home clears it,
so a mark that appears, goes away for a day, then comes back means that board
answered once and went quiet again.

**Game Setup reports only part of this.** Its Transport faults row counts
notices. A board silent for seven days writes one. So does a board whose packets
still arrive while no probe sent to it has come back for three days, which
points at your own outbound. A link that recovers every two or three days
reaches neither. The row gives one count for the whole board; the notice itself,
in the run report and `planetary.log`, names the link.

The probe is a round trip. Your board sends a record, the far board sends it
straight back untouched, and your board times the journey. Four things have to
work — your outbound, their run, their outbound, your inbound — and the mark
says only that one of them did not.

### Narrowing it from your own board

With shell access to your own board you can tell which side the fault is on
without any access to theirs.

- Read the timestamps in your own data directory. `TravelSeen` is when each
  board's probe last came home, to the second, which is what the mark rounds to
  whole days:

  ```
  jq '{TravelSeen, TravelTimes}' world.json
  ```

- Run `-lastpacket` for when each board was last heard from at all.

Those two answer different questions, and the pair is what localizes the fault:

| Heard from | Travel Times | Where the fault is |
| --- | --- | --- |
| recently | stale | your outbound to them, or their run is not processing what you send |
| stale | stale | nothing is coming back: their run, their outbound, or your inbound |

Two patterns settle it without waiting for a reply:

- **Several boards going stale on the same day, and recovering together**, is
  your own board: either its planetary run is not happening or its outbound is
  not moving. A probe goes out on every run, so none can come home while
  nothing leaves.
- **A board that reads `No Data` and never changes** is not being probed at all.
  Check it is on the roster and routable; an unroutable board is skipped on
  every run rather than measured and found slow.

A strike is the same signal on the same link, and it reaches the baron who sent
it rather than the sysop. One sent to that board and never heard about turns up
on that baron's recap opening `No word came back from <board>.`, with the rest
of the line saying what came home — the agents, the force sent against a realm,
the gold from a bid, a trade deal's goods. That is the lost-forces timer giving back what it can, and
the lines date the outage as well as confirming it. A player seeing a run of
them against one board has found the same fault from the other end, and it is
worth passing on.

### What a second board's screen tells you

Travel Times on another board settles it, and any player there can read it —
this one does not need a sysop. Ask for the same row.

- **Stale on both** — that board is answering nobody, so the fault is its own
  run or its own transport, and the next section is for its sysop.
- **Stale on yours, clear on theirs** — that board is answering. The fault is
  the path between it and you.

The second case is the one to look for, because from your own board the two look
identical. A board answering its neighbors while your probes go unanswered
points at the route rather than at the board, so check that your roster places
it the same way the other board's roster does.

### If the board is yours

The mark on someone else's screen says your board stopped answering for a while.
Work down the path a packet takes:

- **Is the planetary run happening?** `planetary.log` cannot tell you: the game
  writes it only when a run has something to report, so a healthy board's runs
  leave nothing there, and `packets.log` gets a line only when a run moves a
  packet. Check the scheduled script's own log instead (see
  [Scheduling it safely](ftn-transport.md#scheduling-it-safely)). A run leaves a line each
  time; a gap in that log is a gap in the service, and the usual cause is a
  scheduler that stopped rather than the game.
- **Is anything waiting in the inbound directory?** Packets sitting unread mean
  the run is not reaching them, or is failing before it gets that far.
- **Is anything stuck in the outbound directory?** Packets written and never
  collected mean the game is fine and the mailer is not moving them.
- **Does the mailer log show the transfers?** With the FTN transport, the
  `ftn  out` lines in `packets.log` name each attachment to look for.

A run that happens but finds nothing to do still answers probes, so a board that
is quiet on someone's screen while its own log looks healthy points at the
transport on either side of the game rather than at the game.

## For the League Coordinator

Everything above applies to the Coordinator's own board too. These are the
problems that are only yours.

**Your orders are being refused.** The refusing board's log says which of the
seven checks failed, so the first move is to ask for that line rather than to
guess; the table under [Refused packets](#refused-packets) says whose fix each
one is. The common one in a young league is a board that never
ran `-coord-key`.

**Check the routing before you wonder why nothing arrives.** `-league-routes`
prints which board each planet's packets are handed to and the directory they
are written in. Run it on any board after sending a new roster. A roster with no
`HOST` lines is a legitimate setup — every board links to every other, and one
unaddressed broadcast file is written that your transport has to copy to
everybody — but it is not what a routed league looks like, and the command says
which of the two you have.

**A circle destroys packets.** When a `HOST` line points back the way a packet
came, the packet is passed between boards 25 times and then destroyed, with a
log line on whichever board finally gave up. `-league-routes` on each board is
how the loop is found.

**Your roster is the league's roster.** It travels with your orders, and a
member board applies it under the same check as the ruleset. A board that never
accepted your key never accepted your roster either, so it is still routing by
whatever it had — which is a slow, quiet failure rather than an error anyone
sees.

**A league reset.** `-league-reset <YYYY-MM-DD>` resets your board and sends a signed
order for the others to reset on their next `-planetary` run. A board that
refuses your orders will not reset, and will then be a board playing a different
game from everyone else. A member with `AcceptLeagueScripts` off refuses an
order whose mods carry scripts, and its `-planetary` run prints the reason and
records it in `planetary.log`.
Confirm with `-bbsinfo` that every board is being heard from *before* you send
it.

**Boards playing by different rules.** Your ruleset goes out on every
`-planetary` run of yours, so a board that was down for one broadcast is brought
into line on the next exchange. What that cannot catch is a sysop editing
`config.json` after adopting it: `BBSINFO.LST` marks such a board "other rules",
and marks your own board on a line under the table when its rules are not the
ones you last sent.

Its packets are also **held**, not applied — a board playing its own
turns-per-day or attack limits would otherwise feed that into everyone else's
game. Each packet states the rules it was written under, so the ones sent while
it was off never apply, whatever it does afterward; they expire on the ordinary
held-packet timer. Its traffic flows again as soon as it takes your ruleset, and it
is told so by a bounce naming the reason — it cannot see your held directory.
Once your board accepts new traffic from it stating your rules (a bounce
counts), the bounces and notices stop, and its old packets wait out the timer
quietly.

When the board has your settings but plays other mods, the bounce and your log
say so instead. Your ruleset does not carry mods. Your board sends the league's
mods to a board whose packets it holds, so look at the reason that board gives
in its own `planetary.log`. The usual one is a mod with scripts on a board
without [`AcceptLeagueScripts Yes`](bbs-cfg.md#acceptleaguescripts). See
[Mods](mods.md#in-a-league).

Changing the rules yourself costs nothing either way. Boards adopt on their own
next run, so for a day the ones that have adopted look divergent to the ones that
have not; those packets state the rules that are about to be the league's and go
through as soon as the receiving board catches up. Packets already in flight
under the old rules keep applying for a week after the change. Packets from the
Coordinator are never held this way, since the ruleset that heals a board travels
in them.

**Version floors.** If you require a minimum release, a board below it has every
packet refused, and its sysop sees only that their packets bounce. `BBSINFO.LST`
marks those boards; tell them what the floor is rather than letting them work it
out from refusals.

## When two boards disagree about what happened

A trade bid, a land claim, or a group attack that both sides remember
differently is a question about ordering, not about transport. When more than
one board's packets arrive in the same run, the log records the order the
contested batch applied in. That line is the answer, and it is on the board
where the two packets met — which is not necessarily either of the boards
arguing.

`-detailed` on the next run shows the same thing as it happens.
