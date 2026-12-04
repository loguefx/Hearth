<script lang="ts">
  // Live TV: a channel guide (HDHomeRun tuners and Jellyfin's Live TV) and recordings.
  import { api, type LiveGuide, type LiveProgram, type LiveRecording } from '../lib/api';
  import { focusInitial } from '../lib/nav';
  import { attempt, go, toast, ui } from '../lib/store.svelte';

  const SLOT = 30; // minutes per column
  const SLOT_W = 17; // rem per column
  let tab = $state<'guide' | 'recordings'>('guide');
  let guide = $state<LiveGuide | null>(null);
  let recs = $state<LiveRecording[]>([]);
  let loading = $state(true);
  let focused = $state<LiveProgram | null>(null);
  let now = $state(Date.now());

  async function load() {
    loading = true;
    guide = await api.liveGuide(6).catch(() => ({ from: new Date().toISOString(), hours: 6, channels: [], programs: [], errors: ['No answer from Hearth'] }));
    loading = false;
    setTimeout(() => focusInitial(), 50);
  }
  async function loadRecs() {
    recs = await api.liveRecordings().catch(() => []);
  }
  $effect(() => {
    load();
    loadRecs();
    const t = setInterval(() => (now = Date.now()), 30_000);
    return () => clearInterval(t);
  });
  $effect(() => {
    void ui.liveRev;
    loadRecs();
  });

  const from = $derived(guide ? new Date(guide.from).getTime() : 0);
  const end = $derived(from + (guide?.hours ?? 6) * 3600_000);
  const slots = $derived(Array.from({ length: ((guide?.hours ?? 6) * 60) / SLOT }, (_, i) => from + i * SLOT * 60_000));
  const rem = (ms: number) => ((ms / 60_000) * SLOT_W) / SLOT;
  const byChannel = $derived.by(() => {
    const m = new Map<string, LiveProgram[]>();
    for (const p of guide?.programs ?? []) {
      const list = m.get(p.channelId) ?? [];
      list.push(p);
      m.set(p.channelId, list);
    }
    for (const l of m.values()) l.sort((a, b) => +new Date(a.start) - +new Date(b.start));
    return m;
  });
  const time = (t: string | number) => new Date(t).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' });
  const airing = (p: LiveProgram) => +new Date(p.start) <= now && now < +new Date(p.end);

  function watch(channelId: string) {
    attempt(api.livePlay(channelId), "Couldn't tune the channel");
  }
  function pickProgram(p: LiveProgram) {
    if (airing(p) && !ui.state?.profile.kids) {
      ui.menu = { title: p.title, items: [{ label: 'Watch now', run: () => watch(p.channelId) }, recordItem(p)] };
    } else if (airing(p)) watch(p.channelId);
    else ui.menu = { title: `${p.title} · ${time(p.start)}`, items: [recordItem(p)] };
  }
  function recordItem(p: LiveProgram) {
    if (p.recording) {
      const r = recs.find((x) => x.programId === p.id);
      return { label: 'Cancel recording', danger: true, run: async () => { if (r && (await attempt(api.liveCancel(r.id)))) { p.recording = false; toast('Recording cancelled'); } } };
    }
    return {
      label: 'Record',
      run: async () => {
        if (await attempt(api.liveRecord(p.id), "Couldn't set the recording")) {
          p.recording = true;
          toast(`Recording ${p.title}`, `${time(p.start)}–${time(p.end)}`, '⏺');
        }
      },
    };
  }
  function addTuner() {
    ui.prompt = {
      title: 'HDHomeRun address',
      value: '',
      hint: 'For example 192.168.1.50 (shown in your router, or on the HDHomeRun app).',
      done: async (v: string) => {
        const r = await attempt(api.liveTuner(v), "Couldn't add the tuner");
        if (r) {
          toast(`Added ${r.name}`);
          load();
        }
      },
    };
  }
  const recState: Record<string, string> = { scheduled: 'Set', recording: '● Recording', done: 'Recorded', failed: 'Failed' };
  function recMenu(r: LiveRecording) {
    const items = [];
    if (r.state === 'done' && r.where === 'This TV') items.push({ label: 'Watch (Local Files → Recordings)', run: () => go({ name: 'files' }) });
    if (r.state === 'done' && r.where === 'Jellyfin') items.push({ label: 'Watch in Jellyfin', run: () => go({ name: 'jellyfin' }) });
    if (r.state === 'scheduled' || r.state === 'recording')
      items.push({ label: r.state === 'recording' ? 'Stop recording' : 'Cancel recording', danger: true, run: async () => { if (await attempt(api.liveCancel(r.id))) loadRecs(); } });
    if (items.length) ui.menu = { title: r.title, items };
    else if (r.error) toast(r.title, r.error);
  }
</script>

<div class="page">
  <header>
    <h1 class="screen-title">Live TV</h1>
    <div class="tabs" data-nav-row>
      <button class="pill focusable" class:primary={tab === 'guide'} data-nav data-nav-id="lt-guide" onclick={() => (tab = 'guide')}>Guide</button>
      <button class="pill focusable" class:primary={tab === 'recordings'} data-nav data-nav-id="lt-recs" onclick={() => ((tab = 'recordings'), loadRecs())}>Recordings{recs.filter((r) => r.state === 'scheduled' || r.state === 'recording').length ? ` (${recs.filter((r) => r.state === 'scheduled' || r.state === 'recording').length})` : ''}</button>
    </div>
    <span class="clock dim">{time(now)}</span>
  </header>

  {#if tab === 'guide'}
    {#if loading && !guide}
      <p class="dim empty">Looking for channels…</p>
    {:else if !guide?.channels.length}
      <div class="empty">
        <h2>No TV channels yet</h2>
        <p class="dim">Connect an HDHomeRun antenna tuner to your network (it's found by itself), or set up Live TV in your Jellyfin server.</p>
        {#each guide?.errors ?? [] as e}<p class="dim small">{e}</p>{/each}
        <div data-nav-row>
          <button class="pill primary focusable" data-nav data-nav-default onclick={load}>Look again</button>
          <button class="pill focusable" data-nav onclick={addTuner}>Add a tuner by address</button>
        </div>
      </div>
    {:else}
      <section class="info" aria-live="polite">
        {#if focused}
          <p class="when dim">{airing(focused) ? 'On now' : 'Later'} · {time(focused.start)}–{time(focused.end)}{focused.recording ? ' · ⏺ Recording set' : ''}</p>
          <h2>{focused.title}</h2>
          {#if focused.episode}<p class="ep">{focused.episode}</p>{/if}
          {#if focused.summary}<p class="sum dim">{focused.summary}</p>{/if}
        {/if}
      </section>
      <div class="grid">
        <div class="times" style="margin-left: 15rem">
          {#each slots as t}<span style="width: {SLOT_W}rem">{time(t)}</span>{/each}
          {#if now >= from && now < end}<span class="nowline" style="left: {rem(now - from)}rem; height: {Math.min(guide.channels.length, 12) * 5.5}rem"></span>{/if}
        </div>
        <div class="rows">
          {#each guide.channels as c, ci (c.id)}
            <div class="row" data-nav-row>
              <button class="chan focusable" data-nav data-nav-id={ci === 0 ? 'lt-first' : undefined} data-nav-default={ci === 0 || undefined} onclick={() => watch(c.id)} title="Watch {c.name}">
                {#if c.logo}<img src={c.logo} alt="" />{/if}
                <span class="num">{c.number}</span>
                <span class="name">{c.name}</span>
              </button>
              <div class="line" style="width: {rem(end - from)}rem">
                {#each byChannel.get(c.id) ?? [] as p (p.id)}
                  {@const s = Math.max(+new Date(p.start), from)}
                  {@const e = Math.min(+new Date(p.end), end)}
                  {#if e > s}
                    <button
                      class="prog focusable"
                      class:now={airing(p)}
                      data-nav
                      style="left: {rem(s - from)}rem; width: calc({rem(e - s)}rem - 0.375rem)"
                      onfocus={() => (focused = p)}
                      onclick={() => pickProgram(p)}
                    >
                      <span class="t">{#if p.recording}<span class="rec">●</span>{/if}{p.title}</span>
                      <span class="s dim">{time(p.start)}</span>
                    </button>
                  {/if}
                {:else}
                  <span class="noguide dim">No guide for this channel</span>
                {/each}
              </div>
            </div>
          {/each}
        </div>
      </div>
      {#if guide.errors?.length}<p class="dim small">{guide.errors.join(' · ')}</p>{/if}
    {/if}
  {:else}
    <div class="recs">
      {#each recs as r, i (r.id)}
        <button class="recrow focusable" data-nav data-nav-default={i === 0 || undefined} onclick={() => recMenu(r)}>
          <span class="rt">{r.title}{r.episode ? ` · ${r.episode}` : ''}</span>
          <span class="dim">{new Date(r.start).toLocaleDateString([], { weekday: 'short', month: 'short', day: 'numeric' })} {time(r.start)}–{time(r.end)} · {r.channelName} · {r.where}</span>
          <span class="st" class:on={r.state === 'recording'} class:bad={r.state === 'failed'}>{recState[r.state]}</span>
        </button>
      {:else}
        <p class="dim empty">No recordings. Choose a programme in the guide and pick Record.</p>
      {/each}
    </div>
  {/if}
</div>

<style>
  .page {
    position: absolute;
    inset: 0;
    padding: var(--safe-y) var(--safe-x);
    display: flex;
    flex-direction: column;
    gap: 1.5rem;
    overflow: hidden;
  }
  header {
    display: flex;
    align-items: center;
    gap: 2rem;
  }
  header h1 {
    margin: 0;
  }
  .tabs {
    display: flex;
    gap: 0.75rem;
  }
  .clock {
    margin-left: auto;
    font-size: 1.5rem;
  }
  .empty {
    margin-top: 6rem;
    text-align: center;
  }
  .empty [data-nav-row] {
    display: flex;
    gap: 1rem;
    justify-content: center;
    margin-top: 2rem;
  }
  .info {
    min-height: 9.5rem;
  }
  .info h2 {
    margin: 0.25rem 0 0;
    font-size: 2.25rem;
  }
  .when {
    margin: 0;
    font-size: 1.25rem;
  }
  .ep {
    margin: 0.25rem 0 0;
    font-size: 1.375rem;
  }
  .sum {
    margin: 0.5rem 0 0;
    max-width: 70rem;
    font-size: 1.25rem;
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .grid {
    flex: 1;
    min-height: 0;
    overflow: hidden;
    display: flex;
    flex-direction: column;
  }
  .times {
    position: relative;
    display: flex;
    font-size: 1.125rem;
    color: var(--text-dim);
    padding-bottom: 0.5rem;
    white-space: nowrap;
  }
  .times span {
    flex: none;
  }
  .nowline {
    position: absolute;
    top: 1.75rem;
    width: 0.2rem;
    background: #ff5a5a;
    z-index: 2;
    pointer-events: none;
  }
  .rows {
    overflow: hidden;
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }
  .row {
    display: flex;
    gap: 0.5rem;
    height: 5rem;
    flex: none;
  }
  .chan {
    flex: none;
    width: 14.5rem;
    display: flex;
    align-items: center;
    gap: 0.75rem;
    padding: 0 1rem;
    border-radius: var(--radius);
    background: var(--surface-raised);
    color: var(--text);
    text-align: left;
    border: 0;
  }
  .chan img {
    width: 3rem;
    height: 2rem;
    object-fit: contain;
  }
  .num {
    font-weight: 700;
    font-size: 1.375rem;
  }
  .name {
    font-size: 1.125rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .line {
    position: relative;
    flex: none;
  }
  .prog {
    position: absolute;
    top: 0;
    bottom: 0;
    display: flex;
    flex-direction: column;
    justify-content: center;
    gap: 0.25rem;
    padding: 0 1rem;
    border-radius: var(--radius);
    background: var(--surface);
    color: var(--text);
    text-align: left;
    border: 0;
    overflow: hidden;
  }
  .prog.now {
    background: var(--surface-raised);
  }
  .prog:focus,
  .chan:focus {
    background: var(--text);
    color: var(--bg);
    outline: none;
  }
  .prog:focus .dim {
    color: inherit;
    opacity: 0.7;
  }
  .t {
    font-size: 1.25rem;
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .s {
    font-size: 1rem;
  }
  .rec {
    color: #ff5a5a;
    margin-right: 0.4rem;
  }
  .noguide {
    display: flex;
    align-items: center;
    height: 100%;
    padding-left: 1rem;
  }
  .small {
    font-size: 1rem;
  }
  .recs {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    overflow: hidden;
  }
  .recrow {
    display: grid;
    grid-template-columns: 1fr auto;
    grid-template-rows: auto auto;
    column-gap: 2rem;
    padding: 1rem 1.5rem;
    border-radius: var(--radius);
    background: var(--surface);
    color: var(--text);
    text-align: left;
    border: 0;
    font-size: 1.125rem;
  }
  .recrow:focus {
    background: var(--text);
    color: var(--bg);
  }
  .rt {
    font-size: 1.375rem;
    font-weight: 600;
  }
  .st {
    grid-row: 1 / 3;
    grid-column: 2;
    align-self: center;
    font-weight: 600;
  }
  .st.on {
    color: #ff5a5a;
  }
  .st.bad {
    color: #ff8a8a;
  }
</style>
