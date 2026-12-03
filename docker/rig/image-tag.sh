#!/bin/sh
# Prints the rig image reference for this checkout, tagged by the image's
# inputs (the docker/ tree and .dockerignore), so a run always uses the image
# built from its own scripts. Both CI workflows call it, so they agree.
set -eu
cd "$(dirname "$0")/../.."
h=$(printf '%s\n%s\n' "$(git rev-parse HEAD:docker)" "$(git hash-object .dockerignore)" | sha256sum | cut -c1-12)
echo "ghcr.io/andy5995/immortal-barons-rig:docker-$h"
