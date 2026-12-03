# Integration-test rig image. Build from the repo root:
#
#   docker build -f docker/Dockerfile -t immortal-barons-rig .
#
# It holds only the tools: binkd, and nova-hub + nova-client from upstream at
# pinned commits, with the rig scripts. It does NOT contain Immortal Barons: the
# game and rigseed are mounted at /ib/bin when the rig runs (docker/rig/build-bins.sh
# makes them), so the rig always tests the checkout and the image changes only
# when the tooling does. No keys and no game data are baked in.

FROM debian:trixie-slim
# Upstream main of github.com/lime-red, taken 2026-12-03. Bump deliberately.
ARG NOVA_HUB_SHA=cac3989897f97f5985bd94360df5f82daa6e2a99
ARG NOVA_CLIENT_SHA=d47f07fb2d84f3cebeb14878dd0852b545ef6cd4
RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        binkd ca-certificates curl git python3 python3-venv unzip \
    && rm -rf /var/lib/apt/lists/*

# The hub's requirements pin sr-harness from a private tailnet-only git server.
# It is imported lazily by the hub's DOS-game code only, which the IB rig never
# reaches, so that one line is left out.
RUN fetch() { mkdir -p "$1" && cd "$1" && git init -q \
        && git fetch -q --depth 1 "$2" "$3" && git checkout -q FETCH_HEAD; } \
    && fetch /opt/nova-hub https://github.com/lime-red/nova-hub "$NOVA_HUB_SHA" \
    && fetch /opt/nova-client https://github.com/lime-red/nova-client "$NOVA_CLIENT_SHA" \
    && python3 -m venv /opt/venv-hub \
    && grep -v '^sr-harness @' /opt/nova-hub/requirements.txt > /tmp/hub-requirements.txt \
    && /opt/venv-hub/bin/pip install --no-cache-dir -r /tmp/hub-requirements.txt \
    && python3 -m venv /opt/venv-client \
    && /opt/venv-client/bin/pip install --no-cache-dir -r /opt/nova-client/python/requirements.txt \
    && rm -rf /opt/nova-hub/.git /opt/nova-client/.git

COPY docker/rig/ /opt/rig/
RUN chmod +x /opt/rig/rig \
    && ln -s /opt/rig/rig /usr/local/bin/rig \
    && useradd -m rig \
    && chown -R rig /opt/nova-hub /opt/nova-client
USER rig
WORKDIR /home/rig
ENTRYPOINT ["rig"]
CMD ["all"]
