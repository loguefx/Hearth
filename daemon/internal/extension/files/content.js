// Hearth Companion content script.
// 1. While a video plays, report what it is and where you are, so Continue watching can
//    reopen the same service at the same episode.
// 2. Map the remote's Back button: go back inside the service, or return to Hearth Home
//    when there is nowhere left to go back to.
(() => {
  'use strict';
  const host = location.hostname.replace(/^www\./, '');

  // Remote navigation on sites made for a mouse: Chromium's spatial navigation moves focus
  // with the arrows; make sure the focused thing is clearly visible from the couch (many
  // sites remove the focus outline). YouTube's TV interface draws its own.
  // Scrollbars are mouse furniture: hide them everywhere for a cleaner TV picture.
  {
    const css = document.createElement('style');
    css.textContent = `html, body { scrollbar-width: none !important; }
      ::-webkit-scrollbar { display: none !important; }`;
    if (host !== 'youtube.com') {
      css.textContent += `
      :focus-visible, :focus { outline: 0.2rem solid #f2f3f5 !important; outline-offset: 0.2rem !important; }
      video:focus, video:focus-visible, [role="dialog"]:focus, html:focus, body:focus, main:focus,
      [tabindex="-1"]:focus { outline: none !important; }`;
    }
    (document.head || document.documentElement).appendChild(css);
  }
  const send = (msg) => { try { chrome.runtime.sendMessage(msg); } catch (_) {} };

  // Tell Hearth when the page has loaded and had a moment to draw: it keeps its "Opening…"
  // splash in front until then, so the TV never shows a blank page.
  if (window.top === window) {
    const ready = () => setTimeout(() => send({ type: 'ready' }), 350);
    if (document.readyState === 'complete') ready();
    else addEventListener('load', ready, { once: true });
    // Heartbeat: if the page's main thread freezes, these stop and Hearth closes the app
    // instead of leaving the TV stuck on a frozen picture.
    setInterval(() => send({ type: 'alive' }), 5000);
  }
  const text = (sel) => document.querySelector(sel)?.textContent?.trim() || '';

  // Per-service adapters. Each returns {title, subtitle, url, showUrl, exact} or null.
  // Generic fallback uses Media Session metadata, which most services set.
  const adapters = {
    'netflix.com': () => {
      const m = location.pathname.match(/^\/watch\/(\d+)/);
      if (!m) return null;
      const box = document.querySelector('[data-uia="video-title"]');
      const show = box?.querySelector('h4')?.textContent?.trim() || box?.childNodes[0]?.textContent?.trim() || '';
      const spans = box ? [...box.querySelectorAll('span')].map((s) => s.textContent.trim()) : [];
      return { title: show, subtitle: spans.join(' · '), url: `https://www.netflix.com/watch/${m[1]}`, exact: true };
    },
    'youtube.com': () => {
      const id = new URLSearchParams(location.hash.split('?')[1] || location.search).get('v');
      if (!id) return null;
      const md = navigator.mediaSession?.metadata;
      return { title: md?.title || document.title.replace(/ - YouTube$/, ''), subtitle: md?.artist || '',
               url: `https://www.youtube.com/tv#/watch?v=${id}`, exact: true, key: id };
    },
  };

  function generic() {
    const md = navigator.mediaSession?.metadata;
    const watchy = /\/(watch|play|video|player|movies?|episode)/i.test(location.pathname);
    let title = md?.album || md?.artist || md?.title || '';
    let subtitle = md && title !== md.title ? md.title : '';
    if (!title) {
      title = document.title.replace(/\s*[|\-–·]\s*[^|\-–·]+$/, '').trim(); // strip " | Service"
    }
    return { title, subtitle, url: location.href, exact: watchy };
  }

  function artwork() {
    const art = navigator.mediaSession?.metadata?.artwork || [];
    const best = [...art].sort((a, b) => (parseInt(b.sizes) || 0) - (parseInt(a.sizes) || 0))[0];
    return best?.src || document.querySelector('meta[property="og:image"]')?.content || '';
  }

  function mainVideo() {
    return [...document.querySelectorAll('video')]
      .filter((v) => v.readyState > 0 && (v.duration > 30 || v.duration === Infinity))
      .sort((a, b) => b.clientWidth * b.clientHeight - a.clientWidth * a.clientHeight)[0];
  }

  let last = 0;
  function report(force) {
    const v = mainVideo();
    if (!v) return;
    if (!force && (v.paused || Date.now() - last < 15000)) return;
    const info = (adapters[host] || generic)() || generic();
    if (!info.title) return;
    last = Date.now();
    send({
      type: 'report', ...info, artwork: artwork(),
      position: isFinite(v.currentTime) ? v.currentTime : 0,
      duration: isFinite(v.duration) ? v.duration : 0,
      live: v.duration === Infinity,
    });
  }
  setInterval(() => report(false), 5000);
  document.addEventListener('pause', () => report(true), true);
  document.addEventListener('ended', () => report(true), true);
  addEventListener('pagehide', () => report(true));
  document.addEventListener('visibilitychange', () => document.hidden && report(true));

  // Hearth apps (docs/apps.md): if the TV says this site is one, give the page window.hearth
  // and relay its calls. Other sites never see it.
  let sdkApp = false;
  try {
    chrome.runtime.sendMessage({ type: 'sdk', call: 'hello', args: {} }, (res) => {
      if (!res?.ok) return;
      sdkApp = true;
      addEventListener('message', (e) => {
        if (e.source !== window || e.data?.hearth !== 'call') return;
        const { id, call, args } = e.data;
        chrome.runtime.sendMessage({ type: 'sdk', call: String(call), args: args || {} }, (r) =>
          postMessage({ hearth: 'result', id, res: r || { ok: false, error: 'no answer' } }, location.origin));
      });
      const s = document.createElement('script');
      s.src = chrome.runtime.getURL('sdk.js');
      s.dataset.sdk = (res.data.sdk || []).join(',');
      (document.head || document.documentElement).appendChild(s);
    });
  } catch (_) {}

  // Remote Back button (KEY_BACK arrives as "BrowserBack").
  document.addEventListener('keydown', (e) => {
    if (e.key !== 'BrowserBack' && e.key !== 'GoBack') return;
    e.preventDefault();
    e.stopImmediatePropagation();
    // A Hearth app may handle Back itself (hearth.onBack).
    if (sdkApp && !dispatchEvent(new Event('hearthback', { cancelable: true }))) return;
    if (document.fullscreenElement) { document.exitFullscreen(); return; }
    report(true);
    const before = location.href;
    history.back();
    setTimeout(() => { if (location.href === before) send({ type: 'home' }); }, 450);
  }, true);
})();
