#!/bin/bash
# Boot a built x86_64 image in QEMU and check that it comes up: Hearth answers on its web
# port, and no system service failed. Leaves serial-<mode>.log and screen-<mode>.png next to
# the image. Used by CI (.github/workflows/image.yml); works by hand too:
#   os/builder/ci-boot-check.sh build/images/hearth-<version>-x86_64.img uefi|bios [seconds]
set -euo pipefail
IMG=$(realpath "$1"); MODE=${2:-uefi}; LIMIT=${3:-600}
DIR=$(dirname "$IMG"); NAME=hearth-boot-$MODE; PORT=${PORT:-7380}
cd "$(dirname "$0")/../.."
docker rm -f "$NAME" >/dev/null 2>&1 || true
rm -f "$DIR/serial-$MODE.log" "$DIR/screen-$MODE.ppm"
docker run -d --name "$NAME" --privileged -v /dev:/dev -v "$DIR":/out \
  -v "$PWD/os/builder/boot-test.sh":/usr/local/bin/boot-test.sh:ro -p "127.0.0.1:$PORT:7380" \
  hearth-builder boot-test.sh "/out/$(basename "$IMG")" "$MODE" >/dev/null
trap 'docker rm -f "$NAME" >/dev/null 2>&1 || true' EXIT

echo "Booting $(basename "$IMG") ($MODE), waiting up to ${LIMIT}s for Hearth…"
start=$SECONDS; hello=""
while (( SECONDS - start < LIMIT )); do
  if hello=$(curl -sf -m 3 "http://127.0.0.1:$PORT/api/hello"); then break; fi
  hello=""
  if [ "$(docker inspect -f '{{.State.Running}}' "$NAME" 2>/dev/null)" != true ]; then
    echo "QEMU stopped:"; docker logs --tail 20 "$NAME" || true; break
  fi
  sleep 5
done
took=$((SECONDS - start))
fail=0
if [ -n "$hello" ]; then
  echo "✓ Hearth answered after ${took}s: $hello"
  sleep 30 # let the rest of the services start
else
  echo "✗ Hearth didn't answer within ${LIMIT}s"; fail=1
fi
# A picture of the TV screen.
docker exec "$NAME" sh -c "echo 'screendump /out/screen-$MODE.ppm' | socat - UNIX-CONNECT:/tmp/qemu-monitor" >/dev/null 2>&1 || true
sleep 2
[ -f "$DIR/screen-$MODE.ppm" ] && { convert "$DIR/screen-$MODE.ppm" "$DIR/screen-$MODE.png" 2>/dev/null || magick "$DIR/screen-$MODE.ppm" "$DIR/screen-$MODE.png" 2>/dev/null || true; }
# Services that failed (systemd prints these on the serial console).
LOG=$DIR/serial-$MODE.log
if [ -f "$LOG" ]; then
  failed=$(grep -aE 'Failed to start|\[FAILED\]|hearthd.*(panic|fatal)' "$LOG" | sed 's/\x1b\[[0-9;]*m//g' | sort -u || true)
  if [ -n "$failed" ]; then echo "✗ Failed during boot:"; echo "$failed"; fail=1; else echo "✓ No failed services"; fi
  echo "$(grep -ac . "$LOG") lines of serial log in $LOG"
else
  echo "✗ No serial log"; fail=1
fi
exit $fail
