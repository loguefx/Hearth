<script lang="ts">
  import { api, ApiError, type AppInfo } from '../lib/api';
  import Icon from '../tv/Icon.svelte';

  type Tab = 'remote' | 'cast' | 'apps';
  let tvName = $state('Hearth');
  let phase = $state<'loading' | 'pair-name' | 'pair-code' | 'ready' | 'offline'>('loading');
  let deviceName = $state(localStorage.getItem('sb-name') || guessName());
  let pairId = $state('');
  let code = $state('');
  let error = $state('');
  let tab = $state<Tab>('remote');
  let text = $state('');
  let link = $state('');
  let apps = $state<AppInfo[]>([]);
  let flash = $state('');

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
      if (h.paired) loadApps();
    } catch {
      phase = 'offline';
    }
  }
  init();

  async function startPair() {
    error = '';
    localStorage.setItem('sb-name', deviceName);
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

  // Touchpad: swipe = arrows (keeps stepping while you drag), tap = OK.
  let sx = 0, sy = 0, moved = false, down = false;
  function pdown(e: PointerEvent) {
    down = true;
    moved = false;
    sx = e.clientX;
    sy = e.clientY;
    (e.target as HTMLElement).setPointerCapture(e.pointerId);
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
    if (down && !moved) send('ok');
    down = false;
  }

  async function sendText() {
    if (!text) return;
    await api.text(text).catch(() => {});
    note('Sent to TV');
    text = '';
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
      <button class="btn primary" onclick={startPair}>Continue</button>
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
  {:else}
    <main>
      {#if tab === 'remote'}
        <div
          class="pad"
          role="application"
          aria-label="Touchpad: swipe to move, tap to select"
          onpointerdown={pdown}
          onpointermove={pmove}
          onpointerup={pup}
          onpointercancel={() => (down = false)}
        >
          <span class="dim">swipe · tap</span>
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
        <div class="row3">
          <button class="btn" onclick={() => send('voldown')} aria-label="Volume down"><Icon name="voldown" size="1.4rem" /></button>
          <button class="btn" onclick={() => send('mute')} aria-label="Mute"><Icon name="mute" size="1.4rem" /></button>
          <button class="btn" onclick={() => send('volup')} aria-label="Volume up"><Icon name="volup" size="1.4rem" /></button>
        </div>
        <form class="type" onsubmit={(e) => { e.preventDefault(); sendText(); }}>
          <input bind:value={text} placeholder="Type on TV…" autocomplete="off" enterkeyhint="send" />
          <button class="btn primary" type="submit">Send</button>
        </form>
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
      {/if}
    </main>

    <nav class="tabs">
      {#each [['remote', 'Remote'], ['cast', 'Cast'], ['apps', 'Apps']] as [id, label]}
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
  .tabs {
    position: sticky;
    bottom: 0;
    display: grid;
    grid-template-columns: repeat(3, 1fr);
    gap: 0.4rem;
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
