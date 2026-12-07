// Runs inside Netflix's page (not the extension's sandbox), where Netflix's own player is:
// Watch together seeks, pauses and plays through it, because moving Netflix's <video>
// directly stops playback with an error.
(() => {
  const player = () => {
    try {
      const api = window.netflix.appContext.state.playerApp.getAPI().videoPlayer;
      return api.getVideoPlayerBySessionId(api.getAllPlayerSessionIds()[0]);
    } catch (_) {
      return null;
    }
  };
  addEventListener('message', (e) => {
    if (e.source !== window || !e.data || !e.data.hearthNfx) return;
    const p = player();
    if (!p) return;
    if (e.data.hearthNfx === 'seek') p.seek(e.data.ms);
    else if (e.data.hearthNfx === 'pause') p.pause();
    else if (e.data.hearthNfx === 'play') p.play();
  });
})();
