#!/usr/bin/env bash
# Build the patched HPE CSI node image (see README.md).
#   hpe-node/build.sh TAG              -> local image $IMAGE_REPO:TAG
#   PUSH=1 hpe-node/build.sh TAG       ... and push it (registry login from $AUTHFILE)
set -euo pipefail
cd "$(dirname "$0")"
TAG="${1:?usage: build.sh TAG, e.g. v3.3.0-sc.1}"
IMAGE="${IMAGE_REPO:-docker.io/shalb/hpe-csi-driver}:${TAG}"
ENGINE="${ENGINE:-$(command -v podman || command -v docker)}"
"$ENGINE" build --platform linux/amd64 -t "$IMAGE" .
echo "built $IMAGE"
if [ "${PUSH:-0}" = 1 ]; then
  if [ "$(basename "$ENGINE")" = podman ]; then
    "$ENGINE" push --authfile "${AUTHFILE:-$HOME/.docker/config.json}" --digestfile digest.txt "$IMAGE"
    echo "pushed $IMAGE@$(cat digest.txt)"; rm -f digest.txt
  else
    "$ENGINE" push "$IMAGE"
  fi
fi
