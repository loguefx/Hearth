# App Store

Our own catalog. There are no accounts, ratings or ads. It's a curated list, and you can
add your own sources.

## Browse

```
┌────────────────────────────────────────────────────────────────────────────────────┐
│   Store                                                              ⌕   Sources   │
│                                                                                    │
│   [ All ]   Streaming   Live TV   Your media   Music   Games   Tools               │
│                                                                                    │
│   Streaming                                                                        │
│   ╔══════════════╗ ┌──────────────┐ ┌──────────────┐ ┌──────────────┐              │
│   ║   NETFLIX    ║ │     HULU     │ │     MAX      │ │   DISNEY+    │   ›          │
│   ║  ✓ Installed ║ │   Get        │ │   Get        │ │   Get        │              │
│   ╚══════════════╝ └──────────────┘ └──────────────┘ └──────────────┘              │
│                                                                                    │
│   Your media                                                                       │
│   ┌──────────────┐ ┌──────────────┐ ┌──────────────┐ ┌──────────────┐              │
│   │   JELLYFIN   │ │     PLEX     │ │  LOCAL FILES │ │   MOONLIGHT  │              │
│   │  ✓ Installed │ │   Get        │ │  ✓ Built-in  │ │   Get        │              │
│   └──────────────┘ └──────────────┘ └──────────────┘ └──────────────┘              │
└────────────────────────────────────────────────────────────────────────────────────┘
```

## App page

```
┌────────────────────────────────────────────────────────────────────────────────────┐
│   ‹ Store                                                                          │
│                                                                                    │
│   ┌──────────────┐   Netflix                                                       │
│   │   NETFLIX    │   Streaming · Web app                                           │
│   └──────────────┘                                                                 │
│                      ╔═══════════╗  ┌───────────┐                                  │
│                      ║   Get     ║  │  Details  │                                  │
│                      ╚═══════════╝  └───────────┘                                  │
│                                                                                    │
│   What to expect on this device                                                    │
│   ● Max quality   720p  (DRM limit on non-certified devices)                       │
│   ● Remote        TV remote works · phone remote works                             │
│   ● Casting       Not from the Netflix phone app                                   │
│   ● Size          < 1 MB  (runs in the built-in browser engine)                    │
└────────────────────────────────────────────────────────────────────────────────────┘
```

**The "What to expect" box is required on every app page.** It's honest about quality
limits, so users never wonder why Netflix looks soft.

## App types (shown as a small label)

| Label | Meaning | Examples |
|---|---|---|
| **Native** | A real program, using full hardware decode | Jellyfin, Plex HTPC, Moonlight, Steam Link, Local Files |
| **Web app** | The service's TV website in a sandboxed, full-screen browser profile | Netflix, Hulu, Max, Disney+, YouTube TV, Prime |
| **Leanback** | The service's official TV web interface | YouTube (youtube.com/tv) |
| **Custom** | Any URL or package you add yourself | Your own sites, home dashboards |

## Sources

```
   Sources
   ✓ Hearth official        built-in
   ✓ My homelab                http://192.168.1.20/catalog.json
     + Add source (URL or QR code)
```
- A catalog is a single JSON file, so making your own store is trivial.

## Install feedback

- Pressing **Get** turns the button into a progress bar, which then becomes **Open**. The
  app tile appears at the end of the Apps row on Home. There's no dialog.
