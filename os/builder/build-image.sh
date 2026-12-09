#!/bin/bash
# Build one Hearth disk image. Runs inside the builder container:
#   docker run --privileged -v /dev:/dev -v <project>:/src -v <out>:/out hearth-builder build-image.sh x86_64|rpi
set -euo pipefail
TARGET=${1:?target: x86_64 or rpi}
VERSION=${VERSION:-0.1.0}
SRC=/src
OUT=/out
WORK=/work/$TARGET
ROOT=$WORK/rootfs
IMG=$WORK/hearth-$VERSION-$TARGET.img
SUITE=trixie
DEB=http://deb.debian.org/debian
COMP="main contrib non-free non-free-firmware"

log() { echo -e "\n==> $*"; }

COMMON=(
  systemd systemd-sysv systemd-timesyncd systemd-resolved dbus dbus-user-session libpam-systemd udev kmod
  login passwd procps iproute2 ca-certificates curl tzdata
  network-manager wpasupplicant iw wireless-regdb avahi-daemon libnss-mdns
  sway swaybg polkitd plymouth xwayland flatpak
  chromium mpv ffmpeg v4l-utils inputattach
  uxplay gstreamer1.0-plugins-good gstreamer1.0-plugins-bad gstreamer1.0-libav gstreamer1.0-pulseaudio
  pipewire pipewire-pulse wireplumber libspa-0.2-bluetooth bluez shairport-sync libpulse0 pulseaudio-utils
  fonts-noto-core fonts-noto-color-emoji fonts-inter
  libgl1-mesa-dri mesa-va-drivers
  unattended-upgrades cloud-guest-utils e2fsprogs zram-tools initramfs-tools rsync fdisk
  cifs-utils nfs-common espeak-ng
)

case $TARGET in
  x86_64)
    ARCH=amd64
    PKGS=("${COMMON[@]}"
      linux-image-amd64 intel-microcode amd64-microcode
      firmware-linux-free firmware-misc-nonfree firmware-realtek firmware-iwlwifi firmware-atheros
      firmware-amd-graphics firmware-intel-graphics firmware-mediatek firmware-brcm80211 firmware-libertas
      intel-media-va-driver-non-free vainfo
      grub-pc-bin grub-efi-amd64-bin grub-efi-amd64-signed shim-signed grub2-common)
    SOURCES=("deb $DEB $SUITE $COMP" "deb $DEB $SUITE-updates $COMP"
             "deb http://security.debian.org/debian-security $SUITE-security $COMP")
    ;;
  rpi)
    ARCH=arm64
    PKGS=("${COMMON[@]}"
      raspi-firmware linux-image-rpi-v8 firmware-brcm80211 bluez-firmware pi-bluetooth
      raspberrypi-archive-keyring libwidevinecdm0
      # Steam Link: Valve's launcher (it downloads, verifies and updates Steam Link itself),
      # zenity for its first-run progress, and every library on Valve's list
      # (steamlinkdeps.txt) so it never needs to "sudo apt install" on a TV.
      steamlink zenity
      libavcodec61 libavutil59 libdbus-1-3 libdouble-conversion3 libdrm2 libegl1 libepoxy0
      libfontconfig1 libfreetype6 libgbm1 libgles2 libglib2.0-0t64 libgssapi-krb5-2 libharfbuzz0b
      libice6 libinput10 libjpeg62-turbo libmd4c0 libmtdev1t64 libpng16-16t64 libsm6 libudev1
      libwayland-client0 libwayland-egl1 libx11-6 libx11-xcb1 libxcb-icccm4 libxcb-image0
      libxcb-keysyms1 libxcb-randr0 libxcb-render-util0 libxcb-render0 libxcb-shape0 libxcb-shm0
      libxcb-sync1 libxcb-xfixes0 libxcb-xinerama0 libxcb-xinput0 libxcb-xkb1 libxcb1
      libxkbcommon-x11-0 libxkbcommon0 libzstd1 zlib1g)
    SOURCES=("deb $DEB $SUITE $COMP" "deb $DEB $SUITE-updates $COMP"
             "deb http://security.debian.org/debian-security $SUITE-security $COMP"
             "deb [signed-by=/usr/share/keyrings/raspberrypi-archive-keyring.gpg] http://archive.raspberrypi.com/debian $SUITE main")
    ;;
  *) echo "unknown target $TARGET"; exit 2 ;;
esac

mkdir -p "$WORK" "$OUT"
rm -f "$IMG"
if [ "${REUSE_ROOTFS:-0}" = 1 ] && [ -f "$WORK/.rootfs-ok" ]; then
  log "Reusing bootstrapped rootfs (REUSE_ROOTFS=1)"
else
rm -rf "$ROOT" "$WORK/.rootfs-ok"

log "Bootstrapping Debian $SUITE ($ARCH) with ${#PKGS[@]} packages"
mmdebstrap --variant=minbase --arch="$ARCH" --components="$COMP" \
  --aptopt='APT::Install-Recommends "false"' \
  --include="$(IFS=,; echo "${PKGS[*]}")" \
  --setup-hook='mkdir -p "$1/usr/share/keyrings" && cp /usr/share/keyrings/raspberrypi-archive-keyring.gpg "$1/usr/share/keyrings/"' \
  --setup-hook='mkdir -p "$1/boot/firmware"' \
  "$SUITE" "$ROOT" "${SOURCES[@]}"

log "Adding Hearth"
# --no-preserve=ownership: the overlay must be owned by root on the device, not by
# whoever owns the checkout (uid 1000 there is the unprivileged "hearth" user here).
cp -a --no-preserve=ownership "$SRC/os/overlay/common/." "$ROOT/"
cp -a --no-preserve=ownership "$SRC/os/overlay/$TARGET/." "$ROOT/"
install -D -m 0755 "$SRC/build/hearthd-$ARCH" "$ROOT/opt/hearth/bin/hearthd"

# Spotify Connect receiver: librespot (not packaged by Debian), from raspotify's release,
# pinned and checked. Only the librespot program is used; hearthd runs it.
LIBRESPOT_REL=0.48.4
LIBRESPOT_DEB="raspotify_${LIBRESPOT_REL}.librespot.v0.8.0-99b6088_${ARCH}.deb"
case "$ARCH" in
  amd64) LIBRESPOT_SHA=7b228feb0623bf0f9b65904961ad3ad9df8e1f4b07a002ab2388e1ee9385eeed ;;
  arm64) LIBRESPOT_SHA=4d272678f475ad18961563951b6c36e5395c8a85b8d5607d1e3e9f94671108e2 ;;
esac
log "Spotify Connect receiver (librespot from raspotify $LIBRESPOT_REL)"
curl -fsSL -o "$WORK/$LIBRESPOT_DEB" "https://github.com/dtcooper/raspotify/releases/download/$LIBRESPOT_REL/$LIBRESPOT_DEB"
echo "$LIBRESPOT_SHA  $WORK/$LIBRESPOT_DEB" | sha256sum -c -
rm -rf "$WORK/librespot" && dpkg-deb -x "$WORK/$LIBRESPOT_DEB" "$WORK/librespot"
install -m 0755 "$WORK/librespot/usr/bin/librespot" "$ROOT/usr/bin/librespot"

cat > "$ROOT/tmp/setup.sh" <<'SETUP'
set -eux
export DEBIAN_FRONTEND=noninteractive
# Streaming services open in Chromium and Jellyfin plays in mpv: never ship an image without them.
for c in chromium mpv; do command -v $c >/dev/null || { echo "ERROR: $c is missing from the image" >&2; exit 1; }; done
apt-mark manual chromium mpv >/dev/null
for g in render input video audio netdev plugdev; do getent group $g >/dev/null || groupadd -r $g; done
getent group bluetooth >/dev/null || groupadd -r bluetooth
useradd -m -u 1000 -s /bin/bash -G video,render,input,audio,netdev,bluetooth,systemd-journal,plugdev hearth
passwd -l hearth
mkdir -p /var/lib/hearth
chown -R hearth:hearth /opt/hearth /var/lib/hearth
echo hearth > /etc/hostname
printf '127.0.0.1\tlocalhost\n127.0.1.1\thearth\n::1\tlocalhost ip6-localhost ip6-loopback\n' > /etc/hosts
echo 'LANG=C.UTF-8' > /etc/default/locale
systemctl enable hearth-session.service hearthd.service hearth-firstboot.service \
  NetworkManager.service avahi-daemon.service systemd-timesyncd.service systemd-resolved.service \
  zramswap.service unattended-upgrades.service
[ -f /etc/systemd/system/hearth-widevine.timer ] && systemctl enable hearth-widevine.timer
systemctl set-default graphical.target
# Boot screen: Hearth's logo from the bootloader until the TV interface is up.
plymouth-set-default-theme hearth
update-initramfs -u -k all
systemctl enable bluetooth.service hearth-wakeup.service hearth-reset-check.service
# AirPlay: hearthd runs shairport-sync itself, inside the TV's sound session.
systemctl mask shairport-sync.service
systemctl mask getty@tty1.service
: > /etc/machine-id
rm -f /var/lib/dbus/machine-id
apt-get clean
rm -rf /var/lib/apt/lists/* /tmp/setup.sh
# Caches made while building (e.g. Mesa's shader cache) don't belong on a new TV.
rm -rf /home/hearth/.cache /root/.cache
SETUP
# /proc and /sys inside: package hooks need them (raspi-firmware only recognises a chroot
# when /proc is there, and otherwise insists on a mounted boot partition).
mount -t proc proc "$ROOT/proc"; mount -t sysfs sys "$ROOT/sys"
chroot "$ROOT" /bin/bash /tmp/setup.sh
umount "$ROOT/proc" "$ROOT/sys"
touch "$WORK/.rootfs-ok"
fi

log "Creating disk image"
ROOT_USED_MB=$(du -sm --exclude=./proc --exclude=./sys "$ROOT" | cut -f1)
echo "rootfs uses ${ROOT_USED_MB} MB"
# System slot A. Room for years of updates: slot B (made on first boot) is the same size,
# and empty space compresses to nothing in the .xz. Drives too small for two slots grow
# slot A to fill them instead (see /usr/lib/hearth/firstboot).
ROOT_MB=$(( ROOT_USED_MB * 150 / 100 + 1500 ))
if [ "$TARGET" = x86_64 ]; then
  BOOT_MB=256; SIZE_MB=$(( 2 + BOOT_MB + ROOT_MB ))
  truncate -s ${SIZE_MB}M "$IMG"
  sfdisk -q "$IMG" <<PT
label: gpt
size=1MiB, type=21686148-6449-6E6F-744E-656564454649, name="bios"
size=${BOOT_MB}MiB, type=C12A7328-F81F-11D2-BA4B-00A0C93EC93B, name="esp"
type=4F68BCE3-E8CD-4DB1-96E7-FBCAF984B709, name="hearth-a"
PT
else
  BOOT_MB=512; SIZE_MB=$(( 4 + BOOT_MB + ROOT_MB ))
  truncate -s ${SIZE_MB}M "$IMG"
  sfdisk -q "$IMG" <<PT
label: dos
start=4MiB, size=${BOOT_MB}MiB, type=c
start=$(( 4 + BOOT_MB ))MiB, type=83
PT
fi

LOOP=$(losetup -fP --show "$IMG")
trap 'umount -R /mnt/hearth 2>/dev/null || true; losetup -d "$LOOP" 2>/dev/null || true' EXIT
partprobe "$LOOP" 2>/dev/null || true; sleep 1
if [ "$TARGET" = x86_64 ]; then BOOTP=${LOOP}p2; ROOTP=${LOOP}p3; else BOOTP=${LOOP}p1; ROOTP=${LOOP}p2; fi
mkfs.vfat -F 32 -n HEARTHBOOT "$BOOTP" >/dev/null
mkfs.ext4 -q -m 1 -L hearth-a -O ^orphan_file "$ROOTP"
ROOT_UUID=$(blkid -s UUID -o value "$ROOTP")
BOOT_UUID=$(blkid -s UUID -o value "$BOOTP")

mkdir -p /mnt/hearth
mount "$ROOTP" /mnt/hearth
echo "image ${SIZE_MB} MB, root partition planned ${ROOT_MB} MB:"
lsblk -o NAME,SIZE,FSTYPE "$LOOP"; df -h /mnt/hearth | tail -1
# Only Hearth's own data and its self-updating binary may belong to the hearth user.
BAD=$(find "$ROOT" -xdev -uid 1000 -not -path "$ROOT/home/hearth*" -not -path "$ROOT/var/lib/hearth*" \
  -not -path "$ROOT/opt/hearth*" -not -path "$ROOT/run/*" -not -path "$ROOT/tmp/*" | head -20)
if [ -n "$BAD" ]; then echo "Files wrongly owned by the hearth user:"; echo "$BAD"; exit 1; fi
rsync -aHAX --exclude='/boot/firmware/*' "$ROOT/" /mnt/hearth/

if [ "$TARGET" = x86_64 ]; then
  mkdir -p /mnt/hearth/boot/efi
  mount "$BOOTP" /mnt/hearth/boot/efi
  cat > /mnt/hearth/etc/fstab <<FSTAB
LABEL=hearth-a  /          ext4  defaults,noatime,commit=60  0 1
UUID=$BOOT_UUID  /boot/efi  vfat  umask=0077                  0 2
FSTAB
  for d in dev proc sys; do mount --rbind /$d /mnt/hearth/$d; done
  log "Installing bootloaders (legacy BIOS + UEFI with Secure Boot)"
  # Legacy BIOS GRUB keeps its files on the ESP, so BIOS and UEFI boots read the same slot
  # selector (the system partitions come and go between slots).
  chroot /mnt/hearth grub-install --target=i386-pc --recheck --boot-directory=/boot/efi/hearth "$LOOP"
  chroot /mnt/hearth grub-install --target=x86_64-efi --efi-directory=/boot/efi --removable --uefi-secure-boot --no-nvram
  chroot /mnt/hearth update-grub
  chroot /mnt/hearth update-initramfs -u -k all
  log "Slot selector (system slots A/B)"
  CMDLINE=$(sed -n 's/^GRUB_CMDLINE_LINUX_DEFAULT="\(.*\)"/\1/p' /mnt/hearth/etc/default/grub.d/hearth.cfg)
  cat > /mnt/hearth/boot/efi/hearth/grub/grub.cfg <<GRUBCFG
# Hearth: boots system slot A or B. /usr/lib/hearth/slot sets "slot" (the default) and
# "try" (one boot of a freshly updated slot; cleared here before booting it, so a slot
# that fails to come up is never booted twice).
set timeout=0
set timeout_style=hidden
insmod part_gpt
insmod ext2
insmod fat
insmod loadenv
set esp=\$root
load_env --file (\$esp)/hearth/grubenv slot try
if [ -z "\$slot" ]; then set slot=a; fi
set boot=\$slot
if [ "\$try" = a -o "\$try" = b ]; then
  set boot=\$try
  set try=
  save_env --file (\$esp)/hearth/grubenv try
fi
if ! search --no-floppy --set=sys --label hearth-\$boot; then
  set boot=\$slot
  search --no-floppy --set=sys --label hearth-\$boot
fi
if linux (\$sys)/vmlinuz root=LABEL=hearth-\$boot ro $CMDLINE panic=10 hearth.slot=\$boot; then
  initrd (\$sys)/initrd.img
  boot
fi
# The trial slot's kernel didn't even load: start the default slot.
search --no-floppy --set=sys --label hearth-\$slot
linux (\$sys)/vmlinuz root=LABEL=hearth-\$slot ro $CMDLINE panic=10 hearth.slot=\$slot
initrd (\$sys)/initrd.img
boot
GRUBCFG
  cp /mnt/hearth/boot/efi/hearth/grub/grub.cfg /mnt/hearth/boot/efi/EFI/BOOT/grub.cfg
  chroot /mnt/hearth grub-editenv /boot/efi/hearth/grubenv create
  chroot /mnt/hearth grub-editenv /boot/efi/hearth/grubenv set slot=a
else
  PARTUUID=$(blkid -s PTUUID -o value "$LOOP")
  mkdir -p /mnt/hearth/boot/firmware
  mount "$BOOTP" /mnt/hearth/boot/firmware
  cp -r --no-preserve=ownership,mode "$ROOT/boot/firmware/." /mnt/hearth/boot/firmware/
  # System slot A's kernel lives in slot-a/ (the firmware's os_prefix); a trial boot of
  # slot B uses tryboot.txt pointing at slot-b/. See /usr/lib/hearth/slot.
  FW=/mnt/hearth/boot/firmware
  mkdir -p $FW/slot-a
  mv $FW/kernel8.img $FW/initramfs8 $FW/*.dtb $FW/slot-a/
  [ -d $FW/overlays ] && mv $FW/overlays $FW/slot-a/
  # PARTUUID (not LABEL): the kernel finds it even without an initramfs.
  echo "console=tty3 root=PARTUUID=$PARTUUID-02 rootfstype=ext4 fsck.repair=yes rootwait quiet loglevel=3 vt.global_cursor_default=0 logo.nologo cfg80211.ieee80211_regdom=US splash plymouth.ignore-serial-consoles panic=10 hearth.slot=a" \
    > $FW/slot-a/cmdline.txt
  rm -f $FW/cmdline.txt
  sed -i '0,/^arm_64bit=1/s//arm_64bit=1\n# The system slot to boot (A or B).\nos_prefix=slot-a\//' $FW/config.txt
  cat > /mnt/hearth/etc/fstab <<FSTAB
LABEL=hearth-a         /              ext4  defaults,noatime,commit=60  0 1
PARTUUID=$PARTUUID-01  /boot/firmware vfat  defaults                    0 2
FSTAB
  log "Boot partition contents"
  ls /mnt/hearth/boot/firmware | tr '\n' ' '; echo
  for f in slot-a/kernel8.img slot-a/initramfs8 slot-a/bcm2710-rpi-3-b.dtb slot-a/bcm2710-rpi-3-b-plus.dtb slot-a/bcm2711-rpi-4-b.dtb slot-a/bcm2712-rpi-5-b.dtb slot-a/cmdline.txt start4.elf config.txt; do
    [ -e "/mnt/hearth/boot/firmware/$f" ] && echo "  ok      $f" || echo "  MISSING $f"
  done
fi

sync
umount -R /mnt/hearth
losetup -d "$LOOP"; trap - EXIT

log "Compressing"
xz -T0 -6 -k -f "$IMG"
mv "$IMG.xz" "$OUT/"
cp --sparse=always "$IMG" "$OUT/" 2>/dev/null || true
ls -lh "$OUT"/hearth-$VERSION-$TARGET.img*
