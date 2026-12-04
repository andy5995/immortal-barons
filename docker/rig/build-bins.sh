#!/bin/sh
# Builds the game for the rig to mount, static so it runs in the image's Debian
# whatever built it. Usage: build-bins.sh [OUTDIR]
# (default docker/bin, which the compose file mounts and git ignores).
set -eu
root=$(cd "$(dirname "$0")/../.." && pwd)
out=${1:-$root/docker/bin}
mkdir -p "$out"
cd "$root"
CGO_ENABLED=0 GOOS=linux go build -o "$out/immortal-barons" ./cmd/immortal-barons
echo "built $out/immortal-barons"
