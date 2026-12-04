# Home Screen

The screen you see on boot and whenever you press **Home**.

## Layout (1080p, dark theme)

```
┌────────────────────────────────────────────────────────────────────────────────────┐
│                                                                                    │
│   Good evening                              ( ⌕ Search ) ( ⚙ Settings )   8:42    │
│                                                                                    │
│   ┌────────────────────────────────────────────────────────────────────────────┐   │
│   │                                                                            │   │
│   │                 [ backdrop art of the focused item, blurred ]              │   │
│   │                                                                            │   │
│   │   The Expanse                                                              │   │
│   │   S3 · E7  ·  "Delta-V"  ·  24 min left                                    │   │
│   │                                                                            │   │
│   │   ▶ Resume in Jellyfin                                                     │   │
│   └────────────────────────────────────────────────────────────────────────────┘   │
│                                                                                    │
│   Apps                                                                             │
│   ┌────────┐ ┌────────┐ ┌────────┐ ┌────────┐ ┌────────┐ ┌────────┐ ┌────────┐     │
│   │JELLYFIN│ │YOUTUBE │ │NETFLIX │ │  HULU  │ │YT  TV  │ │DISNEY+ │ │   +    │     │
│   └────────┘ └────────┘ └────────┘ └────────┘ └────────┘ └────────┘ └────────┘     │
│                                                                                    │
│   Continue watching                                                                │
│   ╔═══════════════╗ ┌───────────────┐ ┌───────────────┐ ┌───────────────┐          │
│   ║  The Expanse  ║ │Stranger Things│ │  Bluey        │ │  Abbott Elem. │  ›       │
│   ║ ████████░░░░  ║ │ ███░░░░░░░░░  │ │ ██████████░░  │ │ █████░░░░░░░  │          │
│   ║ ▣ Jellyfin    ║ │ ▣ Netflix     │ │ ▣ Disney+     │ │ ▣ Hulu        │          │
│   ╚═══════════════╝ └───────────────┘ └───────────────┘ └───────────────┘          │
│                                                                                    │
└────────────────────────────────────────────────────────────────────────────────────┘
```

## Behavior

- **Hero area:** shows the most recent Continue watching item, then whichever tile is focused
  in that row. Its backdrop cross-fades (200 ms) as focus moves. With nothing to continue
  it collapses, so a new TV opens straight onto the apps.
- **Rows, top to bottom:**
  1. **Apps.** The user's installed apps in the user's order; focus starts here. The last
     tile, `+`, opens the Store.
  2. **Continue watching.** Every show you started, from any service, in one row. Each
     tile carries the service's badge (`▣ Netflix`), and pressing OK opens **that service,
     straight to that episode**. See [Continue watching](#continue-watching) below.
  3. *(optional, off by default)* **From your library.** Jellyfin's recently added items.
- **Top bar:** labelled **Search** and **Settings** buttons and a clock. It's reachable by
  pressing Up from the Apps row. The greeting fades after 5 s.
- **Opening an app** shows its colour and name full screen (like a Chromecast launch
  screen) until the app has drawn its window, instead of a blank screen while it starts.
- **Long-press OK on an app tile** opens a small menu:
  ```
  ┌──────────────────┐
  │  Move            │
  │  App info        │
  │  Sign out        │
  │  Uninstall       │
  └──────────────────┘
  ```
  **Sign out** forgets that service's sign-in on this TV (its cookies and saved data, like
  "Clear data" on a Fire TV); next time it opens at the sign-in page. For Jellyfin it signs
  out of your server. It's also on the app's info page and in Jellyfin's ⚙ menu.

## Continue watching

**Rule: a tile always opens the service you were watching it on.** We never switch you to
a different service or source.

### What happens when you press OK

```
 Tile: Stranger Things · S4 E3 · ▣ Netflix
        │
        ▼
 Netflix web app launches (or resumes if it's already suspended in memory)
        │
        ▼
 Opens the saved deep link  →  netflix.com/watch/<episode-id>
        │
        ▼
 Netflix resumes at its own saved position (the service tracks it on its servers)
```

| Service type | How we know what you were watching | Where OK takes you |
|---|---|---|
| Native (Jellyfin, Plex) | The server's own resume API | Straight into playback at the exact second |
| YouTube (leanback) | The video ID from the player | That video, at the saved time |
| Web apps (Netflix, Hulu, Disney+, Max, Prime, YouTube TV…) | The built-in browser records the page's watch URL, title and playback position while you watch | That service's player page for the episode, which resumes at the service's saved position |
| Live TV (YouTube TV, Hulu Live) | The channel you were on | That channel, live (no progress bar; the tile shows `● LIVE`) |

- **Fallback:** if a service changes its site and we can't read the episode, the tile still
  opens **that service** on the show's page, never a different app. The tile shows a small
  `↗ Open in Netflix` label instead of a progress bar, so it's clear.
- **Same show on two services:** each service keeps its own tile, so you always resume
  where you actually were.
- **Long-press OK on a tile:**
  ```
  ┌──────────────────────────────┐
  │  Resume in Netflix           │
  │  Start from beginning        │
  │  Go to show page             │
  │  Remove from row             │
  └──────────────────────────────┘
  ```
- **Hero area** for a focused tile: the title, `S4 · E3 · 31 min left`, and the button
  reads **▶ Resume in Netflix**, so the destination is always named before you press it.
- **Privacy:** this history stays on the device. Settings → Privacy → *Clear watch history*
  wipes it, and it can be turned off per service.

## Search (`⌕`)

```
┌────────────────────────────────────────────────────────────────────────────────────┐
│   ⌕  expanse▌                                                                      │
│                                                                                    │
│   a b c d e f g h i j k l m       Results                                          │
│   n o p q r s t u v w x y z       ┌─────────┐ ┌─────────┐                          │
│   1 2 3 ␣ ⌫  🎤                    │ Poster  │ │ Poster  │   The Expanse (Jellyfin) │
│                                   └─────────┘ └─────────┘   The Expanse (YouTube)  │
│   Or type on your phone →  tv.local                                                │
└────────────────────────────────────────────────────────────────────────────────────┘
```
- Searches Jellyfin/Plex libraries, installed apps and YouTube.
- A hint points to the phone remote for typing without the on-screen keyboard.

## Empty state (first boot, no apps yet)

```
   Apps
   ┌──────────────────────────────┐
   │   +   Get your first apps    │   ← focused by default
   └──────────────────────────────┘
```
