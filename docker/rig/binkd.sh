# The binkd rig: three IB boards, three real binkd mailers, BSO outbound.
# Sourced by `rig`; expects lib.sh.
#
#   node 1  Alpha BBS    League Coordinator, hosts 2 and 3 (a star)
#   node 2  Bravo BBS    member
#   node 3  Charlie BBS  member
#
# Each board has its own data directory and its own binkd (server on
# 127.0.0.1:2455N, plus a polling client run between maintenance passes).
# Packets leave a board through IB's FTN transport (`Link N BSO`), binkd carries
# the bundles, and the receiving board's -maint unwraps them from
# IncomingFileDir. Nothing here moves a packet by hand.

# RIG_SBBS=1 swaps node 3's binkd for Synchronet: a services-only sbbs runs
# BinkIT's binkp listener, and BinkIT (through jsexec) makes its calls. IB on
# node 3 writes straight to BinkIT's BSO outbound, as docs/inter-bbs.md tells a
# Synchronet sysop to, so nodes 1 and 2 (binkd) exchange with BinkIT.
SBBS=/opt/sbbs
sbbs_node() { [ -n "${RIG_SBBS:-}" ] && (($1 == 2)); }
# BinkIT's per-link totals, data/binkstats.ini (written by exec/binkit.js).
# Check 1 reads them rather than log lines: under jsexec BinkIT's calls log
# nowhere the rig can read. A renamed key fails the check loudly.
binkit_stat() { # DIR KEY -> the sum of KEY across every [totals: ...] section
	awk -F' = ' -v k="$2" '/^\[/ { t = /^\[totals:/ } t && $1 ~ "^[ \t]*" k "$" { n += $2 } END { print n + 0 }' "$1/sbbs/data/binkstats.ini"
}

BINKD_DAYS=${BINKD_DAYS:-4}
BARON_DAYS=${BARON_DAYS:-7} # days the barons run plays (rig barons)
BINKD_BASE_PORT=24550
NAMES=("Alpha BBS" "Bravo BBS" "Charlie BBS")

binkd_conf() { # INDEX(0-based)
	local i=$1 d=${BOARD_DIR[$1]} n j
	{
		echo "domain iblocal $d/out 99"
		echo "address 99:1/$((i + 1))@iblocal"
		echo "sysname \"${NAMES[i]}\""
		echo "sysop Rig"
		echo "location Docker"
		echo "nodeinfo 115200,TCP,BINKP"
		echo "iport $((BINKD_BASE_PORT + i + 1))"
		echo "inbound $d/in"
		echo "inbound-nonsecure $d/in-ns"
		echo "temp-inbound $d/tmp"
		echo "log $d/binkd.log"
		echo "loglevel 4"
		echo "conlog 0"
		echo "pid-file $d/binkd.pid"
		echo "call-delay 1"
		echo "rescan-delay 1"
		echo "minfree 0"
		echo "minfree-nonsecure 0"
		echo "try 1"
		for ((j = 0; j < ${#BOARD_DIR[@]}; j++)); do
			((j == i)) && continue
			echo "node 99:1/$((j + 1))@iblocal 127.0.0.1:$((BINKD_BASE_PORT + j + 1)) rigsecret"
		done
	} >"$d/binkd.conf"
}

# sbbs_conf INDEX  -- a Synchronet board in $d/sbbs: the image's stock ctrl/
# and text/, its own node folders, and only what BinkIT reads changed: the
# FTN address, the binkp port, and sbbsecho.ini's folders and links. Zone 99
# must be declared as a domain or BinkIT cannot match its links' addresses.
sbbs_conf() {
	local i=$1 d=${BOARD_DIR[$1]} s n j
	s=$d/sbbs
	mkdir -p "$s"/{data,temp,mods}
	cp -r "$SBBS/ctrl" "$s/ctrl"
	ln -s "$SBBS/exec" "$s/exec"
	ln -s "$SBBS/text" "$s/text"
	for n in 1 2 3 4; do
		mkdir -p "$s/node$n"
		cp "$SBBS/node1/node.ini" "$s/node$n/"
	done
	sed -i "s|^\(\s*addr_list=\).*|\199:1/$((i + 1))@iblocal|" "$s/ctrl/msgs.ini"
	grep -q "addr_list=99:1/$((i + 1))@iblocal" "$s/ctrl/msgs.ini" || die "could not set node $((i + 1))'s FTN address in msgs.ini"
	printf '[BINKP]\nEnabled=true\nPort=%d\nCommand=binkit.js\n' $((BINKD_BASE_PORT + i + 1)) >"$s/ctrl/services.ini"
	{
		printf 'Inbound=%s\nSecureInbound=%s\nOutbound=%s\nBinkleyStyleOutbound=true\n' "$d/in-ns" "$d/in" "$d/out"
		printf '[domain:iblocal]\nZones=99\n[BinkP]\nSysop=Rig\n'
		for ((j = 0; j < ${#BOARD_DIR[@]}; j++)); do
			((j == i)) && continue
			printf '[node:99:1/%d@iblocal]\nSessionPwd=rigsecret\nBinkpHost=127.0.0.1\nBinkpPort=%d\n' \
				$((j + 1)) $((BINKD_BASE_PORT + j + 1))
		done
	} >"$s/ctrl/sbbsecho.ini"
}

# Members link only to the Coordinator; the Coordinator links to everyone.
board_links() { # INDEX -> bbs.cfg lines
	local i=$1 j
	if ((i == 0)); then
		for ((j = 1; j < ${#BOARD_DIR[@]}; j++)); do
			echo "Link $((j + 1)) BSO ${BOARD_DIR[0]}/out Normal"
		done
	else
		echo "Link 1 BSO ${BOARD_DIR[i]}/out Normal"
	fi
}

maint_all() { # DAY
	local day=$1 i d
	((day > 0)) && RIG_OFFSET=$((day * 24))h
	for ((i = 0; i < ${#BOARD_DIR[@]}; i++)); do
		d=${BOARD_DIR[i]}
		(
			((day > 0)) && export IB_CLOCK_OFFSET=$((day * 24))h
			[ "${RIG_SCENARIO:-}" = barons ] && export IB_AI_TRACE=$d/ai-trace.log
			timeout 60 "$IB" -maint -data "${BOARD_DATA[i]}" -detailed
		) >>"$d/maint.log" 2>&1 && continue
		# -maint exits 1 to alarm the sysop about a new fault. A run that loses
		# or holds packets on purpose raises one for them, which is expected.
		[ -n "${RIG_DROP:-}${HOLDING:-}" ] && tail -1 "$d/maint.log" | grep -qE '^immortal-barons -maint: .*(never confirmed as arrived|never arrived, even sent)' && continue
		die "board $((i + 1)) -maint failed (day $day); see $d/maint.log: $(tail -5 "$d/maint.log")"
	done
}

# RIG_DROP=1 (the negative control) removes everything queued for node 3 once
# the strikes are launched, as a mailer losing the files in transit would.
# RIG_DROP=results instead removes what node 3 queues for node 1 on the three
# polls after the launch, which carry both strikes' results (node 2's strike is
# relayed, so its result is written a pass later). Only results are sent again
# (#393), so the resends are what bring them home. DROPPED counts the files.
DROPPING=0
# skipped_op BOARD -- true for an operation launched from BOARD (0-based) that
# this run leaves out. RIG_DROP=results removes what node 3 sends node 1, and a
# lost strike is not resent (#393), so node 3's own strikes would end by the
# timer however the resends behave.
#
# RIG_LOSE=restore puts node 3's world and ledger back to a copy taken at
# launch, so whatever it applied and answered in between is gone from its side;
# the strikes on it from nodes 1 and 2 may end either way, and are not checked.
#
# RIG_MIN_TRAVEL leaves out node 2's strike on node 3: both strikes on Carthage
# would land in one run, before its own win brings land home, and could take
# every region it has. Carthage's spy on Brigantia still crosses the relay.
skipped_op() { # BOARD TARGET_BOARD
	[ -n "${RIG_MIN_TRAVEL:-}" ] && (($1 == 1)) && return 0
	[ "${RIG_DROP:-}" = results ] && (($1 == 2)) && return 0
	[ "${RIG_LOSE:-}" = restore ] && (($1 != 2)) && [ "$2" = "Charlie BBS" ]
}
DROPPED=0
# RIG_MANGLE=dup or reorder changes what the mailers delivered, once the strikes
# are launched, before any board reads it:
#   dup      every file arrives a second time, on the next poll
#   reorder  every other poll's files are held back two polls, so they arrive
#            after the files that left after them
# MANGLED counts the files moved, so a run that touched nothing fails.
MANGLING=0
MANGLED=0
POLL=0
# release FILE DIR -- put a held file back in DIR; a newer file of the same name
# there would be overwritten, so that fails the run instead.
release() {
	[ -e "$2/${1##*/}" ] && die "a held ${1##*/} would overwrite a newer one in $2"
	mv "$1" "$2/"
}
mangle_inbound() {
	local i d f
	POLL=$((POLL + 1))
	for ((i = 0; i < ${#BOARD_DIR[@]}; i++)); do
		d=${BOARD_DIR[i]}
		mkdir -p "$d/mangle"
		case $RIG_MANGLE in
		dup)
			# Last poll's copies go back in; this poll's arrivals are copied.
			for f in "$d"/mangle/*; do
				[ -e "$f" ] || continue
				release "$f" "$d/in"
				MANGLED=$((MANGLED + 1))
			done
			for f in "$d"/in/* "$d"/in-ns/*; do
				[ -f "$f" ] && ! grep -qxF "$(basename "$f")" "$d/mangle.seen" 2>/dev/null || continue
				basename "$f" >>"$d/mangle.seen"
				cp "$f" "$d/mangle/"
			done
			;;
		reorder)
			# A batch held two polls ago goes in now, behind the batch that
			# passed through in between; then odd polls' arrivals are held.
			# Hold first, release second, so a released batch is not held
			# again on the same poll.
			mkdir -p "$d/mangle/$POLL"
			if ((POLL % 2)); then
				for f in "$d"/in/* "$d"/in-ns/*; do
					[ -f "$f" ] && mv "$f" "$d/mangle/$POLL/" && MANGLED=$((MANGLED + 1))
				done
			fi
			if [ -d "$d/mangle/$((POLL - 2))" ]; then
				for f in "$d/mangle/$((POLL - 2))"/*; do
					[ -e "$f" ] && release "$f" "$d/in"
				done
				rmdir "$d/mangle/$((POLL - 2))"
			fi
			;;
		*) die "RIG_MANGLE must be dup or reorder, not $RIG_MANGLE" ;;
		esac
	done
}
# While HOLDING is set, everything the mailers bring node 1 is put aside before
# its game reads it (the late run). HELD counts the files.
HOLDING=
HELD=0
hold_inbound() {
	local f d=${BOARD_DIR[0]}
	mkdir -p "$d/held"
	for f in "$d"/in/* "$d"/in-ns/*; do
		[ -f "$f" ] && mv "$f" "$d/held/" && HELD=$((HELD + 1))
	done
	return 0
}
poll_all() {
	local i d f
	if ((DROPPING)) && [ "${RIG_DROP:-}" = results ]; then
		for f in "${BOARD_DIR[2]}"/out/00010001.*; do
			[ -e "$f" ] && rm -f "$f" && DROPPED=$((DROPPED + 1))
		done
		DROPPING=$((DROPPING < 3 ? DROPPING + 1 : 0))
	elif ((DROPPING)); then
		for ((i = 0; i < ${#BOARD_DIR[@]}; i++)); do
			rm -f "${BOARD_DIR[i]}"/out/00010003.* 2>/dev/null
		done
	fi
	# Synchronet's node calls first: otherwise node 1's call collects what it
	# has queued, and BinkIT's own outbound sessions are never exercised.
	local order=(0 1 2)
	[ -n "${RIG_SBBS:-}" ] && order=(2 0 1)
	for i in "${order[@]}"; do
		d=${BOARD_DIR[i]}
		if sbbs_node "$i"; then
			SBBSCTRL=$d/sbbs/ctrl timeout 30 "$SBBS/exec/jsexec" -c "$d/sbbs/ctrl" binkit.js >>"$d/binkit-poll.log" 2>&1 ||
				log "  BinkIT poll from board $((i + 1)) exited $? (see $d/binkit-poll.log)"
			continue
		fi
		timeout 30 binkd -p "$d/binkd.conf" >>"$d/binkd-poll.log" 2>&1 ||
			log "  binkd poll from board $((i + 1)) exited $? (see $d/binkd-poll.log)"
	done
	((MANGLING)) && mangle_inbound
	[ -n "$HOLDING" ] && hold_inbound
	return 0
}

# exchange DAY: maintenance on every board, then every binkd calls out. A
# packet written in one pass is read by its receiver in the NEXT pass.
exchange() {
	maint_all "$1"
	poll_all
}

# RIG_LOSE=ledger or restore loses node 3's state once, a day after the
# launch: ledger deletes its packet ledger, restore puts the copy back. Then
# Dacia strikes Carthage, so node 3 must answer with packet numbers the others
# still accept.
lose_state() {
	local d3=${BOARD_DATA[2]}
	case $RIG_LOSE in
	ledger) rm -f "$d3/packet-ledger.json" ;;
	restore) cp "$W/b3-snapshot/world.json" "$W/b3-snapshot/packet-ledger.json" "$d3/" ;;
	*) die "RIG_LOSE must be ledger or restore, not $RIG_LOSE" ;;
	esac
	log "lost node 3's state ($RIG_LOSE); launching Dacia -> Carthage (node 1 to 3)"
	IB_CLOCK_OFFSET=$RIG_OFFSET IB_RIG_ATTACK="dave:Charlie BBS:Carthage" "$IB" -data "${BOARD_DATA[0]}" ||
		die "could not launch the strike after the loss"
}

binkd_rig() {
	local W i d links
	W=$(mktemp -d /tmp/ib-rig-binkd.XXXXXX)
	# The Synchronet run gets ports of its own: earlier runs in the same
	# container leave connections to 24553 in TIME_WAIT, which binkd binds
	# through and sbbs does not, so its listener gives up before they clear.
	[ -n "${RIG_SBBS:-}" ] && BINKD_BASE_PORT=24560
	log "binkd rig in $W"
	BOARD_DIR=()
	BOARD_DATA=()
	ROSTER_NAME=()
	ROSTER_ADDR=()
	ROSTER_KEY=()
	for i in 0 1 2; do
		BOARD_DIR[i]=$W/b$((i + 1))
		BOARD_DATA[i]=$W/b$((i + 1))/data
		ROSTER_NAME[i]=${NAMES[i]}
		ROSTER_ADDR[i]=99:1/$((i + 1))
	done

	log "creating boards"
	for i in 0 1 2; do
		d=${BOARD_DIR[i]}
		mkdir -p "$d/in" "$d/in-ns" "$d/out" "$d/tmp" "$d/att"
		mapfile -t links < <(board_links "$i")
		new_board "$d/data" "${NAMES[i]}" \
			"IncomingFileDir $d/in" \
			"IncomingFileDir $d/in-ns" \
			"AttachDir $d/att" \
			"${links[@]}"
		if sbbs_node "$i"; then sbbs_conf "$i"; else binkd_conf "$i"; fi
	done
	gen_keys
	for i in 0 1 2; do write_roster "${BOARD_DATA[i]}/ibnodes.dat"; done
	for i in 0 1 2; do
		"$IB" -data "${BOARD_DATA[i]}" -league-check >"${BOARD_DIR[i]}/check.out" 2>&1 ||
			die "board $((i + 1)) fails -league-check: $(cat "${BOARD_DIR[i]}/check.out")"
	done

	log "founding realms"
	IB_RIG_REALM=alice:Alethia:rich "$IB" -data "${BOARD_DATA[0]}" >/dev/null || die "founding Alethia failed"
	IB_RIG_REALM=bob:Brigantia:rich "$IB" -data "${BOARD_DATA[1]}" >/dev/null || die "founding Brigantia failed"
	IB_RIG_REALM=carol:Carthage:rich "$IB" -data "${BOARD_DATA[2]}" >/dev/null || die "founding Carthage failed"
	IB_RIG_REALM=dave:Dacia:rich "$IB" -data "${BOARD_DATA[0]}" >/dev/null || die "founding Dacia failed"

	log "starting three binkp servers${RIG_SBBS:+ (node 3: Synchronet)}"
	for i in 0 1 2; do
		d=${BOARD_DIR[i]}
		if sbbs_node "$i"; then
			SBBSCTRL=$d/sbbs/ctrl "$SBBS/exec/sbbs" s! nd ne "$d/sbbs/ctrl" >"$d/sbbs.log" 2>&1 &
		else
			binkd -s "$d/binkd.conf" >"$d/binkd-server.log" 2>&1 &
		fi
		PIDS+=($!)
	done
	for i in 0 1 2; do
		wait_for 15 "binkd $((i + 1)) to listen" bash -c "exec 3<>/dev/tcp/127.0.0.1/$((BINKD_BASE_PORT + i + 1))"
	done

	# Day 0: every board meets the others (scores, roster, rules). Days 1 and
	# 2 settle the Coordinator's ruleset: packets written before a member had it
	# are HELD on first contact, which is IB working, and applied later.
	local day=0
	for ((day = 0; day <= 2; day++)); do
		log "day $day: exchange x2"
		exchange "$day"
		exchange "$day"
	done

	if [ "${RIG_SCENARIO:-}" = gooie ]; then
		gooie_scenario "$day"
		log "binkd rig passed"
		return 0
	fi

	if [ "${RIG_SCENARIO:-}" = late ]; then
		late_scenario "$W" "$day"
		log "binkd rig passed"
		return 0
	fi

	if [ "${RIG_SCENARIO:-}" = barons ]; then
		barons_scenario "$W" "$day"
		log "binkd rig passed"
		return 0
	fi

	local off=$RIG_OFFSET
	if [ -z "${RIG_MIN_TRAVEL:-}" ]; then
		log "launching: Brigantia -> Carthage (node 2 to 3, relayed through node 1)"
		IB_CLOCK_OFFSET=$off IB_RIG_ATTACK="bob:Charlie BBS:Carthage" "$IB" -data "${BOARD_DATA[1]}" ||
			die "could not launch the strike on board 2"
	fi
	log "launching: Alethia -> Carthage (node 1 to 3)"
	IB_CLOCK_OFFSET=$off IB_RIG_ATTACK="alice:Charlie BBS:Carthage" "$IB" -data "${BOARD_DATA[0]}" ||
		die "could not launch the strike on board 1"
	log "launching: a group strike Dacia+Alethia -> Brigantia (node 1 to 2)"
	IB_CLOCK_OFFSET=$off IB_RIG_GROUP="dave:Bravo BBS:Brigantia:alice" "$IB" -data "${BOARD_DATA[0]}" ||
		die "could not form the group strike on board 1"
	if ! skipped_op 2; then
		log "launching: Carthage -> Alethia (node 3 to 1), Carthage spies on Brigantia (node 3 to 2, relayed)"
		IB_CLOCK_OFFSET=$off IB_RIG_ATTACK="carol:Alpha BBS:Alethia" "$IB" -data "${BOARD_DATA[2]}" ||
			die "could not launch the strike on board 3"
		IB_CLOCK_OFFSET=$off IB_RIG_TERROR="carol:Bravo BBS:Brigantia:1" "$IB" -data "${BOARD_DATA[2]}" ||
			die "could not send the spy from board 3"
	fi

	if [ -n "${RIG_LOSE:-}" ]; then
		mkdir -p "$W/b3-snapshot"
		cp "${BOARD_DATA[2]}/world.json" "${BOARD_DATA[2]}/packet-ledger.json" "$W/b3-snapshot/"
	fi
	local lose_day=$((day + 1)) launched
	launched=$(status_of "${BOARD_DATA[0]}" alice | python3 -c 'import json,sys; print(json.load(sys.stdin)["game_day"])') || die "status for alice failed"
	[ -n "${RIG_DROP:-}" ] && DROPPING=1
	[ -n "${RIG_MANGLE:-}" ] && MANGLING=1
	local done_=0
	for ((; day <= BINKD_DAYS + 4; day++)); do
		log "day $day: exchange x2"
		exchange "$day"
		exchange "$day"
		[ -n "${RIG_LOSE:-}" ] && ((day == lose_day)) && lose_state
		if strikes_home "${BOARD_DATA[0]}" alice "${BOARD_DATA[1]}" bob "${BOARD_DATA[2]}" carol "${BOARD_DATA[0]}" dave; then
			done_=1
			break
		fi
	done
	((done_)) || die "strikes still in flight after day $day; logs in $W"

	log "checking"
	check_binkd "$W"
	if [ "${RIG_DROP:-}" = results ]; then
		((DROPPED > 0)) || die "RIG_DROP=results removed nothing, so no resend was needed"
		grep -qs 'sent again' "${BOARD_DATA[2]}/packets.log" ||
			die "the strikes came home but node 3 logged no resend; logs in $W"
		echo "  $DROPPED file(s) from node 3 were removed, and its resends delivered the results"
	fi
	[ -n "${RIG_MANGLE:-}" ] && check_mangled
	[ -n "${RIG_MIN_TRAVEL:-}" ] && check_travel "$launched"
	log "binkd rig passed"
}

# threats_on BOARD_INDEX  -- what is aimed at that board and how long its own
# SpyGuys have left, as the IB_RIG_THREATS hook prints it.
# It returns the hook's status rather than calling die: it runs inside $(...),
# where die would end only the subshell and leave the caller with empty output.
threats_on() {
	env ${RIG_OFFSET:+IB_CLOCK_OFFSET=$RIG_OFFSET} IB_RIG_THREATS=1 "$IB" -data "${BOARD_DATA[$1]}"
}

# threat_field BOARD_INDEX KEY BOARD_ID  -- a number from threats_on's JSON
# (KEY is watched_for or watchers_here). Dies, in this shell, on a failed hook
# or on output that is not the expected JSON, so a failure is never read as 0.
threat_field() {
	local json n
	json=$(threats_on "$1") || die "threats on board $(($1 + 1)) failed"
	n=$(python3 -c 'import json,sys; print(int(json.load(sys.stdin)[sys.argv[1]].get(sys.argv[2], 0)))' "$2" "$3" <<<"$json") ||
		die "board $(($1 + 1)): threats output is not the expected JSON: $json"
	echo "$n"
}

# expect_threats BOARD_INDEX WHAT WANT  -- WANT is none | unfunded | timed | any;
# fails the run, naming WHAT, unless the board holds exactly that many Gooie
# reports from Alpha BBS of that kind. Echoes the watch days left.
expect_threats() {
	local json
	json=$(threats_on "$1") || die "threats on board $(($1 + 1)) failed"
	python3 - "$json" "$2" "$3" <<'PY' || exit 1
import json, sys
t = json.loads(sys.argv[1])["threats"]
what, want = sys.argv[2], sys.argv[3]
g = [r for r in t if r["kind"] == "gooie" and r["from"] == "Alpha BBS"]
ok = {"none": not g, "unfunded": len(g) == 1 and not g[0]["at"],
      "timed": len(g) == 1 and bool(g[0]["at"]), "any": len(g) == 1}[want]
if not ok:
    sys.exit(f"RIG FAILED: {what}: want {want}, board holds {g}")
if g and not g[0]["heard"]:
    sys.exit(f"RIG FAILED: {what}: the report carries no received date: {g}")
print(f"  {what}: {want}" + (f", watcher has {g[0]['watch_days']} day(s) left" if g else ""))
PY
}

# gooie_scenario DAY  -- the Incoming view's intelligence on Bravo, about a Gooie
# Kablooie on Alpha. Every wait is four passes (one game day), since a packet
# written in one pass is read in the next.
#
#   1. a watched weapon: reported while being built, then with a launch hour,
#      and the row goes the moment the weapon is scrapped;
#   2. an unwatched one: the watcher lapses with the weapon still unfunded, the
#      weapon is scrapped unseen, and the row stays as last-known (an
#      unwatched report with no hour stays five days); a new watcher's
#      complete snapshot clears it at once.
gooie_scenario() {
	local day=$1 i
	pass4() { local k; for k in 1 2; do exchange "$day"; exchange "$day"; done; day=$((day + 1)); }
	off() { echo $((day * 24))h; }
	# alpha_do ENV...  -- a rig hook on Alpha (the builder, alice); bravo_do on Bravo (bob).
	alpha_do() { RIG_OFFSET=$(off); env IB_CLOCK_OFFSET=$RIG_OFFSET "$1" "$IB" -data "${BOARD_DATA[0]}" >/dev/null || die "Alpha: $1 failed"; }
	bravo_do() { RIG_OFFSET=$(off); env IB_CLOCK_OFFSET=$RIG_OFFSET "$1" "$IB" -data "${BOARD_DATA[1]}" >/dev/null || die "Bravo: $1 failed"; }

	log "day $day: Bravo posts a SpyGuy on Alpha; Alpha starts a Gooie Kablooie aimed at Bravo"
	bravo_do "IB_RIG_SPYGUY=bob:Alpha BBS:3"
	alpha_do "IB_RIG_GOOIE=alice:Bravo BBS"
	pass4
	expect_threats 1 "being built, watched" unfunded

	log "day $day: Alpha funds it"
	alpha_do "IB_RIG_GOOIE=alice:Bravo BBS:fund"
	pass4
	expect_threats 1 "funded, watched" timed

	log "day $day: Alpha scraps it while Bravo's watcher is still posted"
	alpha_do "IB_RIG_GOOIE=alice:Bravo BBS:scrap"
	pass4
	expect_threats 1 "scrapped, watched" none

	log "day $day: a second weapon, with a fresh watcher"
	bravo_do "IB_RIG_SPYGUY=bob:Alpha BBS:3"
	alpha_do "IB_RIG_GOOIE=alice:Bravo BBS"
	pass4
	expect_threats 1 "second weapon, watched" unfunded

	# Let the watcher run out on BOTH planets: his stay is counted in game days
	# from the day he was sent on Bravo's side and from his arrival on Alpha's,
	# so Alpha can still count him a day after Bravo has stopped. While it does,
	# Alpha rightly sends complete snapshots, and the row is not yet last-known.
	local left
	for ((i = 0; i < 8; i++)); do
		left=$(threat_field 1 watched_for "Alpha BBS")
		left=$((left + $(threat_field 0 watchers_here "Bravo BBS")))
		((left == 0)) && break
		log "day $day: the watcher has $left day(s) left between the two planets"
		pass4
	done
	((left == 0)) || die "the watcher never lapsed"

	log "day $day: Alpha scraps the second weapon while nobody is watching"
	alpha_do "IB_RIG_GOOIE=alice:Bravo BBS:scrap"
	pass4
	expect_threats 1 "scrapped unseen, watcher lapsed" unfunded

	log "day $day: Bravo posts a new SpyGuy"
	bravo_do "IB_RIG_SPYGUY=bob:Alpha BBS:2"
	pass4
	expect_threats 1 "new watcher's snapshot" none
	for i in 0 1 2; do
		env ${RIG_OFFSET:+IB_CLOCK_OFFSET=$RIG_OFFSET} "$IB" -data "${BOARD_DATA[i]}" -league-check >"${BOARD_DIR[i]}/check-end.out" 2>&1 ||
			die "board $((i + 1)) fails -league-check after the run: $(cat "${BOARD_DIR[i]}/check-end.out")"
	done
	echo "  all three boards pass -league-check"
}

# late_scenario DIR DAY  -- a result that comes after the lost-forces timer (#392)
# and a realm removed while its force is away (#436). Alethia and Dacia each
# strike a small realm on node 3, and node 1's incoming files are held until the
# timer has sent both forces home. Meanwhile Dacia is removed and its caller
# founds a new realm. When the files arrive, Alethia must get the land and one
# report and no second army, and the new realm nothing.
late_scenario() {
	local W=$1 day=$2 before after new i
	hook() { # BOARD_INDEX ENV
		IB_CLOCK_OFFSET=$RIG_OFFSET env "$2" "$IB" -data "${BOARD_DATA[$1]}" >/dev/null 2>"$W/hook.err" || die "$2: $(tail -1 "$W/hook.err")"
	}
	log "day $day: founding a small realm on node 3"
	hook 2 "IB_RIG_REALM=erin:Hamlet"
	exchange "$day"
	exchange "$day"
	log "Alethia and Dacia strike Hamlet; node 1's incoming files are held from here"
	hook 0 "IB_RIG_ATTACK=alice:Charlie BBS:Hamlet"
	hook 0 "IB_RIG_ATTACK=dave:Charlie BBS:Hamlet"
	HOLDING=1
	exchange "$day"
	exchange "$day"
	log "Dacia is removed, and its caller founds New Dacia"
	hook 0 "IB_RIG_REMOVE=dave"
	hook 0 "IB_RIG_REALM=dave:New Dacia"
	new=$(status_of "${BOARD_DATA[0]}" dave) || die "status for dave failed"
	for i in 1 2 3 4; do
		day=$((day + 1))
		log "day $day: exchange x2"
		exchange "$day"
		exchange "$day"
		strikes_home "${BOARD_DATA[0]}" alice && break
	done
	before=$(status_of "${BOARD_DATA[0]}" alice) || die "status for alice failed"
	((HELD > 0)) || die "no files were held, so this run tested nothing"
	log "releasing $HELD held file(s)"
	HOLDING=
	for i in "${BOARD_DIR[0]}"/held/*; do release "$i" "${BOARD_DIR[0]}/in"; done
	exchange "$day"
	exchange "$day"
	after=$(status_of "${BOARD_DATA[0]}" alice) || die "status for alice failed"
	log "checking"
	python3 - "$before" "$after" "$new" "$(status_of "${BOARD_DATA[0]}" dave)" <<'PY' || exit 1
import json, sys
before, after, new, dave = map(json.loads, sys.argv[1:])
def fail(why):
    sys.exit(f"RIG FAILED: {why}")
def reports(st):
    return [e for e in st["events"] if "Normal Attack Results" in e and "Hamlet" in e]
if before["in_flight"] or not any(e["timer"] for e in before["ends"]):
    fail(f"Alethia's strike did not end by the timer: {before}")
if reports(before) or before["pending"]:
    fail(f"Alethia had a result before the files were released: {before}")
if before["troopers"] != 1_000_000:
    fail(f"the timer left Alethia {before['troopers']} troopers, want the 1000000 it had")
if len(reports(after)) != 1:
    fail(f"Alethia has {len(reports(after))} reports of its strike, want 1: {after['events']}")
if after["pending"] <= 0:
    fail(f"the late result brought Alethia no land: {after['events']}")
if after["troopers"] != before["troopers"]:
    fail(f"the late result changed Alethia's troopers from {before['troopers']} to {after['troopers']}")
# Every realm on the planet hears of Alethia's strike; only the old realm's own
# report, or a line naming it, would be out of place here.
if dave["troopers"] != new["troopers"] or dave["pending"] or reports(dave) or any("Dacia" in e for e in dave["events"]):
    fail(f"the new realm got something of the old one's: {dave}")
print(f"  Alethia: home by the timer, then one late report, {after['pending']} regions and no second army")
print("  New Dacia: nothing of the removed realm's strike")
PY
	local RIG_OPS=()
	check_binkd "$W"
}

# coordinator_mods VERSION CAPTURE NAME...  -- node 1 writes the rig-missiles mod
# as VERSION, whose missiles from another planet capture CAPTURE percent of the
# target's regions and cost the firing realm people, lists the mods NAME... in
# its config.json, and puts them into the league's game with -league-mods.
coordinator_mods() {
	local version=$1 capture=$2 d=${BOARD_DATA[0]} m kind
	shift 2
	for m in rig-missiles rig-tanks; do
		mkdir -p "$d/mods/$m"
		printf 'name = "%s"\nversion = "%s"\nmod_api = 1\nlicense = "CC0-1.0"\n' "$m" "$version" >"$d/mods/$m/mod.toml"
	done
	printf '[units.tank]\nbuild_cost = 300\n' >"$d/mods/rig-tanks/values.toml"
	for kind in ip.nuclear ip.chemical; do
		printf '[attacks.%s.target]\ncapture_regions = %d\n[attacks.%s.attacker]\npeople = 2\n' "$kind" "$capture" "$kind"
	done >"$d/mods/rig-missiles/values.toml"
	python3 - "$d/config.json" "$@" <<'PY' || die "could not list the mods"
import json, sys
path, *mods = sys.argv[1:]
with open(path) as f:
    cfg = json.load(f)
cfg["Mods"] = mods
with open(path, "w") as f:
    json.dump(cfg, f)
PY
	IB_CLOCK_OFFSET=$RIG_OFFSET "$IB" -data "$d" -league-mods >"${BOARD_DIR[0]}/league-mods.out" 2>&1 ||
		die "-league-mods failed: $(tail -3 "${BOARD_DIR[0]}/league-mods.out")"
	log "the Coordinator sent the mods $* (version $version)"
}

# check_mods DIR...  -- the mods reached every board, no packet was held over
# them, and a missile brought land home and cost the realm that fired it.
check_mods() {
	python3 - "$@" <<'PY' || exit 1
import json, os, re, sys

def fail(why):
    sys.exit(f"RIG FAILED: {why}")

took = paid = 0
for n, d in enumerate(sys.argv[1:], 1):
    with open(os.path.join(d, "data/world.json")) as f:
        mods = [(m["Name"], m["Version"]) for m in json.load(f).get("Mods") or []]
    if mods != [("rig-missiles", "2"), ("rig-tanks", "2")]:
        fail(f"board {n} plays {mods}, want version 2 of rig-missiles and rig-tanks")
    with open(os.path.join(d, "data/packets.log")) as f:
        lines = f.read().splitlines()
    with open(os.path.join(d, "packets.before-mods")) as f:
        held = [l for l in lines[int(f.read()):] if ": held" in l]
    if held:
        fail(f"board {n} held {len(held)} packet(s) after the mods changed, the first: {held[0]}")
    told = set()
    with open(os.path.join(d, "traffic.jsonl")) as f:
        for line in f:
            told.update(e for b in json.loads(line)["barons"] for e in b["events"])
    missiles = [e for e in told if re.search(r"You captured [1-9][\d,]* of .*'s regions", e)]
    took += len(missiles)
    paid += sum(1 for e in missiles if re.search(r"Your own losses: [1-9][\d,]* people", e))
if not took:
    fail("no missile brought captured regions home on any board")
if not paid:
    fail("no missile cost the realm that fired it on any board")
print(f"  every board plays version 2 of both mods, no packet was held, and {took} missile report(s) brought regions home, {paid} at a cost to the realm that fired")
PY
}

# barons_scenario DIR DAY  -- a league played by the computer: two test barons on
# each board run every kind of interplanetary action by rotation
# (internal/game/ai_league.go), and check_traffic then accounts for all of it.
# What each baron decided is in its board's ai-trace.log. RIG_DROP=1 loses
# node 3's files from the third day on, and the run must then fail. With
# RIG_MODS=1 the Coordinator puts a mod into the game on the first day, and on the
# fourth a new version of it and a second mod, with packets in transit each time.
barons_scenario() {
	local W=$1 day=$2 i pass last=$(($2 + BARON_DAYS - 1)) first=$2
	log "day $day: two test barons on every board, and a realm too small to hold one off"
	for i in 0 1 2; do
		IB_CLOCK_OFFSET=$RIG_OFFSET IB_RIG_REALM="weak$((i + 1)):Hamlet $((i + 1))" "$IB" -data "${BOARD_DATA[i]}" >/dev/null 2>&1 ||
			die "could not found the small realm on board $((i + 1))"
		IB_CLOCK_OFFSET=$RIG_OFFSET IB_RIG_BARONS=2 "$IB" -data "${BOARD_DATA[i]}" >/dev/null 2>&1 ||
			die "could not seed test barons on board $((i + 1))"
	done
	for (( ; day <= last; day++)); do
		log "day $day: exchange x2"
		[ -n "${RIG_DROP:-}" ] && ((day == first + 2)) && DROPPING=1
		if [ -n "${RIG_MODS:-}" ] && ((day == first)); then
			for i in 0 1 2; do wc -l <"${BOARD_DATA[i]}/packets.log" >"${BOARD_DIR[i]}/packets.before-mods"; done
			coordinator_mods 1 10 rig-missiles
		elif [ -n "${RIG_MODS:-}" ] && ((day == first + 3)); then
			coordinator_mods 2 20 rig-missiles rig-tanks
		fi
		((day == first + 2)) && coordinator_protects "$W"
		for pass in 1 2; do
			exchange "$day"
			for i in 0 1 2; do
				IB_CLOCK_OFFSET=$RIG_OFFSET IB_RIG_TRAFFIC=1 "$IB" -data "${BOARD_DATA[i]}" >>"${BOARD_DIR[i]}/traffic.jsonl" 2>"${BOARD_DIR[i]}/traffic.err" ||
					die "traffic report for board $((i + 1)) failed: $(cat "${BOARD_DIR[i]}/traffic.err")"
			done
		done
	done
	log "checking"
	check_traffic "${BOARD_DIR[@]}"
	check_protection "${BOARD_DIR[@]}"
	[ -n "${RIG_MODS:-}" ] && check_mods "${BOARD_DIR[@]}"
	local RIG_OPS=() # no fixed operations in this run, only check_binkd's other checks
	check_binkd "$W"
}

# coordinator_protects DIR  -- node 1 places board 3's small realm (letter B),
# which the barons strike, under protection for two days while things are on their
# way to it, and asks board 2 to lift protection from a realm that has none.
coordinator_protects() {
	local order log=$1/protect.log
	for order in "-league-protect 3:B:2" "-league-unprotect 2:B"; do
		# shellcheck disable=SC2086 # the flag and its value are two words
		IB_CLOCK_OFFSET=$RIG_OFFSET timeout 60 "$IB" $order -data "${BOARD_DATA[0]}" >>"$log" 2>&1 ||
			die "$order failed: $(tail -5 "$log")"
	done
}

# check_protection DIR...  -- both boards' answers reached node 1, the
# protection ended by itself, and what was turned back came home refunded.
check_protection() {
	local log=$1/data/planetary.log
	grep -q "Hamlet 3 of Charlie BBS is under your protection for 2 game days" "$log" ||
		die "node 1 has no answer to its protection order; see $log"
	grep -q "Hamlet 2 of Bravo BBS is not under your protection" "$log" ||
		die "node 1 has no answer to the order that changes nothing; see $log"
	# Taken by a later attack, the realm has no record left; nothing could have
	# taken it while the protection held.
	local realm
	realm=$(status_of "$3/data" weak3 2>&1) || true
	grep -q -e "protection of your realm has ended" -e 'no realm for "weak3"' <<<"$realm" ||
		die "Hamlet 3's protection did not end"
	python3 - "$@" <<'PY' || exit 1
import json, os, sys
back = set()
for d in sys.argv[1:]:
    with open(os.path.join(d, "traffic.jsonl")) as f:
        for line in f:
            back.update(ev for b in json.loads(line)["barons"] for ev in b["events"]
                        if "Hamlet 3" in ev and "protection" in ev and "has been refunded" in ev)
if not back:
    sys.exit("RIG FAILED: nothing on its way to Hamlet 3 came home with its gold")
print(f"  the Coordinator's protection of Hamlet 3 was answered and ended by itself; {len(back)} kind(s) of action came home with their gold")
PY
}

# check_traffic DIR...  -- reads each board's traffic.jsonl, one IB_RIG_TRAFFIC
# report per exchange. The game keeps only its latest strike endings, so they are
# gathered across the reports. Every ID a board gave out must have ended by its
# result or still be freshly out, and every kind of action must have crossed.
check_traffic() {
	python3 - "$@" <<'PY' || exit 1
import json, os, re, sys

TERROR = {"Send Spy", "Bomb Intelligence", "Demoralize", "Cause Dissensions", "Bomb AirBases",
          "Stir Emigrations", "Spread Propaganda", "Bomb Food Stores", "Sabotage HQ"}
SPECIAL = {"Bomb Food Market", "Bomb Trading Market", "Bomb Trade Routes", "Undermine Investments",
           "Nuclear Assault", "Chemical Bombing", "S3-Sabre"}
GROUP = {"group", "group, joined", "group, whole planet"}
ATTACKS = {"Quick Strike", "Normal Attack", "Extended Battle"}
KINDS = {"attack", "terror", "special", "trade", "deal"}
# A relayed action and its answer cross four hops, two a day.
FRESH_DAYS = 2

def fail(why):
    sys.exit(f"RIG FAILED: {why}")

ops, attacks, filled, won, placed = set(), set(), 0, 0, False
for n, d in enumerate(sys.argv[1:], 1):
    where = f"board {n}"
    with open(os.path.join(d, "traffic.jsonl")) as f:
        reports = [json.loads(line) for line in f]
    ended, out, told, mail, watched = {}, {}, set(), 0, False
    for r in reports:
        ended.update((e["id"], e) for e in r["ends"])
        out.update((s["id"], s) for s in r["in_flight"])
        mail = max(mail, sum(b["mail"] for b in r["barons"]))
        watched = watched or bool(r["watchers_here"])
        told.update(ev for b in r["barons"] for ev in b["events"])
    end = reports[-1]
    timed = [e for e in ended.values() if e["timer"]]
    if timed:
        e = timed[0]
        fail(f"{where}: {len(timed)} action(s) ended by the lost-forces timer, the first a {e['kind']} on {e['board']} (id {e['id']}, game day {e['day']})")
    settled = {r_id for r in reports if r["game_day"] <= end["game_day"] - FRESH_DAYS for r_id in r["forming"]}
    away = {s["id"]: s for s in end["in_flight"]}
    for i in range(1, end["last_id"] + 1):
        if i in ended:
            continue
        if i in away:
            if away[i]["day"] <= end["game_day"] - FRESH_DAYS - 1:
                fail(f"{where}: no answer yet to {away[i]}, on game day {end['game_day']}")
        elif i not in end["forming"]:
            fail(f"{where}: id {i} is neither out nor ended")
        elif i in settled:
            fail(f"{where}: group attack {i} never left")
    missing = KINDS - {e["kind"] for e in ended.values()}
    if missing:
        fail(f"{where}: nothing came home of kind {sorted(missing)}")
    if not mail:
        fail(f"{where}: its barons hold no message from another planet")
    if not watched:
        fail(f"{where}: no SpyGuy ever arrived")
    # Both forms of group attack must reach each planet: the two choices once
    # moved in step, so each planet only ever got one of them.
    for board in {s["board"] for s in out.values()}:
        got = {s["op"] == "group, whole planet" for i, s in out.items()
               if i in ended and s["board"] == board and s.get("op") in GROUP}
        if len(got) < 2:
            fail(f"{where}: {board} did not get both a one-realm and a whole-planet group attack")
    ops |= {s["op"] for i, s in out.items() if i in ended and "op" in s}
    filled += sum(1 for ev in told if ev.startswith("Your bid on") and "came home with" in ev)
    attacks |= {a for a in ATTACKS for ev in told if ev.startswith(a + " Results")}
    # A win over a realm with no land left captures 0 regions.
    won += sum(1 for ev in told if re.search(r"broke the enemy and captured [1-9]", ev))
    # Won land waits untyped; only placing it makes the count fall.
    for before, after in zip(reports, reports[1:]):
        held = {b["name"]: b["pending"] for b in after["barons"]}
        placed = placed or any(held.get(b["name"], b["pending"]) < b["pending"] for b in before["barons"])
    print(f"  board {n}: {end['last_id']} actions sent, {len(ended)} answered, none by the timer")
missing = (TERROR | SPECIAL | GROUP | ATTACKS) - ops - attacks
if missing:
    fail(f"never sent and answered on any board: {sorted(missing)}")
if not filled:
    fail("no trade bid was filled on any board")
if not won:
    fail("no attack took land on any board")
if not placed:
    fail("no baron ever placed the land it won")
print(f"  every attack type, group attack form, terrorist op and special operation crossed; {filled} trade bids filled, {won} attack reports of land taken")
PY
}

# Every operation the binkd rig launches, as
# BOARD|HANDLE|TARGET|TARGET_BOARD|KIND|MARKER|LABEL: the 0-based board the
# launching realm is on, the strike record expect_returned looks for, and the
# text its one report must carry (check_mangled). A terror report names the
# target's board whatever became of the agents (terrorOpReport,
# ibbs_terror.go), but carol's invasion news names it too, so the spy's marker
# is the words its outcomes use. A comma in MARKER separates alternatives.
RIG_OPS=(
	"0|alice|Carthage|Charlie BBS|attack|Normal Attack Results|Alethia's strike on Carthage (node 1 -> 3)"
	"1|bob|Carthage|Charlie BBS|attack|Normal Attack Results|Brigantia's strike on Carthage (node 2 -> 3, relayed)"
	"2|carol|Alethia|Alpha BBS|attack|Normal Attack Results|Carthage's strike on Alethia (node 3 -> 1)"
	"0|dave|Brigantia|Bravo BBS|attack|Group Attack Results|Dacia's group strike on Brigantia (node 1 -> 2)"
	"0|alice|Brigantia|Bravo BBS|attack|Group Attack Results|Alethia's part in that group strike"
	"2|carol|Brigantia|Bravo BBS|terror|spy,agent|Carthage's spy on Brigantia (node 3 -> 2, relayed)"
)

check_binkd() {
	local W=$1 i j d f n
	# 1. The mailer carried files in both directions on every board, and on
	#    Synchronet's node BinkIT also completed a session it placed itself.
	for i in 0 1 2; do
		d=${BOARD_DIR[i]}
		if sbbs_node "$i"; then
			n=$(binkit_stat "$d" received_files)
			f=$(binkit_stat "$d" sent_files)
			((n > 0 && f > 0)) || die "board $((i + 1)): BinkIT received $n and sent $f files; see $d/sbbs/data/binkstats.ini"
			grep -q '^\[callout success:' "$d/sbbs/data/binkstats.ini" ||
				die "board $((i + 1)): BinkIT never completed a call of its own; see $d/sbbs/data/binkstats.ini and $d/binkit-poll.log"
			echo "  board $((i + 1)): BinkIT received $n files, sent $f, and placed calls of its own"
			continue
		fi
		n=$(grep -c 'rcvd:' "$d/binkd.log" || true)
		f=$(grep -c 'sent:' "$d/binkd.log" || true)
		((n > 0 && f > 0)) || die "board $((i + 1)): binkd received $n and sent $f files; see $d/binkd.log"
		echo "  board $((i + 1)): binkd received $n files, sent $f"
	done
	# 2. Every board heard from both of the others (-lastpacket).
	for i in 0 1 2; do
		d=${BOARD_DIR[i]}
		env ${RIG_OFFSET:+IB_CLOCK_OFFSET=$RIG_OFFSET} "$IB" -data "${BOARD_DATA[i]}" -lastpacket >/dev/null 2>"$d/lastpacket.err" ||
			die "board $((i + 1)): -lastpacket failed: $(cat "$d/lastpacket.err")"
		for j in 0 1 2; do
			((i == j)) && continue
			grep -qs "${NAMES[j]}" "$d/data/LASTPACKET.LST" ||
				die "board $((i + 1)) has no packet from ${NAMES[j]} on record"
		done
		echo "  board $((i + 1)): has a packet on record from each of the other two"
	done
	# 3. Every board's league setup is sound after the run.
	for i in 0 1 2; do
		env ${RIG_OFFSET:+IB_CLOCK_OFFSET=$RIG_OFFSET} "$IB" -data "${BOARD_DATA[i]}" -league-check >"${BOARD_DIR[i]}/check-end.out" 2>&1 ||
			die "board $((i + 1)) fails -league-check after the run: $(cat "${BOARD_DIR[i]}/check-end.out")"
	done
	echo "  all three boards pass -league-check"
	# 4. The strikes completed by result, not by the lost-forces timer.
	local op b who target board kind label
	for op in "${RIG_OPS[@]}"; do
		IFS='|' read -r b who target board kind _ label <<<"$op"
		skipped_op "$b" "$board" && continue
		expect_returned "${BOARD_DATA[b]}" "$who" "$board" "$label" "$kind"
	done
	if [ -n "${RIG_LOSE:-}" ]; then
		expect_returned "${BOARD_DATA[0]}" dave "Charlie BBS" "Dacia's strike on Carthage after node 3 lost its state ($RIG_LOSE)"
		grep -qs "packet numbers restart" "${BOARD_DATA[2]}/planetary.log" ||
			die "node 3 lost its state ($RIG_LOSE) but never said its numbers restart; see ${BOARD_DATA[2]}/planetary.log"
	fi
	# 5. No stale .bsy lock left in any outbound.
	for i in 0 1 2; do
		d=${BOARD_DIR[i]}
		if ls "$d"/out/*.bsy >/dev/null 2>&1; then die "board $((i + 1)): stale .bsy in outbound"; fi
	done
}

# check_travel GAME_DAY: the minimum travel time was obeyed on every board.
# GAME_DAY is node 1's when the strikes were launched; they leave on the next
# day's first exchange. The two exchanges of a day are seconds apart, so
# with no minimum a strike lands on the day it leaves and its result is home on
# the day after. With one, each takes until the next day, which is a day more.
check_travel() {
	local i st
	for i in 0 1 2; do
		grep -q "still traveling" "${BOARD_DIR[i]}/maint.log" ||
			die "board $((i + 1)) never made a packet wait; see ${BOARD_DIR[i]}/maint.log"
	done
	st=$(status_of "${BOARD_DATA[0]}" alice) || die "status for alice failed"
	python3 - "$st" "$1" <<'PY' || exit 1
import json, sys
st, launched = json.loads(sys.argv[1]), int(sys.argv[2])
days = [e["day"] for e in st["ends"] if e["target_board"] == "Charlie BBS"]
if not days or min(days) < launched + 3:
    sys.exit(f"RIG FAILED: launched on game day {launched}, home on {days}; want day {launched + 3} or later")
print(f"  minimum travel time: every board made packets wait, and Alethia's strike took until game day {min(days)}")
PY
}

# check_mangled: the mangling really happened, and the strikes each came home
# exactly once, so a duplicate result was not applied twice.
check_mangled() {
	((MANGLED > 0)) || die "RIG_MANGLE=$RIG_MANGLE moved no files, so this run tested nothing"
	echo "  $RIG_MANGLE: $MANGLED file(s) delivered again or late"
	# A duplicate the game never read proves nothing: both strike packets must
	# have reached node 3 twice and been dropped the second time.
	if [ "$RIG_MANGLE" = dup ]; then
		local seen
		seen=$(grep -c "attacks.*: deleted: already seen" "${BOARD_DATA[2]}/packets.log" || true)
		((seen >= 2)) || die "node 3 dropped $seen duplicate strike packet(s), want both; see ${BOARD_DATA[2]}/packets.log"
		echo "  node 3 read both strike packets twice and dropped the second copy"
	fi
	# Every operation's report, exactly once: a duplicate result applied twice
	# would show as two.
	local op b who target marker st
	for op in "${RIG_OPS[@]}"; do
		IFS='|' read -r b who target _ _ marker _ <<<"$op"
		st=$(status_of "${BOARD_DATA[b]}" "$who") || die "status for $who failed"
		python3 - "$st" "$who" "$target" "$marker" <<'PY2' || exit 1
import json, sys
st, who, target, marker = json.loads(sys.argv[1]), *sys.argv[2:5]
n = sum(1 for e in st["events"] if target in e and any(m in e for m in marker.split(",")))
if n != 1:
    sys.exit(f"RIG FAILED: {who} has {n} {marker!r} reports for {target}, want exactly 1")
print(f"  {who}: exactly one {marker!r} report for {target}")
PY2
	done
}
