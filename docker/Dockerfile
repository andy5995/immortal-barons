# Integration-test rig image. Build from the repo root:
#
#   docker build -f docker/Dockerfile -t immortal-barons-rig .
#
# It holds only the tools: binkd, Synchronet (built from source, for BinkIT
# and SBBSecho), and nova-hub + nova-client from upstream at pinned commits.
# Nothing from the repository is copied in: the rig scripts are mounted at
# /ib/rig and the game and rigseed at /ib/bin when the rig runs
# (docker/rig/build-bins.sh makes them), so the rig always runs the checkout's
# scripts against the checkout's game, and the image changes only when this
# file does. No keys and no game data are baked in.

# Two stages: git, curl and unzip are needed only to fetch and install nova,
# so they stay in the build stage. The final stage is the same base with
# python3 and binkd, and the venvs copied across still find their python.
FROM debian:trixie-slim AS build
# Upstream main of github.com/lime-red, taken 2026-12-03. Bump deliberately.
ARG NOVA_HUB_SHA=cac3989897f97f5985bd94360df5f82daa6e2a99
ARG NOVA_CLIENT_SHA=d47f07fb2d84f3cebeb14878dd0852b545ef6cd4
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

# Synchronet, for its mailer (BinkIT) and tosser (SBBSecho). Its makefile is
# not safe to run in parallel from clean: the git headers and the vendored
# JavaScript engine and cryptlib are built first, each in its own step. Only what a
# services-only board needs reaches the final stage: the binaries and their
# libraries in one exec/ (they find each other through $ORIGIN), exec/'s
# scripts, and the stock ctrl/, text/ and node.ini each rig board copies.
FROM debian:trixie-slim AS sbbs
# Upstream master of gitlab.synchro.net/main/sbbs, taken 2026-12-04. Bump deliberately.
ARG SBBS_SHA=f90dc580273435e9412b198b69c8a1338b1cc978
RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        ca-certificates git g++ make pkgconf patch perl python3 unzip zip \
        libarchive-dev libncurses-dev libnspr4-dev libsqlite3-dev libcap-dev \
    && rm -rf /var/lib/apt/lists/*
RUN mkdir /src && cd /src && git init -q \
    && git fetch -q --depth 1 https://gitlab.synchro.net/main/sbbs.git "$SBBS_SHA" \
    && git checkout -q FETCH_HEAD \
    && make -C src/sbbs3 RELEASE=1 gitinfo \
    && make -C src/sbbs3 RELEASE=1 -j"$(nproc)" js \
    && make -C src/sbbs3 RELEASE=1 -j"$(nproc)" cl \
    && make -C src/sbbs3 RELEASE=1 -j"$(nproc)" \
    && mkdir -p /opt/sbbs/node1 \
    && cp -r exec ctrl text /opt/sbbs/ \
    && cp node1/node.ini /opt/sbbs/node1/ \
    && find src/sbbs3 -path '*gcc.linux.*.release/*' -type f \
        \( -name '*.so' -o -perm -u+x \) -exec cp -f {} /opt/sbbs/exec/ \;

FROM debian:trixie-slim
RUN apt-get update \
    && apt-get install -y --no-install-recommends binkd python3 \
        libarchive13t64 libncursesw6 libnspr4 libsqlite3-0 libcap2 \
    && rm -rf /var/lib/apt/lists/* \
    && useradd -m rig
COPY --from=build --chown=rig /opt/ /opt/
COPY --from=sbbs --chown=rig /opt/sbbs/ /opt/sbbs/
USER rig
WORKDIR /home/rig
# docker/rig, mounted read-only. Run through bash so the exec bit is not needed.
ENTRYPOINT ["bash", "/ib/rig/rig"]
CMD ["all"]
