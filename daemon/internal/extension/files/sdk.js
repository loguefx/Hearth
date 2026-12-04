// window.hearth for Hearth apps (docs/apps.md). Runs in the page; calls go through the
// Hearth Companion extension to the TV, which checks the app's permissions.
(() => {
  if (window.hearth) return;
  const perms = (document.currentScript?.dataset.sdk || '').split(',').filter(Boolean);
  let seq = 0;
  const waiting = new Map();
  addEventListener('message', (e) => {
    if (e.source !== window || e.data?.hearth !== 'result') return;
    const w = waiting.get(e.data.id);
    if (!w) return;
    waiting.delete(e.data.id);
    e.data.res?.ok ? w.resolve(e.data.res.data) : w.reject(new Error(e.data.res?.error || 'Hearth did not answer'));
  });
  const call = (name, args = {}) =>
    new Promise((resolve, reject) => {
      const id = ++seq;
      waiting.set(id, { resolve, reject });
      postMessage({ hearth: 'call', id, call: name, args }, location.origin);
      setTimeout(() => waiting.has(id) && (waiting.delete(id), reject(new Error('Hearth did not answer'))), 8000);
    });
  window.hearth = Object.freeze({
    version: 1,
    /** What this app may use: profile, continue, player, notify. */
    permissions: Object.freeze(perms),
    /** Who's watching: { id, name, color } (needs "profile"). */
    profile: () => call('profile'),
    /** Show this on Hearth's Continue watching row (needs "continue"). */
    continueWatching: (item) => call('continue', item),
    /** Play a video URL in Hearth's own player (needs "player"). */
    play: (url, opts = {}) => call('play', { url, ...opts }),
    /** A short message on the TV (needs "notify"). */
    toast: (title, detail = '') => call('toast', { title, detail }),
    /** Back to Hearth's Home screen. */
    home: () => call('home'),
    /** The remote's Back button: return true (or call event.preventDefault()) to handle it. */
    onBack: (fn) => addEventListener('hearthback', (e) => { if (fn(e) === true) e.preventDefault(); }),
  });
  dispatchEvent(new Event('hearthready'));
})();
