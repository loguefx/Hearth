#!/bin/bash
# Boot an x86_64 image headless in QEMU. Port 80 → host 7380, screenshots on request.
#   boot-test.sh <image> uefi|bios|secureboot   (GL=1: GPU-accelerated, VNC on :5900)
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
  # Any other changed OS files, laid out as in the image (e.g. /override/rootfs/etc/...).
  [ -d /override/rootfs ] && cp -a --no-preserve=ownership /override/rootfs/. /mnt/t/
  sed -i 's|vt.global_cursor_default=0|vt.global_cursor_default=0 console=ttyS0,115200 ignore_loglevel systemd.journald.forward_to_console=1 systemd.log_target=console|' /mnt/t/boot/grub/grub.cfg
  umount /mnt/t; losetup -d "$LOOP"
fi
FW=()
[ "$MODE" = uefi ] && { cp /usr/share/OVMF/OVMF_VARS_4M.fd /tmp/vars.fd; FW=(-drive if=pflash,format=raw,readonly=on,file=/usr/share/OVMF/OVMF_CODE_4M.fd -drive if=pflash,format=raw,file=/tmp/vars.fd); }
# secureboot: UEFI with Secure Boot enforced and Microsoft's keys enrolled, like a stock PC.
[ "$MODE" = secureboot ] && { cp /usr/share/OVMF/OVMF_VARS_4M.ms.fd /tmp/vars.fd; FW=(-machine q35,smm=on -global driver=cfi.pflash01,property=secure,value=on -drive if=pflash,format=raw,unit=0,readonly=on,file=/usr/share/OVMF/OVMF_CODE_4M.ms.fd -drive if=pflash,format=raw,unit=1,file=/tmp/vars.fd); }
ACCEL=(); [ -e /dev/kvm ] && ACCEL=(-enable-kvm -cpu host)
# BIOS needs a VGA-compatible card to show the firmware/bootloader screens.
GPU=(-vga none -device virtio-gpu-pci,xres=1920,yres=1080)
[ "$MODE" = bios ] && GPU=(-vga none -device virtio-vga,xres=1920,yres=1080)
# GL=1: a 3D-capable virtual GPU rendered on the host's GPU (closer to real hardware).
[ "${GL:-0}" = 1 ] && GPU=(-vga none -device virtio-vga-gl,xres=1920,yres=1080 -display egl-headless,rendernode=/dev/dri/renderD128 -vnc 0.0.0.0:0)
exec qemu-system-x86_64 "${ACCEL[@]}" -m 4096 -smp 4 "${FW[@]}" \
  -drive file=/tmp/test.img,format=raw,if=virtio \
  "${GPU[@]}" $([ "${GL:-0}" = 1 ] || echo -display none) \
  -netdev user,id=n0,hostfwd=tcp::7380-:80 -device virtio-net-pci,netdev=n0 \
  -audiodev none,id=snd0 -device intel-hda -device hda-output,audiodev=snd0 \
  -monitor unix:/tmp/qemu-monitor,server,nowait -serial file:/out/serial-$MODE.log
