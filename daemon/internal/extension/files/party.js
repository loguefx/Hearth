// Hearth Companion: Watch together for streaming websites (Netflix, Hulu, YouTube…).
// Hearth can't push to a page, so the page keeps itself in step: a few times a second it
// tells its TV where its video is, gets back the party's timeline (in this TV's clock) and
// its sound delay, and seeks / pauses briefly / nudges the speed to stay on it. The
// viewer's own pause, play and seek go to the party. A TV showing an ad makes the others wait.
(() => {
  'use strict';
  if (window.top !== window) return;
  const host = location.hostname.replace(/^www\./, '');
  const isNetflix = host === 'netflix.com' || host.endsWith('.netflix.com');

  function mainVideo() {
    return [...document.querySelectorAll('video')]
      .filter((v) => v.readyState > 0 && (v.duration > 30 || v.duration === Infinity))
      .sort((a, b) => b.clientWidth * b.clientHeight - a.clientWidth * a.clientHeight)[0];
  }

  // Ads: the party waits for this TV while one plays.
  function inAd() {
    if (host === 'youtube.com') return !!document.querySelector('.ad-showing, .ytp-ad-player-overlay, .ytlr-ad-ui');
    if (host === 'hulu.com') return !!document.querySelector('[class*="AdUnitView"], .ad-container:not(:empty)');
    if (host === 'peacocktv.com') return !!document.querySelector('[class*="ad-countdown"], [data-testid*="ad-"]');
    return false;
  }

  // Netflix stops with an error if a script moves its <video>: use its own player instead
  // (nfx.js runs in the page, where Netflix's player lives).
  let nfxReady = false;
  if (isNetflix) {
    const s = document.createElement('script');
    s.src = chrome.runtime.getURL('nfx.js');
    s.onload = () => (nfxReady = true);
    (document.head || document.documentElement).appendChild(s);
  }
  const nfx = (op, sec) => postMessage({ hearthNfx: op, ms: Math.round((sec || 0) * 1000) }, location.origin);

  // Our own changes to the video aren't the viewer's.
  let mine = 0;
  const act = (fn) => {
    mine = Date.now();
    try { fn(); } catch (_) {}
  };
  const seek = (v, sec) => act(() => (isNetflix && nfxReady ? nfx('seek', sec) : (v.currentTime = sec)));
  const pause = (v) => act(() => (isNetflix && nfxReady ? nfx('pause') : v.pause()));
  const play = (v) => act(() => (isNetflix && nfxReady ? nfx('play') : v.play().catch(() => {})));
  const rate = (v, r) => {
    if (isNetflix) return; // (Netflix: speed changes aren't safe; seeks and waits only)
    if (Math.abs(v.playbackRate - r) > 1e-4) act(() => (v.playbackRate = r));
  };

  // The viewer's presses, for the party.
  let pending = [];
  let watched = null;
  function watch(v) {
    if (watched === v) return;
    watched = v;
    const user = () => Date.now() - mine > 700;
    v.addEventListener('pause', () => partyOn && user() && !v.ended && pending.push({ action: 'pause' }));
    v.addEventListener('play', () => partyOn && user() && pending.push({ action: 'play' }));
    v.addEventListener('seeked', () => partyOn && user() && pending.push({ action: 'seek', pos: v.currentTime }));
  }

  let partyOn = false;
  let waitUntil = 0;
  let busy = false;
  function tick() {
    if (busy) return;
    const v = mainVideo();
    if (v) watch(v);
    const ad = inAd();
    const report = {
      position: v && isFinite(v.currentTime) ? v.currentTime : null,
      paused: v ? v.paused : true,
      waiting: !v || ad || v.readyState < 3 || v.seeking,
      ad,
      url: location.href,
      actions: pending.splice(0),
    };
    busy = true;
    try {
      chrome.runtime.sendMessage({ type: 'party', ...report }, (p) => {
        busy = false;
        if (chrome.runtime.lastError || !p || !p.active) {
          if (partyOn && v) rate(v, 1);
          partyOn = false;
          return;
        }
        partyOn = true;
        if (!v || ad || Date.now() < waitUntil) return;
        if (typeof p.volume === 'number') v.volume = Math.max(0, Math.min(1, p.volume / 100));
        v.muted = p.muted === true;
        follow(v, p);
      });
    } catch (_) {
      busy = false;
    }
  }

  // Put the video on the party's timeline (the player's rule, coarser: pages report their
  // position less precisely than Hearth's own player).
  function follow(v, p) {
    const now = Date.now();
    const want = p.playing ? p.pos + (now - p.at) / 1000 + p.delay / 1000 : p.pos + p.delay / 1000;
    const diff = v.currentTime - want; // > 0: ahead
    if (!p.playing) {
      if (!v.paused) pause(v);
      if (Math.abs(diff) > 0.3) seek(v, p.pos);
      return;
    }
    if (p.live) { // live: only big jumps (a live page can't seek finely)
      if (Math.abs(diff) > 2) seek(v, want);
      if (v.paused) play(v);
      return;
    }
    if (diff < -1 || diff > 8) {
      seek(v, want + 0.4); // lands a little ahead, then waits for the party
      return;
    }
    if (diff > 0.12) {
      pause(v);
      waitUntil = now + diff * 1000;
      setTimeout(() => play(v), diff * 1000);
      rate(v, 1);
      return;
    }
    if (v.paused) play(v);
    if (Math.abs(diff) > 0.025) rate(v, 1 - Math.max(-0.05, Math.min(0.05, diff)));
    else rate(v, 1);
  }

  setInterval(tick, 300);
})();
