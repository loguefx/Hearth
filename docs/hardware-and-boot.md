# Hardware & Boot

## Two images, every device

PCs and ARM boards can't share one boot format, so there are two images. Both run the
same Hearth: identical interface, apps, remote, CEC and updates.

| Image | Runs on | Boot from |
|---|---|---|
| `hearth-<ver>-x86_64.img.xz` | Any 64-bit PC: mini PCs (Intel N100 etc.), NUCs, old laptops and desktops. Legacy BIOS **and** UEFI, Secure Boot on or off | USB stick, SSD |
| `hearth-<ver>-rpi.img.xz` | Raspberry Pi 3, 3B+, 4, 400, 5, CM4/CM5, Zero 2 W | SD card, USB stick, NVMe (Pi 5) |

Flash with Raspberry Pi Imager or balenaEtcher (both take `.img.xz` directly), or
`xzcat hearth-….img.xz | sudo dd of=/dev/sdX bs=4M status=progress`. Plug in, power on.
On first boot the storage grows to fill the stick/card, then setup starts on the TV.

**Pi 3 USB boot:** the 3B+ boots from USB out of the box. The original 3B needs a one-time
setting (`program_usb_boot_mode=1`) or an SD card. Pi 4/5 boot from USB with current firmware.

## What differs by hardware (automatically)

Hearth detects the device and adapts. You don't configure anything.

| | Pi 3 | Pi 4 / 400 | Pi 5 | x86 PC |
|---|---|---|---|---|
| Jellyfin / local video | 1080p H.264 | 4K HEVC | 4K HEVC | up to 4K HDR (depends on GPU) |
| Streaming apps (Netflix…) | Same everywhere: Widevine L3 limit | | | |
| Apps kept in background | 1 | 2 | 2 | 2 (configurable) |
| Animations | lighter | full | full | full |
| HDMI-CEC | built in | built in | built in | Pulse-Eight USB-CEC adapter (auto-detected) |

## Build

```sh
os/build.sh x86_64      # or: rpi | all
```

Docker builds the images (no root on the host besides Docker itself). The Pi image is
built with ARM64 emulation, which `build.sh` registers until the next reboot.
Output lands in `build/images/`.

## What's inside

- **Debian 13 (trixie)** minimal base. Pi images add Raspberry Pi's kernel, firmware,
  Chromium and Widevine packages.
- **sway** as a bare kiosk compositor on tty1 (no desktop, no bars, no cursor), running as the
  unprivileged `hearth` user.
- **hearthd** (`/opt/hearth/bin`) as a system service for that same user, with just two extra
  capabilities: port 80 (`http://hearth.local`) and CEC traffic monitoring.
- **Chromium** for web apps, **mpv** for native playback, **PipeWire** for audio,
  **NetworkManager** for Wi-Fi, **Avahi** for `hearth.local`, compressed RAM swap (zram).
- **Widevine** at `/opt/WidevineCdm` on every device (Pi: Raspberry Pi's package;
  PC: extracted from Google's Chrome package on first boot and refreshed weekly).
- Pi 5 runs the 4K-page kernel (`kernel8.img`) like Pi 3/4: Widevine requires 4K pages.

## Updates

See [updates.md](updates.md): Hearth updates itself (signed, with rollback); the OS
(kernel, Chromium, drivers, security fixes) updates through Debian/Raspberry Pi packages.
The stick is flashed once.

## Footprint targets

- Boot to home screen: under 15 s on a Pi 4 from USB 3, under 8 s on an N100
- Idle RAM: under 400 MB (Chromium shell included)
