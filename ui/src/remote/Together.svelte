<script lang="ts">
  // The phone's Watch together tab: every TV's picture, sound, volume, language and sound
  // delay; adding TVs; the sound check; and this phone as headphones.
  import { onDestroy } from 'svelte';
  import { api, type PartyInfo, type PartyMember, type PartySwitch, type PartyTrack } from '../lib/api';
  import { PartyListener } from './partyListen';

  let { note }: { note: (msg: string) => void } = $props();

  let info = $state<PartyInfo | null>(null);
  let busy = $state('');

  async function load() {
    info = await api.party().catch(() => info);
  }
  load();
  // Changes from any TV arrive at once.
  const es = new EventSource('/api/events');
  es.onmessage = (m) => {
    const t = (JSON.parse(m.data) as { type: string }).type;
    if (t === 'party' || t === 'party-nearby' || t === 'peers') load();
  };
  onDestroy(() => {
    es.close();
  });

  const p = $derived(info?.party ?? null);
  const audio = $derived((p?.tracks ?? []).filter((t) => t.type === 'audio'));
  const subs = $derived((p?.tracks ?? []).filter((t) => t.type === 'sub'));

  const LANGS: Record<string, string> = {
    eng: 'English', en: 'English', spa: 'Spanish', es: 'Spanish', fre: 'French', fra: 'French', fr: 'French',
    ger: 'German', deu: 'German', de: 'German', ita: 'Italian', it: 'Italian', por: 'Portuguese', pt: 'Portuguese',
    jpn: 'Japanese', ja: 'Japanese', kor: 'Korean', ko: 'Korean', chi: 'Chinese', zho: 'Chinese', zh: 'Chinese',
    rus: 'Russian', ru: 'Russian', ara: 'Arabic', hin: 'Hindi', dut: 'Dutch', nld: 'Dutch', swe: 'Swedish',
    pol: 'Polish', tur: 'Turkish',
  };
  function trackName(t: PartyTrack) {
    const lang = t.lang ? (LANGS[t.lang.toLowerCase()] ?? t.lang) : '';
    return t.title && lang && !t.title.toLowerCase().includes(lang.toLowerCase()) ? `${t.title} · ${lang}` : t.title || lang || `Track ${t.id}`;
  }

  async function act(label: string, fn: () => Promise<unknown>, done?: string) {
    busy = label;
    try {
      await fn();
      if (done) note(done);
    } catch (e) {
      note((e as Error).message);
    }
    busy = '';
    load();
  }

  function set(m: PartyMember, patch: PartySwitch) {
    Object.assign(m, patch); // show it straight away
    act('', () => api.partySwitch(m.id, patch));
  }

  function delayBy(m: PartyMember, by: number) {
    set(m, { delay: Math.max(0, Math.min(500, m.delay + by)), delayAuto: false });
  }

  // --- this phone as headphones ---
  const ear = new PartyListener();
  if (location.hash.includes('debug')) (window as unknown as { hearthEar: PartyListener }).hearthEar = ear;
  let hearing = $state<'' | 'waiting' | 'playing' | 'paused'>('');
  let myTrack = $state(0);
  let myDelay = $state(+(localStorage.getItem('sb-phone-delay') ?? 0));
  ear.onEnd = (err) => {
    hearing = '';
    if (err) note(err);
  };
  ear.onState = (s) => (hearing = s);
  $effect(() => {
    localStorage.setItem('sb-phone-delay', String(myDelay));
    ear.change(myTrack, myDelay);
  });
  function toggleEar() {
    navigator.vibrate?.(8);
    if (ear.active) return ear.stop();
    hearing = 'waiting';
    ear.start(myTrack, myDelay);
  }
  onDestroy(() => ear.stop());
</script>

{#if !info}
  <p class="dim">Loading…</p>
{:else if !p}
  <h2>Watch together</h2>
  {#if info.nearby.length}
    {#each info.nearby as ad (ad.id)}
      <section class="card">
        <p class="dim small">{ad.hostName} is hosting · {ad.count} {ad.count === 1 ? 'TV' : 'TVs'}</p>
        <p class="title">{ad.title}</p>
        <button class="btn primary wide" disabled={!!busy} onclick={() => act('join', () => api.partyJoin(ad.hostId), 'Joining on this TV')}>Join on this TV</button>
      </section>
    {/each}
  {/if}
  {#if info.canHost && info.tvs.length}
    <p class="dim">Play what's on this TV on other TVs too:</p>
    <div class="chips">
      {#each info.tvs as t (t.id)}
        <button class="chip" disabled={!!busy} onclick={() => act('add', () => api.partyAdd(t.id), `Asking ${t.name}…`)}>+ {t.name}</button>
      {/each}
    </div>
  {:else if !info.nearby.length}
    <p class="dim">
      {info.tvs.length
        ? 'Start something in Jellyfin, your own files or Live TV on this TV, then add other TVs here.'
        : 'Link another Hearth TV first (TV Settings → Other TVs).'}
    </p>
  {/if}
  {#if info.tvs.length}
    <section class="card">
      <p class="title small-title">Line up the sound</p>
      <p class="dim small">Every TV plays the same click each second. Change each TV's sound delay here until the clicks sound like one.</p>
      <button class="btn wide" disabled={!!busy} onclick={() => act('check', () => api.partySoundCheck(), 'Sound check started')}>Start the sound check</button>
    </section>
  {/if}
{:else}
  <section class="card">
    <p class="dim small">{p.kind === 'check' ? 'Sound check' : p.hostId === info.me ? 'Hosting on this TV' : `Hosted by ${p.hostName}`}{p.note ? ` · ${p.note}` : ''}</p>
    <p class="title">{p.title}</p>
    <div class="row">
      <button class="btn primary" onclick={() => act('', () => api.partyControl('toggle'))}>{p.state.playing ? 'Pause' : 'Play'} for everyone</button>
      {#if p.kind !== 'check'}
        <button class="btn" onclick={() => act('', () => api.key('replay'))}>What did they say?</button>
      {/if}
    </div>
  </section>

  {#each p.members as m (m.id)}
    <section class="card tv">
      <p class="title small-title">
        {m.name}{m.id === info.me ? ' · this TV' : ''}{m.host ? ' · host' : ''}
        {#if m.waiting}<span class="dim small"> · loading…</span>{/if}
      </p>
      <div class="row">
        <button class="toggle" class:on={m.video} onclick={() => set(m, { video: !m.video })}>Picture {m.video ? 'on' : 'off'}</button>
        <button class="toggle" class:on={m.sound} onclick={() => set(m, { sound: !m.sound })}>Sound {m.sound ? 'on' : 'off'}</button>
      </div>
      <label class="line">
        <span>Volume</span>
        <input type="range" min="0" max="100" step="5" value={m.volume} onchange={(e) => set(m, { volume: +(e.target as HTMLInputElement).value })} />
        <span class="dim num">{m.volume}%</span>
      </label>
      {#if audio.length > 1}
        <label class="line">
          <span>Language</span>
          <select value={m.audio} onchange={(e) => set(m, { audio: +(e.target as HTMLSelectElement).value })}>
            <option value={0}>Usual</option>
            {#each audio as t (t.id)}<option value={t.id}>{trackName(t)}</option>{/each}
          </select>
        </label>
      {/if}
      {#if subs.length}
        <label class="line">
          <span>Subtitles</span>
          <select value={m.sub} onchange={(e) => set(m, { sub: +(e.target as HTMLSelectElement).value })}>
            <option value={-1}>Off</option>
            <option value={0}>Usual</option>
            {#each subs as t (t.id)}<option value={t.id}>{trackName(t)}</option>{/each}
          </select>
        </label>
      {/if}
      <div class="line stacked">
        <span>Sound delay</span>
        <span class="stepper">
          <button onclick={() => delayBy(m, -10)}>−10</button>
          <button onclick={() => delayBy(m, -1)}>−1</button>
          <b>{m.delay} ms</b>
          <button onclick={() => delayBy(m, 1)}>+1</button>
          <button onclick={() => delayBy(m, 10)}>+10</button>
        </span>
      </div>
      <button class="link" onclick={() => set(m, { delayAuto: true })} disabled={m.delayAuto}>{m.delayAuto ? 'Automatic (from the TV)' : 'Back to automatic'}</button>
    </section>
  {/each}

  {#if info.tvs.length}
    <div class="chips">
      {#each info.tvs as t (t.id)}
        <button class="chip" disabled={!!busy} onclick={() => act('add', () => api.partyAdd(t.id), `Asking ${t.name}…`)}>+ {t.name}</button>
      {/each}
    </div>
  {/if}

  {#if p.kind !== 'check'}
    <section class="card">
      <p class="title small-title">🎧 Listen on this phone</p>
      <p class="dim small">The sound plays here in step with every TV. Plug in headphones; turn a TV's sound off above if you like.</p>
      {#if audio.length > 1}
        <label class="line">
          <span>Language</span>
          <select bind:value={myTrack}>
            <option value={0}>Usual</option>
            {#each audio as t (t.id)}<option value={t.id}>{trackName(t)}</option>{/each}
          </select>
        </label>
      {/if}
      <div class="line stacked">
        <span>Headphone delay</span>
        <span class="stepper">
          <button onclick={() => (myDelay = Math.max(0, myDelay - 10))}>−10</button>
          <b>{myDelay} ms</b>
          <button onclick={() => (myDelay = Math.min(500, myDelay + 10))}>+10</button>
        </span>
      </div>
      <p class="dim small">Bluetooth headphones play late: raise this until the phone matches the TV.</p>
      <button class="btn wide" class:primary={!!hearing} onclick={toggleEar}>
        {hearing === '' ? 'Listen on this phone' : hearing === 'waiting' ? 'Getting in step… · tap to stop' : hearing === 'paused' ? 'Paused · tap to stop' : 'Listening · tap to stop'}
      </button>
    </section>
  {/if}

  <div class="row">
    <button class="btn" onclick={() => act('', () => api.partyLeave(), 'This TV left')}>This TV leaves</button>
    <button class="btn danger" onclick={() => act('', () => api.partyEnd(), 'Ended for everyone')}>End for everyone</button>
  </div>
{/if}

<style>
  h2 {
    margin: 0.25rem 0 0.5rem;
  }
  .card {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    padding: 0.9rem;
    border-radius: 1.25rem;
    background: var(--surface);
    border: 1px solid var(--line);
  }
  .title {
    margin: 0;
    font-size: 1.2rem;
    font-weight: 700;
  }
  .small-title {
    font-size: 1.05rem;
  }
  .small {
    font-size: 0.85rem;
    margin: 0;
  }
  .dim {
    opacity: 0.7;
  }
  .row {
    display: grid;
    grid-auto-flow: column;
    grid-auto-columns: 1fr;
    gap: 0.6rem;
  }
  .btn {
    display: inline-flex;
    justify-content: center;
    align-items: center;
    min-height: 3.2rem;
    padding: 0 0.8rem;
    border-radius: 1rem;
    background: var(--surface-raised);
    font-weight: 600;
    -webkit-tap-highlight-color: transparent;
  }
  .btn.primary {
    background: var(--accent);
    color: var(--accent-ink);
  }
  .btn.danger {
    color: #ff7a7a;
  }
  .btn:disabled {
    opacity: 0.5;
  }
  .wide {
    width: 100%;
  }
  .chips {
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
  .toggle {
    min-height: 2.8rem;
    border-radius: 0.9rem;
    background: var(--surface-raised);
    font-weight: 600;
    opacity: 0.7;
  }
  .toggle.on {
    background: color-mix(in srgb, var(--accent) 25%, var(--surface-raised));
    opacity: 1;
  }
  .line {
    display: flex;
    align-items: center;
    gap: 0.6rem;
  }
  .line > span:first-child {
    flex: 0 0 7.5rem;
    font-size: 0.95rem;
  }
  .line input[type='range'],
  .line select {
    flex: 1;
    min-width: 0;
  }
  .line select {
    padding: 0.5rem;
    border-radius: 0.6rem;
    background: var(--surface-raised);
    color: inherit;
    border: 1px solid var(--line);
  }
  .num {
    width: 3rem;
    text-align: right;
  }
  .line.stacked {
    flex-direction: column;
    align-items: stretch;
    gap: 0.4rem;
  }
  .stepper {
    display: flex;
    align-items: center;
    gap: 0.35rem;
  }
  .stepper button {
    flex: 1;
    min-width: 0;
    height: 2.4rem;
    border-radius: 0.7rem;
    background: var(--surface-raised);
    font-weight: 600;
  }
  .stepper b {
    min-width: 4.2rem;
    text-align: center;
  }
  .link {
    align-self: flex-start;
    font-size: 0.85rem;
    color: var(--accent);
    background: none;
  }
  .link:disabled {
    color: inherit;
    opacity: 0.6;
  }
</style>
