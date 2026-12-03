# Integration rig

`docker/` holds an image and compose file that run three-board IB leagues over
real [binkd](https://github.com/pgul/binkd) (BSO outbound) and over
[nova-hub](https://github.com/lime-red/nova-hub) and
[nova-client](https://github.com/lime-red/nova-client), with a negative control
that must fail. See [`docker/README.md`](../../docker/README.md) for how to run
it and what each rig proves.

CI runs it in `.github/workflows/rig.yml`. The image does not contain the game:
the rig mounts binaries built from the checkout. `.github/workflows/rig-image.yml`
tags the image by its Dockerfile and publishes it to
`ghcr.io/andy5995/immortal-barons-rig` from trunk.
