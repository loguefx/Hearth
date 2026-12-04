// Hearth Companion: makes streaming websites behave like TV apps with a 5-button remote.
//  - During playback: OK = play/pause, ◀ ▶ = −10 / +10 s (a small badge confirms), ▲ ▼ bring
//    up the site's own controls so you can move into them.
//  - "Skip intro", "Next episode", "Are you still watching?": focused as they appear, so one
//    OK press does it (never clicked for you).
//  - Cookie banners: answered "reject all / necessary only" where a standard one is found.
//  - Text and buttons sized for a TV (page zoom, per app, set by Hearth).
// Sites made for remotes (YouTube's TV interface) are left alone.
(() => {
  'use strict';
  if (window.top !== window) return;
  const host = location.hostname.replace(/^www\./, '');
  if (host === 'youtube.com' && location.pathname.startsWith('/tv')) return;

  // Sites that seek with the arrow keys themselves, and break if a script moves the video
  // (Netflix shows an error): leave the arrows to them.
  const nativeSeek = ['netflix.com'];
  const own = (h) => nativeSeek.some((d) => h === d || h.endsWith('.' + d));

  // Page zoom for a TV: Hearth says how much (per app); the extension applies it. Hearth also
  // says where you stopped in this video last time (Continue watching).
  let resumeFor = '';
  function config(zoom) {
    const url = location.href;
    resumeFor = url;
    try {
      chrome.runtime.sendMessage({ type: 'tv-config', url, zoom }, (cfg) => {
        if (cfg?.resume > 0 && location.href === url) resume(cfg.resume, url);
      });
    } catch (_) {}
  }
  config(true);

  // ---------- playback ----------

  function mainVideo() {
    const vs = [...document.querySelectorAll('video')].filter((v) => v.readyState > 0);
    let best = null, area = 0;
    for (const v of vs) {
      const r = v.getBoundingClientRect();
      const a = r.width * r.height;
      if (a > area) (best = v), (area = a);
    }
    // "Playing a video" = one taking up most of the screen.
    return best && area > 0.4 * innerWidth * innerHeight ? best : null;
  }

  // A control of the site's player (or anything else) has focus: let the keys work it.
  function onControl() {
    const el = document.activeElement;
    // A control that has disappeared (e.g. "Skip intro" once the intro is over) doesn't count.
    if (el && el.getBoundingClientRect && !el.getClientRects().length) return false;
    return !!el && el !== document.body && el !== document.documentElement && !(el instanceof HTMLVideoElement) &&
      el.matches('button, a[href], input, select, textarea, [role="button"], [role="slider"], [role="menuitem"], [role="option"], [tabindex]:not([tabindex="-1"])');
  }

  // A small badge so each press visibly did something.
  let badge, badgeTimer;
  function show(text) {
    if (!badge) {
      const holder = document.createElement('div');
      holder.style.cssText = 'position:fixed;top:6vh;left:50%;transform:translateX(-50%);z-index:2147483647;pointer-events:none';
      const root = holder.attachShadow({ mode: 'closed' });
      root.innerHTML = '<style>div{font:700 2.2vh/1 system-ui,sans-serif;color:#fff;background:rgba(0,0,0,.72);padding:1.1vh 2vh;border-radius:999px;opacity:0;transition:opacity .15s}div.on{opacity:1}</style><div></div>';
      document.documentElement.appendChild(holder);
      badge = root.querySelector('div');
    }
    badge.textContent = text;
    badge.classList.add('on');
    clearTimeout(badgeTimer);
    badgeTimer = setTimeout(() => badge.classList.remove('on'), 900);
  }
  function badgeHold(ms) {
    clearTimeout(badgeTimer);
    badgeTimer = setTimeout(() => badge.classList.remove('on'), ms);
  }

  let skip = 0, skipTimer;
  function seek(v, by) {
    skip += by;
    clearTimeout(skipTimer);
    show(`${skip > 0 ? '+' : '−'}${Math.abs(skip)} s`);
    const target = Math.max(0, Math.min((isFinite(v.duration) ? v.duration : Infinity) - 1, v.currentTime + by));
    v.currentTime = target;
    skipTimer = setTimeout(() => (skip = 0), 900);
  }

  // Bring up the site's own control bar (most show it on mouse movement).
  function wakeControls(v) {
    const r = v.getBoundingClientRect();
    const opts = { bubbles: true, clientX: r.left + r.width / 2, clientY: r.top + r.height * 0.8 };
    v.dispatchEvent(new MouseEvent('mousemove', opts));
    document.elementFromPoint(opts.clientX, opts.clientY)?.dispatchEvent(new MouseEvent('mousemove', opts));
  }

  addEventListener(
    'keydown',
    (e) => {
      if (e.ctrlKey || e.altKey || e.metaKey) return;
      const v = mainVideo();
      if (!v || onControl()) return;
      const stop = () => (e.preventDefault(), e.stopImmediatePropagation());
      switch (e.key) {
        case 'Enter':
        case ' ':
          if (own(host) && e.key === ' ') return; // the site's own Space
          stop();
          if (e.repeat) return;
          if (v.paused) {
            v.play().catch(() => {});
            show('▶');
          } else {
            v.pause();
            show('❚❚  Paused');
          }
          return;
        case 'ArrowLeft':
        case 'ArrowRight':
          if (own(host)) return wakeControls(v); // e.g. Netflix seeks itself
          stop();
          seek(v, e.key === 'ArrowRight' ? 10 : -10);
          wakeControls(v);
          return;
        case 'ArrowUp':
        case 'ArrowDown':
          wakeControls(v); // then the arrows move into the site's controls as usual
          return;
      }
    },
    true,
  );

  // Continue where you stopped, if the site starts the video from the beginning (sites that
  // resume by themselves, like Netflix, are left to it).
  function resume(at, url) {
    if (own(host)) return;
    const t0 = Date.now();
    const timer = setInterval(() => {
      if (location.href !== url || Date.now() - t0 > 30000) return clearInterval(timer);
      const v = mainVideo();
      if (!v || !isFinite(v.duration) || v.duration < at + 60) return;
      clearInterval(timer);
      if (v.currentTime > 5) return; // the site resumed by itself
      v.currentTime = at;
      const m = Math.floor(at / 60);
      show(`Continuing from ${m >= 60 ? Math.floor(m / 60) + ':' + String(m % 60).padStart(2, '0') : m}:${String(Math.floor(at % 60)).padStart(2, '0')}  ·  ◀ to go back`);
      badgeHold(3500);
    }, 500);
  }

  // ---------- prompts: skip intro, next episode, still watching ----------

  const prompt = /^(skip( intro| recap| credits| ad)?|next episode|play next( episode)?|watch next|continue watching|keep watching|i'?m still (here|watching)|yes,? (continue|keep watching)|still watching\??)$/i;
  const offered = new WeakSet();
  function label(el) {
    return (el.getAttribute('aria-label') || el.textContent || '').replace(/\s+/g, ' ').trim();
  }
  function visible(el) {
    const r = el.getBoundingClientRect();
    return r.width > 0 && r.height > 0 && r.bottom > 0 && r.top < innerHeight && getComputedStyle(el).visibility !== 'hidden';
  }
  function offerPrompts() {
    for (const el of document.querySelectorAll('button, [role="button"], a')) {
      if (offered.has(el)) continue;
      const text = label(el);
      if (text.length > 40 || !prompt.test(text) || !visible(el)) continue;
      offered.add(el);
      const typing = document.activeElement?.matches('input, textarea, select');
      if (!typing) {
        el.focus({ preventScroll: true });
        show(`OK: ${text}`);
      }
      return;
    }
  }

  // ---------- cookie banners ----------

  const consent = [
    '#onetrust-reject-all-handler',
    '#CybotCookiebotDialogBodyButtonDecline',
    '#didomi-notice-disagree-button',
    '.trustarc-agree-btn ~ .trustarc-decline-btn',
    'button[data-testid="uc-deny-all-button"]',
    '.qc-cmp2-summary-buttons button[mode="secondary"]',
  ];
  const answered = new WeakSet();
  function answerConsent() {
    for (const sel of consent) {
      const b = document.querySelector(sel);
      if (b && !answered.has(b) && visible(b)) {
        answered.add(b);
        b.click();
      }
    }
  }

  // Look again when the page changes (at most twice a second).
  let pending = false;
  new MutationObserver(() => {
    if (pending) return;
    pending = true;
    setTimeout(() => {
      pending = false;
      if (location.href !== resumeFor) config(false); // a site that changes page without loading one
      offerPrompts();
      answerConsent();
    }, 500);
  }).observe(document.documentElement, { subtree: true, childList: true, attributes: true, attributeFilter: ['class', 'style', 'hidden'] });
  offerPrompts();
  answerConsent();
})();
