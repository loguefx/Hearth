# Player, Casting & Quick Panel

## Native player overlay (Jellyfin, local files, cast video)

Hidden while playing. It appears on any button press and fades after 4 s.

```
┌────────────────────────────────────────────────────────────────────────────────────┐
│                                                                                    │
│                                                                                    │
│                              [ video playing ]                                     │
│                                                                                    │
│                                                                                    │
│                                                                                    │
│   The Expanse                                                                      │
│   S3 · E7  "Delta-V"                                                               │
│                                                                                    │
│   21:14  ━━━━━━━━━━━━━━━━━━━━━━━━━━━●──────────────────────────────  45:02         │
│                                                                                    │
│      ⏮     ⏪10     ╔═══╗     10⏩     ⏭              CC    🔊    ⚙                  │
│                    ║ ⏸ ║                                                           │
│                    ╚═══╝                                                           │
└────────────────────────────────────────────────────────────────────────────────────┘
```
- A gradient appears at the bottom only. The top of the picture stays clean.
- Left/Right while the overlay is hidden skips ±10 s and shows a small toast with no full overlay.
- `⚙` opens audio track, subtitles, quality and speed in a right-side panel.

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
