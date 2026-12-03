#!/bin/bash
# Boot an x86_64 image headless in QEMU. Port 80 → host 7380, screenshots on request.
#   boot-test.sh <image> uefi|bios
set -euo pipefail
IMG=$1; MODE=${2:-uefi}
cp --sparse=always "$IMG" /tmp/test.img
# Test copies only: send all system logs to the serial port (saved to /out/serial-*.log).
if [ -w /dev/loop-control ]; then
  LOOP=$(losetup -fP --show /tmp/test.img); sleep 1
  mkdir -p /mnt/t && mount "${LOOP}p3" /mnt/t
  # Optional: test newer Hearth files without rebuilding the image.
  [ -f /override/hearthd ] && install -m 0755 -o 1000 -g 1000 /override/hearthd /mnt/t/opt/hearth/bin/hearthd
  [ -f /override/sway.conf ] && cp /override/sway.conf /mnt/t/etc/hearth/sway.conf
  sed -i 's|vt.global_cursor_default=0|vt.global_cursor_default=0 console=ttyS0,115200 systemd.journald.forward_to_console=1 systemd.log_target=console|' /mnt/t/boot/grub/grub.cfg
  umount /mnt/t; losetup -d "$LOOP"
fi
FW=()
[ "$MODE" = uefi ] && { cp /usr/share/OVMF/OVMF_VARS_4M.fd /tmp/vars.fd; FW=(-drive if=pflash,format=raw,readonly=on,file=/usr/share/OVMF/OVMF_CODE_4M.fd -drive if=pflash,format=raw,file=/tmp/vars.fd); }
ACCEL=(); [ -e /dev/kvm ] && ACCEL=(-enable-kvm -cpu host)
# BIOS needs a VGA-compatible card to show the firmware/bootloader screens.
GPU=(-vga none -device virtio-gpu-pci,xres=1920,yres=1080)
[ "$MODE" = bios ] && GPU=(-vga none -device virtio-vga,xres=1920,yres=1080)
exec qemu-system-x86_64 "${ACCEL[@]}" -m 4096 -smp 4 "${FW[@]}" \
  -drive file=/tmp/test.img,format=raw,if=virtio \
  "${GPU[@]}" -display none \
  -netdev user,id=n0,hostfwd=tcp::7380-:80 -device virtio-net-pci,netdev=n0 \
  -monitor unix:/tmp/qemu-monitor,server,nowait -serial file:/out/serial-$MODE.log
