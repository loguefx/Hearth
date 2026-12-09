# Over-the-air Updates

You flash a USB stick **once**. After that, every Hearth updates itself over the network.

## Two layers

| Layer | What updates | How | Status |
|---|---|---|---|
| **App** | `hearthd` + the whole TV interface (it's embedded in the binary) | Signed binary swap + restart | **Built** |
| **System** | Kernel, Chromium, drivers, firmware, security fixes | Debian (and Raspberry Pi) package updates, installed into the *other* system slot and tried once (A/B, below) | **Built into the images** |

Most changes (new screens, fixes, new store apps, new service adapters) are app updates:
~8 MB download, about one second of downtime, no reboot.

## How a device updates

```
every 6 h ──► fetch <feed>/<channel>.json
                 │  verify ed25519 signature (public key is built into every Hearth)
                 ▼
            newer version for my CPU (linux/amd64 or linux/arm64)?
                 │  yes, and "Install automatically" is on
                 ▼
            wait until nothing is playing
                 │
                 ▼
            download → check SHA-256 → keep current as hearthd.old → swap → restart
                 │
                 ▼
            new version runs 90 s healthy → confirmed
            new version fails to start twice → previous version restored automatically
```

- **Nothing unsigned ever installs.** A tampered manifest, a manifest signed by another key,
  or a binary whose checksum doesn't match is rejected (covered by tests).
- **Rollback** happens in two places: `hearthd` checks on start, and the systemd
  `ExecStartPre` hook (`os/overlay/common/usr/lib/hearth/rollback-check`) covers a binary that
  crashes before its own code runs.
- **Channels:** `stable` (default) and `beta`, switchable in Settings → Updates.
- **Manual control:** Settings → Updates → Check for updates / Install, or turn auto-install off.
- Dev mode never installs updates (it would overwrite your build).

## One-time setup

1. Create the signing key:
   ```sh
   make keygen
   ```
   This writes `keys/update.pub` (commit it: it gets built into every Hearth) and
   `keys/update.key` (**secret**: it's git-ignored; back it up somewhere safe. If you lose it,
   devices can't be updated without re-flashing).
2. Put the project on GitHub and add a repository secret **`HEARTH_UPDATE_KEY`** with the
   contents of `keys/update.key` (Settings → Secrets and variables → Actions).
3. The feed (`https://github.com/loguefx/Hearth/releases/latest/download`) is the default in
   the Makefile, so every build and image already points at it.

## Shipping an update

```sh
git tag -a v0.2.0 -m "Faster home screen, new store apps"
git push origin v0.2.0
```

GitHub Actions (`.github/workflows/release.yml`) builds both architectures, signs
`stable.json`, and publishes the release. The tag's message becomes the release notes:
its first line and body, one change per line (`- Faster home screen`). After updating,
each TV shows them once ("What's new in Hearth 0.2.0"), and says so if an update didn't
start and the previous version came back. Devices pick it up within 6 hours, or
immediately with Settings → Updates → Check. A tag with a suffix (`v0.3.0-beta.1`) goes
to the beta channel only.

Not using GitHub? `make release VERSION=0.2.0 BASE=https://your-server/hearth` and
upload the three files in `build/` to that folder; point devices' feed at it.

## Verified

The full path was tested end-to-end with a throwaway key: v0.1.0 found v0.2.0 on a local
feed, verified it, installed it and restarted into it (≈0.3 s); after two simulated failed
starts it rolled back to v0.1.0 on its own.

## Safe system updates (A/B slots)

On first boot the drive is laid out as:

```
[boot] [hearth-a: system] [hearth-b: system] [hearth-data: settings, profiles, sign-ins,
                                              Wi-Fi networks, Bluetooth pairings]
```

Every night (`hearth-sysupdate.timer`, ~03:15) `/usr/lib/hearth/slot auto`:

1. checks Debian/Raspberry Pi for package updates (nothing to do → done);
2. copies the running system into the other slot and runs the upgrade **there**; the
   running system is never touched;
3. once nothing is playing and no app is on screen (hearthd keeps `/run/user/1000/hearth/busy`
   while busy), restarts into the updated slot **once** (GRUB `try` in
   `/boot/efi/hearth/grubenv`; on Raspberry Pi 4/5 the firmware's `tryboot`);
4. `hearth-slot-confirm.service` waits for Hearth to answer and stay up 90 s, then makes the
   slot the default. If it doesn't (kernel panic: `panic=10`; Hearth not healthy within
   5 minutes: reboot), the next boot is the old slot, untouched.

Settings → Updates → System updates shows the running slot, a waiting update and the last
update or rollback. `slot status|prepare [--force]|try|confirm` works by hand too.

Slots are chosen by a small GRUB script on the ESP (`/hearth/grub/grub.cfg`, also
`EFI/BOOT/grub.cfg`), shared by legacy BIOS and UEFI boots. On Raspberry Pi each slot's
kernel, initramfs, device trees and overlays live in `slot-a/` / `slot-b/` on the boot
partition (`os_prefix`).

**Verified in the VM** (BIOS, UEFI and UEFI with Secure Boot enforced): first boot adds slot B
and the data partition; a prepared update boots once and is confirmed; a deliberately
broken update (corrupt initramfs) panics, the box comes back on the previous slot by
itself and records the rollback. The Raspberry Pi `tryboot` path needs a real Pi 4/5 to test
(QEMU doesn't emulate the Pi firmware).

**One slot instead:** drives too small for two (less than about twice the system size plus
2 GB) and Raspberry Pi 3 (no `tryboot`) keep a single slot that fills the drive, and get
system updates in place through `unattended-upgrades`, as before.
