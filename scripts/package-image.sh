#!/usr/bin/env bash
set -euo pipefail

: "${BUILD_SHA:?Missing source revision}"
test "$(git rev-parse HEAD)" = "$BUILD_SHA"
(cd build/upstream && sha256sum -c SHA256.txt)
mkdir -p build/image build/docker
tar -xzf build/upstream/Say-It-Server-linux-amd64.tar.gz -C build/image
test "$(cat build/image/commit.txt)" = "$BUILD_SHA"
version=$(cat build/image/version.txt)
image="say-it-server:$version"
if SAYIT_PASSWORD= docker compose config --quiet 2>/dev/null; then
    echo "Compose accepted a missing password" >&2
    exit 1
fi
export SAYIT_PASSWORD="$(cat /proc/sys/kernel/random/uuid)"
test "$(docker compose config --images)" = "$image"
for i in {1..45}; do
    if docker info >/dev/null 2>&1; then break; fi
    sleep 2
done
docker version
docker build --platform linux/amd64 --build-arg VERSION="$version" --build-arg REVISION="$BUILD_SHA" \
    -f deploy/Dockerfile -t "$image" build/image
archive=build/docker/Say-It-Docker-linux-amd64.tar.gz
docker image save "$image" | gzip -1 > "$archive"
docker image rm "$image"
docker image load -i "$archive"
test "$(docker image inspect -f '{{.Architecture}}' "$image")" = amd64
test "$(docker image inspect -f '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$image")" = "$BUILD_SHA"
bash scripts/qa/container.sh
cp compose.yaml build/docker/
(cd build/docker && sha256sum Say-It-Docker-linux-amd64.tar.gz compose.yaml > SHA256.txt)
