#!/bin/bash
# Build Hearth device images.   os/build.sh x86_64 | rpi | all
# Output: build/images/hearth-<version>-<target>.img.xz (flash with Raspberry Pi Imager,
# balenaEtcher, or: xzcat file.img.xz | sudo dd of=/dev/sdX bs=4M status=progress)
set -euo pipefail
cd "$(dirname "$0")/.."
VERSION=${VERSION:-0.1.0}
TARGETS=${1:-all}; [ "$TARGETS" = all ] && TARGETS="x86_64 rpi"
make amd64 arm64 VERSION="$VERSION" >/dev/null
docker build -q -t hearth-builder os/builder >/dev/null
for t in $TARGETS; do
  if [ "$t" = rpi ] && [ "$(uname -m)" != aarch64 ] && ! [ -e /proc/sys/fs/binfmt_misc/qemu-aarch64 ]; then
    echo "Registering ARM64 emulation (until next reboot)…"
    docker run --privileged --rm tonistiigi/binfmt --install arm64 >/dev/null
  fi
  mkdir -p build/images
  docker run --rm --privileged -v /dev:/dev -v "$PWD":/src:ro -v "$PWD/build/images":/out \
    -e VERSION="$VERSION" hearth-builder build-image.sh "$t"
done
