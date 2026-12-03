# Hardware & Boot

## Short answer

Yes, it can boot from a USB stick. "All hardware" in practice means **two images**, because
PCs and ARM boards can't share a single boot format:

| Image | Runs on | Boot media |
|---|---|---|
| `hearth-x86_64.img` | Almost any 64-bit PC from about 2012 on: Intel N100 / NUC mini PCs, old laptops, desktops, Steam Deck | USB stick, SSD |
| `hearth-arm64-rpi.img` | Raspberry Pi 4, Pi 5, Pi 400, CM4/CM5 | USB stick, SD card, NVMe (Pi 5) |
| *(later)* `hearth-arm64-generic.img` | Other ARM boards with UEFI or mainline support (Rockchip RK3588 boards and similar) | USB, SD |

Users flash with Raspberry Pi Imager, balenaEtcher or `dd`, plug it in and boot. Nothing
gets installed to the device's internal drive unless they choose "Install to disk" in settings.

## How one image handles many devices

- **Kernel with broad drivers:** the x86 image ships the standard driver set (Intel, AMD and
  NVIDIA GPUs; common Wi-Fi and Bluetooth chips), the same approach as live Linux USBs.
- **Auto-detected video decode:** at boot we check what the GPU can decode in hardware
  (VA-API on Intel/AMD, V4L2 on the Pi, NVDEC on NVIDIA) and configure the player to match.
- **Read-only system plus a writable data partition:**
  ```
  USB stick
  ├── EFI / boot      (bootloader: systemd-boot on PC, Pi firmware on ARM)
  ├── system A  (ro)  ← running OS, compressed squashfs
  ├── system B  (ro)  ← update slot; switches on reboot and rolls back if it fails
  └── data      (rw)  ← logins, settings, downloaded apps (expands to fill the stick)
  ```
  The system can't get corrupted by pulling the plug, and updates are atomic.
- **Secure Boot:** shim-signed for PCs where possible. Otherwise the user disables Secure Boot once.

## Hardware tiers (what the UI shows in Settings → About)

| Tier | Example | Experience |
|---|---|---|
| ★★★ | Intel N100 mini PC (~$120) | Smooth 4K HDR Jellyfin, everything instant |
| ★★☆ | Raspberry Pi 5 / Pi 4 | 4K HEVC Jellyfin, 1080p everything else, YouTube in software decode on Pi 5 |
| ★☆☆ | Old laptop, Pi 3 (unsupported) | 1080p, slower UI animations (auto-reduced) |

## Footprint targets

- Image size: under 1.2 GB (most of it is Chromium)
- Boot to home screen: under 10 s on a Pi 5 from USB 3, under 6 s on an N100
- Idle RAM: under 300 MB
