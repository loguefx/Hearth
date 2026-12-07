# Watch Together

One feature, every app: several Hearth TVs play the same thing at the same moment.

**One Hearth box hosts, the others join** — like a Jellyfin server and its apps. The host is
the TV where you pressed "Watch together"; it owns the party, and for everything Hearth plays
itself (Jellyfin, local files, Live TV) it is also the **source of the video and audio**:
joining TVs play the host's stream and need no Jellyfin login, tuner or file access of their
own. Every other Hearth box on the network sees the party as soon as it starts and can join
from Home. Each TV's **video and sound can be switched on or off** from the TV, the phone
remote or any web browser.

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

- **The host can be the source only for what Hearth plays itself.** Netflix, Hulu, Disney+,
  Max, Prime and YouTube TV protect their video so it can't be captured and resent (Chromium
  shows black), and getting around that is off-limits. For those, the host still runs the
  party and everyone joins it the same way, but each TV streams its own copy on the same
  account and the host keeps them in step. To you it looks the same.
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

- **Jellyfin, local files and Live TV are streamed by the host:** one Jellyfin session, one
  HDHomeRun tuner, one copy of the file for the whole house.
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

### Seen on every other Hearth TV

The moment a box hosts, every other Hearth box on the network shows it, without anyone
sending an invite. On Home it's the first thing in the banner area:

```
┌────────────────────────────────────────────────────────────────────────────────────┐
│   Good evening                              ( ⌕ Search ) ( ⚙ Settings )   8:42    │
│                                                                                    │
│   ┌────────────────────────────────────────────────────────────────────────────┐   │
│   │  ⧉  Living room is hosting                                                │   │
│   │     The Bear · S3 E2 · Hulu  ·  2 TVs watching                             │   │
│   │                                                                            │   │
│   │     ( ▶ Join )   ( Not now )                                               │   │
│   └────────────────────────────────────────────────────────────────────────────┘   │
│                                                                                    │
│   Apps                                                                             │
│   ┌────────┐ ┌────────┐ ┌────────┐ ┌────────┐ ┌────────┐ ┌────────┐ ┌────────┐     │
```

If the TV is busy playing something else, a small toast instead: "Living room is hosting
The Bear — Join from Home". Parties from linked boxes in the house only; friends' parties
need a code.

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

### Video and sound on each TV

Every TV in the party has two switches: **Video** and **Sound**. Any combination works —
a kitchen TV with video and no sound, a bedroom TV with sound only (screen off, so it acts
as a speaker in step with the others), or both on. Defaults: both on.

They can be changed from:
- **the TV:** the Watch Together panel, on that TV's row;
- **the phone remote:** a Watch Together tab, for every TV at once;
- **any web browser:** `http://<tv name>.local/` → Watch together (same page as the phone).

Phone / browser:

```
┌──────────────────────────────────┐
│  Watch together                  │
│  The Bear · S3 E2 · Hulu         │
│  ━━━━━━━━━━●──────  18:42        │
│      ⏮     ❚❚     ⏭              │
│                                  │
│  Living room  (host)             │
│    Video ●━━   Sound ●━━   🔉▬▬▬ │
│  Kitchen                         │
│    Video ●━━   Sound ━━○   🔉▬── │
│  Bedroom                         │
│    Video ━━○   Sound ●━━   🔉▬▬─ │
│                                  │
│  ( Add a TV )   ( End party )    │
└──────────────────────────────────┘
```

- **Video off** turns that TV's screen off (CEC standby of the picture, or DPMS when the TV
  doesn't support it) and, for host-streamed sources, stops decoding video on that box.
- **Sound off** mutes that box (its own volume is kept for when it's switched back on).
- Volume sliders are per TV; play/pause/seek are for everyone.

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

- **Host as source:** for Jellyfin, local files and Live TV the host opens the stream once
  and serves it to members over the LAN (`/party/stream`, the same bytes it plays, no
  re-encode). Members play it in mpv; the host also answers seeks within it. Friends get the
  same stream through the homelab address (or their own guest Jellyfin session if your
  upload is too slow for the file's bitrate — Hearth checks).
- **Discovery:** the host tells every linked box directly (`POST /api/party/announce`, when
  it starts, when someone joins or leaves, and once a minute), so it works even where the
  network drops broadcasts. Every linked box shows it on Home; a box that loses the host
  forgets the party at once.
- **Members** talk to the host over one WebSocket: same-house TVs over the existing peer link
  (already paired and authenticated), friends over `wss://` through your homelab.
- **State** is one small record the host owns:
  `{item, source app, playing, position, rate, at: host-clock time, members}`.
  Commands from anyone (pause, seek, next) go to the host, which updates the state and sends
  it to everyone with a start time slightly in the future (~150 ms on LAN, ~400 ms with
  friends) so everyone acts at the same instant.
- **Clock sync:** NTP-style pings on the same socket (best of 8, refreshed every 30 s), so each
  member knows the host's clock to ~1 ms on a wired LAN.
- **Staying in step:** each TV compares where its *sound* is with where it should be (the
  median of the last few readings: the player's audio position jitters by a few ms):
  - more than 150 ms behind → jump ahead, then wait for the group;
  - more than 40 ms ahead → pause for exactly that long;
  - otherwise → play 5 %, 1 % or 0.2 % faster/slower for exactly as long as the gap needs,
    back to normal speed, measure again (steering by feedback overshot: a speed change
    reaches the speakers only after the sound already queued for them);
  - corrects until within 1 ms, then leaves it until it drifts past 3 ms.
- **Sound delay per TV:** TVs, soundbars and receivers each take their own time to play
  sound. Each TV plays early by its own delay: what the TV reports over HDMI
  (`audio_sync_delay`), or what was set in a sound check. **Sound check** (`POST
  /api/party/soundcheck`): every TV plays the same click each second, in step; nudge a
  TV's delay (`/api/party/switch {member, delay}` or `delayAuto`) until the clicks are
  one. Each TV saves its own (`soundDelay` in its settings). A phone-mic measurement needs
  the phone page on HTTPS (later, with the homelab address).
- Measured with two instances: every delay change lands within ~1 ms in 2–4 s, files and
  live TV.
  If a member buffers or hits an ad, it reports "waiting"; the host pauses everyone and
  resumes together when all are ready (as SyncPlay does).
- **Host leaves / goes to standby:** the longest-joined same-house TV becomes host; friends
  are re-pointed automatically. If nobody in the house is left, the party ends.

### Per source

| Source | How each TV plays it | How Hearth controls it | Expected sync |
|---|---|---|---|
| Jellyfin, local files | mpv, playing the **host's stream** | mpv IPC: `speed`, `seek`, `pause` | ±10 ms |
| Live TV (HDHomeRun, Jellyfin Live TV) | mpv, playing the **host's stream** (one tuner) | as above | ±20 ms |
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
- **Jellyfin guests** (only when the host's upload can't carry the stream) are created through your Jellyfin admin API with access to just that item
  (and the rest of the season for "next episode"), no downloads, deleted at the end.
- Nothing else in the house is exposed; if the homelab isn't set up, Invite friends says how.

### Same account, one profile

Members in the house run the party under the **host's profile**: Continue watching and
watch history are written once (by the host); members don't add their own entry. A member
TV goes back to its own profile when it leaves.

---

## Build order

Status 2026-12-07 (later): **step 4 (friends) built** (daemon/internal/api/friends.go).
Settings → Watch together → Address for friends (your homelab's HTTPS name forwarding
/party/ to the TV) + Test. The host's phone makes an invite link (and QR); a friend
pastes it into their own phone remote (Together → Join a friend's party). Reachable
from outside, all needing the invite: /party/hello, /party/j/<code> (page),
/party/j/<code>/join (gives the friend's TV a token), and /party/f/api/party/{feed,
clock,report,control,switch} + /party/f/party/stream/<key> — a friend's TV uses
"<address>/party/f" as the host's address, so nothing else changes. Friends pause,
play, seek and set their own TV; never anyone else's, never add TVs, never become the
host. A new link cuts off the old one. For streaming apps each friend needs the app
(checked on joining). Checked with two unlinked instances: 0.0 ms apart. **Not checked
through a real proxy** (your Postern / Cloudflare setup): forward only /party/.

Status 2026-12-07: **step 2 (streaming apps) built.** A party of a streaming app (kind
`web`: the app and the title's page) opens the same page on every TV; each TV's own
signed-in app plays it. Pages keep themselves in step (extension `party.js`, 3×/s
`POST /api/party/web`: the page's position in, the timeline in this TV's clock + its
sound delay, volume and mute out): seek over 1 s, pause briefly when ahead, ±5 % speed
for the rest. Netflix goes through its own player (`nfx.js` in the page; no speed
changes). The viewer's pause / play / seek on the site go to the party; YouTube, Hulu
and Peacock ads make the others wait. Checked with two headless browsers, each with the
extension and its own TV, on a test page: 1–3 ms apart, pause / play / seek from either
page. **Not checked on the real services** (no accounts here): Netflix's player API and the
ad detectors are best guesses to confirm on a TV.
Also: shared queue + next episode, parties to pick up later, video wall, fireplace,
Hearth Channels (see the commits).

Status 2026-12-06 (evening): also built and checked with two instances —
- **Seamless room switch** (`POST /api/party/move {to}`, the phone's "Move to" buttons,
  the player menu's "Carry on in …"): the other TV joins, and once it reports it's in
  step (`inStep`) this TV fades out and leaves; the host keeps serving. ~3.5 s, no gap.
- **Sleep timer per TV** (`/api/sleep`; in a party, any TV's from any TV or phone): a
  minute's warning, fade out, leave, standby. "At the end" stops before up next.
- **Subtitles on phones** (`GET /api/party/subs?track=` → WebVTT, text tracks only,
  cached): the phone shows each line at the party's moment (checked: right line ±0.1 s).
- **Music in every room** (`POST /api/party/music`, kind `room`): everything the host
  plays goes to a silent virtual output, is captured (ffmpeg → AAC in MPEG-TS) and relayed
  like a live channel; the host plays it too, on its real output. Checked with a test
  tone (development mode never touches the desktop's sound): 0.8 ms apart, phones too.

Status 2026-12-06 (later): **step 3 (screens) done for what Hearth plays itself**, plus:
- **Host hand-over:** the host TV stopping (Back, standby) keeps serving the others; the
  party ends when nobody is left ("Watch again" / "End for everyone" on its Home). If the
  host *box* disappears, the TV that joined first among those that can open the video
  themselves (same Jellyfin server, same tuner; not a file on the host) hosts from where
  everyone was, and the others join it (linked TVs only).
- **A language per TV:** each TV's soundtrack and subtitles (`audio`, `sub` on a member).
- **Phones as headphones:** `/api/party/now` (the party's clock) + `/api/party/listen?from=
  &track=` (8-byte first-sample moment, then 48 kHz stereo from ffmpeg, real time after a
  3 s head start). The phone schedules every 40 ms piece at the party's moment
  (getOutputTimestamp), early by its own headphone delay; its own language. ffmpeg added
  to the image.
- **"What did they say?":** back 10 s with subtitles on that TV until past the press (the
  remote's Previous key, `r`, the player menu, the phone). In a party everyone goes back.
- **Screens:** the player overlay's menu (Watch together: each TV's picture, sound, volume,
  language, subtitles, sound delay; add a TV; leave; end), the corner badge ("Kitchen
  paused"), the joining card; Home's "X is hosting · Join" card; Settings → Watch
  together (this TV's sound delay, sound check); the phone's Together tab
  (`/remote#tab=together`).
- Checked with two instances: start from the overlay, per-TV language, replay, host
  stop/rejoin, hand-over, phone listening (headless browser). Not yet on real TVs, and
  the phone's timing hasn't been measured against real speakers.

Status earlier 2026-12-06: **step 1 done** (`internal/party`, `internal/api/party.go`), tested with
two Hearth instances and real mpv players: TVs stay within ~1 ms (sound position, sampled
together) for files and a live channel; pause/seek/play from any TV; Video/Sound/volume
switches; buffering pauses everyone and resumes together; joining from Home; leaving; host
ending; losing the host; one tuner connection for the whole house. Host hand-over to
another TV when the host leaves is not built yet (the party ends instead). No screens yet:
step 3. `HEARTH_PARTY_DEBUG=1` logs every sync decision.

API (any TV; phones and browsers use their own TV's):
`GET /api/party` · `POST /api/party/start` · `/add {id}` · `/join {host}` · `/leave` ·
`/control {action: pause|play|toggle|seek, pos}` · `/switch {member, video, sound, volume}`.
Between TVs: `/api/party/invite`, `/announce`, `/feed` (SSE), `/clock`, `/report`;
`GET /party/stream/<key>` serves the video.

1. **Party engine (same house, mpv sources):** host/member over the peer link, discovery,
   clock sync, drift correction, host streaming Jellyfin + local files + Live TV, per-TV
   video/sound switches. Testable in the VM with two `hearthd`s.
2. **Web apps:** extension sync bridge + site adapters (YouTube/YouTube TV first, then Hulu,
   Disney+, Max, Prime, Peacock, Paramount+, Netflix), ads and live handling, stream-limit
   warnings.
3. **Screens:** pause-screen button, panel, Home "is hosting" banner, join card, badge,
   phone/browser Watch Together page, Settings.
4. **Friends:** `/party/` endpoint, invites + QR + code entry, homelab address test, service
   check, Jellyfin guests (SyncPlay bridge for Jellyfin's own apps).
5. **Real-hardware check (you):** two or three TVs in earshot, each service, with ads.

Replaces today's Jellyfin-only "Watch together" button (that still works the same way and
becomes one source of the new feature).
