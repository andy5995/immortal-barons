#!/bin/sh
# Prints the rig image reference for this checkout, tagged by its only input,
# docker/Dockerfile as it is on disk, so a run always uses an image built from
# that file. Both CI workflows call it, so they agree.
set -eu
cd "$(dirname "$0")/../.."
h=$(git hash-object docker/Dockerfile | cut -c1-12)
echo "ghcr.io/andy5995/immortal-barons-rig:docker-$h"
