// Hearth Companion: forwards reports from content scripts to the local daemon.
importScripts('config.js'); // defines SB_ENDPOINT and SB_KEY (written by hearthd)

chrome.runtime.onMessage.addListener((msg, sender) => {
  const paths = { home: '/api/home', ready: '/api/app/ready', alive: '/api/app/alive' };
  const path = paths[msg.type] || '/api/watch/report';
  const body = { ...msg, host: sender.url ? new URL(sender.url).hostname : '' };
  fetch(SB_ENDPOINT + path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', 'X-Hearth-Key': SB_KEY },
    body: JSON.stringify(body),
  }).catch(() => {});
});
