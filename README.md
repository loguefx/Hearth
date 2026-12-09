# Hearth

A private, lean streaming OS for your TV. It boots from a USB stick or SD card on almost
any hardware, opens straight into a clean 10-foot TV interface, and includes its own app
store, casting, HDMI-CEC and over-the-air updates.

## Status

| Milestone | What | State |
|---|---|---|
| **1 · Software** | TV interface, app store, Continue watching, phone remote, HDMI-CEC, Jellyfin + local playback, OTA app updates | **Built** |
| **2 · Device images** | Bootable USB/SD images for any x86_64 PC and Raspberry Pi 3/4/5, safe A/B system updates, install to an internal drive, factory reset, backup/restore | **Built.** PC image verified in a VM (BIOS, UEFI, Secure Boot); Pi image builds in CI, needs a real Pi for the screen |
| **3 · Casting & together** | YouTube (DIAL), AirPlay (+ mirroring), DLNA, Jellyfin "Play on", Spotify Connect, Watch together across TVs and with friends | **Built** |
| **4 · Polish** | Profiles and kids rules, For You, search across services, Live TV, accessibility, privacy page, hardware check | **Built**; real-TV testing in progress |

## Make a bootable stick

```sh
os/build.sh x86_64      # any PC          → build/images/hearth-0.1.0-x86_64.img.xz
os/build.sh rpi         # Pi 3 / 4 / 5    → build/images/hearth-0.1.0-rpi.img.xz
```

Flash with Raspberry Pi Imager or balenaEtcher. Details: [docs/hardware-and-boot.md](docs/hardware-and-boot.md).

## Run it on your PC (dev mode)

Requirements: Go 1.24+, Node 20+, `mpv` (Jellyfin/local playback) and Chromium (streaming
apps open in it as frameless app windows, like on the device). Without Chromium, dev mode
falls back to Firefox tabs with no TV user agent or watch tracking; the device images
always include Chromium and the build fails if it's missing.

```sh
make dev                 # builds everything, runs on http://127.0.0.1:7300
```

- Open **http://127.0.0.1:7300** in a browser (press F11 for full screen) and use the arrow keys,
  Enter (hold for the long-press menu), Esc/Backspace for Back, Home for Home.
- Phone remote: open **http://&lt;your-pc-ip&gt;:7300/remote** on your phone (pairing code shows on the TV).
  In dev mode the daemon listens only where you tell it: `./build/hearthd -dev -listen :7300`.
- UI hot reload: `cd ui && npm run dev` (proxies the API to the running daemon).

## Layout

```
daemon/                 Go: hearthd (single static binary, UI embedded)
  cmd/hearthd        entry point
  cmd/hearth-release         update signing tool
  internal/api          HTTP API, auth (shell cookie / extension key / paired phones)
  internal/catalog      app store: built-in catalog + your own sources
  internal/cec          HDMI-CEC via the kernel CEC framework (cec-ctl)
  internal/input        virtual keyboard (uinput) + remote key reading (evdev)
  internal/launcher     opens apps (Chromium app windows / native), sway workspaces
  internal/player       mpv for native playback
  internal/jellyfin     Jellyfin login, resume, search, progress reporting
  internal/watch        on-device Continue-watching history
  internal/extension    Companion browser extension (watch tracking + Back key)
  internal/update       signed OTA updates with automatic rollback
  internal/speech       spoken feedback (espeak-ng)
ui/                     Svelte 5 TV interface + phone remote
os/                     device images: build.sh, builder (Docker), overlay (files added to the OS)
docs/                   design docs
```

## Docs

| File | What's in it |
|---|---|
| [docs/hardware-and-boot.md](docs/hardware-and-boot.md) | USB boot, supported hardware, one image per architecture |
| [docs/updates.md](docs/updates.md) | How over-the-air updates work and how to publish one |
| [docs/apps.md](docs/apps.md) | Making a Hearth app (`window.hearth`, catalogs); example in `examples/hello-hearth` |
| [docs/ui/01-design-language.md](docs/ui/01-design-language.md) | Colors, type, spacing, focus, motion |
| [docs/ui/02-home.md](docs/ui/02-home.md) | Home screen and Continue watching |
| [docs/ui/03-store.md](docs/ui/03-store.md) | App store |
| [docs/ui/04-player-and-cast.md](docs/ui/04-player-and-cast.md) | Player, casting, quick panel |
| [docs/ui/05-settings-and-setup.md](docs/ui/05-settings-and-setup.md) | First-boot setup and settings (incl. HDMI-CEC, Updates) |
| [docs/ui/06-phone-remote.md](docs/ui/06-phone-remote.md) | Phone remote |
| [docs/ui/07-jellyfin.md](docs/ui/07-jellyfin.md) | Jellyfin sign-in, library and item pages |

## Known limits

- Netflix, Hulu, Max and Disney+ run as web apps with Widevine L3, so resolution is limited
  (about 720p for Netflix, SD for Prime Video). Jellyfin, Plex, local files and YouTube aren't.
- Chromecast casting from Netflix-style phone apps is not possible. YouTube, AirPlay, DLNA
  and Jellyfin casting are (Milestone 3).
- Web services are their normal websites. The remote's arrows move between links and buttons
  (Chromium spatial navigation) and the phone remote types into text boxes; it works, but it
  isn't as smooth as a native TV app.
- Continue watching for web apps reads the service's page while you watch. If a service
  redesigns its player, its tiles fall back to opening the show page until we update the adapter.
