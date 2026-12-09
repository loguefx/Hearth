# First-Boot Setup & Settings

## First boot (four screens, under a minute)

```
  1 ─────────────── 2 ─────────────── 3 ─────────────── 4
  Network           Name this TV      What time is it?  Pick apps
```

Content sits centred (a little above the middle), with "Hearth" above it and progress dots
at the bottom. There is no language screen while English is the only translation.

### 1 · Network
- Already online (Ethernet, or Wi-Fi from before): "You're connected ✓ Ethernet" for a
  moment, then it moves on by itself.
- Otherwise a Wi-Fi list; the password is typed on screen or on the phone remote.
  **Skip for now** is always there.

### 2 · Name this TV
Chips: Living Room, Bedroom, Basement, Office, Kitchen, **Type a name…**. Phones see this
name when they cast or pair.

### 3 · What time is it?
Eight big buttons in a 2 × 4 grid: the current time in Eastern, Central, Mountain, Arizona,
Pacific, Alaska and Hawaii, plus **Somewhere else…** (region → city). You pick the one that
matches your clock; no need to know the zone's name. Skipped in dev mode. A TV still on UTC
also takes the time zone of the first phone that pairs.

### 4 · Pick apps
A grid of every app in full brand colour. Jellyfin, YouTube and Local Files start selected;
selected tiles get an accent border and a filled check. **Done · N apps** lands on Home.

Signing in to services happens the first time you open them (Jellyfin: the TV finds servers
on the network, then asks for a username and password), so setup stays short.

## Settings

Settings is a two-pane layout: categories on the left and options on the right.

```
┌────────────────────────────────────────────────────────────────────────────────────┐
│   Settings                                                                         │
│                                                                                    │
│   ╔════════════════╗   Display                                                     │
│   ║  Display       ║                                                               │
│   ╚════════════════╝   Resolution            Auto (3840×2160 @ 60)      ›          │
│     Sound              Match frame rate      On                         ●          │
│     Network            HDR                   Auto                       ›          │
│     Casting            Overscan              Adjust…                    ›          │
│     Remotes            Theme                 Dark                       ›          │
│     Apps               Reduce motion         Off                        ○          │
│     Privacy                                                                        │
│     System                                                                         │
│     About                                                                          │
└────────────────────────────────────────────────────────────────────────────────────┘
```

| Category | Contents |
|---|---|
| Profiles | People in the home, kids profiles (apps, ratings, daily watching time, bedtime), parent PIN, erase one person's data |
| Display | Resolution, frame-rate matching, HDR, fit to screen, theme, accent, screensaver, reduce motion |
| Sound | Output (HDMI/optical/Bluetooth), surround passthrough, volume |
| Accessibility | Text size (large / larger), high contrast, spoken feedback (espeak-ng reads what's focused and messages), reduce motion; subtitles: always on, size, style (outline / dark band / yellow) for Hearth's player |
| Network | Wi-Fi, Ethernet, IP info |
| Casting | YouTube / AirPlay / DLNA / Jellyfin / Spotify toggles, guest policy (Ask/Allow/Block) |
| HDMI-CEC | See below |
| Remotes | Phone remote QR code, **secure address** (https through the homelab: phones get the microphone), paired phones, TV remote, IR remotes |
| Media | Jellyfin sign-in, media folders, **network folders** (SMB / NFS, read-only), player |
| Apps | Store, store sources, apps kept running |
| Privacy | TMDB key, country, watch history per app, analytics: **none collected**; **what this TV keeps** (with sizes) and **what it connects to** (worked out from the settings in use) |
| Updates | Check / install, install automatically (default on), channel (stable/beta), current version, system updates (A/B). See [../updates.md](../updates.md) |
| System | Sleep, sleep with the TV / when idle, deep sleep, **power use this week**, time zone, **install on this device**, restart, power off, run setup again, back up settings (phone), **erase and reset** |
| About | Device, hardware tier (★★★), what decodes in hardware, diagnostics, version |
| Hardware check | What only a real TV can show (picture, sound, surround, video decoding, HDR, CEC, network, Bluetooth, Widevine, phone remote): Hearth fills in what it can tell, you answer the rest; answers go into the diagnostics download |

### Backup, reset and install

- **Backup** (phone remote → Apps → Download a backup): one JSON file with settings,
  profiles and the parent PIN (hashed), Continue watching, learned IR remotes and saved
  parties. Not in it: sign-ins (Jellyfin tokens, web app cookies), paired phones, linked TVs,
  Wi-Fi passwords, Bluetooth pairings. **Restore** from the same tab, or from the first step
  of phone setup on a new box; settings that belong to the box and its TV (screen mode, fit
  to screen, sound delay, CEC device) stay as they are.
- **Erase and reset** (System, parent PIN in a kids profile): erases Hearth's data, the
  hearth user's home (web app data, Flathub apps), Wi-Fi networks and Bluetooth pairings,
  then restarts into first-time setup. The system and its update slots stay. Without a
  working screen or remote: put a file named `hearth-reset` (any extension) on the drive's
  `HEARTHBOOT` partition from any computer; Hearth erases itself on the next start.
- **Install on this device** (System, when running from a USB stick or SD card): copies
  Hearth onto an internal drive (SSD, NVMe, eMMC; a USB SSD on a Pi), keeping everything.
  The stick's boot area is copied as it is, slot A gets the running system and your data,
  and the drive's first start lays out slot B and the data partition like a fresh flash.
  When it's done: power off, remove the stick, power on. Needs 16 GB or more.

## HDMI-CEC

```
┌────────────────────────────────────────────────────────────────────────────────────┐
│   Settings                                                                         │
│                        ● Connected to Samsung TV                                   │
│     …                    vc4-hdmi-0 · address 1.0.0.0 · remote keys via kernel     │
│   ╔════════════════╗                                                               │
│   ║  HDMI-CEC      ║   HDMI-CEC                                          ●        │
│   ╚════════════════╝   Turn the TV on                                    ●        │
│     Remotes            Switch the TV to Hearth                        ●        │
│     …                  Pause when the TV turns off                       ●        │
│                        Turn the TV off with Hearth                    ○        │
│                        Volume through TV or receiver                     ●        │
│                        Test: turn TV on / off                            ›        │
│                        Look for CEC again                                ›        │
└────────────────────────────────────────────────────────────────────────────────────┘
```

- **Your TV's own remote drives Hearth.** Arrows/OK/Back/Home/Play/Pause, in the shell
  *and* inside apps (keys are re-sent through a virtual keyboard to whatever is in front).
- **TV on + switch input** at boot, when opening an app, and when something is cast.
- **TV off → pause.** Turning the TV off pauses whatever is playing.
- **Volume** from the phone remote goes to the TV or soundbar.
- Works on Raspberry Pi 4/5 out of the box; most PCs need a Pulse-Eight USB-CEC adapter
  (the status line says so when none is found).
