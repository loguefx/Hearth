<script lang="ts">
  // The phone's Watch together tab: every TV's picture, sound, volume, language and sound
  // delay; adding TVs; the sound check; and this phone as headphones.
  import { onDestroy } from 'svelte';
  import { api, type PartyInfo, type PartyMember, type PartySwitch, type PartyTrack, type QueueItem as QueueItemT } from '../lib/api';
  import { PartyClock, PartyListener, parseVTT } from './partyListen';
  import { measureClicks, micAvailable } from './micMeasure';
  import qrcode from 'qrcode-generator';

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

  // Measuring each TV's sound with this phone's microphone (sound check; https only).
  const canMeasure = micAvailable();
  let measured = $state<Record<string, number>>({});
  let measuring = $state('');
  async function measure(m: PartyMember) {
    if (!p) return;
    measuring = m.id;
    // Only this TV clicks while it's measured, so the next room doesn't confuse it.
    const others = p.members.filter((x) => x.id !== m.id && x.sound);
    const clock = new PartyClock();
    try {
      await Promise.all(others.map((x) => api.partySwitch(x.id, { sound: false })));
      if (!m.sound) await api.partySwitch(m.id, { sound: true });
      await clock.start();
      await new Promise((r) => setTimeout(r, 800)); // the muting reaches the TVs
      const r = await measureClicks(clock, 5);
      measured = { ...measured, [m.id]: r.lateMs };
      note(`${m.name}: ${r.clicks} clicks heard${r.spread > 40 ? ' (echoey room: measure again closer)' : ''}`);
    } catch (e) {
      note((e as Error).message);
    } finally {
      clock.stop();
      await Promise.all(others.map((x) => api.partySwitch(x.id, { sound: true }).catch(() => {})));
      measuring = '';
      load();
    }
  }
  /** Moves every measured TV's delay so all of them click at the same moment. */
  function lineUp() {
    if (!p) return;
    const ids = Object.keys(measured).filter((id) => p!.members.some((m) => m.id === id));
    if (ids.length < 2) return note('Measure at least two TVs');
    const base = Math.min(...ids.map((id) => measured[id]));
    for (const id of ids) {
      const m = p.members.find((x) => x.id === id)!;
      const by = measured[id] - base;
      if (by) set(m, { delay: Math.max(0, Math.min(500, m.delay + by)), delayAuto: false });
    }
    measured = {};
    note('Lined up. Measure again to check.');
  }

  function delayBy(m: PartyMember, by: number) {
    set(m, { delay: Math.max(0, Math.min(500, m.delay + by)), delayAuto: false });
  }

  // --- this phone as headphones ---
  // Streaming apps: every TV streams its own copy, so each counts on the plan.
  const LIMITS: Record<string, [string, string]> = {
    netflix: ['Netflix', '2 at once on Standard, 4 on Premium'],
    hulu: ['Hulu', '2 at once (unlimited with the add-on)'],
    'youtube-tv': ['YouTube TV', '3 at once'],
    'disney-plus': ['Disney+', '2 to 4 at once, by plan'],
    'hbo-max': ['Max', '2 to 4 at once, by plan'],
    'prime-video': ['Prime Video', '3 at once'],
    peacock: ['Peacock', '3 at once'],
    'paramount-plus': ['Paramount+', '3 at once'],
  };

  // --- friends in other houses ---
  let invite = $state<{ link: string; code: string } | null>(null);
  let joinLink = $state('');
  const inviteQR = $derived.by(() => {
    if (!invite) return '';
    const q = qrcode(0, 'M');
    q.addData(invite.link);
    q.make();
    return q.createSvgTag({ cellSize: 5, margin: 2, scalable: true });
  });
  async function makeInvite(fresh = false) {
    try {
      invite = await api.partyInviteFriends(fresh);
    } catch (e) {
      note((e as Error).message);
    }
  }
  async function shareInvite() {
    if (!invite) return;
    const text = `Watch "${p?.title}" with us: ${invite.link}`;
    if (navigator.share) await navigator.share({ text }).catch(() => {});
    else await navigator.clipboard?.writeText(invite.link).then(() => note('Link copied')).catch(() => note(invite!.link));
  }

  // --- the queue ---
  let findQ = $state('');
  let found = $state<QueueItemT[]>([]);
  let finding = $state(false);
  async function find() {
    if (!findQ.trim()) return;
    finding = true;
    found = await api.partyFind(findQ.trim()).catch((e) => (note(e.message), []));
    finding = false;
  }
  function clockOf(sec: number) {
    const t = Math.floor(sec);
    return t >= 3600 ? `${Math.floor(t / 3600)}:${String(Math.floor(t / 60) % 60).padStart(2, '0')}:${String(t % 60).padStart(2, '0')}` : `${Math.floor(t / 60)}:${String(t % 60).padStart(2, '0')}`;
  }

  // --- video wall ---
  const walls: [number, number, string][] = [
    [0, 0, 'Off'],
    [2, 1, '2 side by side'],
    [3, 1, '3 side by side'],
    [2, 2, '2 × 2'],
  ];
  // Tiles in order (left to right, top to bottom) → member ids.
  const wallOrder = $derived(
    p ? [...p.members].sort((a, b) => (a.wallRow ?? 0) - (b.wallRow ?? 0) || (a.wallCol ?? 0) - (b.wallCol ?? 0)).map((m) => m.id) : [],
  );
  function moveTile(id: string, by: number) {
    const o = [...wallOrder];
    const i = o.indexOf(id);
    const j = i + by;
    if (i < 0 || j < 0 || j >= o.length) return;
    [o[i], o[j]] = [o[j], o[i]];
    act('', () => api.partyWall(p!.wallCols ?? 0, p!.wallRows ?? 0, o));
  }

  // --- sleep timers ---
  function sleepLabel(m: PartyMember) {
    if (m.sleepEnd) return 'At the end';
    if (m.sleepAt) return `In ${Math.max(0, Math.round((m.sleepAt - Date.now()) / 60000))} min`;
    return 'Off';
  }
  function setSleep(m: PartyMember, v: string) {
    if (v === 'end') set(m, { sleepEnd: true });
    else set(m, { sleep: +v });
  }

  // --- subtitles on this phone ---
  const textSubs = $derived(subs.filter((t) => ['subrip', 'srt', 'ass', 'ssa', 'webvtt', 'mov_text', 'text'].includes(t.codec ?? '')));
  let capTrack = $state(0);
  $effect(() => {
    if (!textSubs.some((t) => t.id === capTrack) && textSubs.length) capTrack = textSubs[0].id;
  });
  let cues = $state<[number, number, string][] | null>(null);
  let capText = $state('');
  let capSize = $state(+(localStorage.getItem('sb-cap-size') ?? 1.6));
  let capLoading = $state(false);
  let clock: PartyClock | null = null;
  let capTimer: ReturnType<typeof setInterval> | null = null;
  async function startCaptions() {
    const track = capTrack || textSubs[0]?.id;
    if (!track) return;
    capLoading = true;
    try {
      const res = await fetch(`/api/party/subs?track=${track}`, { credentials: 'same-origin' });
      if (!res.ok) throw new Error((await res.json().catch(() => ({}))).error || res.statusText);
      const list = parseVTT(await res.text());
      clock = new PartyClock();
      clock.onView = (v) => !v && stopCaptions();
      await clock.start();
      cues = list;
      capTimer = setInterval(() => {
        const t = clock!.pos();
        capText = cues?.filter(([a, b]) => t >= a && t < b).map((c) => c[2]).join('\n') ?? '';
      }, 100);
    } catch (e) {
      note((e as Error).message);
    }
    capLoading = false;
  }
  function stopCaptions() {
    if (capTimer) clearInterval(capTimer);
    clock?.stop();
    clock = null;
    cues = null;
    capText = '';
  }
  $effect(() => localStorage.setItem('sb-cap-size', String(capSize)));
  onDestroy(stopCaptions);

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
  {#each info.saved ?? [] as sp (sp.id)}
    <section class="card">
      <p class="dim small">Pick up {sp.name}'s party · at {clockOf(sp.pos)} · {sp.members.map((m) => m.name).join(', ')}</p>
      <p class="title">{sp.title}</p>
      <div class="row">
        <button class="btn primary" disabled={!!busy} onclick={() => act('resume', () => api.partyResume(sp.id), 'Asking everyone back…')}>Resume together</button>
        <button class="btn" disabled={!!busy} onclick={() => act('forget', () => api.partyForget(sp.id))}>Forget</button>
      </div>
    </section>
  {/each}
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
    <p class="dim">Or carry on in another room, without a gap:</p>
    <div class="chips">
      {#each info.tvs as t (t.id)}
        <button class="chip" disabled={!!busy} onclick={() => act('move', () => api.partyMove(t.id), `Carrying on in ${t.name}`)}>→ {t.name}</button>
      {/each}
    </div>
  {:else if !info.nearby.length}
    <p class="dim">
      {info.tvs.length
        ? 'Start something in Jellyfin, your own files or Live TV on this TV, then add other TVs here.'
        : 'Link another Hearth TV first (TV Settings → Other TVs).'}
    </p>
  {/if}
  <section class="card">
    <p class="title small-title">Join a friend's party</p>
    <p class="dim small">Paste the link a friend sent you: this TV joins them, in step.</p>
    <form class="find" onsubmit={(e) => { e.preventDefault(); if (joinLink.trim()) act('join', () => api.partyJoinLink(joinLink.trim()), 'Joining…').then(() => (joinLink = '')); }}>
      <input bind:value={joinLink} placeholder="https://…/party/j/…" inputmode="url" autocomplete="off" />
      <button class="btn" type="submit" disabled={!!busy || !joinLink.trim()}>Join</button>
    </form>
  </section>
  <section class="card">
    <p class="title small-title">🔥 Fireplace</p>
    <p class="dim small">A crackling fire on {info.tvs.length ? 'every TV — the same flames in every room' : 'the TV'}. Any button on a TV puts it out there.</p>
    <div class="row">
      <button class="btn" disabled={!!busy} onclick={() => act('fire', () => api.fireplace(true), 'The fire is lit')}>Light it</button>
      <button class="btn" disabled={!!busy} onclick={() => act('fire', () => api.fireplace(false), 'The fire is out')}>Put it out</button>
    </div>
  </section>
  {#if info.tvs.length}
    <section class="card">
      <p class="title small-title">🎵 Music in every room</p>
      <p class="dim small">Everything this TV plays — Spotify, AirPlay, music — plays on the other TVs too, in step. Turn any TV's sound off or down here.</p>
      <button class="btn wide" disabled={!!busy} onclick={() => act('music', () => api.partyMusic(), 'Music is on every TV')}>Play this TV's music everywhere</button>
    </section>
    <section class="card">
      <p class="title small-title">Line up the sound</p>
      <p class="dim small">Every TV plays the same click each second. Change each TV's sound delay here until the clicks sound like one{canMeasure ? ', or let this phone measure each TV' : ''}.</p>
      {#if !canMeasure}<p class="dim small">To measure with this phone's microphone, open the remote at the TV's https address (Settings → Remotes → Secure address).</p>{/if}
      <button class="btn wide" disabled={!!busy} onclick={() => act('check', () => api.partySoundCheck(), 'Sound check started')}>Start the sound check</button>
    </section>
  {/if}
{:else}
  <section class="card">
    <p class="dim small">{p.kind === 'check' ? 'Sound check' : p.kind === 'room' ? 'Music in every room' : p.hostId === info.me ? 'Hosting on this TV' : `Hosted by ${p.hostName}`}{p.note ? ` · ${p.note}` : ''}</p>
    <p class="title">{p.title}</p>
    {#if p.kind === 'web'}
      <p class="dim small">
        Every TV plays its own copy, signed in to {LIMITS[p.source ?? '']?.[0] ?? 'the app'}{LIMITS[p.source ?? ''] ? ` — it allows ${LIMITS[p.source ?? ''][1]}` : ''}.{p.members.length > 2 && LIMITS[p.source ?? '']?.[1].startsWith('2') ? ' You may be over your plan.' : ''}
      </p>
    {/if}
    <div class="row">
      <button class="btn primary" onclick={() => act('', () => api.partyControl('toggle'))}>{p.state.playing ? 'Pause' : 'Play'} for everyone</button>
      {#if p.kind !== 'check' && p.kind !== 'room'}
        <button class="btn" onclick={() => act('', () => api.key('replay'))}>What did they say?</button>
      {/if}
    </div>
  </section>

  {#if p.kind === 'jellyfin' || p.kind === 'local'}
    <section class="card">
      <p class="title small-title">Up next</p>
      {#each p.queue ?? [] as q, i (q.entry)}
        <div class="qrow">
          {#if q.artwork}<img src={q.artwork} alt="" />{/if}
          <div class="qtext">
            <span>{q.title}</span>
            {#if q.by}<span class="dim small">added by {q.by}</span>{/if}
          </div>
          <button class="mini" onclick={() => act('', () => api.partyQueue('next', { entry: q.entry }), 'Playing it now')}>▶</button>
          {#if i > 0}<button class="mini" onclick={() => act('', () => api.partyQueue('top', { entry: q.entry }))}>↑</button>{/if}
          <button class="mini" onclick={() => act('', () => api.partyQueue('remove', { entry: q.entry }))}>✕</button>
        </div>
      {:else}
        <p class="dim small">{p.kind === 'jellyfin' ? 'Nothing added: a series carries on with its next episode.' : 'Nothing added yet.'}</p>
      {/each}
      <form class="find" onsubmit={(e) => { e.preventDefault(); find(); }}>
        <input bind:value={findQ} placeholder="Add from Jellyfin…" autocomplete="off" enterkeyhint="search" />
        <button class="btn" type="submit" disabled={finding}>{finding ? '…' : 'Search'}</button>
      </form>
      {#each found as r (r.source)}
        <div class="qrow">
          {#if r.artwork}<img src={r.artwork} alt="" />{/if}
          <div class="qtext"><span>{r.title}</span>{#if r.subtitle}<span class="dim small">{r.subtitle}</span>{/if}</div>
          <button class="mini" onclick={() => { found = found.filter((x) => x !== r); act('', () => api.partyQueue('add', { source: r.source }), 'Added'); }}>＋</button>
        </div>
      {/each}
    </section>
  {/if}

  {#if p.kind === 'check' && canMeasure}
    <section class="card">
      <p class="dim small">Stand next to each TV in turn and tap its Measure button: only that TV clicks while it's measured. Then line them up.</p>
      <button class="btn primary wide" disabled={Object.keys(measured).length < 2 || !!measuring} onclick={lineUp}>Line up the {Object.keys(measured).length || ''} measured TVs</button>
    </section>
  {/if}
  {#each p.members as m (m.id)}
    <section class="card tv">
      <p class="title small-title">
        {m.name}{m.id === info.me ? ' · this TV' : ''}{m.host ? ' · host' : ''}{m.friend ? ' · friend' : ''}
        {#if m.waiting}<span class="dim small"> · loading…</span>{/if}
      </p>
      <div class="row">
        {#if p.kind !== 'room' && p.kind !== 'check'}
          <button class="toggle" class:on={m.video} onclick={() => set(m, { video: !m.video })}>Picture {m.video ? 'on' : 'off'}</button>
        {/if}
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
      {#if p.kind === 'check' && canMeasure}
        <button class="btn wide" disabled={!!measuring} onclick={() => measure(m)}>
          {measuring === m.id ? 'Listening…' : measured[m.id] !== undefined ? `Measured: ${measured[m.id]} ms · again` : 'Measure with this phone (stand near this TV)'}
        </button>
      {/if}
      <label class="line">
        <span>Sleep timer</span>
        <select value={m.sleepEnd ? 'end' : ''} onchange={(e) => setSleep(m, (e.target as HTMLSelectElement).value)}>
          <option value="">{sleepLabel(m)}</option>
          <option value="0">Off</option>
          <option value="15">15 minutes</option>
          <option value="30">30 minutes</option>
          <option value="60">1 hour</option>
          <option value="90">1½ hours</option>
          <option value="end">At the end of this</option>
        </select>
      </label>
      {#if m.id !== info.me && p.members.some((x) => x.id === info!.me)}
        <button class="link" onclick={() => act('move', () => api.partyMove(m.id), `Carrying on in ${m.name}`)}>Carry on only in {m.name} (this TV stops)</button>
      {/if}
    </section>
  {/each}

  {#if info.tvs.length}
    <div class="chips">
      {#each info.tvs as t (t.id)}
        <button class="chip" disabled={!!busy} onclick={() => act('add', () => api.partyAdd(t.id), `Asking ${t.name}…`)}>+ {t.name}</button>
      {/each}
    </div>
  {/if}

  {#if p.hostId === info.me && p.kind !== 'check' && p.kind !== 'room'}
    <section class="card">
      <p class="title small-title">Invite friends</p>
      {#if invite}
        <div class="qr">{@html inviteQR}</div>
        <p class="small link-text">{invite.link}</p>
        <div class="row">
          <button class="btn primary" onclick={shareInvite}>Send the link</button>
          <button class="btn" onclick={() => makeInvite(true)}>New link</button>
        </div>
        <p class="dim small">{p.kind === 'web' ? 'Each friend needs the same app on their Hearth TV, signed in.' : 'Friends stream it from this TV, over your internet.'} A new link stops the old one.</p>
      {:else}
        <p class="dim small">Friends in other houses join from their own Hearth TV, through your homelab's address.</p>
        <button class="btn wide" onclick={() => makeInvite()}>Make an invite link</button>
      {/if}
    </section>
  {/if}

  {#if p.members.length > 1 && p.kind !== 'room' && p.kind !== 'check'}
    <section class="card">
      <p class="title small-title">🖼 Video wall</p>
      <p class="dim small">Put the TVs side by side: each shows its part of one big picture.</p>
      <div class="chips">
        {#each walls as [c, r, label]}
          <button class="chip" class:sel={(p.wallCols ?? 0) === c && (p.wallRows ?? 0) === r} disabled={c * r > p.members.length} onclick={() => act('', () => api.partyWall(c, r, wallOrder))}>{label}</button>
        {/each}
      </div>
      {#if p.wallCols}
        {#each wallOrder.slice(0, (p.wallCols ?? 0) * (p.wallRows ?? 0)) as id, i (id)}
          <div class="qrow">
            <span class="tile">{i + 1}</span>
            <div class="qtext"><span>{p.members.find((m) => m.id === id)?.name}</span><span class="dim small">{(p.wallRows ?? 1) > 1 ? (i < (p.wallCols ?? 1) ? 'top ' : 'bottom ') : ''}{['left', 'middle', 'right'][(p.wallCols ?? 2) === 2 ? (i % 2) * 2 : i % 3]}</span></div>
            <button class="mini" disabled={i === 0} onclick={() => moveTile(id, -1)}>←</button>
            <button class="mini" onclick={() => moveTile(id, 1)}>→</button>
          </div>
        {/each}
      {/if}
    </section>
  {/if}

  {#if textSubs.length}
    <section class="card">
      <p class="title small-title">💬 Subtitles on this phone</p>
      {#if cues}
        <div class="caption" style="font-size: {capSize}rem">{capText || ' '}</div>
        <div class="row">
          <button class="btn" onclick={() => (capSize = Math.max(1, capSize - 0.2))}>A−</button>
          <button class="btn" onclick={() => (capSize = Math.min(3.2, capSize + 0.2))}>A+</button>
          <button class="btn" onclick={stopCaptions}>Stop</button>
        </div>
      {:else}
        <p class="dim small">The subtitles show here, in step, while the TV stays clean.</p>
        {#if textSubs.length > 1}
          <label class="line">
            <span>Language</span>
            <select bind:value={capTrack}>
              {#each textSubs as t (t.id)}<option value={t.id}>{trackName(t)}</option>{/each}
            </select>
          </label>
        {/if}
        <button class="btn wide" disabled={capLoading} onclick={startCaptions}>{capLoading ? 'Getting the subtitles…' : 'Show subtitles here'}</button>
      {/if}
    </section>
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
  .line.stacked > span:first-child {
    flex: none; /* (in a column the label's width would become its height) */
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
  .qrow {
    display: flex;
    align-items: center;
    gap: 0.6rem;
  }
  .qrow img {
    width: 4.5rem;
    aspect-ratio: 16 / 9;
    object-fit: cover;
    border-radius: 0.4rem;
  }
  .qtext {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .qtext > span:first-child {
    font-weight: 600;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .chip.sel {
    background: var(--accent);
    color: var(--accent-ink);
  }
  .tile {
    width: 2rem;
    height: 2rem;
    display: grid;
    place-items: center;
    border-radius: 0.5rem;
    background: var(--surface-raised);
    font-weight: 700;
  }
  .mini {
    width: 2.3rem;
    height: 2.3rem;
    border-radius: 0.7rem;
    background: var(--surface-raised);
    font-weight: 700;
  }
  .find {
    display: flex;
    gap: 0.5rem;
  }
  .find input {
    flex: 1;
    min-width: 0;
    padding: 0.6rem 0.8rem;
    border-radius: 0.8rem;
    background: var(--surface-raised);
    border: 1px solid var(--line);
    color: inherit;
  }
  .qr {
    width: 11rem;
    align-self: center;
    background: #fff;
    border-radius: 0.6rem;
    padding: 0.4rem;
  }
  .qr :global(svg) {
    display: block;
    width: 100%;
    height: auto;
  }
  .link-text {
    word-break: break-all;
    text-align: center;
  }
  .caption {
    min-height: 6.5rem;
    display: flex;
    align-items: center;
    justify-content: center;
    text-align: center;
    white-space: pre-line;
    font-weight: 600;
    line-height: 1.3;
    padding: 0.5rem;
    border-radius: 0.9rem;
    background: #000;
    color: #fff;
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
