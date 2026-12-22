---
name: ib-rig
description: Use when running, debugging or extending the Docker integration rig (docker/, docker/rig/) — a rig run that fails, a new run or check, the IB_RIG_* hooks, the Synchronet/BinkIT node, the rig image, or tracing one packet across three boards' logs. Also when a CI "rig" job fails.
---

# The integration rig

`docker/README.md` says what each run proves and how to start it; read it
first. This guide is for working ON the rig: reading a run, adding to it, and
the traps that each cost a debugging round. The `ib-nova` guide covers the
`nova` run, including running it against local nova-hub and nova-client
clones.

## Running it from a checkout

```
docker/rig/build-bins.sh                       # after any Go change
nice -n 19 ionice -c 3 docker build --load -f docker/Dockerfile -t ib-rig-local:dev . > /tmp/ib-rig-build.log 2>&1
cd docker && docker run --rm --init -v "$PWD/bin:/ib/bin:ro" -v "$PWD/rig:/ib/rig:ro" -v /some/dir:/tmp ib-rig-local:dev binkd
```

- The scripts and the game are mounted, not baked in, so a script edit needs
  no rebuild. The image changes only with `docker/Dockerfile`, and its tag is a
  hash of that file: even a comment edit makes CI rebuild it.
- Mount a host directory at `/tmp` to keep a run's files. Without it a failed
  run's evidence dies with the container.
- `rig all` runs everything in ONE container; CI runs each in its own. A
  failure only `all` shows is state carried between runs (see TIME_WAIT below).

## Reading a run

`/tmp/ib-rig-binkd.XXXXXX/b1..b3` is one board each:

| File | What it answers |
| --- | --- |
| `data/packets.log` | every packet in and out, its payload kinds (`(1 attacks, 1 time checks)`) and its fate (`applied`, `deleted: already seen`, held) |
| `binkd.log` | what binkd sent and received (`sent:` / `rcvd:` lines) |
| `maint.log` | the game's `-maint` output per day |
| `sbbs.log`, `sbbs/data/binkstats.ini` | the Synchronet node: listener log, and BinkIT's per-link totals |

To follow one packet: its game name is `L<league>-<from>-<seq>-<to>.brp`;
`packets.log` on the sender pairs it with the bundle name binkd carries
(`ftn out GNJD0028.BRP ... : L777-1-...-3.brp`); grep that bundle name in both
boards' `binkd.log`; then look for the game name in the receiver's
`packets.log`. A packet sent and never applied is in one of those gaps.

A realm's view comes from the game itself:
`IB_CLOCK_OFFSET=<last day*24>h IB_RIG_STATUS=alice bin/immortal-barons -data .../b1/data`.
The offset is required: the clock guard refuses a world last saved under a
larger shift.

## The hooks

The `IB_RIG_*` variables (listed in `cmd/immortal-barons/righooks.go`, usage in
the `ib-testing` guide). They found realms and launch operations through the same World calls
the menus end in. Prefer a new hook over driving menus, and a deterministic
launch over anything random: the rig names each operation and checks it.

The `barons` run is the exception: the computer picks what to send, so it checks
that every ID a board gave out is accounted for (`check_traffic`). A new
interplanetary action belongs in `aiLeagueOps` (`internal/game/ai_league.go`) and
in that check's list of variants.

## Writing a check

- **How a strike ended comes from the record, not the text.** `IB_RIG_STATUS`
  prints `ends` (`World.StrikeEnds`: by result or by the timer) and
  `expect_returned` reads that. Event text is only for counting reports, where
  a duplicate applied twice shows as two.
- **A check on a random outcome must hold for every roll.** A spy is caught
  some runs and gets through on others; the spy check matches the target's
  board ("on Bravo BBS"), which every terror report carries, not the success
  text. It failed an `all` run before that.
- **Match a report, not a mention.** `"Normal Attack"` also matches the
  defender's `Invasion From ... (Normal Attack)` on a realm that was hit as well
  as hitting. Match `"Normal Attack Results"` / `"Group Attack Results"`.
- **A run that changes delivery must prove it changed something.** The dup and
  reorder runs fail when they moved no files, and the dup run also requires the
  receiver to log the copies `deleted: already seen`; otherwise a mangle that
  touched nothing passes as green as one that worked.
- **Break each new check once** before trusting it: rerun with the condition
  undone (the old poll order, no mangling) and watch it fail for the reason it
  names. `binkd-lossy` is that standing for the whole rig.
- **A run that throws state away must say which checks it voids.** Losing
  packets on purpose (`RIG_DROP=results`) or putting a board back from a copy
  (`RIG_LOSE=restore`) leaves some operations free to end either way; list them
  in `skipped_op` (by launching board and target board) instead of loosening
  `expect_returned`. Then add an operation launched AFTER the loss and check
  that one strictly. `expect_returned` fails on any timer end for that target,
  not only the last, so a stray earlier one cannot hide behind a later result.
- **Every realm on a planet hears of a neighbor's strike** (`ibbs_bystander.go`),
  so a target's name in a realm's events does not make the strike that realm's.
- **A broken build must have been built.** When proving a check with an altered
  copy of the game, confirm the build succeeded: a failed one leaves the old
  binary in place, and the run passes for that reason.
- **Timing runs are not order runs.** The lost-forces timer is 3 days and a
  relayed strike crosses four hops; a run that delays hops must lengthen it
  (`RIG_LOST_FORCES_DAYS`) or the timer, not the delivery order, decides it.

## Synchronet node (`rig sbbs`)

- Runs services only: `sbbs s! nd ne <ctrl>`, with `SBBSCTRL` set per board.
  The host shell may export `SBBSCTRL` for a live board; never inherit it.
- `sbbsecho.ini` needs `[domain:iblocal] Zones=99` and `@iblocal` link
  addresses, or BinkIT looks the links up in DNS.
- **BinkIT run by `jsexec` logs nowhere the rig can read.** Count from
  `sbbs/data/binkstats.ini` (`[totals: ...]`, `[callout success: ...]`,
  `[inbound success: ...]`).
- **Poll node 3 first.** binkp sends both ways in one session, so node 1's call
  collects node 3's queue and BinkIT never places a call; the check requires a
  `[callout success:` section.
- **TIME_WAIT.** Earlier runs in the same container leave connections to their
  ports in TIME_WAIT. binkd binds through that; sbbs does not, and its retries
  give up first. The sbbs run uses its own port base, set inside `binkd_rig`:
  `binkd.sh` is sourced before any `RIG_*` variable is set, so a per-run choice
  made at file scope never takes effect.
- **Building it:** its makefile is not safe in parallel from clean. The
  Dockerfile builds `gitinfo`, `js` and `cl` first, each in its own step, and
  the JS engine's configure needs `zip`.
