<script lang="ts">
  import { Listener } from './listen';
  import { api, ApiError, type AppInfo, type NowPlaying } from '../lib/api';
  import Icon from '../tv/Icon.svelte';
  import PhoneSetup from './PhoneSetup.svelte';
  import Together from './Together.svelte';

  type Tab = 'remote' | 'together' | 'cast' | 'apps';
  let tvName = $state('Hearth');
  let phase = $state<'loading' | 'pair-name' | 'pair-code' | 'setup' | 'ready' | 'offline'>('loading');
  // Scanned the TV's setup code: set the TV up from here once paired.
  const setupLink = new URLSearchParams(location.hash.slice(1)).get('setup') === '1';
  let deviceName = $state(localStorage.getItem('sb-name') || guessName());
  let pairId = $state('');
  let code = $state('');
  let error = $state('');
  // #tab=together opens a tab directly (a link to Watch together).
  let tab = $state<Tab>((['remote', 'together', 'cast', 'apps'].find((t) => t === new URLSearchParams(location.hash.slice(1)).get('tab')) as Tab) ?? 'remote');
  let text = $state('');
  let link = $state('');
  let apps = $state<AppInfo[]>([]);
  let flash = $state('');
  // Scanned the QR code on the TV: pairing needs no code.
  let invite = $state(new URLSearchParams(location.hash.slice(1)).get('pair') ?? '');
  let np = $state<NowPlaying | null>(null);
  let seeking = $state<number | null>(null);

  function guessName() {
    const ua = navigator.userAgent;
    if (/iPhone/.test(ua)) return 'iPhone';
    if (/iPad/.test(ua)) return 'iPad';
    if (/Android/.test(ua)) return 'Android phone';
    return 'Phone';
  }

  async function init() {
    try {
      const h = await api.hello();
      tvName = h.tvName;
      document.documentElement.dataset.theme = h.theme;
      phase = h.paired ? 'ready' : 'pair-name';
      if (h.paired) {
        loadApps();
        dropInvite();
        maybeSetup();
      }
    } catch {
      phase = 'offline';
    }
  }
  init();

  // A TV that isn't set up yet: the setup wizard instead of the remote.
  async function maybeSetup() {
    if (!setupLink) return;
    const st = await api.state().catch(() => null);
    if (st && !st.settings.setupDone) phase = 'setup';
  }

  function dropInvite() {
    invite = '';
    if (location.hash) history.replaceState(null, '', location.pathname);
  }

  async function startPair() {
    error = '';
    localStorage.setItem('sb-name', deviceName);
    if (invite) {
      try {
        await api.pairAccept(invite, deviceName);
        dropInvite();
        phase = 'ready';
        loadApps();
        maybeSetup();
      } catch (e) {
        error = (e as Error).message + ' You can pair with a code instead.';
        dropInvite();
      }
      return;
    }
    try {
      pairId = (await api.pairStart(deviceName)).id;
      code = '';
      phase = 'pair-code';
    } catch (e) {
      error = (e as Error).message;
    }
  }

  async function finishPair() {
    error = '';
    try {
      await api.pairFinish(pairId, code);
      phase = 'ready';
      loadApps();
    } catch (e) {
      error = (e as Error).message;
      code = '';
    }
  }

  $effect(() => {
    if (phase === 'pair-code' && code.length === 4) finishPair();
  });

  async function loadApps() {
    apps = (await api.catalog().catch(() => ({ installed: [] as AppInfo[] }))).installed ?? [];
  }

  function buzz() {
    navigator.vibrate?.(8);
  }

  async function send(key: string) {
    buzz();
    try {
      await api.key(key);
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) phase = 'pair-name';
    }
  }

  function note(msg: string) {
    flash = msg;
    setTimeout(() => (flash = ''), 2500);
  }

  // What's playing on the TV (the card above the touchpad), refreshed every 2 s.
  $effect(() => {
    if (phase !== 'ready' || tab !== 'remote') return;
    const poll = () => {
      if (document.visibilityState === 'visible') api.nowPlaying().then((v) => (np = v)).catch(() => {});
    };
    poll();
    const t = setInterval(poll, 2000);
    return () => clearInterval(t);
  });
  function clock(sec: number) {
    sec = Math.max(0, Math.floor(sec));
    const h = Math.floor(sec / 3600), m = Math.floor((sec % 3600) / 60), s = sec % 60;
    return (h ? `${h}:${String(m).padStart(2, '0')}` : `${m}`) + `:${String(s).padStart(2, '0')}`;
  }
  // Other Hearth TVs in the house that are on: "Move to Bedroom".
  let tvs = $state<{ id: string; name: string }[]>([]);
  $effect(() => {
    if (!np) return;
    api.peers(false).then((r) => (tvs = r.linked.filter((t) => t.online))).catch(() => {});
  });
  async function moveTo(t: { id: string; name: string }) {
    buzz();
    await api.peersMove(t.id).then(() => note('Moved to ' + t.name)).catch((e) => note(e.message));
  }

  async function seekTo(pos: number) {
    buzz();
    seeking = null;
    await api.seek(pos).catch(() => {});
    if (np) np.position = pos;
  }

  // Touchpad: swipe = arrows (keeps stepping while you drag), tap = OK, hold = menu.
  let sx = 0, sy = 0, moved = false, down = false, held = false;
  let holdTimer: number | undefined;
  function pdown(e: PointerEvent) {
    down = true;
    moved = false;
    held = false;
    sx = e.clientX;
    sy = e.clientY;
    (e.target as HTMLElement).setPointerCapture(e.pointerId);
    clearTimeout(holdTimer);
    holdTimer = window.setTimeout(() => {
      if (down && !moved) {
        held = true;
        send('menu');
      }
    }, 550);
  }
  function pmove(e: PointerEvent) {
    if (!down) return;
    const dx = e.clientX - sx, dy = e.clientY - sy;
    const step = 56;
    if (Math.abs(dx) < step && Math.abs(dy) < step) return;
    moved = true;
    if (Math.abs(dx) > Math.abs(dy)) send(dx > 0 ? 'right' : 'left');
    else send(dy > 0 ? 'down' : 'up');
    sx = e.clientX;
    sy = e.clientY;
  }
  function pup() {
    clearTimeout(holdTimer);
    if (down && !moved && !held) send('ok');
    down = false;
  }

  // Search the TV: typed, or spoken with the keyboard's microphone. Browsers only allow
  // their own speech recognition on secure pages, so the mic button appears only there.
  let q = $state('');
  let listening = $state(false);
  const Speech = (window as any).SpeechRecognition || (window as any).webkitSpeechRecognition;
  const canListen = !!Speech && window.isSecureContext;
  async function searchTV() {
    if (!q.trim()) return;
    buzz();
    await api.searchTV(q).then(() => note('Searching on ' + tvName)).catch((e) => note(e.message));
    q = '';
  }
  // Voice search. Where the browser recognises speech (https pages), hold the mic and talk;
  // the words appear as you speak and are searched when you let go. Elsewhere (the TV's
  // plain-http address) the phone keyboard's own dictation does it: the mic opens the
  // keyboard and the search goes to the TV once you stop talking.
  let rec: any = null;
  let dictating = $state(false);
  let qInput = $state<HTMLInputElement>();
  function micDown(e: PointerEvent) {
    e.preventDefault();
    buzz();
    if (!canListen) {
      dictating = true;
      qInput?.focus();
      note('Tap 🎤 on your keyboard and speak');
      return;
    }
    rec = new Speech();
    rec.lang = navigator.language;
    rec.interimResults = true;
    rec.onresult = (ev: any) => (q = [...ev.results].map((x: any) => x[0].transcript).join(''));
    rec.onend = () => {
      listening = false;
      rec = null;
      searchTV();
    };
    listening = true;
    rec.start();
  }
  function micUp() {
    rec?.stop(); // a tap (not a hold) keeps listening until you pause
  }
  $effect(() => {
    if (!dictating || !q.trim()) return;
    const t = setTimeout(() => {
      dictating = false;
      qInput?.blur();
      searchTV();
    }, 1600);
    return () => clearTimeout(t);
  });

  // This TV's sleep timer.
  let sleepAt = $state(0);
  let sleepEnd = $state(false);
  async function loadSleep() {
    const r = await api.sleep().catch(() => null);
    if (r) [sleepAt, sleepEnd] = [r.at, r.end];
  }
  loadSleep();
  async function setSleep(m: number) {
    buzz();
    const r = await api.setSleep(Math.max(0, m), m < 0).catch((e) => (note(e.message), null));
    if (r) [sleepAt, sleepEnd] = [r.at, r.end];
  }

  // Private listening: the TV's sound on this phone.
  const ear = new Listener();
  let hearing = $state(false);
  ear.onEnd = (err) => {
    hearing = false;
    if (err) note(err);
  };
  function toggleListen() {
    buzz();
    if (ear.active) return ear.stop();
    hearing = true;
    note('Sound is on your phone. Plug in headphones.');
    ear.start();
  }

  async function sendText() {
    if (!text) return;
    await api.text(text).catch(() => {});
    note('Sent to TV');
    text = '';
  }

  // Downloads a file from the TV and hands it to the phone (share sheet, or Downloads).
  async function fetchFile(url: string, fallback: string, type: string, title: string) {
    const res = await fetch(url, { credentials: 'same-origin' });
    if (!res.ok) throw new Error((await res.json().catch(() => ({}))).error || res.statusText);
    const name = /filename="([^"]+)"/.exec(res.headers.get('Content-Disposition') ?? '')?.[1] ?? fallback;
    const blob = await res.blob();
    const file = new File([blob], name, { type });
    if (navigator.canShare?.({ files: [file] })) {
      await navigator.share({ files: [file], title }).catch(() => {});
    } else {
      const a = document.createElement('a');
      a.href = URL.createObjectURL(blob);
      a.download = name;
      a.click();
      setTimeout(() => URL.revokeObjectURL(a.href), 10_000);
      note('Saved to your downloads');
    }
  }

  let gathering = $state(false);
  async function diagnostics() {
    gathering = true;
    try {
      await fetchFile('/api/diagnostics', 'hearth-diagnostics.tar.gz', 'application/gzip', 'Hearth diagnostics');
    } catch (e) {
      note("Couldn't get diagnostics: " + (e as Error).message);
    }
    gathering = false;
  }

  // Backup and restore (settings, profiles, Continue watching, remotes; no sign-ins).
  let backingUp = $state(false);
  async function backup() {
    backingUp = true;
    try {
      await fetchFile('/api/backup', 'hearth-backup.json', 'application/json', 'Hearth backup');
    } catch (e) {
      note("Couldn't make a backup: " + (e as Error).message);
    }
    backingUp = false;
  }
  let restoreInput = $state<HTMLInputElement>();
  async function restore(e: Event) {
    const f = (e.target as HTMLInputElement).files?.[0];
    (e.target as HTMLInputElement).value = '';
    if (!f) return;
    if (!confirm(`Replace this TV's settings, profiles and Continue watching with the backup "${f.name}"?`)) return;
    try {
      const res = await fetch('/api/backup/restore', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' }, body: await f.text() });
      const r = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(r.pin ? 'Enter the parent PIN on the TV first' : r.error || res.statusText);
      note('Restored. The TV restarts with your settings: sign in to Jellyfin there again.');
    } catch (err) {
      note("Couldn't restore: " + (err as Error).message);
    }
  }

  async function castLink() {
    try {
      await api.cast(link, deviceName);
      note('Playing on ' + tvName);
      link = '';
    } catch (e) {
      note((e as Error).message);
    }
  }

  async function pasteLink() {
    try {
      link = await navigator.clipboard.readText();
    } catch {
      note('Paste into the box instead');
    }
  }
</script>

<div class="wrap">
  <header>
    <span class="tv"><Icon name="tv" size="1.25rem" /> {tvName}</span>
    {#if phase === 'ready'}<span class="live"></span>{/if}
  </header>

  {#if phase === 'loading'}
    <p class="center dim">Connecting…</p>
  {:else if phase === 'offline'}
    <p class="center dim">Can't reach the TV. Make sure this phone is on the same Wi-Fi.</p>
    <button class="btn primary" onclick={init}>Try again</button>
  {:else if phase === 'pair-name'}
    <div class="pair">
      <h1>Pair with {tvName}</h1>
      <p class="dim">Give this phone a name so you can recognize it later.</p>
      <input bind:value={deviceName} maxlength="40" autocomplete="off" />
      <button class="btn primary" onclick={startPair}>{invite ? 'Pair' : 'Continue'}</button>
      {#if error}<p class="err">{error}</p>{/if}
    </div>
  {:else if phase === 'pair-code'}
    <div class="pair">
      <h1>Enter the code</h1>
      <p class="dim">It's showing at the bottom of the TV screen now.</p>
      <!-- svelte-ignore a11y_autofocus -->
      <input class="code" bind:value={code} inputmode="numeric" maxlength="4" autocomplete="one-time-code" autofocus />
      {#if error}<p class="err">{error}</p>{/if}
      <button class="btn" onclick={() => (phase = 'pair-name')}>Start over</button>
    </div>
  {:else if phase === 'setup'}
    <PhoneSetup bind:tvName ondone={() => { phase = 'ready'; note(`${tvName} is ready`); loadApps(); }} />
  {:else}
    <main>
      {#if tab === 'remote'}
        <form class="search" onsubmit={(e) => { e.preventDefault(); searchTV(); }}>
          <span class="sicon"><Icon name="search" size="1.1rem" /></span>
          <input bind:this={qInput} bind:value={q} placeholder={listening ? 'Listening…' : 'Search the TV'} autocomplete="off" enterkeyhint="search" onblur={() => (dictating = false)} />
          <button class="mic" class:on={listening || dictating} type="button" onpointerdown={micDown} onpointerup={micUp} onpointercancel={micUp} oncontextmenu={(e) => e.preventDefault()} aria-label="Hold to speak">🎤</button>
        </form>
        {#if np}
          <section class="np">
            {#if np.artwork}<img src={np.artwork} alt="" />{/if}
            <div class="np-text">
              <p class="np-app dim">{np.app ? `Playing in ${np.app}` : 'Now playing'}{np.paused ? ' · Paused' : ''}</p>
              <p class="np-title">{np.title}</p>
              {#if np.subtitle}<p class="np-sub dim">{np.subtitle}</p>{/if}
            </div>
            {#if np.duration > 0}
              <div class="np-bar">
                {#if np.seekable}
                  <input
                    type="range"
                    min="0"
                    max={np.duration}
                    step="1"
                    value={seeking ?? np.position}
                    oninput={(e) => (seeking = +(e.target as HTMLInputElement).value)}
                    onchange={(e) => seekTo(+(e.target as HTMLInputElement).value)}
                    aria-label="Seek"
                  />
                {:else}
                  <span class="np-track"><span style="width: {(np.position / np.duration) * 100}%"></span></span>
                {/if}
                <span class="np-times dim"><span>{clock(seeking ?? np.position)}</span><span>{clock(np.duration)}</span></span>
              </div>
            {/if}
            {#if tvs.length}
              <div class="np-move">
                {#each tvs as t (t.id)}<button class="chip" onclick={() => moveTo(t)}>Move to {t.name}</button>{/each}
              </div>
            {/if}
          </section>
        {/if}
        <div
          class="pad"
          role="application"
          aria-label="Touchpad: swipe to move, tap to select"
          onpointerdown={pdown}
          onpointermove={pmove}
          onpointerup={pup}
          onpointercancel={() => (down = false)}
        >
          <span class="dim">swipe · tap · hold for menu</span>
        </div>
        <div class="row3">
          <button class="btn" onclick={() => send('back')}><Icon name="back" size="1.25rem" /> Back</button>
          <button class="btn" onclick={() => send('home')}><Icon name="tv" size="1.25rem" /> Home</button>
          <button class="btn" onclick={() => send('menu')} aria-label="Quick panel"><Icon name="menu" size="1.4rem" /></button>
        </div>
        <div class="row3">
          <button class="btn" onclick={() => send('rewind')} aria-label="Rewind"><Icon name="rewind" size="1.4rem" /></button>
          <button class="btn primary" onclick={() => send('playpause')} aria-label="Play or pause"><Icon name="playpause" size="1.4rem" /></button>
          <button class="btn" onclick={() => send('forward')} aria-label="Fast forward"><Icon name="forward" size="1.4rem" /></button>
        </div>
        {#if np}
          <button class="btn" onclick={() => send('replay')}>What did they say? · back 10 s with subtitles</button>
        {/if}
        <div class="sleep">
          <span class="dim small">Sleep {sleepAt ? `· in ${Math.max(0, Math.round((sleepAt - Date.now()) / 60000))} min` : sleepEnd ? '· at the end' : ''}</span>
          {#each [[0, 'Off'], [30, '30 min'], [60, '1 h'], [-1, 'At the end']] as [m, label]}
            <button class="chip" onclick={() => setSleep(m as number)}>{label}</button>
          {/each}
        </div>
        <div class="row3">
          <button class="btn" onclick={() => send('voldown')} aria-label="Volume down"><Icon name="voldown" size="1.4rem" /></button>
          <button class="btn" onclick={() => send('mute')} aria-label="Mute"><Icon name="mute" size="1.4rem" /></button>
          <button class="btn" onclick={() => send('volup')} aria-label="Volume up"><Icon name="volup" size="1.4rem" /></button>
        </div>
        <button class="btn listen" class:on={hearing} onclick={toggleListen}>🎧 {hearing ? 'Listening on this phone · tap to stop' : 'Listen on this phone'}</button>
        <form class="type" onsubmit={(e) => { e.preventDefault(); sendText(); }}>
          <input bind:value={text} placeholder="Type on TV…" autocomplete="off" enterkeyhint="send" />
          <button class="btn primary" type="submit">Send</button>
        </form>
      {:else if tab === 'together'}
        <Together {note} />
      {:else if tab === 'cast'}
        <h2>Send to {tvName}</h2>
        <form class="stack" onsubmit={(e) => { e.preventDefault(); castLink(); }}>
          <input bind:value={link} placeholder="Paste a link…" inputmode="url" autocomplete="off" />
          <div class="row2">
            <button class="btn" type="button" onclick={pasteLink}>Paste</button>
            <button class="btn primary" type="submit" disabled={!link}>Play on TV</button>
          </div>
        </form>
        <p class="dim small">YouTube links open in YouTube. Video links (.mp4, .mkv, .m3u8…) play in the built-in player. Links to a streaming service open in that service's app. Anything else opens as a web page.</p>
      {:else}
        <h2>Apps</h2>
        <div class="apps">
          {#each apps as a (a.id)}
            <button class="app" style="--c: {a.color}; --ink: {a.ink}" onclick={() => { buzz(); a.id === 'local-files' ? note('Open Local Files with the TV remote') : api.open(a.id).catch((e) => note(e.message)); }}>{a.name}</button>
          {/each}
        </div>
        <section class="help">
          <h3>Something not working?</h3>
          <p class="dim small">Download the TV's diagnostics (system, settings and logs, without passwords or sign-ins) and send the file to whoever is helping you.</p>
          <button class="btn" onclick={diagnostics} disabled={gathering}>{gathering ? 'Gathering…' : 'Download diagnostics'}</button>
        </section>
        <section class="help">
          <h3>Back up this TV</h3>
          <p class="dim small">Settings, profiles, Continue watching, learned remotes and saved parties in one file. Restore it on a new or reset Hearth. Sign-ins, Wi-Fi passwords and paired phones aren't in it.</p>
          <button class="btn" onclick={backup} disabled={backingUp}>{backingUp ? 'Making it…' : 'Download a backup'}</button>
          <button class="btn" onclick={() => restoreInput?.click()}>Restore a backup…</button>
          <input type="file" accept=".json,application/json" hidden bind:this={restoreInput} onchange={restore} />
        </section>
      {/if}
    </main>

    <nav class="tabs">
      {#each [['remote', 'Remote'], ['together', 'Together'], ['cast', 'Cast'], ['apps', 'Apps']] as [id, label]}
        <button class:active={tab === id} onclick={() => { tab = id as Tab; if (id === 'apps') loadApps(); }}>{label}</button>
      {/each}
    </nav>
  {/if}

  {#if flash}<div class="flash">{flash}</div>{/if}
</div>

<style>
  :global(html),
  :global(body) {
    overscroll-behavior: none;
    touch-action: manipulation;
  }
  .wrap {
    min-height: 100dvh;
    display: flex;
    flex-direction: column;
    padding: max(1rem, env(safe-area-inset-top)) 1.25rem 0;
    max-width: 28rem;
    margin: 0 auto;
  }
  header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    height: 3rem;
  }
  .tv {
    display: inline-flex;
    gap: 0.5rem;
    align-items: center;
    font-weight: 600;
    font-size: 1.05rem;
  }
  .live {
    width: 0.6rem;
    height: 0.6rem;
    border-radius: 50%;
    background: #3ddc84;
  }
  .help {
    margin-top: 2rem;
    padding-top: 1rem;
    border-top: 1px solid rgb(255 255 255 / 0.1);
  }
  .help h3 {
    margin: 0 0 0.25rem;
    font-size: 1rem;
  }
  .help .btn {
    width: 100%;
    justify-content: center;
    margin-top: 0.5rem;
  }
  .listen {
    width: 100%;
    justify-content: center;
  }
  .listen.on {
    background: #1f6f43;
    color: #fff;
  }
  .center {
    text-align: center;
    margin-top: 30vh;
  }
  main {
    flex: 1;
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
    padding: 0.5rem 0 1rem;
  }
  h1 {
    font-size: 1.6rem;
    margin: 2rem 0 0.25rem;
  }
  h2 {
    font-size: 1.3rem;
    margin: 0.5rem 0;
  }
  .pair {
    display: flex;
    flex-direction: column;
    gap: 0.9rem;
  }
  input {
    font: inherit;
    font-size: 1.05rem;
    color: var(--text);
    background: var(--surface);
    border: 1px solid var(--line);
    border-radius: 0.9rem;
    padding: 0.9rem 1rem;
    width: 100%;
    outline: none;
  }
  input:focus {
    border-color: var(--accent);
  }
  .code {
    font-size: 2.2rem;
    letter-spacing: 0.6em;
    text-align: center;
    font-weight: 700;
  }
  .btn {
    display: inline-flex;
    justify-content: center;
    align-items: center;
    gap: 0.4rem;
    height: 3.6rem;
    border-radius: 1rem;
    background: var(--surface);
    font-weight: 600;
    font-size: 1.05rem;
    -webkit-tap-highlight-color: transparent;
  }
  .btn:active {
    background: var(--surface-raised);
    transform: scale(0.97);
  }
  .btn.primary {
    background: var(--text);
    color: var(--bg);
  }
  .btn:disabled {
    opacity: 0.4;
  }
  .pad {
    height: 44vh;
    max-height: 22rem;
    border-radius: 1.5rem;
    background: var(--surface);
    border: 1px solid var(--line);
    display: grid;
    place-items: end center;
    padding-bottom: 1rem;
    font-size: 0.85rem;
    touch-action: none;
    user-select: none;
  }
  .search {
    position: relative;
    display: flex;
    gap: 0.5rem;
  }
  .search input {
    padding-left: 2.6rem;
    font-size: 0.95rem;
  }
  .sicon {
    position: absolute;
    left: 0.95rem;
    top: 50%;
    transform: translateY(-50%);
    color: var(--text-dim);
    display: flex;
  }
  .mic {
    flex: none;
    width: 3.2rem;
    border-radius: 0.9rem;
    background: var(--surface);
    font-size: 1.2rem;
  }
  .mic.on {
    background: var(--accent);
  }
  .np {
    display: grid;
    grid-template-columns: auto 1fr;
    gap: 0.4rem 0.9rem;
    padding: 0.8rem;
    border-radius: 1.25rem;
    background: var(--surface);
    border: 1px solid var(--line);
  }
  .np img {
    width: 6.5rem;
    aspect-ratio: 16 / 9;
    object-fit: cover;
    border-radius: 0.6rem;
    background: var(--surface-raised);
  }
  .np-text {
    min-width: 0;
    align-self: center;
  }
  .np-text p {
    margin: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .np-app {
    font-size: 0.8rem;
  }
  .np-title {
    font-weight: 700;
  }
  .np-sub {
    font-size: 0.9rem;
  }
  .np-move {
    grid-column: 1 / -1;
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
  }
  .chip {
    padding: 0.55rem 0.9rem;
    border-radius: 999px;
    background: var(--surface-raised);
    font-weight: 600;
    font-size: 0.9rem;
  }
  .np-bar {
    grid-column: 1 / -1;
  }
  .np-bar input[type='range'] {
    width: 100%;
    padding: 0;
    border: 0;
    background: none;
    accent-color: var(--text);
  }
  .np-track {
    display: block;
    height: 0.3rem;
    border-radius: 999px;
    background: var(--line);
    overflow: hidden;
    margin: 0.5rem 0;
  }
  .np-track span {
    display: block;
    height: 100%;
    background: var(--text);
  }
  .np-times {
    display: flex;
    justify-content: space-between;
    font-size: 0.8rem;
    font-variant-numeric: tabular-nums;
  }
  .row3 {
    display: grid;
    grid-template-columns: repeat(3, 1fr);
    gap: 0.6rem;
  }
  .row2 {
    display: grid;
    grid-template-columns: 1fr 2fr;
    gap: 0.6rem;
  }
  .type {
    display: grid;
    grid-template-columns: 1fr auto;
    gap: 0.6rem;
    margin-top: 0.25rem;
  }
  .type .btn {
    height: auto;
    padding: 0 1.2rem;
  }
  .stack {
    display: grid;
    gap: 0.6rem;
  }
  .small {
    font-size: 0.9rem;
    line-height: 1.45;
  }
  .apps {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 0.6rem;
  }
  .app {
    height: 5.5rem;
    border-radius: 1rem;
    background: var(--c);
    color: var(--ink);
    font-weight: 800;
    font-size: 1.1rem;
  }
  .sleep {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.4rem;
  }
  .tabs {
    position: sticky;
    bottom: 0;
    display: grid;
    grid-template-columns: repeat(4, 1fr);
    gap: 0.3rem;
    padding: 0.6rem 0 max(0.8rem, env(safe-area-inset-bottom));
    background: var(--bg);
  }
  .tabs button {
    height: 2.8rem;
    border-radius: 999px;
    font-weight: 600;
    color: var(--text-dim);
  }
  .tabs .active {
    background: var(--surface-raised);
    color: var(--text);
  }
  .err {
    color: var(--danger);
    margin: 0;
  }
  .flash {
    position: fixed;
    left: 50%;
    bottom: 6rem;
    transform: translateX(-50%);
    padding: 0.7rem 1.2rem;
    border-radius: 999px;
    background: var(--surface-raised);
    box-shadow: var(--shadow);
    font-weight: 600;
    white-space: nowrap;
  }
</style>
