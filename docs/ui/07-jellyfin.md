# Jellyfin

Jellyfin is browsed natively in Hearth's own interface and plays through mpv (full quality,
hardware decoding, no transcoding). Jellyfin's web client is never shown on the TV, so
there's one sign-in and one look.

## Signing in (first time the tile is opened)
1. "Looking for Jellyfin servers…": Jellyfin's own network discovery (UDP 7359).
2. Found → a menu: `Media · 192.168.1.20:8096`, plus **Enter an address…**. None found → the
   address prompt.
3. Username, then password (on screen or on the phone remote).
Errors are plain: "Can't reach … Check the address, and that Jellyfin is running",
"Wrong username or password". Settings → Media → Jellyfin shows who's signed in; signing
out asks first.

## Jellyfin screen
- Top: Jellyfin mark and a menu bar: **Home** · one tab per library (Movies, Shows, …) ·
  **Search** · **⚙** (Refresh, Switch server or user, Sign out). The signed-in user and
  server sit on the right. Hero: the focused item's title and details
  over its backdrop.
- Rows: **Continue watching** (wide, progress bar) · **Next up** (wide) · one row per
  library with its newest posters, ending in an **All movies / All shows** tile (A–Z grid,
  loads more as you scroll).
- OK on a movie or show opens its page; OK on an episode in Continue watching / Next up
  plays it straight away.

## Item page
- Title, year · rating · runtime, description (four lines max), backdrop on the right
  (or the poster when there's no backdrop).
- **Resume from 12:31** + **Start over** when partly watched, otherwise **Play**. For a show
  the button plays the next episode (`Play S2 E4`).
- Shows: season chips (when there's more than one), then a row of episode stills.
- Back from the player returns to this page with the new position.
