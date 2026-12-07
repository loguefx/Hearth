// Hearth Companion: forwards reports from content scripts to the local daemon, and Hearth
// apps' window.hearth calls (answered back to the page).
importScripts('config.js'); // defines SB_ENDPOINT and SB_KEY (written by hearthd)

const post = (path, body) =>
  fetch(SB_ENDPOINT + path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', 'X-Hearth-Key': SB_KEY },
    body: JSON.stringify(body),
  });

chrome.runtime.onMessage.addListener((msg, sender, reply) => {
  // The page's host comes from Chrome, never from the page: an app can't pass for another.
  const host = sender.url ? new URL(sender.url).hostname : '';
  if (msg.type === 'sdk') {
    post('/api/sdk/' + encodeURIComponent(msg.call), { ...msg.args, host })
      .then(async (r) => reply(r.ok ? { ok: true, data: await r.json() } : { ok: false, error: (await r.json().catch(() => ({}))).error || r.statusText }))
      .catch((e) => reply({ ok: false, error: String(e) }));
    return true; // answers later
  }
  if (msg.type === 'tv-config') {
    // TV-sized pages: Chromium's own page zoom (like Ctrl +), as much as Hearth says.
    post('/api/app/config', { host, url: msg.url || '' })
      .then((r) => r.json())
      .then((cfg) => {
        if (msg.zoom !== false && cfg.zoom && sender.tab) chrome.tabs.setZoom(sender.tab.id, cfg.zoom);
        reply(cfg);
      })
      .catch(() => reply({}));
    return true; // answers later
  }
  if (msg.type === 'party') {
    // Watch together: the page's video for the party, the party's timeline back.
    post('/api/party/web', { ...msg, host })
      .then((r) => (r.ok ? r.json() : { active: false }))
      .then(reply)
      .catch(() => reply({ active: false }));
    return true; // answers later
  }
  const paths = { home: '/api/home', ready: '/api/app/ready', alive: '/api/app/alive' };
  post(paths[msg.type] || '/api/watch/report', { ...msg, host }).catch(() => {});
});
