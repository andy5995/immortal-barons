---
name: ib-nova
description: Use when running an Immortal Barons league through nova-hub and nova-client — the rig's nova run, a local hub-and-members league, a packet the hub refuses or never delivers, the hub's own game as node 1, bumping the pinned nova commits, or reading nova-hub/nova-client source to answer an IB question.
---

# IB on nova-hub and nova-client

[nova-hub](https://github.com/lime-red/nova-hub) and
[nova-client](https://github.com/lime-red/nova-client) are lime-red's projects:
a hub that relays inter-BBS packets over HTTP, and the client each member board
runs. They carry BRE, Falcon's Eye and IB leagues. IB support is on their
`main` branches. IB itself needs nothing nova-specific: its packet names carry
the routing.

## Sources

Andy's clones are `~/src/nova-hub` and `~/src/nova-client`. In each one,
`origin` is his fork and `upstream` is lime-red's repository. Fetch `upstream`
before reading, because the clones fall behind. When the question is about a
rig run, read at the pinned commit instead
(`git -C ~/src/nova-hub show <NOVA_HUB_SHA>:<path>`, with the sha from
`docker/Dockerfile`): the pin can lag well behind `main`.

Read these before guessing how the hub treats IB:

- `backend/services/providers/immortal_barons.py` in the hub. Its docstring
  is the design: the hub as node 1, routing, broadcasts, names, the
  nodelist, and where `coord.pub` comes from.
- `backend/services/ib_hub_game.py` in the hub: what the hub's console reads
  from its own game's data directory, including its copy of the held-packet
  reasons (`store.holdReason`).
- The client's `README.md`, "Joining a league: start from a fresh install" and
  "Packet naming".

A defect found in either project belongs to lime-red's tracker, not IB's. Ask
Andy where it goes, as for any finding.

## How a league runs

- **The hub is node 1, the League Coordinator.** Its own copy of IB runs
  `-maint` in `<[games] root>/I<league>`, found through a `league_games` row.
  Nobody plays on it. It holds `coord.key` and signs the rules, the roster and
  resets.
- **The hub routes and the game never does.** The roster has no HOST lines, so
  each board writes a packet once, for its final destination. A destination of
  0 is a broadcast, which the hub copies to every board except the sender. The
  hub's own game gets only packets for node 1 and broadcasts.
- **A member's `bbs_index` must equal its IB node number.** The hub refuses
  an upload whose source number does not match the uploader. A wrong
  destination is not refused: the packet sits on the hub, uncollected.
- **A member has no roster until its first sync.** Until then, its game writes
  packets without a node number, which the hub refuses. The client installs
  `IBNODES.<league>` as `ibnodes.dat`, and the Coordinator's key as `coord.pub`,
  only when the file is missing. So a game folder copied from another league
  keeps that league's files and never joins this one. The fix is the client
  README's "Joining a league: start from a fresh install".
- **A sync uploads, downloads, then runs the game.** What the game writes
  leaves on the NEXT sync. The hub runs its own game a few seconds after an
  upload.
- **The members' first packets are held, and stay held.** They were written
  under the rules the member had before the Coordinator's ruleset reached it,
  so they never apply; they expire on `HeldPacketDays`. Packets written after
  that apply. `-maint` exits 1 while it reports a hold, and the hub logs that
  as a failed processing run; its packets still go out. That is IB working.

## Running one

**The rig, for a pass/fail answer:** `nova` mode
(`RIG_TRANSPORT=nova docker compose run --rm rig`, or `rig nova` in the image).
`docker/rig/nova.sh` sets up the hub, seeds the league from Python against the
hub's own models, and runs rounds until both strikes come home by result. Its
nova commits are pinned in `docker/Dockerfile` (`NOVA_HUB_SHA`,
`NOVA_CLIENT_SHA`). Bumping them changes the image tag, so CI rebuilds the image,
and since the seeding uses the hub's models, `nova.sh` may need updating too.

**Against a local nova checkout, with no image rebuild:** mount the clones
over the copies baked into the image, and mount a host directory at `/tmp` to
keep the run's files.

```
cd docker && docker run --rm --init -v "$PWD/bin:/ib/bin:ro" -v "$PWD/rig:/ib/rig:ro" -v ~/src/nova-hub:/opt/nova-hub:ro -v ~/src/nova-client:/opt/nova-client:ro -v /some/dir:/tmp <rig image> nova
```

`docker/rig/image-tag.sh` prints the image's tag.

This passed on 2026-12-08 with hub `ae46d0e` and client `d47f07f`, both newer
than the pins. It runs in the image's venvs, so a branch that needs a Python
package they lack would fail.

The rig keeps the real clock (no `IB_CLOCK_OFFSET`): a strike resolves within
a few rounds, without the date changing.

## Testing a change to nova itself

Two scripts exist only on Andy's machine, in
`~/.claude/projects/-home-andy-src-andy5995-immortal-barons/scripts/`. Neither
writes into the checkout: the hub script copies the tree itself, and the Pester
script's header gives the copy step to run first.

- `nova-hub-test.sh [repo-dir] [pytest args]` runs the hub's pytest suite in a
  throwaway `python:3.12` container, the version its CI uses.
- `nova-client-pester.sh` runs the client's PowerShell Pester suite in
  Microsoft's pwsh image, since pwsh is not installed on the host. Its header
  has the `docker run` line. PSScriptAnalyzer is pinned to 1.22.0, because newer
  versions refused the image's pwsh when the script was written; the image tag
  is `latest`, so recheck the pin if installing it fails. Without
  PSScriptAnalyzer the PowerShell 5.1 compatibility test is skipped.
