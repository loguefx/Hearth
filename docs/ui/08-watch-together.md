# Watch Together

One feature, every app: several Hearth TVs play the same thing at the same moment.

- **Same house, "one screen":** the TVs in your home act as one TV. Start something on the
  living-room TV, add the kitchen and bedroom TVs, and they all play it in lock-step. Any
  remote or phone controls all of them; Continue watching is updated once, for one profile.
- **Friends in other houses:** a watch party. Everyone's pause, play and seek happen at the
  same moment on every TV in the party.

Both work in Jellyfin, Netflix, Hulu, YouTube, YouTube TV, Disney+, Max, Prime Video and the
other web apps, and in Live TV. A party can mix both: three TVs in your house plus a friend.

Decided (2026-12-06): sound on every TV by default, mute any of them; friends reach the party
through your homelab's HTTPS (no third-party service); no chat/reactions/voice for now.

---

## What it can't do (on purpose)

- **It never forwards one TV's picture to another.** Netflix, Hulu, Disney+, Max, Prime and
  YouTube TV protect their video so it can't be captured and resent, and getting around that
  is off-limits. Every TV streams its own copy.
- **So every TV counts as a stream on that subscription.** Hearth knows the usual limits and
  warns before a TV joins if you'd go over (it can't see your plan, so it asks once and
  remembers):

  | Service | Streams at once |
  |---|---|
  | Netflix | 2 (Standard) · 4 (Premium) |
  | Hulu | 2 · unlimited with the add-on |
  | YouTube TV | 3 |
  | Disney+ | 2–4 depending on plan |
  | Max | 2–4 depending on plan |
  | Prime Video | 3 |
  | Jellyfin, YouTube, Live TV | no limit from Hearth's side |

- **Live TV from an HDHomeRun is the exception:** that signal is yours, so the first TV
  shares its tuner with the others and the whole house uses one tuner.
- **Each TV must be signed in to the service.** A TV that isn't shows "Sign in to Netflix to
  join" with the phone-assisted sign-in.

---

## Screens

### Starting: the pause screen (any app)

The pause screen gets one new button. Pressing it opens the Watch Together panel.

```
┌────────────────────────────────────────────────────────────────────────────────────┐
│                                                                                    │
│   The Bear                                                                         │
│   S3 · E2  ·  "Next"                                                    Hulu       │
│                                                                                    │
│   ━━━━━━━━━━━━━━━━━━━━━━━━━━━●──────────────────────────────  18:42 / 31:10       │
│                                                                                    │
│   ( ▶ Resume )  ( Subtitles )  ( Audio )  ( ⧉ Watch together )                     │
│                                                                                    │
└────────────────────────────────────────────────────────────────────────────────────┘
```

### The Watch Together panel

A side panel over the paused video. TVs in the house are listed first: one press adds a TV.

```
                                         ┌──────────────────────────────────────────┐
                                         │  Watch together                          │
                                         │                                          │
                                         │  TVs in this house                       │
                                         │  ┌────────────────────────────────────┐  │
                                         │  │ ▣ Living room   this TV      🔊    │  │
                                         │  └────────────────────────────────────┘  │
                                         │  ╔════════════════════════════════════╗  │
                                         │  ║ ▢ Kitchen       add               ║  │
                                         │  ╚════════════════════════════════════╝  │
                                         │  ┌────────────────────────────────────┐  │
                                         │  │ ▢ Bedroom       off · wakes it     │  │
                                         │  └────────────────────────────────────┘  │
                                         │                                          │
                                         │  Friends                                 │
                                         │  ┌────────────────────────────────────┐  │
                                         │  │ ＋ Invite friends                   │  │
                                         │  └────────────────────────────────────┘  │
                                         │                                          │
                                         │  Hulu: 1 of 2 streams in use             │
                                         └──────────────────────────────────────────┘
```

- **Bedroom off:** adding it wakes that TV (CEC power-on via its Hearth box, as with
  handoff today).
- The stream line appears only for services with limits. At the limit, "add" turns into
  "Hulu allows 2 at once" and the row is dimmed.

### On the TV that's added

No prompt by default (it's your house); the TV wakes, shows a short card, then the video
starts in step with the others.

```
┌────────────────────────────────────────────────────────────────────────────────────┐
│                                                                                    │
│                                                                                    │
│                          ⧉  Joining Living room                                    │
│                          The Bear · S3 E2 · Hulu                                   │
│                                                                                    │
│                          ━━━━━━━━━━━━━━━●───────  getting in step                 │
│                                                                                    │
│                          Back = leave · Mute with your remote                      │
│                                                                                    │
└────────────────────────────────────────────────────────────────────────────────────┘
```

If the profile on that TV is a kids profile and the show isn't allowed for it, it asks for
the parent PIN instead of joining.

### While playing together

A small badge in the corner for 4 seconds after any change (someone joined, someone paused):

```
                                                          ┌──────────────────────────┐
                                                          │ ⧉ 3 TVs · Kitchen paused │
                                                          └──────────────────────────┘
```

Pause, seek, next episode, subtitles-off etc. from **any** TV's remote or any phone apply to
the whole group (subtitles and volume stay per TV). The pause screen shows who is in it.

### Inviting friends

"Invite friends" shows a QR code and a short link. The friend opens it on their phone (or
types the code on their Hearth TV under Watch Together → Join).

```
┌────────────────────────────────────────────────────────────────────────────────────┐
│                                                                                    │
│   Invite friends to The Bear                                                       │
│                                                                                    │
│   ┌──────────────┐     Scan with a phone, or on their Hearth TV:                   │
│   │ ▄▄▄ ▄ ▄▄▄    │     Watch together → Join → code                                │
│   │ █▄█ ▀▄ █▄█   │                                                                 │
│   │ ▄▄▄▀▄▀▄ ▄▄   │         K7  ·  4M  ·  Q2                                         │
│   └──────────────┘                                                                 │
│                        party.hearth.example.net/j/K74MQ2                           │
│                                                                                    │
│   Works until the party ends · They need their own Hulu                            │
│                                                                                    │
└────────────────────────────────────────────────────────────────────────────────────┘
```

- **Netflix, Hulu, etc.:** the friend uses their own subscription. When they join, their TV
  checks it has the service; if not, the host sees "Sam doesn't have Hulu" and the friend sees
  where else the title is (TMDB watch providers), or nothing to join.
- **Jellyfin:** the friend watches from your server. The invite creates a guest Jellyfin
  account (no library besides what you're watching, deleted when the party ends unless you
  keep it). Friends can also join from Jellyfin's own phone/TV apps, which use SyncPlay.

### Joining from a friend's Hearth TV

```
┌────────────────────────────────────────────────────────────────────────────────────┐
│                                                                                    │
│   Join a watch party                                                               │
│                                                                                    │
│      ┌────┐ ┌────┐   ┌────┐ ┌────┐   ┌────┐ ┌────┐                                 │
│      │ K  │ │ 7  │ · │ 4  │ │ M  │ · │ Q  │ │ 2  │                                 │
│      └────┘ └────┘   └────┘ └────┘   └────┘ └────┘                                 │
│                                                                                    │
│      Alex's party · The Bear S3 E2 · Hulu · 2 TVs                                  │
│                                                                                    │
│      ( Join )                                                                      │
│                                                                                    │
└────────────────────────────────────────────────────────────────────────────────────┘
```

### Settings → Watch together

- **Address for friends:** `party.hearth.example.net` (your homelab's HTTPS name) · Test it
- **Stream limits:** your plan per service (Netflix Standard / Premium …)
- **TVs join without asking:** On (same house) · friends always ask the host
- **Sound on TVs that join:** On

---

## How it works

### The group

One TV is the **host** (the one you started on). The host runs the party inside `hearthd`:

```
                 house (LAN, linked peers)                      internet (HTTPS via homelab)
 ┌───────────┐   state + clock   ┌───────────┐                 ┌──────────────────┐
 │  Kitchen  │◀────────────────▶│Living room│◀───────────────▶│ Friend's Hearth  │
 │ (member)  │   commands        │  (host)   │   wss://party…  │ (member)         │
 └───────────┘                   └───────────┘                 └──────────────────┘
                                       ▲  Jellyfin items: SyncPlay group on your server
                                       ▼  (Jellyfin's own apps can join that side)
                                 ┌───────────┐
                                 │ Jellyfin  │
                                 └───────────┘
```

- **Members** talk to the host over one WebSocket: same-house TVs over the existing peer link
  (already paired and authenticated), friends over `wss://` through your homelab.
- **State** is one small record the host owns:
  `{item, source app, playing, position, rate, at: host-clock time, members}`.
  Commands from anyone (pause, seek, next) go to the host, which updates the state and sends
  it to everyone with a start time slightly in the future (~150 ms on LAN, ~400 ms with
  friends) so everyone acts at the same instant.
- **Clock sync:** NTP-style pings on the same socket (best of 8, refreshed every 30 s), so each
  member knows the host's clock to ~1 ms on a wired LAN.
- **Staying in step:** each member compares where it is with where it should be:
  - more than 1 s off → seek;
  - 20 ms–1 s off → play 3–5 % faster/slower until caught up (inaudible);
  - under 20 ms → leave it.
  If a member buffers or hits an ad, it reports "waiting"; the host pauses everyone and
  resumes together when all are ready (as SyncPlay does).
- **Host leaves / goes to standby:** the longest-joined same-house TV becomes host; friends
  are re-pointed automatically. If nobody in the house is left, the party ends.

### Per source

| Source | How each TV plays it | How Hearth controls it | Expected sync |
|---|---|---|---|
| Jellyfin, local files | mpv (Hearth's player) | mpv IPC: `speed`, `seek`, `pause` | ±10 ms |
| Live TV (HDHomeRun) | mpv; host shares its tuner stream over the LAN | as above | ±20 ms |
| YouTube, YouTube TV, Twitch, Tubi, Pluto | Chromium app | extension: `<video>` `playbackRate` / `currentTime` | ±20–40 ms |
| Hulu, Disney+, Max, Prime, Peacock, Paramount+ | Chromium app | extension site adapters (some sites break if the video is moved by script, so they use the site's own player calls) | ±40–100 ms |
| Netflix | Chromium app | Netflix's own player API (moving the `<video>` directly shows an error) | ±50–150 ms |
| Native apps (Plex HTPC, Steam Link, Moonlight) | — | not supported | — |

The web numbers are targets to confirm on real TVs: services differ in how finely they let a
script seek. Where a site can't hold ±20 ms, two TVs in earshot may sound slightly hollow;
muting one fixes it.

**Ads (Hulu with ads, YouTube TV, Peacock):** the adapters report "ad playing". Members
waiting on someone else's ad see "Waiting for Kitchen's ad to finish" and resume together.

**Live streams (YouTube TV live, Live TV):** synced by "seconds behind live" instead of a
position, with everyone held at the slowest TV's delay.

### Friends over the internet

- The host's `hearthd` serves the party under `/party/` on its own port; your homelab reverse
  proxy (Postern / Cloudflare DNS + Let's Encrypt) publishes it as
  `https://party.<your domain>`. Settings tests the name from outside before the first invite.
- **Invites:** a random 6-character code mapped to a 128-bit token, valid until the party
  ends, single-party only, and revocable from the panel. Joining only allows controlling and
  following *this* party — no other API is reachable through `/party/`.
- **Jellyfin guests** are created through your Jellyfin admin API with access to just that item
  (and the rest of the season for "next episode"), no downloads, deleted at the end.
- Nothing else in the house is exposed; if the homelab isn't set up, Invite friends says how.

### Same account, one profile

Members in the house run the party under the **host's profile**: Continue watching and
watch history are written once (by the host); members don't add their own entry. A member
TV goes back to its own profile when it leaves.

---

## Build order

1. **Party engine (same house, mpv sources):** host/member over the peer link, clock sync,
   drift correction; Jellyfin + local files + Live TV with a shared tuner. Testable in the VM
   with two `hearthd`s.
2. **Web apps:** extension sync bridge + site adapters (YouTube/YouTube TV first, then Hulu,
   Disney+, Max, Prime, Peacock, Paramount+, Netflix), ads and live handling, stream-limit
   warnings.
3. **Screens:** pause-screen button, panel, join card, badge, Settings.
4. **Friends:** `/party/` endpoint, invites + QR + code entry, homelab address test, service
   check, Jellyfin guests (SyncPlay bridge for Jellyfin's own apps).
5. **Real-hardware check (you):** two or three TVs in earshot, each service, with ads.

Replaces today's Jellyfin-only "Watch together" button (that still works the same way and
becomes one source of the new feature).
