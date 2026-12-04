# Player, Casting & Quick Panel

## Native player overlay (Jellyfin, local files, cast video)

Styled after Chromecast with Google TV. Drawn by `daemon/internal/player/hearth.lua`, an
mpv script; the remote's buttons reach it as `script-message hearth <key>`.

```
┌────────────────────────────────────────────────────────────────────────────────────┐
│                                                                                    │
│                              [ video playing ]                                     │
│                                                       ┌────────────────────────┐   │
│                                                       │ Playback               │   │
│                                                       │ ┌────────────────────┐ │   │
│                                                       │ │ Subtitles  English │ │   │
│                                                       │ └────────────────────┘ │   │
│                                                       │   Audio      English   │   │
│   ┌───────┐                                           │   Speed      Normal    │   │
│   │ 21:44 │   ← where you'll land                     └────────────────────────┘   │
│   └───────┘                                                                        │
│   ━━━━━━━━━━━━━━━━━━━━━━●───────────────────────────────────────────────────────   │
│   21:44   +0:30                                                          45:02     │
└────────────────────────────────────────────────────────────────────────────────────┘
```
- Hidden while playing. Any button shows it (title, progress bar, elapsed and total time
  over a soft gradient at the bottom); it fades after 4 s, and stays while paused.
- **◀ / ▶** skip 10 s per press and add up while you keep pressing (+10, +20, +30…). A bubble
  above the bar shows where you'll land, and the jump happens once you stop pressing.
  **OK** jumps right away; **Back** cancels. Rewind / Fast-forward buttons skip 30 s.
- **OK** pauses and plays. While paused, a round play badge sits in the middle.
- **▼** (or the remote's menu button) opens **Playback**: subtitles, audio language and
  speed. Track names show languages in words ("English", not "eng").
- Subtitles move up while the controls are showing, so they never sit under the bar.
- **Back** stops playback and returns to the page you played from.

## Incoming cast

When a phone casts (YouTube, AirPlay, DLNA or Jellyfin "Play on"), a small toast appears first:

```
                                              ┌──────────────────────────────────┐
                                              │  📱 Sam's iPhone is casting      │
                                              │     "Lo-fi beats"  · AirPlay     │
                                              └──────────────────────────────────┘
```
- If nothing is playing, playback starts immediately.
- If something is playing, the toast becomes a choice (auto-accept after 10 s is configurable):
  ```
  ┌────────────────────────────────────────┐
  │  Sam's iPhone wants to cast            │
  │  ╔══════════╗  ┌──────────┐            │
  │  ║  Allow   ║  │  Ignore  │            │
  │  ╚══════════╝  └──────────┘            │
  └────────────────────────────────────────┘
  ```
- Guests (unknown devices) can be set to **Ask / Allow / Block** in Settings.

## Quick panel (long-press Home, or the ≡ button on the phone remote)

It slides in from the right over whatever is running, and the app keeps playing behind it.

```
                                         ┌──────────────────────────────┐
                                         │  Quick panel                 │
                                         │                              │
                                         │  ▶ Now: Netflix              │
                                         │                              │
                                         │  ┌────┐ ┌────┐ ┌────┐        │
                                         │  │ 🔊 │ │ 🌙 │ │ ⏻  │        │
                                         │  │ Vol│ │Sleep│ │Off │        │
                                         │  └────┘ └────┘ └────┘        │
                                         │                              │
                                         │  Cast receiving   ● On       │
                                         │  Wi-Fi            Home 5G    │
                                         │  Recent apps                 │
                                         │   Jellyfin  ·  YouTube       │
                                         └──────────────────────────────┘
```

## Web apps (Netflix, Hulu, …)

- These run full-screen, and the service's own interface is shown as-is.
- **Back on the service's home screen** returns to our Home. Otherwise Back goes to the
  service's own back.
- **Home** always returns to our Home, and the app is suspended to save RAM.
