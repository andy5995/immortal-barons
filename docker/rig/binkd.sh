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

BINKD_DAYS=${BINKD_DAYS:-4}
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
			timeout 60 "$IB" -maint -data "${BOARD_DATA[i]}" -detailed
		) >>"$d/maint.log" 2>&1 || die "board $((i + 1)) -maint failed (day $day); see $d/maint.log: $(tail -5 "$d/maint.log")"
	done
}

# RIG_DROP=1 (the negative control) removes everything queued for node 3 once
# the strikes are launched, as a mailer losing the files in transit would.
DROPPING=0
poll_all() {
	local i d
	if ((DROPPING)); then
		for ((i = 0; i < ${#BOARD_DIR[@]}; i++)); do
			rm -f "${BOARD_DIR[i]}"/out/00010003.* 2>/dev/null
		done
	fi
	for ((i = 0; i < ${#BOARD_DIR[@]}; i++)); do
		d=${BOARD_DIR[i]}
		timeout 30 binkd -p "$d/binkd.conf" >>"$d/binkd-poll.log" 2>&1 ||
			log "  binkd poll from board $((i + 1)) exited $? (see $d/binkd-poll.log)"
	done
}

# exchange DAY: maintenance on every board, then every binkd calls out. A
# packet written in one pass is read by its receiver in the NEXT pass.
exchange() {
	maint_all "$1"
	poll_all
}

binkd_rig() {
	local W i d links
	W=$(mktemp -d /tmp/ib-rig-binkd.XXXXXX)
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
		binkd_conf "$i"
	done
	gen_keys
	for i in 0 1 2; do write_roster "${BOARD_DATA[i]}/ibnodes.dat"; done
	for i in 0 1 2; do
		"$IB" -data "${BOARD_DATA[i]}" -league-check >"${BOARD_DIR[i]}/check.out" 2>&1 ||
			die "board $((i + 1)) fails -league-check: $(cat "${BOARD_DIR[i]}/check.out")"
	done

	log "founding realms"
	"$SEED" realm -data "${BOARD_DATA[0]}" -handle alice -realm Alethia -rich >/dev/null || die "founding Alethia failed"
	"$SEED" realm -data "${BOARD_DATA[1]}" -handle bob -realm Brigantia -rich >/dev/null || die "founding Brigantia failed"
	"$SEED" realm -data "${BOARD_DATA[2]}" -handle carol -realm Carthage >/dev/null || die "founding Carthage failed"

	log "starting three binkd servers"
	for i in 0 1 2; do
		binkd -s "${BOARD_DIR[i]}/binkd.conf" >"${BOARD_DIR[i]}/binkd-server.log" 2>&1 &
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

	log "launching strikes: Alethia -> Carthage (node 1 to 3), Brigantia -> Carthage (node 2 to 3, relayed through node 1)"
	local off=$RIG_OFFSET
	IB_CLOCK_OFFSET=$off "$SEED" attack -data "${BOARD_DATA[1]}" -handle bob -board "Charlie BBS" -target Carthage ||
		die "could not launch the strike on board 2"
	IB_CLOCK_OFFSET=$off "$SEED" attack -data "${BOARD_DATA[0]}" -handle alice -board "Charlie BBS" -target Carthage ||
		die "could not launch the strike on board 1"

	[ -n "${RIG_DROP:-}" ] && DROPPING=1
	local done_=0
	for ((; day <= BINKD_DAYS + 4; day++)); do
		log "day $day: exchange x2"
		exchange "$day"
		exchange "$day"
		if strikes_home "${BOARD_DATA[0]}" alice "${BOARD_DATA[1]}" bob; then
			done_=1
			break
		fi
	done
	((done_)) || die "strikes still in flight after day $day; logs in $W"

	log "checking"
	check_binkd "$W"
	log "binkd rig passed"
}

check_binkd() {
	local W=$1 i j d f n
	# 1. binkd carried files in both directions on every board.
	for i in 0 1 2; do
		d=${BOARD_DIR[i]}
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
	expect_returned "${BOARD_DATA[0]}" alice Carthage "Alethia's strike on Carthage (node 1 -> 3)"
	expect_returned "${BOARD_DATA[1]}" bob Carthage "Brigantia's strike on Carthage (node 2 -> 3, relayed)"
	# 5. No stale .bsy lock left in any outbound.
	for i in 0 1 2; do
		d=${BOARD_DIR[i]}
		if ls "$d"/out/*.bsy >/dev/null 2>&1; then die "board $((i + 1)): stale .bsy in outbound"; fi
	done
}
