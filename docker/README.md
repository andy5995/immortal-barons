# Integration rig

A Docker image that runs Immortal Barons leagues over real transports, so the
FTN and nova code is exercised by real mailers and not only by the in-process
harness (`internal/leaguetest`). Each run generates its boards in a temporary
directory inside the container; the image holds no keys or game data.

The image holds only the tools ([binkd](https://github.com/pgul/binkd),
[Synchronet](https://www.synchro.net/) for its BinkIT mailer, taken prebuilt
from a pinned [image](https://github.com/dgcosenza/synchronet-docker),
[nova-hub](https://github.com/lime-red/nova-hub) and
[nova-client](https://github.com/lime-red/nova-client)). The rig scripts, the
game is NOT in it: they are mounted from `docker/rig` and
`docker/bin`, so the rig always runs your checkout. Needs Go, Docker and the Compose plugin. From this
directory:

    rig/build-bins.sh                              # again after changing Go code
    docker compose run --rm rig                    # the binkd rig
    RIG_TRANSPORT=nova docker compose run --rm rig
    RIG_TRANSPORT=all docker compose run --rm rig  # every run below

`docker compose build` builds the image from this checkout; without a build it
pulls `ghcr.io/andy5995/immortal-barons-rig:latest`. CI tags the image
`docker-<hash>` of `docker/Dockerfile`, and every run uses the tag for its own
checkout, building it if it is not published; trunk also publishes it as
`:latest`. The image is amd64 only. Settings are in
`env.example`; copy it to `.env` to change them. The rig exits non-zero on any
failure and gives up after `RIG_BINKD_LIMIT` / `RIG_NOVA_LIMIT` seconds.

## What each rig proves

**binkd** (about 7 seconds). Three boards, each with its own data directory and
its own binkd, in a star: node 1 is the Coordinator and hosts nodes 2 and 3.
IB's FTN transport hands bundles to binkd through BSO outbound (`Link N BSO`),
binkd carries them over localhost, and the receiver's `-maint` unwraps them.
Days 0 to 2 settle the league, then five operations go out and days run until
all are home, usually day 5:

- a Normal Attack from node 1 on node 3, and one from node 2 on node 3 relayed
  through node 1;
- a Normal Attack the other way, node 3 on node 1;
- a group strike from node 1 on node 2, led by one realm with a second joining;
- a Send Spy from node 3 on node 2, relayed.

It passes when every binkd both sent and received, every board's `-lastpacket`
shows a packet from each other board, every board passes `-league-check` at the
end, and every operation came home with its own report rather than by the
lost-forces timer.

**binkd-lossy**. The negative control: the same run with every file queued for
node 3 removed after the strikes launch. It must fail, and because the forces
came home by the timer. If it passes, the check above cannot fail.

**binkd-resend**. The same run with what node 3 sends on the three polls after
the strikes launch removed, which takes both strikes' results. Node 3 must learn
of the loss from the other boards' receipts and send the results again: it
passes on the binkd checks, plus at least one file removed and a "sent again"
line in node 3's `packets.log`.

**binkd-ledger**. The binkd run with node 3's packet ledger deleted a day after
the strikes launch, then a new strike from node 1 on node 3. Node 3 must restart
its packet numbers where the others still accept them: it passes on the binkd
checks, plus that strike's report, plus a "packet numbers restart" line in node
3's `planetary.log`.

**binkd-restore**. The same, but node 3's world and ledger are put back
together from a copy taken at the launch, as from a backup. The strike that
follows must still come home with its report, and node 3 must say in
`planetary.log` that its numbers restart. The strikes on node 3 from before
the restore are not checked, since the restore threw away their side of them.

**binkd-dup**. The binkd run with every file the mailers deliver after the
strikes launch delivered a second time on the next poll. It passes on the same
checks, plus: node 3 logged both strike packets as "already seen" the second
time, and each operation has exactly one report.

**binkd-reorder**. The binkd run with every other poll's deliveries held back
two polls, so they arrive after files that left after them. The lost-forces
timer is set to 10 days, since a relayed strike crosses four delayed hops and
this run is about order rather than the timer. Same checks as binkd-dup, less
the duplicates.

**binkd-late**. A result that comes after the lost-forces timer (#392, #436).
Two realms on node 1 strike a small realm on node 3, and the files that reach
node 1 are then held until the timer sends the forces home. While they are held,
one of the two realms is removed and its caller founds a new one. The files are
then delivered. It passes when the realm that stayed gets the land and one
report, with no second army, and the new realm gets nothing of the old one's.

**binkd-travel**. A minimum travel time (#110). The league's is an
hour, so each packet waits half of one. The clock moves a day at a time and each
day has two exchanges seconds apart, so a packet read on the day it was sent
must wait for the next day. Node 2's strike on node 3 is left out. It passes on
the binkd checks, plus: every board reported packets still traveling, and the
strike on node 3 came home a day later than it does with no minimum.

**gooie**. The Incoming view's intelligence (#6, #405), with no strikes: node 2
posts a SpyGuy on node 1, which builds a Gooie Kablooie aimed at node 2. Node 2
must hold a report with no hour while it is being paid for, one with a launch
hour once funded, and none the moment the weapon is scrapped while the watcher
is posted. A second weapon is then begun, the watcher is allowed to lapse on
both planets, and the weapon is scrapped unseen: node 2 must still hold its
report, since a report with no hour stays five days once nobody watches. A new
watcher's complete snapshot must then clear it. Every report must carry the date it was received. Take
the snapshot out (`ExportThreatSnapshots`) and the run fails at that last step.

**barons** (about 6 seconds). A league the computer plays (#429). After the
league settles, each board gets two test barons, which act against the other
planets every turn after the day's first: individual and group attacks, all nine
terrorist ops, all seven bombing and missile operations, trade bids, trade deals,
messages and SpyGuys. They take these by rotation, not by chance, for seven days.
Each board also gets one small realm that cannot hold off an attack, and local
attacks are off, so only another planet takes it. It passes when:

- every strike, bid and deal was answered, or left too recently to have been, and
  none ended by the lost-forces timer
- every attack type, group attack form, terrorist op and Special Operation crossed,
  and every board received a message and a SpyGuy
- a bid was filled, an attack took land, and a baron placed land it had won
- node 1 put board 3's small realm under protection for two days
  (`-league-protect`) with actions on their way to it: the board's answer
  reached node 1, the protection ended by itself, and something sent at the
  realm came home with its gold. The answer to an order that changes nothing
  reached node 1 too
- the binkd, `-lastpacket` and `-league-check` checks hold

World seeds differ from run to run. A Gooie Kablooie
is left to the gooie run. What each baron decided is in its board's
`ai-trace.log`. `RIG_DROP=1` loses node 3's files partway, and the run must then
fail by the timer.

**barons-mods**. The barons run, whose Coordinator changes the league's mods
twice with `-league-mods`: a mod on the first day of play, then a new version of
it and a second mod on the fourth, with packets in transit both times. The first
mod's missiles capture regions and cost the realm that fires them (#422, #425).
It passes on the barons checks, plus:

- every board ends on the new version of both mods
- no board held a packet over the change
- a missile brought captured regions home, and one cost the realm that fired it

**sbbs**. The binkd run with node 3 on Synchronet instead of binkd: a
services-only `sbbs` runs BinkIT's binkp listener and BinkIT makes node 3's
calls. Node 3's game writes straight to BinkIT's BSO outbound, the setup
`docs/inter-bbs.md` gives a Synchronet sysop. Node 3 is polled first, so BinkIT
sends its own queue rather than handing it to node 1's call. It passes on the
same checks, with check 1 read from BinkIT's `binkstats.ini` and also requiring
a call BinkIT placed itself.

**nova**. The same three-board league run by nova-hub and nova-client, pinned to
upstream commits in the Dockerfile. The hub holds node 1; the clients upload and
download over HTTP. The hub's game is a relay, as nova makes it for every IB
league: it carries the league's packets and holds no realms. It passes on the
same checks as binkd, plus the hub's roster line reading `1 RELAY` and a
strike from one member to another, through the hub.

## Working on it

The scripts are in `rig/`. They found realms, launch strikes and read the
result through the game's development hooks `IB_RIG_REALM`, `IB_RIG_ATTACK`,
`IB_RIG_STATUS` and the rest (`cmd/immortal-barons/righooks.go`), because the
game has no other non-interactive way to do it. A failed run leaves its directory
in `/tmp` inside the container; set `RIG_OUTPUT_DIR` to a host path to read it.
A script change takes effect on the next run; rebuild the binaries with
`rig/build-bins.sh` after changing Go code, and the image only after changing
the `Dockerfile`. A run needs both mounts, `rig/` at `/ib/rig` and the
binaries at `/ib/bin`; the rig fails at once, naming the path, when the
binaries are missing.

CI runs the rigs in `.github/workflows/rig.yml`, which builds the binaries on
every relevant change and mounts them into the image. The image is published
only by `.github/workflows/rig-image.yml`, on a trunk push that changes the
`Dockerfile` or `rig/image-tag.sh`; `rig/image-tag.sh` names the tag both workflows use.

### Bumping the pins

The Dockerfile pins nova-hub and nova-client to commits and Synchronet to an
image digest. Move a pin on purpose, in its own commit, then run the rig it
serves:

- **nova:** take both projects' upstream `main`, update `NOVA_HUB_SHA`,
  `NOVA_CLIENT_SHA` and the date beside them, and run the nova rig. `nova.sh`
  seeds the hub from its own models, so a hub change can need a `nova.sh`
  change too.
- **Synchronet:** take a new digest from `ghcr.io/dgcosenza/synchronet`, and
  check that GitHub built it from that project's repository:

      gh attestation verify oci://ghcr.io/dgcosenza/synchronet@sha256:DIGEST --owner dgcosenza

  Read the Synchronet commit from the image's `org.synchronet.commit` label,
  check it is on [gitlab.synchro.net](https://gitlab.synchro.net/main/sbbs),
  update the version, commit and date beside the pin, and run `rig sbbs`.

The hub's `requirements.txt` pins `sr-harness` from a private git server, so the
Dockerfile removes that line. The hub imports it only for DOS games.
