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
| Display | Resolution, frame-rate matching, HDR, overscan, theme, reduce motion |
| Sound | Output (HDMI/optical/Bluetooth), passthrough (AC3/DTS/Atmos), volume leveling |
| Network | Wi-Fi, Ethernet, IP info |
| Casting | YouTube / AirPlay / DLNA / Jellyfin toggles, guest policy (Ask/Allow/Block), TV name |
| HDMI-CEC | See below |
| Remotes | TV remote status, paired phones, phone remote QR code, Bluetooth remotes/gamepads |
| Media | Jellyfin sign-in, media folders, player |
| Apps | Installed apps, storage used, store sources |
| Privacy | Clear watch history, per-app data reset, analytics: **none collected** (stated plainly) |
| Updates | Check / install, install automatically (default on), channel (stable/beta), current version. See [../updates.md](../updates.md) |
| System | Time zone (set automatically from the first paired phone), install to internal disk, restart, power off, run setup again, factory reset |
| About | Device, hardware tier (★★★), what decodes in hardware, version |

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
