// Global UI state, view routing and the live event stream from hearthd.
import { api, ApiError, type AppInfo, type SpotifyNow, type State, type Tile, type UpdateStatus } from './api';
import { connectJellyfin } from './jellyfin';
import { action, focusInitial, say, setNavSound, setSpeaker } from './nav';

export type View =
  | { name: 'home' }
  | { name: 'store'; tab?: string }
  | { name: 'app'; id: string }
  | { name: 'sources' }
  | { name: 'settings'; section?: string }
  | { name: 'search'; q?: string }
  | { name: 'files'; path?: string }
  | { name: 'livetv' }
  | { name: 'jellyfin' }
  | { name: 'jf-library'; id: string; title: string }
  | { name: 'jf-item'; id: string };

export interface Toast {
  id: number;
  title: string;
  detail?: string;
  icon?: string;
}

export interface MenuItem {
  label: string;
  danger?: boolean;
  run: () => void | Promise<void>;
}

export interface TextPrompt {
  title: string;
  value: string;
  secret?: boolean;
  hint?: string;
  done: (value: string) => void | Promise<void>;
}

export const ui = $state({
  state: null as State | null,
  apps: [] as AppInfo[],
  installed: [] as AppInfo[],
  sourceErrors: {} as Record<string, string>,
  continue: [] as Tile[],
  view: { name: 'home' } as View,
  stack: [] as { view: View; focus?: string }[],
  focusId: undefined as string | undefined,
  toasts: [] as Toast[],
  pair: null as { name: string; code: string } | null,
  quick: false,
  menu: null as { title?: string; items: MenuItem[] } | null,
  prompt: null as TextPrompt | null,
  connected: true,
  update: null as UpdateStatus | null,
  /** Bumped when native playback ends, so open pages can refresh progress. */
  played: 0,
  // The "Opening Netflix" splash shown while an app's window starts.
  opening: null as AppInfo | null,
  /** The parent PIN pad: submit answers an error message, or nothing when it worked. */
  pin: null as { title: string; detail?: string; submit: (pin: string) => Promise<string | void>; cancel?: () => void } | null,
  /** The latest button code from an IR receiver while learning a remote. */
  irScan: null as { code: string; at: number } | null,
  /** The IR remote learning screen is open. */
  irLearn: false,
  /** Bumped when recordings change. */
  liveRev: 0,
  /** A kids profile's time is up (from hearthd). */
  timesUp: false,
  /** Spotify Connect: what plays (the Now playing screen), and the song it was hidden for. */
  spotify: null as SpotifyNow | null,
  musicHidden: '',
  /** Bumped when linked TVs change. */
  peersRev: 0,
  /** Bumped when Watch together changes here or on a linked TV. */
  partyRev: 0,
  /** Bumped when the For You rows change (the Watchlist). */
  forYouRev: 0,
  /** The fireplace was turned on (or off) for this TV from a phone. */
  fireplace: null as null | { on: boolean; at: number },
  /** The phone setting the TV up (first-boot setup from a phone). */
  setupPhone: '',
  /** Instant-on standby: the screen is off, everything paused. */
  standby: false,
  /** Recent button presses and where they came from (Settings → HDMI-CEC remote test). */
  inputs: [] as { action: string; from: string; at: number }[],
  /** The "Fit to screen" calibration is showing. */
  calibrate: false,
  /** "Who's watching?" is showing. */
  picker: false,
  /** Bumped when profiles change (names, colours, the one in use). */
  profilesRev: 0,
  /** Bumped by remote, phone and playback events: someone is using the TV (screensaver). */
  activity: 0,
  /** A screen with its own on-screen keyboard (Search) takes text typed on the phone. */
  textTarget: null as ((text: string) => void) | null,
});

// --- navigation between views ---

function currentFocusId() {
  return (document.activeElement as HTMLElement | null)?.dataset.navId;
}

export function go(view: View) {
  ui.stack.push({ view: ui.view, focus: currentFocusId() });
  ui.focusId = undefined;
  ui.view = view;
}

export function goBack(): boolean {
  const prev = ui.stack.pop();
  if (!prev) return false;
  ui.focusId = prev.focus;
  ui.view = prev.view;
  return true;
}

export function goHome() {
  // Keep the tile you were on: the one focused now if Home is already showing, else the
  // one you left Home from.
  const keep = ui.view.name === 'home' && !ui.stack.length ? currentFocusId() : ui.stack[0]?.focus;
  ui.menu = null;
  ui.prompt = null;
  ui.quick = false;
  ui.stack = [];
  ui.focusId = keep;
  ui.view = { name: 'home' };
  setTimeout(() => focusInitial(keep), 50);
}

// --- feedback ---

let toastId = 0;
export function toast(title: string, detail?: string, icon?: string) {
  const t = { id: ++toastId, title, detail, icon };
  ui.toasts.push(t);
  say(detail ? `${title}. ${detail}` : title);
  setTimeout(() => (ui.toasts = ui.toasts.filter((x) => x.id !== t.id)), 4500);
}

export async function attempt<T>(p: Promise<T>, failTitle = 'Something went wrong'): Promise<T | undefined> {
  try {
    return await p;
  } catch (e) {
    if (e instanceof ApiError && e.pin) {
      // A kids profile is in use: a grown-up can unlock changes for 10 minutes.
      askPIN('Parent PIN', 'Ask a grown-up to unlock this', async (pin) => {
        await api.parentUnlock(pin);
        toast('Unlocked for 10 minutes', 'Try that again.', '🔓');
      });
      return undefined;
    }
    toast(failTitle, (e as Error).message, '!');
    return undefined;
  }
}

// --- data ---

export function appById(id: string) {
  return ui.apps.find((a) => a.id === id);
}

export async function loadState() {
  try {
    ui.state = await api.state();
  } catch (e) {
    // The shell cookie is set when this page loads; a reload fetches a fresh one.
    if (e instanceof ApiError && e.status === 401) setTimeout(() => location.reload(), 1000);
    throw e;
  }
  applyLook();
  // "Who's watching?" once when Hearth starts, with two or more profiles.
  const st = ui.state;
  if (st && st.settings.setupDone && st.profileCount > 1 && st.settings.profilesAsk && !sessionStorage.getItem('hearth-asked')) {
    sessionStorage.setItem('hearth-asked', '1');
    ui.picker = true;
  }
}

export async function loadCatalog() {
  const c = await api.catalog();
  ui.apps = c.apps;
  ui.installed = c.installed ?? [];
  ui.sourceErrors = c.sourceErrors ?? {};
}

export async function loadContinue() {
  ui.continue = await api.continue();
}

export async function saveSettings(patch: Record<string, unknown>) {
  const s = await attempt(api.settings(patch), "Couldn't save setting");
  if (s && ui.state) {
    ui.state.settings = s;
    applyLook();
  }
}

export function applyLook() {
  const s = ui.state?.settings;
  if (!s) return;
  const html = document.documentElement;
  html.dataset.theme = s.theme;
  html.dataset.accent = s.accent || '';
  // Fit to screen: shrink everything for TVs that crop the edges (overscan).
  html.style.setProperty('--overscan', String((s.overscan ?? 0) / 100));
  if (!s.artTint || s.accessibility?.highContrast) html.style.removeProperty('--accent');
  html.dataset.motion = s.reduceMotion ? 'reduced' : 'full';
  setNavSound(s.navSound);
  const a = s.accessibility;
  html.dataset.text = a?.textSize || '';
  html.dataset.contrast = a?.highContrast ? 'high' : '';
  setSpeaker(a?.speak ? (t) => void api.speak(t).catch(() => {}) : null);
}

/** Open an app tile. Built-in apps open their own views. */
export async function openApp(app: AppInfo) {
  if (app.id === 'local-files') return go({ name: 'files' });
  if (app.id === 'live-tv') return go({ name: 'livetv' });
  if (app.id === 'jellyfin') {
    // Jellyfin is browsed natively; the first time, sign in right here.
    if (ui.state?.jellyfin.connected) return go({ name: 'jellyfin' });
    return connectJellyfin(() => go({ name: 'jellyfin' }));
  }
  if (!app.available) return toast(`${app.name} isn't available yet`, app.note);
  showOpening(app);
  if (!(await attempt(api.open(app.id), `Couldn't open ${app.name}`))) ui.opening = null;
}

let openingTimer: number | undefined;
/** Cover the wait while an app starts. Cleared when its window is up (or after a while). */
export function showOpening(app: AppInfo | undefined) {
  if (!app || ui.state?.dev || app.kind === 'native') return;
  ui.opening = app;
  clearTimeout(openingTimer);
  openingTimer = window.setTimeout(() => (ui.opening = null), 25000);
}

/** Can this app be signed out of on the TV? (Websites keep a sign-in; Jellyfin a token.) */
export function canSignOut(app: AppInfo) {
  if (app.id === 'jellyfin') return !!ui.state?.jellyfin.connected;
  return app.kind === 'web' || app.kind === 'leanback' || app.kind === 'custom';
}

/** Ask, then forget this service's sign-in on this TV (like "Clear data" on a Fire TV). */
export function signOutApp(app: AppInfo, then?: () => void) {
  ui.menu = {
    title: `Sign out of ${app.name}?`,
    items: [
      {
        label: 'Sign out',
        danger: true,
        run: async () => {
          if (app.id === 'jellyfin') {
            const st = await attempt(api.jfLogout(), "Couldn't sign out");
            if (st) ui.state = st;
          } else if (!(await attempt(api.signOut(app.id), "Couldn't sign out"))) return;
          loadContinue();
          toast(`Signed out of ${app.name}`, app.id === 'jellyfin' ? undefined : 'Next time it opens at the sign-in page.', '✓');
          then?.();
        },
      },
      { label: 'Cancel', run: () => {} },
    ],
  };
}

// --- live events ---

export function connectEvents() {
  const es = new EventSource('/api/events');
  es.onopen = () => {
    if (!ui.connected) {
      ui.connected = true;
      refreshAll();
    }
  };
  es.onerror = () => (ui.connected = false);
  es.onmessage = (m) => {
    const ev = JSON.parse(m.data) as { type: string; data: any };
    if (['key', 'text', 'search', 'cast-ask', 'home', 'launched', 'played', 'pair', 'paired', 'cast', 'notice', 'quickpanel'].includes(ev.type)) ui.activity++;
    switch (ev.type) {
      case 'launched':
        // The app is in front now; drop the splash once it's out of sight.
        setTimeout(() => (ui.opening = null), 500);
        loadState(); // which apps are open (the dot on their tiles)
        break;
      case 'home':
        ui.opening = null;
        goHome();
        loadContinue();
        loadState();
        break;
      case 'search':
        ui.opening = null;
        ui.menu = null;
        ui.prompt = null;
        if (ui.view.name === 'search' && ui.textTarget) ui.textTarget(ev.data ?? '');
        else go({ name: 'search', q: ev.data ?? '' }); // (a remote's Search button: empty)
        break;
      case 'notice':
        toast(ev.data.title, ev.data.detail || undefined, '▶');
        break;
      case 'quickpanel':
        ui.quick = true;
        break;
      case 'key':
        action(ev.data);
        break;
      case 'text': {
        const el = document.activeElement as HTMLInputElement | null;
        if (el && (el.tagName === 'INPUT' || el.tagName === 'TEXTAREA')) {
          el.value = ev.data;
          el.dispatchEvent(new Event('input', { bubbles: true }));
        } else if (ui.prompt) {
          ui.prompt.value = ev.data;
        } else if (ui.textTarget) {
          ui.textTarget(ev.data);
        }
        break;
      }
      case 'continue':
        loadContinue();
        break;
      case 'state':
        loadState();
        break;
      case 'played':
        ui.played++;
        loadContinue();
        setTimeout(() => {
          if (document.activeElement === document.body) focusInitial(ui.focusId);
        }, 60);
        break;
      case 'apps':
      case 'catalog':
        loadCatalog();
        break;
      case 'settings':
        if (ui.state) ui.state.settings = ev.data;
        applyLook();
        break;
      case 'cec':
        if (ui.state) ui.state.cec = ev.data;
        break;
      case 'update': {
        const was = ui.update;
        ui.update = ev.data;
        if (ev.data.available && !was?.available) toast(`Update ${ev.data.latest} is available`, 'Settings → Updates');
        if (ev.data.state === 'restarting') toast('Installing update', 'Hearth will be back in a few seconds.', '⟳');
        break;
      }
      case 'toast':
        toast(ev.data.title, ev.data.detail, ev.data.icon);
        break;
      case 'ir-scan':
        ui.irScan = { code: ev.data, at: Date.now() };
        break;
      case 'livetv':
        ui.liveRev++;
        break;
      case 'timesup':
        ui.timesUp = true;
        break;
      case 'spotify':
        ui.spotify = ev.data;
        break;
      case 'foryou':
        ui.forYouRev++;
        break;
      case 'fireplace':
        ui.fireplace = { on: ev.data.on, at: Date.now() };
        break;
      case 'party':
      case 'party-nearby':
        ui.partyRev++;
        break;
      case 'peers':
        ui.peersRev++;
        break;
      case 'move-ask':
        moveMenu(ev.data);
        break;
      case 'setup-phone':
        ui.setupPhone = ev.data;
        loadState();
        break;
      case 'standby':
        ui.standby = true;
        ui.menu = null;
        ui.quick = false;
        break;
      case 'wake':
        ui.standby = false;
        setTimeout(() => focusInitial(ui.focusId), 60);
        break;
      case 'input':
        ui.inputs = [{ ...ev.data, at: Date.now() }, ...ui.inputs].slice(0, 6);
        break;
      case 'profiles':
        ui.profilesRev++;
        loadState(); // the current profile's minutes and rules
        break;
      case 'cast-ask':
        // Settings → Casting → Guests is "Ask": a device that isn't paired wants to play.
        ui.menu = {
          title: `${ev.data.who} wants to play on this TV`,
          items: [
            { label: 'Allow', run: () => void api.castAnswer(ev.data.id, true) },
            { label: 'Block', danger: true, run: () => void api.castAnswer(ev.data.id, false) },
          ],
        };
        break;
      case 'cast':
        toast(`${ev.data.from} is casting`, `“${ev.data.title}” · ${ev.data.via}`, '📱');
        break;
      case 'pair':
        ui.pair = ev.data;
        setTimeout(() => {
          if (ui.pair?.code === ev.data.code) ui.pair = null;
        }, 120000);
        break;
      case 'paired':
        if (ui.pair) toast(`${ui.pair.name} paired`, 'It can now control this TV.', '📱');
        ui.pair = null;
        break;
    }
  };
}

export async function refreshAll() {
  await Promise.allSettled([loadState(), loadCatalog(), loadContinue(), api.update().then((u) => (ui.update = u)), api.spotify().then((v) => (ui.spotify = v))]);
  // First paint happens before data arrives; give focus to the right tile once it has.
  setTimeout(() => {
    if (document.activeElement === document.body) focusInitial(ui.focusId);
  }, 60);
}

/**
 * "Match artwork": tint the accent from the picture in view (a hex colour or an [r,g,b]),
 * kept bright enough to read. Does nothing unless the setting is on.
 */
export function tintFrom(c: string | [number, number, number] | null | undefined) {
  const html = document.documentElement;
  if (!ui.state?.settings.artTint || ui.state.settings.accessibility?.highContrast) return;
  let rgb = Array.isArray(c) ? c : null;
  if (typeof c === 'string' && /^#[0-9a-f]{6}$/i.test(c)) rgb = [1, 3, 5].map((i) => parseInt(c.slice(i, i + 2), 16)) as [number, number, number];
  if (!rgb) return html.style.removeProperty('--accent');
  // To HSL, then clamp saturation and lightness so it reads on the theme's background.
  const [r, g, b] = rgb.map((v) => v / 255);
  const mx = Math.max(r, g, b), mn = Math.min(r, g, b), d = mx - mn;
  let h = 0;
  if (d) h = mx === r ? ((g - b) / d) % 6 : mx === g ? (b - r) / d + 2 : (r - g) / d + 4;
  h = Math.round(h * 60 + 360) % 360;
  const sat = d ? d / (1 - Math.abs(mx + mn - 1)) : 0;
  const light = ui.state.settings.theme === 'light';
  html.style.setProperty('--accent', `hsl(${h} ${Math.round(Math.max(sat, 0.55) * 100)}% ${light ? 40 : 68}%)`);
}

/** "Move to another TV": pick one of the linked TVs that's on. */
export async function moveMenu(title?: string) {
  const r = await api.peers(false).catch(() => null);
  const on = r?.linked.filter((p) => p.online) ?? [];
  if (!on.length) return toast('No other TV is on', 'Turn on another Hearth TV in the house and try again.');
  ui.menu = {
    title: title ? `Move “${title}” to` : 'Move to',
    items: on.map((p) => ({
      label: p.name,
      run: async () => {
        await attempt(api.peersMove(p.id), `Couldn't move to ${p.name}`);
      },
    })),
  };
}

/** Ask for the parent PIN, then run fn with it; a wrong PIN (or fn's error) shows on the pad. */
export function askPIN(title: string, detail: string | undefined, fn: (pin: string) => Promise<unknown>, cancel?: () => void) {
  ui.pin = {
    title,
    detail,
    cancel,
    submit: async (pin) => {
      try {
        await fn(pin);
      } catch (e) {
        return (e as Error).message;
      }
    },
  };
}

/** Run a change; if a kids profile is in use and it needs the parent PIN, ask for it first
 *  (unlocking changes for 10 minutes) and then run it again. */
export async function asParent<T>(run: () => Promise<T>, failTitle = 'Something went wrong'): Promise<T | undefined> {
  try {
    return await run();
  } catch (e) {
    if (!(e instanceof ApiError) || !e.pin) {
      toast(failTitle, (e as Error).message);
      return undefined;
    }
    return new Promise((resolve) =>
      askPIN('Parent PIN', 'Ask a grown-up', async (pin) => {
        await api.parentUnlock(pin);
        resolve(await attempt(run(), failTitle));
      }, () => resolve(undefined)),
    );
  }
}
