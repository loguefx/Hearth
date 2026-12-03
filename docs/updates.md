# Over-the-air Updates

You flash a USB stick **once**. After that, every Hearth updates itself over the network.

## Two layers

| Layer | What updates | How | Status |
|---|---|---|---|
| **App** | `hearthd` + the whole TV interface (it's embedded in the binary) | Signed binary swap + restart | **Built** |
| **System** | Kernel, Chromium, drivers, firmware, security fixes | Debian (and Raspberry Pi) package updates, installed automatically; reboots at 04:00 only when a kernel update needs it | **Built into the images** |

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
`stable.json`, and publishes the release. Devices pick it up within 6 hours, or
immediately with Settings → Updates → Check. A tag with a suffix (`v0.3.0-beta.1`) goes
to the beta channel only.

Not using GitHub? `make release VERSION=0.2.0 BASE=https://your-server/hearth` and
upload the three files in `build/` to that folder; point devices' feed at it.

## Verified

The full path was tested end-to-end with a throwaway key: v0.1.0 found v0.2.0 on a local
feed, verified it, installed it and restarted into it (≈0.3 s); after two simulated failed
starts it rolled back to v0.1.0 on its own.

## Later hardening (optional)

Read-only A/B system partitions (whole-OS image swaps with rollback) can be added on top
of this. For now, package updates keep things simpler and identical on every device.
