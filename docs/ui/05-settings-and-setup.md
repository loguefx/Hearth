# First-Boot Setup & Settings

## First boot (four screens, under 1 minute)

```
  1 ─────────────── 2 ─────────────── 3 ─────────────── 4
  Language          Network           Name this TV      Pick apps
```

### 1 · Language
```
┌────────────────────────────────────────────────────────────────────────────────────┐
│                                                                                    │
│                                  Hearth                                         │
│                                                                                    │
│                         ╔══════════════════════════╗                               │
│                         ║  English (US)            ║                               │
│                         ╚══════════════════════════╝                               │
│                           Español                                                  │
│                           Français                                                 │
│                           Deutsch                                                  │
│                                                                                    │
│                              ● ○ ○ ○                                               │
└────────────────────────────────────────────────────────────────────────────────────┘
```

### 2 · Network
- Ethernet is detected, so this step is skipped.
- On Wi-Fi it shows a network list. Typing the password can be done on screen **or** by
  scanning a QR code on your phone:
```
   Home 5G    🔒
   ┌──────────────────────────┐      Easier: scan with your phone
   │ ••••••••▌                │      ┌────────┐
   └──────────────────────────┘      │ ▄▀▄ ▀▄ │
   a b c d e f g …                   │ ▀▄ ▀▄▀ │
                                     └────────┘
```

### 3 · Name this TV
`Living Room` (default suggestions: Living Room, Bedroom, Basement, Office). This is the
name phones see when casting.

### 4 · Pick apps
A grid of the popular apps with checkboxes. Jellyfin, YouTube and Local Files are pre-checked.
**Done** lands on Home with them installed.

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
