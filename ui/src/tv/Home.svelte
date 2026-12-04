<script lang="ts">
  import { api, type AppInfo, type Tile } from '../lib/api';
  import { focus, focusInitial, intercept } from '../lib/nav';
  import { appById, attempt, canSignOut, go, loadCatalog, loadContinue, openApp, showOpening, signOutApp, toast, ui } from '../lib/store.svelte';
  import AppTile from './AppTile.svelte';
  import ContinueTile from './ContinueTile.svelte';
  import Icon from './Icon.svelte';

  let hero = $state<Tile | null>(null);
  let heroOpen = $state(true);
  let now = $state(new Date());
  let greetingVisible = $state(true);
  let moving = $state<string | null>(null);

  const greeting = $derived.by(() => {
    const h = now.getHours();
    return h < 5 ? 'Good night' : h < 12 ? 'Good morning' : h < 18 ? 'Good afternoon' : 'Good evening';
  });
  const clock = $derived(now.toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' }));

  $effect(() => {
    const t = setInterval(() => (now = new Date()), 15000);
    const g = setTimeout(() => (greetingVisible = false), 5000);
    return () => {
      clearInterval(t);
      clearTimeout(g);
    };
  });

  // Keep the hero pointed at a real tile.
  $effect(() => {
    if (!hero && ui.continue.length) hero = ui.continue[0];
    if (hero && !ui.continue.find((t) => t.id === hero!.id)) hero = ui.continue[0] ?? null;
  });


  function remaining(t: Tile) {
    if (t.live) return 'Live';
    if (!t.exact || !t.duration) return '';
    const m = Math.max(1, Math.round((t.duration - t.position) / 60));
    return m >= 60 ? `${Math.floor(m / 60)} h ${m % 60} min left` : `${m} min left`;
  }

  function resumeLabel(t: Tile) {
    if (t.live) return `Watch live in ${t.appName}`;
    if (!t.exact) return `Open in ${t.appName}`;
    return `Resume in ${t.appName}`;
  }

  async function resume(t: Tile, mode: 'resume' | 'restart' | 'show' = 'resume') {
    if (t.source === 'web') showOpening(appById(t.appId));
    if (!(await attempt(api.openContinue(t.id, mode), `Couldn't open ${t.appName}`))) ui.opening = null;
  }

  function continueMenu(t: Tile) {
    const items = [{ label: resumeLabel(t), run: () => resume(t) }];
    if (t.source !== 'web' && !t.live) items.push({ label: 'Start from beginning', run: () => resume(t, 'restart') });
    if (t.source !== 'local') items.push({ label: 'Go to show page', run: () => resume(t, 'show') });
    if (t.source !== 'jellyfin')
      items.push({
        label: 'Remove from row',
        run: async () => {
          await attempt(api.removeContinue(t.id));
          await loadContinue();
          focusInitial();
        },
      });
    ui.menu = { title: t.title, items };
  }

  function appMenu(a: AppInfo) {
    ui.menu = {
      title: a.name,
      items: [
        { label: 'Move', run: () => startMove(a.id) },
        { label: 'App info', run: () => go({ name: 'app', id: a.id }) },
        ...(canSignOut(a) ? [{ label: 'Sign out', run: () => signOutApp(a) }] : []),
        {
          label: a.builtin ? 'Hide from Home' : 'Uninstall',
          danger: true,
          run: async () => {
            await attempt(api.uninstall(a.id));
            await loadCatalog();
            toast(`${a.name} removed from Home`, a.builtin ? 'Add it again from the Store.' : undefined);
          },
        },
      ],
    };
  }

  function startMove(id: string) {
    moving = id;
    setTimeout(() => focus(document.querySelector<HTMLElement>(`[data-nav-id="app-${id}"]`)), 30);
  }

  async function moveBy(dir: number) {
    if (!moving) return;
    const ids = ui.installed.map((a) => a.id);
    const i = ids.indexOf(moving);
    const j = i + dir;
    if (j < 0 || j >= ids.length) return;
    [ids[i], ids[j]] = [ids[j], ids[i]];
    ui.installed = ids.map((id) => ui.installed.find((a) => a.id === id)!);
    await api.order(ids);
    setTimeout(() => focus(document.querySelector<HTMLElement>(`[data-nav-id="app-${moving}"]`)), 0);
  }

  // While moving a tile, ◀ ▶ reorder it and OK/Back place it.
  $effect(() => {
    if (!moving) return;
    return intercept((a) => {
      if (a === 'left' || a === 'right') moveBy(a === 'left' ? -1 : 1);
      else if (a === 'ok' || a === 'back') moving = null;
      return true;
    });
  });
</script>

<div class="home" class:collapsed={!heroOpen || !hero}>
  {#if hero}
    {#key hero.id}
      <div class="backdrop" style="--c: {hero.color}">
        {#if hero.artwork}<img src={hero.artwork} alt="" />{/if}
      </div>
    {/key}
  {/if}

  <header class="top" data-nav-row>
    <span class="greeting" class:hidden={!greetingVisible}>{greeting}</span>
    <span class="spacer"></span>
    <button class="icon focusable" data-nav data-nav-id="top-search" onclick={() => go({ name: 'search' })} onfocus={() => (heroOpen = true)}>
      <Icon name="search" size="1.5rem" /><span>Search</span>
    </button>
    <button class="icon focusable" data-nav data-nav-id="top-settings" onclick={() => go({ name: 'settings' })} onfocus={() => (heroOpen = true)}>
      <Icon name="gear" size="1.5rem" /><span>Settings</span>
    </button>
    <span class="clock">{clock}</span>
  </header>

  <section class="hero" aria-live="polite">
    {#if hero}
      <h1>{hero.title}</h1>
      <p class="meta">
        {#if hero.subtitle}<span>{hero.subtitle}</span>{/if}
        {#if remaining(hero)}<span>{remaining(hero)}</span>{/if}
      </p>
      <p class="cta"><Icon name={hero.exact || hero.live ? 'play' : 'external'} size="1.25rem" /> {resumeLabel(hero)}</p>
    {/if}
  </section>

  <div class="rows">
    <section class="row">
      <h2 class="row-title">Apps</h2>
      <div class="track" data-nav-row data-nav-track>
        {#if ui.installed.length === 0}
          <button class="first focusable lift" data-nav data-nav-default data-nav-id="store-first" onclick={() => go({ name: 'store' })}>
            <Icon name="plus" size="2rem" /> Get your first apps
          </button>
        {:else}
          {#each ui.installed as a, i (a.id)}
            <AppTile
              app={a}
              first={i === 0}
              moving={moving === a.id}
              onclick={() => (moving ? (moving = null) : openApp(a))}
              onlongpress={() => appMenu(a)}
            />
          {/each}
          <button class="add focusable lift" data-nav data-nav-id="store-add" onclick={() => go({ name: 'store' })} aria-label="Get more apps">
            <Icon name="plus" size="2.5rem" />
            <span class="label">Store</span>
          </button>
        {/if}
      </div>
    </section>
    {#if ui.continue.length}
      <section class="row">
        <h2 class="row-title">Continue watching</h2>
        <div class="track" data-nav-row data-nav-track>
          {#each ui.continue as t, i (t.id)}
            <ContinueTile
              tile={t}
              first={false}
              onfocus={() => {
                hero = t;
                heroOpen = true;
              }}
              onclick={() => resume(t)}
              onlongpress={() => continueMenu(t)}
            />
          {/each}
        </div>
      </section>
    {/if}

    {#if moving}
      <p class="hint dim">Use ◀ ▶ to move · OK to place</p>
    {/if}
  </div>
</div>

<style>
  .home {
    position: absolute;
    inset: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }
  .backdrop {
    position: absolute;
    inset: 0 0 auto 0;
    height: 68vh;
    background: radial-gradient(90% 120% at 85% 0%, color-mix(in srgb, var(--c) 55%, transparent), transparent 70%);
    animation: fade var(--dur) var(--ease) both;
    transition: opacity calc(var(--dur) * 1.5) var(--ease);
  }
  .backdrop img {
    position: absolute;
    right: 0;
    top: 0;
    width: 72%;
    height: 100%;
    object-fit: cover;
    mask-image: linear-gradient(to right, transparent, #000 35%), linear-gradient(to top, transparent, #000 40%);
    mask-composite: intersect;
    opacity: 0.9;
  }
  .collapsed .backdrop {
    opacity: 0;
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
    gap: 1rem;
    padding: var(--safe-y) var(--safe-x) 0;
    height: calc(var(--safe-y) + 4rem);
  }
  .greeting {
    font-size: 1.75rem;
    font-weight: 600;
    transition: opacity 600ms var(--ease);
  }
  .greeting.hidden {
    opacity: 0;
  }
  .spacer {
    flex: 1;
  }
  /* Search and Settings: labelled pills, so they're easy to find from the couch. */
  .icon {
    height: 3.25rem;
    padding: 0 1.375rem 0 1.125rem;
    border-radius: 999px;
    display: inline-flex;
    align-items: center;
    gap: 0.625rem;
    font-size: 1.375rem;
    font-weight: 600;
    color: var(--text-dim);
    background: var(--surface);
  }
  .icon:focus {
    color: var(--bg);
    background: var(--text);
  }
  .clock {
    font-size: 1.5rem;
    font-weight: 500;
    color: var(--text-dim);
    margin-left: 1rem;
    font-variant-numeric: tabular-nums;
  }
  .hero {
    position: relative;
    padding: 0 var(--safe-x);
    height: 15rem;
    display: flex;
    flex-direction: column;
    justify-content: flex-end;
    gap: 0.75rem;
    transition:
      height calc(var(--dur) * 1.4) var(--ease),
      opacity var(--dur) var(--ease);
    max-width: 70rem;
  }
  .collapsed .hero {
    height: 0;
    opacity: 0;
  }
  .hero h1 {
    margin: 0;
    font-size: 4rem;
    font-weight: 700;
    letter-spacing: -0.025em;
    line-height: 1.02;
    text-shadow: 0 0.25rem 2rem rgb(0 0 0 / 0.4);
  }
  .meta {
    margin: 0;
    font-size: 1.5rem;
    color: var(--text-dim);
    display: flex;
    gap: 1rem;
  }
  .meta span + span::before {
    content: '·';
    margin-right: 1rem;
  }
  .cta {
    margin: 0.5rem 0 0;
    display: inline-flex;
    align-items: center;
    gap: 0.625rem;
    font-size: 1.375rem;
    font-weight: 600;
  }
  .rows {
    position: relative;
    flex: 1;
    padding-top: 2.5rem;
    display: flex;
    flex-direction: column;
    /* Room for the focused app's name under its tile. */
    gap: calc(var(--row-gap) + 1rem);
  }
  .row-title {
    padding: 0 var(--safe-x);
  }
  .track {
    display: flex;
    gap: var(--gap);
    overflow-x: auto;
    scrollbar-width: none;
    padding: 0.75rem var(--safe-x) 3rem;
    margin: -0.75rem 0 -3rem;
  }
  .add {
    flex: none;
    width: 11.25rem;
    height: 11.25rem;
    border-radius: var(--radius);
    background: var(--surface);
    border: 1px dashed var(--line);
    display: grid;
    place-items: center;
    position: relative;
    color: var(--text-dim);
  }
  .add .label {
    position: absolute;
    top: calc(100% + 0.875rem);
    font-size: 1.375rem;
    color: var(--text);
    opacity: 0;
  }
  .add:focus {
    color: var(--text);
  }
  .add:focus .label {
    opacity: 1;
  }
  .first {
    display: inline-flex;
    gap: 1rem;
    align-items: center;
    padding: 0 2.5rem;
    height: 7rem;
    border-radius: var(--radius);
    background: var(--surface);
    font-size: 1.75rem;
    font-weight: 600;
  }
  .hint {
    padding: 0 var(--safe-x);
    margin: -2rem 0 0;
    font-size: 1.25rem;
  }
</style>
