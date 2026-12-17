# Integration-test rig image. Build from the repo root:
#
#   docker build -f docker/Dockerfile -t immortal-barons-rig .
#
# It holds only the tools: binkd, Synchronet (prebuilt, for BinkIT and
# SBBSecho), and nova-hub + nova-client from upstream at pinned commits.
# Nothing from the repository is copied in: the rig scripts are mounted at
# /ib/rig and the game at /ib/bin when the rig runs
# (docker/rig/build-bins.sh makes them), so the rig always runs the checkout's
# scripts against the checkout's game, and the image changes only when this
# file does. No keys and no game data are baked in.

# Two stages: git, curl and unzip are needed only to fetch and install nova,
# so they stay in the build stage. The final stage is the same base with
# python3 and binkd, and the venvs copied across still find their python.
FROM debian:trixie-slim AS build
# Upstream main of github.com/lime-red, taken 2026-12-17. Bump deliberately.
ARG NOVA_HUB_SHA=195512046451ce6b3575741f2d57d7f6d6083598
ARG NOVA_CLIENT_SHA=9ac8273d9dab6903359d5af146847aa1013a2a00
RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        ca-certificates curl git python3 python3-venv unzip \
    && rm -rf /var/lib/apt/lists/*

# The hub's requirements pin sr-harness from a private tailnet-only git server.
# It is imported lazily by the hub's DOS-game code only, which the IB rig never
# reaches, so that one line is left out. pip itself is removed once the
# packages are in; nothing installs at run time.
RUN fetch() { mkdir -p "$1" && cd "$1" && git init -q \
        && git fetch -q --depth 1 "$2" "$3" && git checkout -q FETCH_HEAD; } \
    && fetch /opt/nova-hub https://github.com/lime-red/nova-hub "$NOVA_HUB_SHA" \
    && fetch /opt/nova-client https://github.com/lime-red/nova-client "$NOVA_CLIENT_SHA" \
    && python3 -m venv /opt/venv-hub \
    && grep -v '^sr-harness @' /opt/nova-hub/requirements.txt > /tmp/hub-requirements.txt \
    && /opt/venv-hub/bin/pip install --no-cache-dir -r /tmp/hub-requirements.txt \
    && python3 -m venv /opt/venv-client \
    && /opt/venv-client/bin/pip install --no-cache-dir -r /opt/nova-client/python/requirements.txt \
    && /opt/venv-hub/bin/python -m pip uninstall -q -y pip \
    && /opt/venv-client/bin/python -m pip uninstall -q -y pip \
    && rm -rf /opt/nova-hub/.git /opt/nova-client/.git

# Synchronet, for its mailer (BinkIT) and tosser (SBBSecho), taken prebuilt
# from github.com/dgcosenza/synchronet-docker: an unpatched source build of
# upstream master on Debian 13. Only what a services-only board needs is
# copied out: exec/ (binaries, their libraries and the scripts), and the stock
# ctrl/, text/ and node.ini each rig board copies, which that image keeps in
# /sbbs/dist. Synchronet 3.22a, commit 49c5226, built 2026-12-17. Bump
# deliberately: docker/README.md, "Bumping the pins".
FROM ghcr.io/dgcosenza/synchronet@sha256:6ebffdea42c40176e67a57501ffe290942a355c51128cc564ab9ecf2501a8c3d AS sbbs

FROM debian:trixie-slim
RUN apt-get update \
    && apt-get install -y --no-install-recommends binkd python3 \
        libarchive13t64 libncursesw6 libnspr4 libssl3t64 libstdc++6 \
    && rm -rf /var/lib/apt/lists/* \
    && useradd -m rig
COPY --from=build --chown=rig /opt/ /opt/
COPY --from=sbbs --chown=rig /sbbs/exec/ /opt/sbbs/exec/
COPY --from=sbbs --chown=rig /sbbs/dist/ctrl/ /opt/sbbs/ctrl/
COPY --from=sbbs --chown=rig /sbbs/dist/text/ /opt/sbbs/text/
COPY --from=sbbs --chown=rig /sbbs/dist/node1/node.ini /opt/sbbs/node1/
# That image gives sbbs cap_net_bind_service. A binary with a capability runs
# in secure mode, where the loader ignores $ORIGIN, so it cannot find
# libsbbs.so outside /sbbs/exec. A plain copy drops the capability; the rig
# binds no low ports.
RUN cp /opt/sbbs/exec/sbbs /tmp/sbbs && mv -f /tmp/sbbs /opt/sbbs/exec/sbbs
USER rig
WORKDIR /home/rig
# docker/rig, mounted read-only. Run through bash so the exec bit is not needed.
ENTRYPOINT ["bash", "/ib/rig/rig"]
CMD ["all"]
