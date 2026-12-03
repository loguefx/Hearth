# Design Language

Every screen follows these rules. If a screen breaks one, the screen is wrong, not the rule.

## Principles

1. **Content first, chrome last.** No permanent sidebars, no clock widgets fighting for
   space, no banners. Chrome appears only when you reach for it.
2. **One focus, always obvious.** Exactly one element is focused, and it is visible from the
   couch, about 3 m away.
3. **Nothing sponsored, ever.** Rows are yours: your apps, your continue-watching, your library.
4. **Five buttons is enough.** Arrow keys, OK, Back, Home and Play/Pause on a TV remote can
   reach everything. No keyboard required after setup.
5. **Fast feels clean.** Every action shows a response in under 100 ms. Slow hardware gets
   fewer animations, not laggy ones.

## Color

Dark by default (TVs are watched in dim rooms), with an optional light theme.

| Token | Dark | Use |
|---|---|---|
| `bg` | `#0E0F12` | Screen background (near-black, not pure black, so OLED panels don't smear) |
| `surface` | `#17191E` | Cards, panels |
| `surface-raised` | `#1F2229` | Focused card background, menus |
| `text` | `#F2F3F5` | Primary text |
| `text-dim` | `#9097A3` | Secondary text, metadata |
| `accent` | `#7AA2FF` | Focus ring, progress bars, the single accent color |
| `danger` | `#FF6B6B` | Destructive actions only |

Each app's own artwork supplies its color. The UI itself stays neutral.

## Type

- Typeface: **Inter**, with a fallback to the system sans.
- Sizes are designed at 1080p and scale up for 4K:

| Role | Size | Weight |
|---|---|---|
| Screen title | 40 px | 600 |
| Row title | 28 px | 600 |
| Card label | 22 px | 500 |
| Body / metadata | 20 px | 400 |
| Minimum anywhere | 18 px | Nothing on screen goes smaller |

## Layout

- **Overscan-safe margin:** 5% on every edge (96 px × 54 px at 1080p).
- **8 px spacing grid.** Gaps between cards are 24 px; gaps between rows are 48 px.
- **Card shapes:**
  - App tile: 16:9, 320×180, 16 px corner radius
  - Poster: 2:3, 200×300
  - Wide continue-watching tile: 16:9, 420×236, with a progress bar

## Focus

```
  unfocused                focused
  ┌──────────┐           ╔════════════╗
  │          │           ║            ║   ← scales to 1.08×
  │  Card    │    →      ║   Card     ║   ← 3 px accent ring, 4 px gap
  │          │           ║            ║   ← soft shadow below
  └──────────┘           ╚════════════╝
                            Label        ← the label appears only on focus
```

- A row scrolls so the focused card stays in the same horizontal spot (a "fixed focus lane").
  Your eye doesn't have to chase the focus around the screen.

## Motion

- Duration 150–200 ms, ease-out. There are no bounces.
- Settings → Display → **Reduce motion** turns these into simple fades. It switches on
  automatically on ★☆☆ hardware.

## Sound

- No sounds by default. An optional soft click on navigation.
