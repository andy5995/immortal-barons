# Shared helpers for the rig scripts. Sourced, never run.

# The game comes from a mount, never from the image.
BIN_DIR=${BIN_DIR:-/ib/bin}
IB=$BIN_DIR/immortal-barons
LEAGUE=777

START_SECS=$SECONDS
PIDS=()

log() { printf '[%4ds] %s\n' $((SECONDS - START_SECS)) "$*"; }
die() { printf 'RIG FAILED: %s\n' "$*" >&2; exit 1; }

# cleanup_pids: the rig is bounded, so a stuck child is killed rather than waited on.
cleanup_pids() {
	local p
	for p in "${PIDS[@]:-}"; do
		[ -n "$p" ] && kill "$p" 2>/dev/null || true
	done
}

# wait_for SECONDS DESCRIPTION CMD...  -- poll CMD once a second, never forever.
wait_for() {
	local limit=$1 what=$2 i
	shift 2
	for ((i = 0; i < limit; i++)); do
		"$@" >/dev/null 2>&1 && return 0
		sleep 1
	done
	die "timed out after ${limit}s waiting for $what"
}

# key_from: pick the 64-hex key out of what -gen-board-key / -gen-coord-key print.
key_from() { grep -oE '(^|[^0-9a-f])[0-9a-f]{64}($|[^0-9a-f])' | grep -oE '[0-9a-f]{64}' | head -1; }

# new_board DATADIR NAME [BBS_CFG_EXTRA_LINES...]
# Creates a league board: config, bbs.cfg and a fresh world. IBBS on, no
# new-realm protection, and 20 turns a day as the nova reference rig has.
new_board() {
	local d=$1 name=$2
	shift 2
	mkdir -p "$d/inbound" "$d/outbound"
	# RIG_LOST_FORCES_DAYS, when set, lengthens the lost-forces timer for a run
	# that delays packets on purpose and must not be decided by the timer.
	printf '{ "IBBS": true, "TurnsPerDay": 20, "ProtectionTurns": 0%s }\n' \
		"${RIG_LOST_FORCES_DAYS:+, \"LostForcesDays\": $RIG_LOST_FORCES_DAYS}" >"$d/config.json"
	{
		printf 'BoardID       %s\n' "$name"
		printf 'LeagueNumber  %s\n' "$LEAGUE"
		printf 'GameInbound   %s\n' "$d/inbound"
		printf 'GameOutbound  %s\n' "$d/outbound"
		local l
		for l in "$@"; do printf '%s\n' "$l"; done
	} >"$d/bbs.cfg"
	"$IB" -data "$d" -reset-from-config >"$d/reset.out" 2>&1 ||
		die "reset of $name failed: $(tail -3 "$d/reset.out")"
}

# write_roster FILE  -- ibnodes.dat from the ROSTER_* arrays (indexed by node-1).
# Node 1 HOSTs everyone else, which makes the league a star.
write_roster() {
	local f=$1 i n=${#ROSTER_NAME[@]}
	: >"$f"
	for ((i = 0; i < n; i++)); do
		((i > 0)) && echo >>"$f"
		if ((i == 0 && n > 1)); then
			local hosts=1 h
			for ((h = 2; h <= n; h++)); do hosts+=" $h"; done
			printf '%s\n' "${hosts/1 /1 HOST }" >>"$f"
		else
			printf '%d\n' $((i + 1)) >>"$f"
		fi
		printf '%s\n%s\nDockerville\nXX\nUSA\n' "${ROSTER_NAME[i]}" "${ROSTER_ADDR[i]}" >>"$f"
		[ -n "${ROSTER_KEY[i]:-}" ] && printf '%s\n' "${ROSTER_KEY[i]}" >>"$f"
	done
	return 0
}

# gen_keys  -- a board key for every board in BOARD_DATA (into ROSTER_KEY), the
# coordinator key on the first board, installed on the rest.
gen_keys() {
	local i out coord
	for ((i = 0; i < ${#BOARD_DATA[@]}; i++)); do
		out=$("$IB" -data "${BOARD_DATA[i]}" -gen-board-key 2>&1) || die "gen-board-key: $out"
		ROSTER_KEY[i]=$(key_from <<<"$out")
		[ -n "${ROSTER_KEY[i]}" ] || die "no board key in: $out"
	done
	out=$("$IB" -data "${BOARD_DATA[0]}" -gen-coord-key 2>&1) || die "gen-coord-key: $out"
	coord=$(tr -d ' \n' <"${BOARD_DATA[0]}/coord.pub")
	[ ${#coord} -eq 64 ] || die "coordinator key is not 64 hex: $coord"
	for ((i = 1; i < ${#BOARD_DATA[@]}; i++)); do
		"$IB" -data "${BOARD_DATA[i]}" -coord-key "$coord" >/dev/null || die "coord-key on board $((i + 1))"
	done
}

# Facts about an attack, read from the attacker's own realm.
# RIG_OFFSET is the clock shift the boards were last run under; IB_RIG_STATUS
# must load the world under at least that shift or the game refuses it.
RIG_OFFSET=
status_of() { env ${RIG_OFFSET:+IB_CLOCK_OFFSET=$RIG_OFFSET} IB_RIG_STATUS="$2" "$IB" -data "$1"; }

# The game keeps no structured record of HOW a strike ended: a result packet
# applied and the lost-forces timer both just remove the InFlight item and add
# an event line to the owner. So expect_returned reads the event text, and these
# are the only two strings it depends on. They come from internal/game:
#   RIG_LOST_TEXT      World.ReturnLostForces, ibbs_attack.go ("No word came
#                      back from {board}. Your force sent against ...")
#   RIG_RETURNED_TEXT  the returning attack report, ibbs_return.go
#                      ("{units} returned.")
# If the wording changes, this check fails loudly with "no report".
RIG_LOST_TEXT="No word came back"
RIG_RETURNED_TEXT="returned."

# expect_returned DATA HANDLE TARGET LABEL [MARKER [RETURNED]]  -- the strike
# came home by a result: no lost-forces event for TARGET, and a report for it
# carrying MARKER (default "Normal Attack") and RETURNED (default the attack
# report's "returned."; empty for a report that has no such line).
expect_returned() {
	local st
	st=$(status_of "$1" "$2") || die "status for $2 failed"
	python3 - "$st" "$3" "$4" "$RIG_LOST_TEXT" "${6-$RIG_RETURNED_TEXT}" "${5:-Normal Attack}" <<'PY' || exit 1
import json, sys
st, target, label, lost_text, returned_text, marker = json.loads(sys.argv[1]), *sys.argv[2:7]
if st["in_flight"] != 0:
    sys.exit(f"RIG FAILED: {label}: strike still in flight (day {st['game_day']})")
lost = [e for e in st["events"] if lost_text in e and target in e]
if lost:
    sys.exit(f"RIG FAILED: {label}: forces came home by the lost-forces timer, so no result packet arrived: {lost[-1]!r}")
reports = [e for e in st["events"] if marker in e and target in e and returned_text in e]
if not reports:
    sys.exit(f"RIG FAILED: {label}: no {marker!r} report among {len(st['events'])} events")
print(f"  {label}: result came home by game day {st['game_day']}: {reports[-1].splitlines()[0][:90]}")
PY
}

# strikes_home DATA HANDLE [DATA HANDLE ...]  -- true when none of those realms
# has a strike still in flight.
strikes_home() {
	local st args=()
	while (($#)); do
		st=$(status_of "$1" "$2") || die "status for $2 failed"
		args+=("$st")
		shift 2
	done
	python3 -c 'import json, sys; sys.exit(0 if all(json.loads(a)["in_flight"] == 0 for a in sys.argv[1:]) else 1)' "${args[@]}"
}
