#!/bin/sh
# Builds the two binaries the rig mounts: the game and rigseed, static so they
# run in the image's Debian whatever built them. Usage: build-bins.sh [OUTDIR]
# (default docker/bin, which the compose file mounts and git ignores).
set -eu
root=$(cd "$(dirname "$0")/../.." && pwd)
out=${1:-$root/docker/bin}
mkdir -p "$out"
cd "$root"
CGO_ENABLED=0 GOOS=linux go build -o "$out/immortal-barons" ./cmd/immortal-barons
CGO_ENABLED=0 GOOS=linux go build -o "$out/rigseed" ./docker/rigseed
echo "built $out/immortal-barons and $out/rigseed"
