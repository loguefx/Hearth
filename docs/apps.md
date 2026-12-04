# Making a Hearth app

A Hearth app is a web page plus a few lines in a catalog. Hearth opens it full screen like
every streaming app, with the remote's arrows moving between links and buttons, and gives it
`window.hearth` so it fits in: it knows who's watching, can put things on **Continue
watching**, can play video in **Hearth's own player** (skip, progress bar, subtitles, the
phone remote's Now playing card), and can show a message on the TV.

A working example is in [`examples/hello-hearth`](../examples/hello-hearth).

## 1. Publish a catalog

Host a JSON file listing your apps (any web server; GitHub Pages works):

```json
[
  {
    "id": "my-app",
    "name": "My App",
    "category": "media",
    "kind": "hearth",
    "url": "https://example.com/my-app/",
    "hosts": ["example.com"],
    "sdk": ["profile", "continue", "player", "notify"],
    "color": "#2B3040",
    "ink": "#F2F3F5",
    "description": "One sentence for the Store."
  }
]
```

| Field | |
|---|---|
| `id` | Unique, lowercase, no spaces. |
| `kind` | `"hearth"` for an app that uses `window.hearth` (`"web"` for a plain website). |
| `url` | Where the app starts. |
| `hosts` | The web hosts your app's pages are on. `window.hearth` works only on these. |
| `sdk` | What the app may use (below). Ask only for what you need. |
| `color` / `ink` | Tile background and text colour on Home. |
| `category` | `streaming`, `live`, `media`, `music`, `games` or `tools`. Music apps keep playing when you go Home. |

On the TV: **Store → Sources → Add a source** with the catalog's URL, then install the app
from the Store like any other.

## 2. Use `window.hearth`

`window.hearth` exists only when the page runs on a Hearth TV, is installed, and its host is
in `hosts`. Write the page so it works without it too:

```js
function withHearth() {
  /* use window.hearth here */
}
window.hearth ? withHearth() : addEventListener('hearthready', withHearth, { once: true });
```

Every call returns a promise.

| Call | Needs | |
|---|---|---|
| `hearth.profile()` | `profile` | Who's watching: `{ id, name, color }`. Hearth profiles are people in the home, not accounts. |
| `hearth.continueWatching({ title, subtitle, url, artwork, position, duration })` | `continue` | Show (or update) a tile on Home. `url` reopens your app there. A finished item (95 %) leaves the row. |
| `hearth.play(url, { title, subtitle, start, artwork, page })` | `player` | Play an http(s) video in Hearth's player. With `page`, progress goes to Continue watching and reopens that page. |
| `hearth.toast(title, detail)` | `notify` | A short message on the TV. |
| `hearth.home()` | | Back to Hearth's Home. |
| `hearth.onBack(fn)` | | The remote's Back button: return `true` from `fn` to handle it (close a panel, say). Otherwise Back goes back in your app's history, then to Home. |
| `hearth.permissions` | | What this app was given. |

## Designing for a TV

- Everything must work with the arrows, OK and Back: no hover, no scrolling with a mouse.
- Make focus obvious (a bold ring or a colour change) and the type big: Hearth's own screens use
  `font-size: calc(100vw / 120)` as `1rem` (16 px at 1080p) and keep 6rem / 3.4rem margins
  for TVs that crop the edges.
- Put the first useful thing in focus when the page loads.

## How it's kept safe

The calls go through Hearth's companion browser extension, which tells the TV the page's real
host (a page can't claim another one). The TV answers only for installed apps, only within the
permissions in the catalog entry, and never hands out sign-ins or anything from other apps.
