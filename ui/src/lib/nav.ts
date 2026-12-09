// Spatial navigation for a 5-button remote: arrows, OK, Back (+ Home, Play/Pause).
//
// Mark focusable things with `data-nav` (and class "focusable"). Group a horizontal row
// with `data-nav-row` so moving up/down returns to the item you last had in that row.
// A row's `data-nav-entry` item is where focus lands the first time the row is entered.
// Rows that are stacked into a grid (the on-screen keyboard) add `data-nav-grid`: up/down
// then goes straight to whatever is above/below, not to the last-used item.
// A modal adds `data-nav-scope` so focus can't leave it. Long-pressing OK dispatches a
// `longpress` event on the focused element.

export type Dir = 'up' | 'down' | 'left' | 'right';

const rowMemory = new WeakMap<Element, HTMLElement>();
type BackHandler = () => boolean;
const backHandlers: BackHandler[] = [];
let soundOn = false;
let audio: AudioContext | null = null;

export function setNavSound(on: boolean) {
  soundOn = on;
}

// Spoken feedback (Settings → Accessibility): whatever gets focus is read out.
let speaker: ((text: string) => void) | null = null;
let speakTimer = 0;
function onFocusIn(e: FocusEvent) {
  const el = e.target as HTMLElement | null;
  if (!speaker || !el?.hasAttribute?.('data-nav')) return;
  const text = describe(el);
  clearTimeout(speakTimer);
  // Moving quickly through a row only reads where you stop.
  speakTimer = window.setTimeout(() => speaker?.(text), 120);
}
/** What a screen reader would say for el: its label, or its text, plus on/off for switches. */
export function describe(el: HTMLElement): string {
  let text = el.getAttribute('aria-label') || el.innerText || el.getAttribute('title') || '';
  const sw = el.querySelector('[aria-label="On"], [aria-label="Off"]');
  if (sw) text += ', ' + sw.getAttribute('aria-label');
  if (el.classList.contains('danger')) text += ', careful';
  return text;
}
export function setSpeaker(fn: ((text: string) => void) | null) {
  if (fn && !speaker) document.addEventListener('focusin', onFocusIn, true);
  if (!fn && speaker) document.removeEventListener('focusin', onFocusIn, true);
  speaker = fn;
}
export function say(text: string) {
  speaker?.(text);
}

function tick() {
  if (!soundOn) return;
  audio ??= new AudioContext();
  const o = audio.createOscillator();
  const g = audio.createGain();
  o.frequency.value = 1800;
  g.gain.setValueAtTime(0.04, audio.currentTime);
  g.gain.exponentialRampToValueAtTime(0.0001, audio.currentTime + 0.03);
  o.connect(g).connect(audio.destination);
  o.start();
  o.stop(audio.currentTime + 0.03);
}

/** Register a Back handler; the most recent one runs first. Returns an unregister function. */
export function onBack(fn: BackHandler): () => void {
  backHandlers.push(fn);
  return () => {
    const i = backHandlers.lastIndexOf(fn);
    if (i >= 0) backHandlers.splice(i, 1);
  };
}

export function back() {
  for (let i = backHandlers.length - 1; i >= 0; i--) {
    if (backHandlers[i]()) return;
  }
}

function scope(): ParentNode {
  const scopes = document.querySelectorAll('[data-nav-scope]');
  return scopes.length ? scopes[scopes.length - 1] : document;
}

function visible(el: HTMLElement) {
  if (el.closest('[inert]')) return false;
  const r = el.getBoundingClientRect();
  return r.width > 0 && r.height > 0;
}

export function focusables(): HTMLElement[] {
  return [...scope().querySelectorAll<HTMLElement>('[data-nav]')].filter(visible);
}

export function focus(el: HTMLElement | null | undefined) {
  if (!el) return;
  el.focus({ preventScroll: true });
  reveal(el);
}

/** Focus the element with this data-nav-id, else a [data-nav-default], else the first one. */
export function focusInitial(id?: string) {
  const s = scope();
  const list = focusables();
  const byId = id ? s.querySelector<HTMLElement>(`[data-nav-id="${CSS.escape(id)}"]`) : null;
  const el =
    (byId && list.includes(byId) ? byId : null) ||
    list.find((e) => e.hasAttribute('data-nav-default')) ||
    list[0];
  if (el) focus(el);
}

// Holding an arrow: moves start slow and speed up the longer it's held (like Fire TV), and
// scrolling jumps instead of animating so it keeps up.
let holdStart = 0;
let lastMove = 0;
let holding = false;

/** Should this (possibly auto-repeated) arrow press move now? */
function holdAllows(e: KeyboardEvent): boolean {
  const now = performance.now();
  if (!e.repeat) {
    holdStart = lastMove = now;
    holding = false;
    return true;
  }
  holding = true;
  const held = now - holdStart;
  const every = held < 600 ? 150 : held < 1500 ? 60 : 0; // ~6/s, then ~15/s, then every repeat
  if (now - lastMove < every) return false;
  lastMove = now;
  return true;
}

/** Keep the focused card in a fixed lane, and keep its row on screen. */
function reveal(el: HTMLElement) {
  const smooth = document.documentElement.dataset.motion !== 'reduced' && !holding;
  const track = el.closest<HTMLElement>('[data-nav-track]');
  if (track) {
    const lane = parseFloat(getComputedStyle(track).paddingLeft) || 0;
    const left = el.offsetLeft - lane;
    track.scrollTo({ left: Math.max(0, left), behavior: smooth ? 'smooth' : 'auto' });
  }
  el.scrollIntoView({ block: 'nearest', inline: 'nearest', behavior: smooth ? 'smooth' : 'auto' });
}

function center(r: DOMRect) {
  return { x: r.left + r.width / 2, y: r.top + r.height / 2 };
}

export function move(dir: Dir): boolean {
  const list = focusables();
  const cur = document.activeElement as HTMLElement | null;
  if (!cur || !list.includes(cur)) {
    focusInitial();
    return true;
  }
  const curRow = cur.closest('[data-nav-row]');
  const horizontal = dir === 'left' || dir === 'right';

  // Within a row, left/right is strictly sequential.
  if (curRow && horizontal) {
    const items = list.filter((e) => e.closest('[data-nav-row]') === curRow);
    const i = items.indexOf(cur) + (dir === 'right' ? 1 : -1);
    if (i >= 0 && i < items.length) {
      go(items[i], curRow);
      return true;
    }
    if (curRow.hasAttribute('data-nav-wall')) return false;
  }

  const r = cur.getBoundingClientRect();
  const c = center(r);
  let best: HTMLElement | null = null;
  let bestScore = Infinity;
  for (const el of list) {
    if (el === cur) continue;
    const er = el.getBoundingClientRect();
    const ec = center(er);
    let primary: number, secondary: number;
    switch (dir) {
      case 'up':
        if (er.bottom > r.top + 1) continue;
        primary = r.top - er.bottom;
        secondary = Math.abs(ec.x - c.x);
        break;
      case 'down':
        if (er.top < r.bottom - 1) continue;
        primary = er.top - r.bottom;
        secondary = Math.abs(ec.x - c.x);
        break;
      case 'left':
        if (er.right > r.left + 1) continue;
        primary = r.left - er.right;
        secondary = Math.abs(ec.y - c.y);
        break;
      default:
        if (er.left < r.right - 1) continue;
        primary = er.left - r.right;
        secondary = Math.abs(ec.y - c.y);
    }
    const score = primary + secondary * (horizontal ? 3 : 0.6);
    if (score < bestScore) {
      bestScore = score;
      best = el;
    }
  }
  if (!best) return false;

  // Entering a different row: go back to the item last focused there, or to the row's
  // preferred entry point (data-nav-entry, e.g. a banner's Play button) the first time.
  const row = best.closest('[data-nav-row]');
  if (row && row !== curRow && !horizontal && !row.hasAttribute('data-nav-grid')) {
    const remembered = rowMemory.get(row);
    const entry = row.querySelector<HTMLElement>('[data-nav-entry]');
    if (remembered && remembered.isConnected && list.includes(remembered)) best = remembered;
    else if (entry && list.includes(entry)) best = entry;
  }
  go(best, row);
  return true;
}

function go(el: HTMLElement, row: Element | null) {
  if (row) rowMemory.set(row, el);
  focus(el);
  tick();
}

function isTextField(el: Element | null) {
  return !!el && (el.tagName === 'INPUT' || el.tagName === 'TEXTAREA');
}

let pressTimer: number | undefined;
let pressTarget: HTMLElement | null = null;
let longFired = false;

type Interceptor = (a: string) => boolean;
const interceptors: Interceptor[] = [];

/** Take keys before normal navigation (e.g. while moving a tile). Returns an unregister function. */
export function intercept(fn: Interceptor): () => void {
  interceptors.push(fn);
  return () => {
    const i = interceptors.lastIndexOf(fn);
    if (i >= 0) interceptors.splice(i, 1);
  };
}

/** Perform a remote action (from the keyboard, CEC in dev mode, or the phone remote). */
export function action(a: string) {
  for (let i = interceptors.length - 1; i >= 0; i--) {
    if (interceptors[i](a)) return;
  }
  const el = document.activeElement as HTMLElement | null;
  switch (a) {
    case 'up':
    case 'down':
    case 'left':
    case 'right':
      move(a);
      break;
    case 'ok':
      if (el && el !== document.body) el.click();
      else focusInitial();
      break;
    case 'back':
      back();
      break;
    case 'menu':
      el?.dispatchEvent(new CustomEvent('longpress', { bubbles: true }));
      break;
  }
}

// Text typed on a real keyboard: the newest on-screen keyboard gets first say over each key.
type Typer = (e: KeyboardEvent) => boolean;
const typers: Typer[] = [];

/** Take physical key presses (return true when used). Returns an unregister function. */
export function onTyping(fn: Typer): () => void {
  typers.push(fn);
  return () => {
    const i = typers.lastIndexOf(fn);
    if (i >= 0) typers.splice(i, 1);
  };
}

export function installKeyboard(onHome: () => void, onMenu: () => void) {
  const html = document.documentElement;
  addEventListener('mousemove', () => html.classList.add('mouse'), { passive: true });

  addEventListener(
    'keydown',
    (e) => {
      html.classList.remove('mouse');
      const el = document.activeElement as HTMLElement | null;
      const typing = isTextField(el);
      if (!typing && !e.ctrlKey && !e.altKey && !e.metaKey && !e.isComposing && typers.at(-1)?.(e)) {
        e.preventDefault();
        return;
      }
      switch (e.key) {
        case 'ArrowUp':
        case 'ArrowDown':
          e.preventDefault();
          if (holdAllows(e)) action(e.key === 'ArrowUp' ? 'up' : 'down');
          return;
        case 'ArrowLeft':
        case 'ArrowRight': {
          if (typing) {
            const inp = el as HTMLInputElement;
            const atEdge = e.key === 'ArrowLeft' ? inp.selectionStart === 0 : inp.selectionEnd === inp.value.length;
            if (!atEdge) return;
          }
          e.preventDefault();
          if (holdAllows(e)) action(e.key === 'ArrowLeft' ? 'left' : 'right');
          return;
        }
        case 'Enter':
          if (typing) return;
          e.preventDefault();
          if (e.repeat || !el || el === document.body) return;
          pressTarget = el;
          longFired = false;
          clearTimeout(pressTimer);
          pressTimer = window.setTimeout(() => {
            longFired = true;
            action('menu');
          }, 550);
          return;
        case 'Escape':
        case 'BrowserBack':
        case 'GoBack':
          e.preventDefault();
          action('back');
          return;
        case 'Backspace':
          if (typing) return;
          e.preventDefault();
          action('back');
          return;
        case 'Home':
        case 'BrowserHome':
          e.preventDefault();
          onHome();
          return;
        case 'ContextMenu':
          e.preventDefault();
          onMenu();
          return;
      }
    },
    true,
  );

  addEventListener(
    'keyup',
    (e) => {
      if (e.key.startsWith('Arrow')) holding = false;
      if (e.key !== 'Enter' || isTextField(document.activeElement)) return;
      clearTimeout(pressTimer);
      if (pressTarget && !longFired && pressTarget === document.activeElement) action('ok');
      pressTarget = null;
    },
    true,
  );

  // Keep focus inside the UI when something steals it.
  addEventListener('focusout', () => {
    setTimeout(() => {
      if (document.activeElement === document.body) focusInitial();
    }, 0);
  });
}
