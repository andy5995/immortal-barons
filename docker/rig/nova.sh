# The nova rig: a three-board IB league run by nova-hub and nova-client.
# Sourced by `rig`; expects lib.sh. Adapted from the reference script that
# drove the same thing on a developer machine.
#
#   node 1  Nova Hub     the hub's own game, <games root>/I777; League Coordinator
#   node 2  Bravo BBS    member, nova-client "bravo"
#   node 3  Charlie BBS  member, nova-client "charlie"
#
# Packets move only through the hub: a client uploads what its board wrote to
# its outbound directory, the hub runs its own IB over the uploads, and the next
# client sync downloads the answers into the member's inbound directory.
# The rig keeps the real clock (no IB_CLOCK_OFFSET): a strike resolves without
# the date changing.

NOVA_PORT=${NOVA_PORT:-8911}
NOVA_HUB=/opt/nova-hub
NOVA_CLIENT=/opt/nova-client/python
HUB_PY=/opt/venv-hub/bin/python
CLIENT_PY=/opt/venv-client/bin/python
NOVA_ROUNDS=${NOVA_ROUNDS:-6}

nova_hub_config() { # W HUBDIR
	local W=$1 HD=$2
	mkdir -p "$HD/data/packets/"{inbound,outbound,processed}
	cat >"$HD/config.toml" <<-TOML
	[server]
	host = "127.0.0.1"
	port = $NOVA_PORT
	data_dir = "$HD/data"

	[hub]
	bbs_name = "Nova Hub"
	bbs_index = "01"
	city = "Hubtown"
	state = "HT"
	country = "USA"

	[processing]
	retention_days = 30

	[database]
	path = "$HD/data/nova-hub.db"

	[security]
	jwt_secret = "rig-only-secret-not-used-anywhere-real-0123456789abcdef"
	jwt_expiry_hours = 24
	max_upload_size_bytes = 10485760
	min_password_length = 12
	cookie_secure = false

	[dosemu]
	dosemu_path = "/usr/bin/dosemu"

	[rate_limiting]
	enabled = false

	[alerting]
	enabled = false

	[games]
	root = "$W/games"
	TOML
}

nova_seed_hub() { # W HUBDIR HUBKEY
	local W=$1 HD=$2 hubkey=$3
	cat >"$W/seed_hub.py" <<-'PY'
	"""League 777I, two member clients with their board keys, then the roster."""
	import sys, toml
	from pathlib import Path
	cfg_path, w, ib, hubkey = sys.argv[1], Path(sys.argv[2]), sys.argv[3], sys.argv[4]
	config = toml.load(cfg_path)
	from sqlalchemy import create_engine
	from sqlalchemy.orm import sessionmaker
	from backend.models.database import Base, Client, League, LeagueGame, LeagueMembership
	from backend.services.game_images import import_ib_image
	from backend.core.security import get_password_hash
	from backend.services.providers import provider_for

	engine = create_engine(f"sqlite:///{config['database']['path']}")
	Base.metadata.create_all(bind=engine)
	db = sessionmaker(bind=engine)()
	league = League(league_id="777", game_type="I", name="Rig IB", is_active=True)
	db.add(league); db.commit(); db.refresh(league)
	image, _ = import_ib_image(db, config, Path(ib), "rig")
	db.add(LeagueGame(league_id=league.id, folder="I777", image_id=image.id,
	                  hub_board_key=hubkey, state="ready"))
	db.commit(); db.refresh(league)
	for index, cid, name in ((2, "bravo", "Bravo BBS"), (3, "charlie", "Charlie BBS")):
	    c = Client(client_id=cid, client_secret=get_password_hash(f"{cid}-secret-rig"),
	               bbs_name=name, city="Town", state="ST", country="USA", is_active=True)
	    db.add(c); db.commit(); db.refresh(c)
	    key = (w / f"b{index}.pub").read_text().strip()
	    db.add(LeagueMembership(client_id=c.id, league_id=league.id, bbs_index=index,
	                            board_key=key, is_active=True))
	db.commit()
	published, problems = provider_for("I").generate_nodelist(db, config, league)
	print("roster published:", published, "problems:", problems)
	PY
	(cd "$NOVA_HUB" && PYTHONPATH=. PYTHONDONTWRITEBYTECODE=1 "$HUB_PY" "$W/seed_hub.py" \
		"$HD/config.toml" "$W" "$(command -v "$IB")" "$hubkey") >"$W/seed.out" 2>&1 ||
		die "seeding the hub failed: $(tail -8 "$W/seed.out")"
}

nova_client_config() { # W NAME(b2|b3) CLIENTID BBSNAME INDEX DATADIR
	local W=$1 n=$2 cid=$3 name=$4 idx=$5 D=$6
	cat >"$W/$n-client.toml" <<-TOML
	[hub]
	url = "http://127.0.0.1:$NOVA_PORT"
	client_id = "$cid"
	client_secret = "$cid-secret-rig"

	[bbs]
	name = "$name"

	[sync]
	sent_action = "archive"
	archive_dir = "$W/$n-sent"
	max_retries = 2
	retry_delay = 1
	timeout_seconds = 30
	metrics_file = "$W/$n-metrics.json"

	[leagues.IB.777]
	enabled = true
	bbs_index = $idx
	runner = "native"
	game_folder = "$D"
	inbound_dir = "$D/inbound"
	outbound_dir = "$D/outbound"
	game_command = "$(command -v "$IB")"
	maintenance_args = "-maint -data $D"
	TOML
}

nova_sync() { # W NAME
	(cd "$NOVA_CLIENT" && PYTHONDONTWRITEBYTECODE=1 timeout 90 "$CLIENT_PY" client.py --config "$1/$2-client.toml") \
		>>"$1/$2-sync.log" 2>&1 || die "nova-client sync for $2 failed: $(tail -8 "$1/$2-sync.log")"
}

nova_maint() { # DATADIR
	timeout 60 "$IB" -maint -data "$1" >>"$1/maint.log" 2>&1 ||
		die "-maint failed in $1: $(tail -5 "$1/maint.log")"
}

# One round: members run their game and upload, the hub runs its own over what
# arrived, members download and run their game on what came back.
nova_round() { # W
	local W=$1 before
	nova_maint "${BOARD_DATA[1]}"
	nova_maint "${BOARD_DATA[2]}"
	before=$(stat -c %Y "${BOARD_DATA[0]}/world.json")
	nova_sync "$W" b2
	nova_sync "$W" b3
	# The hub runs its game a few seconds after the last upload; its world.json
	# changes when it has.
	wait_for 45 "the hub to run its game" bash -c \
		"[ \"\$(stat -c %Y '${BOARD_DATA[0]}/world.json')\" != '$before' ]"
	sleep 2
	nova_sync "$W" b2
	nova_sync "$W" b3
	nova_maint "${BOARD_DATA[1]}"
	nova_maint "${BOARD_DATA[2]}"
}

nova_rig() {
	local W i HD
	W=$(mktemp -d /tmp/ib-rig-nova.XXXXXX)
	log "nova rig in $W"
	BOARD_DATA=("$W/games/I777" "$W/b2" "$W/b3")
	ROSTER_KEY=()
	new_board "${BOARD_DATA[0]}" "Nova Hub"
	new_board "${BOARD_DATA[1]}" "Bravo BBS"
	new_board "${BOARD_DATA[2]}" "Charlie BBS"
	gen_keys
	printf '%s\n' "${ROSTER_KEY[1]}" >"$W/b2.pub"
	printf '%s\n' "${ROSTER_KEY[2]}" >"$W/b3.pub"

	log "seeding the hub"
	HD=$W/hub
	nova_hub_config "$W" "$HD"
	nova_seed_hub "$W" "$HD" "${ROSTER_KEY[0]}"
	nova_client_config "$W" b2 bravo "Bravo BBS" 2 "${BOARD_DATA[1]}"
	nova_client_config "$W" b3 charlie "Charlie BBS" 3 "${BOARD_DATA[2]}"

	"$SEED" realm -data "${BOARD_DATA[0]}" -handle alice -realm Alethia -rich >/dev/null || die "founding Alethia failed"
	"$SEED" realm -data "${BOARD_DATA[1]}" -handle bob -realm Brigantia -rich >/dev/null || die "founding Brigantia failed"
	"$SEED" realm -data "${BOARD_DATA[2]}" -handle carol -realm Carthage >/dev/null || die "founding Carthage failed"

	log "starting the hub on port $NOVA_PORT"
	(cd "$NOVA_HUB" && NOVA_HUB_CONFIG="$HD/config.toml" PYTHONDONTWRITEBYTECODE=1 \
		exec "$HUB_PY" run.py --config "$HD/config.toml") >"$HD/hub.log" 2>&1 &
	PIDS+=($!)
	wait_for 40 "the hub to listen" bash -c "exec 3<>/dev/tcp/127.0.0.1/$NOVA_PORT"

	# A member has no ibnodes.dat until its first sync, and until then its game
	# writes packets the client will not send. Fetch the roster before any run.
	log "bootstrap: members download the roster"
	nova_sync "$W" b2
	nova_sync "$W" b3
	for i in 1 2; do
		[ -s "${BOARD_DATA[i]}/ibnodes.dat" ] || die "member $((i + 1)) got no ibnodes.dat from the hub"
	done

	# Two rounds first: the members' first packets predate the Coordinator's
	# ruleset and are HELD, which is IB working; the second round applies them.
	for i in 1 2; do
		log "round $i"
		nova_round "$W"
	done

	log "launching strikes: Brigantia (node 2) -> Carthage (node 3); Alethia (hub) -> Carthage"
	"$SEED" attack -data "${BOARD_DATA[1]}" -handle bob -board "Charlie BBS" -target Carthage >/dev/null ||
		die "could not launch the strike on board 2"
	"$SEED" attack -data "${BOARD_DATA[0]}" -handle alice -board "Charlie BBS" -target Carthage >/dev/null ||
		die "could not launch the strike on the hub"

	local done_=0
	for ((i = 3; i <= NOVA_ROUNDS; i++)); do
		log "round $i"
		nova_round "$W"
		if strikes_home "${BOARD_DATA[1]}" bob "${BOARD_DATA[0]}" alice; then done_=1; break; fi
	done
	((done_)) || die "strikes still in flight after $NOVA_ROUNDS rounds; logs in $W"

	log "checking"
	for i in 0 1 2; do
		"$IB" -data "${BOARD_DATA[i]}" -league-check >"$W/check$i.out" 2>&1 ||
			die "board $((i + 1)) fails -league-check: $(cat "$W/check$i.out")"
		"$IB" -data "${BOARD_DATA[i]}" -lastpacket >/dev/null 2>&1 || die "-lastpacket failed on board $((i + 1))"
	done
	echo "  all three boards pass -league-check"
	for i in 1 2; do
		grep -q "Nova Hub" "${BOARD_DATA[i]}/LASTPACKET.LST" ||
			die "board $((i + 1)) never processed a packet from the hub"
	done
	{ grep -q "Bravo BBS" "${BOARD_DATA[0]}/LASTPACKET.LST" && grep -q "Charlie BBS" "${BOARD_DATA[0]}/LASTPACKET.LST"; } ||
		die "the hub has not processed a packet from both members"
	echo "  the hub heard from both members and each member heard from the hub"
	expect_returned "${BOARD_DATA[1]}" bob Carthage "Brigantia's strike on Carthage (node 2 -> 3, through the hub)"
	expect_returned "${BOARD_DATA[0]}" alice Carthage "Alethia's strike on Carthage (hub -> node 3)"
	log "nova rig passed"
}
