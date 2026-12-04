<script lang="ts">
  import { blur } from '../lib/blurhash';
  // Jellyfin, browsed natively: Continue watching, Next up, and each library's newest.
  import { api, type JfCard as Card, type JfHome } from '../lib/api';
  import { focusInitial } from '../lib/nav';
  import { appById, attempt, go, goHome, signOutApp, toast, ui } from '../lib/store.svelte';
  import { connectJellyfin } from '../lib/jellyfin';
  import Icon from './Icon.svelte';
  import JfCard from './JfCard.svelte';

  let data = $state<JfHome | null>(null);
  let error = $state('');
  let hero = $state<Card | null>(null);

  async function load() {
    error = '';
    try {
      data = await api.jfHome();
      hero = data.resume[0] ?? data.nextUp[0] ?? data.libraries.find((l) => l.latest.length)?.latest[0] ?? null;
    } catch (e) {
      error = (e as Error).message;
    }
    setTimeout(() => focusInitial(ui.focusId), 30);
  }
  load();
  let seen = ui.played;
  $effect(() => {
    if (ui.played !== seen) {
      seen = ui.played;
      api.jfHome().then((d) => (data = d)).catch(() => {});
    }
  });

  // Movies and episodes play straight away (resuming); shows open their page.
  function open(c: Card) {
    if (c.type === 'Series' || c.type === 'Season') return go({ name: 'jf-item', id: c.seriesId && c.type === 'Season' ? c.seriesId : c.id });
    attempt(api.jfPlay(c.id), "Couldn't play this");
  }
  function details(c: Card) {
    go({ name: 'jf-item', id: c.id });
  }

  function more() {
    const app = appById('jellyfin');
    ui.menu = {
      title: 'Jellyfin',
      items: [
        { label: 'Refresh', run: load },
        { label: 'Switch server or user', run: () => connectJellyfin(() => load()) },
        ...(app ? [{ label: 'Sign out', danger: true, run: () => signOutApp(app, goHome) }] : []),
      ],
    };
  }

  const empty = $derived(!!data && !data.resume.length && !data.nextUp.length && !data.libraries.some((l) => l.latest.length));
  const server = $derived(data?.server.replace(/^https?:\/\//, '') ?? '');
  function meta(c: Card) {
    return [c.subtitle, c.rating, c.minutes ? `${c.minutes} min` : ''].filter(Boolean);
  }

  // Join a watch party: groups on this Jellyfin server (from Hearth or Jellyfin's apps).
  async function parties() {
    const t = await attempt(api.together(), "Couldn't reach Jellyfin");
    if (!t) return;
    if (t.active)
      return (ui.menu = { title: `You're in ${t.group.GroupName}`, items: [{ label: 'Leave the watch party', danger: true, run: () => void attempt(api.togetherLeave()) }, { label: 'Cancel', run: () => {} }] });
    const groups = t.groups ?? [];
    if (!groups.length) return toast('No watch parties right now', 'Start one with “Watch together” on any film or episode.');
    ui.menu = {
      title: 'Join a watch party',
      items: groups.map((g) => ({
        label: `${g.GroupName}${g.Participants?.length ? ` · ${g.Participants.length} watching` : ''}`,
        run: () => void attempt(api.togetherJoin(g.GroupId), "Couldn't join"),
      })),
    };
  }
</script>

<div class="jf">
  {#if hero?.backdrop}
    {#key hero.id}
      <div class="backdrop"><img src={hero.backdrop} alt="" use:blur={hero.backdropHash} /></div>
    {/key}
  {/if}

  <header class="top">
    <span class="brand"><span class="logo"></span>Jellyfin</span>
    <nav class="menu" data-nav-row>
      <button class="tab focusable active" data-nav data-nav-id="jf-tab-home" onclick={() => document.querySelector<HTMLElement>('.rows [data-nav]')?.focus()}>Home</button>
      {#each data?.libraries ?? [] as lib (lib.id)}
        <button class="tab focusable" data-nav data-nav-id={'jf-tab-' + lib.id} onclick={() => go({ name: 'jf-library', id: lib.id, title: lib.name })}>{lib.name}</button>
      {/each}
      <button class="tab focusable" data-nav data-nav-id="jf-tab-parties" onclick={parties}>Watch parties</button>
      <button class="tab icon focusable" data-nav data-nav-id="jf-tab-search" onclick={() => go({ name: 'search' })} aria-label="Search"><Icon name="search" size="1.5rem" /></button>
      <button class="tab icon focusable" data-nav data-nav-id="jf-tab-more" onclick={more} aria-label="Options"><Icon name="gear" size="1.5rem" /></button>
    </nav>
    <span class="spacer"></span>
    <span class="dim server">{ui.state?.jellyfin.user ? ui.state.jellyfin.user + ' · ' : ''}{server}</span>
  </header>

  {#if error}
    <div class="state">
      <p>Couldn't reach your Jellyfin server.</p>
      <p class="dim small">{error}</p>
      <button class="pill primary focusable" data-nav data-nav-default onclick={load}>Try again</button>
    </div>
  {:else if !data}
    <div class="state dim">Loading your library…</div>
  {:else if empty}
    <div class="state">
      <p>Your server doesn't have any movies or shows yet.</p>
      <p class="dim small">Add a library in Jellyfin's dashboard, then come back.</p>
      <button class="pill focusable" data-nav data-nav-default onclick={load}>Refresh</button>
    </div>
  {:else}
    <section class="hero">
      {#if hero}
        <h1>{hero.type === 'Episode' && hero.subtitle ? hero.subtitle.split(' · ')[0] : hero.title}</h1>
        <p class="meta">
          {#if hero.type === 'Episode'}<span>{hero.subtitle?.split(' · ').slice(1).join(' · ')} · {hero.title}</span>{/if}
          {#each meta(hero).filter((m) => hero?.type !== 'Episode' || m !== hero?.subtitle) as m}<span>{m}</span>{/each}
        </p>
      {/if}
    </section>

    <div class="rows">
      {#if data.resume.length}
        <section class="row">
          <h2 class="row-title">Continue watching</h2>
          <div class="track" data-nav-row data-nav-track>
            {#each data.resume as c, i (c.id)}
              <JfCard card={c} wide first={i === 0} navId={'r-' + c.id} onclick={() => open(c)} onfocus={() => (hero = c)} />
            {/each}
          </div>
        </section>
      {/if}
      {#if data.nextUp.length}
        <section class="row">
          <h2 class="row-title">Next up</h2>
          <div class="track" data-nav-row data-nav-track>
            {#each data.nextUp as c, i (c.id)}
              <JfCard card={c} wide first={i === 0 && !data.resume.length} navId={'n-' + c.id} onclick={() => open(c)} onfocus={() => (hero = c)} />
            {/each}
          </div>
        </section>
      {/if}
      {#each data.libraries.filter((l) => l.latest.length) as lib, li (lib.id)}
        <section class="row">
          <h2 class="row-title">{lib.name}</h2>
          <div class="track" data-nav-row data-nav-track>
            {#each lib.latest as c, i (c.id)}
              <JfCard
                card={c}
                first={li === 0 && i === 0 && !data.resume.length && !data.nextUp.length}
                navId={'l-' + lib.id + '-' + c.id}
                onclick={() => (c.type === 'Episode' ? open(c) : details(c))}
                onfocus={() => (hero = c)}
              />
            {/each}
            <button class="all focusable lift" data-nav data-nav-id={'all-' + lib.id} onclick={() => go({ name: 'jf-library', id: lib.id, title: lib.name })}>
              <Icon name="grid" size="2rem" />
              <span>All {lib.name.toLowerCase()}</span>
            </button>
          </div>
        </section>
      {/each}
    </div>
  {/if}
</div>

<style>
  .jf {
    position: absolute;
    inset: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }
  .backdrop {
    position: absolute;
    inset: 0 0 auto 0;
    height: 66vh;
    animation: fade calc(var(--dur) * 2) var(--ease) both;
  }
  .backdrop img {
    position: absolute;
    right: 0;
    top: 0;
    width: 70%;
    height: 100%;
    object-fit: cover;
    mask-image: linear-gradient(to right, transparent, #000 40%), linear-gradient(to top, transparent, #000 45%);
    mask-composite: intersect;
    opacity: 0.75;
  }
  @keyframes fade {
    from {
      opacity: 0;
    }
  }
  .top {
    position: relative;
    display: flex;
    align-items: center;
    gap: 1.25rem;
    padding: var(--safe-y) var(--safe-x) 0;
  }
  .brand {
    display: inline-flex;
    align-items: center;
    gap: 0.75rem;
    font-size: 1.75rem;
    font-weight: 700;
  }
  .logo {
    width: 1.75rem;
    height: 1.75rem;
    border-radius: 0.5rem;
    background: linear-gradient(135deg, #aa5cc3, #00a4dc);
  }
  .server {
    font-size: 1.25rem;
  }
  .spacer {
    flex: 1;
  }
  .menu {
    display: flex;
    gap: 0.5rem;
    margin-left: 1.5rem;
  }
  .tab {
    font-size: 1.375rem;
    font-weight: 600;
    padding: 0.625rem 1.25rem;
    border-radius: 999px;
    color: var(--text-dim);
  }
  .tab.active {
    color: var(--text);
  }
  .tab.icon {
    padding: 0.625rem;
    display: grid;
    place-items: center;
  }
  .tab:focus {
    background: var(--text);
    color: var(--bg);
  }
  .hero {
    position: relative;
    padding: 0 var(--safe-x);
    height: 15rem;
    display: flex;
    flex-direction: column;
    justify-content: flex-end;
    gap: 0.625rem;
    max-width: 70rem;
  }
  .hero h1 {
    margin: 0;
    font-size: 3.5rem;
    font-weight: 700;
    letter-spacing: -0.025em;
    line-height: 1.05;
    text-shadow: 0 0.25rem 2rem rgb(0 0 0 / 0.4);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .meta {
    margin: 0;
    font-size: 1.375rem;
    color: var(--text-dim);
    display: flex;
    gap: 1rem;
  }
  .meta span + span::before {
    content: '·';
    margin-right: 1rem;
  }
  .rows {
    position: relative;
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    scrollbar-width: none;
    padding: 2rem 0 var(--safe-y);
    display: flex;
    flex-direction: column;
    gap: 2.5rem;
  }
  .row-title {
    margin: 0 0 1rem;
    padding: 0 var(--safe-x);
    font-size: 1.75rem;
    font-weight: 600;
  }
  .track {
    display: flex;
    gap: var(--gap);
    overflow-x: auto;
    scrollbar-width: none;
    padding: 1rem var(--safe-x) 1rem;
    margin: -1rem 0;
    align-items: flex-start;
  }
  .all {
    flex: none;
    width: 12rem;
    aspect-ratio: 2 / 3;
    border-radius: var(--radius);
    background: var(--surface);
    border: 1px solid var(--line);
    display: grid;
    place-content: center;
    justify-items: center;
    gap: 0.75rem;
    font-size: 1.25rem;
    font-weight: 600;
    color: var(--text-dim);
  }
  .all:focus {
    color: var(--text);
  }
  .state {
    flex: 1;
    display: grid;
    place-content: center;
    justify-items: center;
    gap: 1rem;
    font-size: 1.75rem;
    text-align: center;
  }
  .state p {
    margin: 0;
  }
  .small {
    font-size: 1.25rem;
  }
</style>
