<script lang="ts">
  import { api, type AppInfo, type Featured, type ForYouCard, type ForYouRow, type NewItem, type PartyInfo, type Tile } from '../lib/api';
  import NewTile from './NewTile.svelte';
  import PosterTile from './PosterTile.svelte';
  import { averageColor, blur } from '../lib/blurhash';
  import { focus, focusInitial, intercept } from '../lib/nav';
  import { appById, attempt, canSignOut, go, loadCatalog, loadContinue, openApp, showOpening, signOutApp, tintFrom, toast, ui } from '../lib/store.svelte';
  import AppTile from './AppTile.svelte';
  import ContinueTile from './ContinueTile.svelte';
  import Icon from './Icon.svelte';

  let hero = $state<Tile | null>(null); // a focused Continue-watching tile
  let heroOpen = $state(true);
  // The banner: things from Jellyfin, rotating while nothing below is focused.
  let featured = $state<Featured[]>([]);
  let fi = $state(0);
  let inBanner = $state(false); // focus is on the banner's buttons: hold still
  let badLogos = $state(new Set<string>());
  const feat = $derived(!hero && featured.length ? featured[fi % featured.length] : null);
  const reasonLabel = { resume: 'Continue watching', next: 'Up next', new: 'New' } as const;

  $effect(() => {
    void ui.played; // refresh after playback, so "resume" and "up next" are current
    api.featured().then((f) => (featured = f)).catch(() => {});
  });
  $effect(() => {
    if (featured.length < 2 || hero || inBanner || document.documentElement.dataset.motion === 'reduced') return;
    const t = setInterval(() => (fi = (fi + 1) % featured.length), 9000);
    return () => clearInterval(t);
  });

  // "Match artwork": highlights follow what the banner shows.
  $effect(() => {
    void ui.state?.settings.artTint;
    tintFrom(hero ? hero.color : feat ? averageColor(feat.backdropHash) : null);
  });

  // Watch together: a party on another TV in the house (Join), or ours that this TV
  // stopped watching while the others carry on (Watch again).
  let party = $state<PartyInfo | null>(null);
  let partyHidden = $state<string | null>(null); // "Not now" for this party
  $effect(() => {
    void ui.partyRev;
    api.party().then((p) => (party = p)).catch(() => {});
  });
  const partyCard = $derived.by(() => {
    if (!party) return null;
    const p = party.party;
    if (p && p.hostId === party.me && !p.members.some((m) => m.id === party!.me))
      return { id: p.id, host: party.me, line: 'You\'re hosting', title: p.title, art: p.artwork, count: p.members.length, again: true, saved: false };
    if (p) return null; // watching it already
    const ad = party.nearby.find((a) => a.id !== partyHidden);
    if (ad) return { id: ad.id, host: ad.hostId, line: `${ad.hostName} is hosting`, title: ad.title, art: ad.artwork, count: ad.count, again: false, saved: false };
    const sp = party.saved?.find((x) => x.id !== partyHidden);
    return sp
      ? { id: sp.id, host: '', line: `Pick up ${sp.name}'s party`, title: sp.title, art: sp.artwork, count: sp.members.length, again: false, saved: true }
      : null;
  });
  async function joinParty(host: string) {
    await attempt(api.partyJoin(host), "Couldn't join");
  }

  // For You: titles like the ones you watch, that you can watch (your apps, your library).
  let forYou = $state<ForYouRow[]>([]);
  $effect(() => {
    void ui.state?.profile.id;
    void ui.state?.settings.tmdbSet;
    void ui.forYouRev;
    void ui.played;
    api.forYou().then((r) => (forYou = r.rows)).catch(() => {});
  });
  function cardMenu(c: ForYouCard) {
    const items = c.services.map((sv) => ({
      label: sv.appId === 'jellyfin' ? 'Play from your library' : `Watch on ${appById(sv.appId ?? '')?.name ?? sv.name}`,
      run: async () => {
        if (sv.appId !== 'jellyfin') showOpening(appById(sv.appId ?? ''));
        if (!(await attempt(api.forYouOpen(sv.appId ?? '', c.name, sv.itemId ?? ''), "Couldn't open it"))) ui.opening = null;
      },
    }));
    if (c.tmdbId)
      items.push(
        c.listed
          ? { label: 'Remove from your Watchlist', run: async () => void (await attempt(api.watchlistRemove(c.tmdbId!))) }
          : { label: 'Add to your Watchlist', run: async () => void ((await attempt(api.watchlistAdd(c))) && toast('On your Watchlist', c.name)) },
      );
    ui.menu = { title: c.year ? `${c.name} (${c.year})` : c.name, items };
  }

  // New for you: new episodes and seasons of shows you watch in streaming apps.
  let fresh = $state<NewItem[]>([]);
  $effect(() => {
    void ui.state?.profile.id; // per person
    void ui.state?.settings.tmdbSet;
    api.whatsNew().then((r) => (fresh = r.items)).catch(() => {});
  });
  function openNew(n: NewItem) {
    const app = appById(n.appId);
    showOpening(app);
    attempt(api.open(n.appId, n.url), `Couldn't open ${n.appName}`).then((ok) => !ok && (ui.opening = null));
  }

  function featMeta(f: Featured) {
    return [f.type === 'Episode' ? f.subtitle : f.year ? String(f.year) : f.subtitle, f.rating, f.minutes && f.type !== 'Series' ? `${f.minutes} min` : ''].filter(Boolean);
  }
  function playFeatured(f: Featured) {
    if (f.type === 'Series') return go({ name: 'jf-item', id: f.id });
    attempt(api.jfPlayFrom(f.id, false), "Couldn't play this");
  }
  function leaveContinue() {
    hero = null;
  }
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

  // Keep the hero pointed at a real tile (or, with no banner, the first one).
  $effect(() => {
    if (!hero && !featured.length && ui.continue.length) hero = ui.continue[0];
    if (hero && !ui.continue.find((t) => t.id === hero!.id)) hero = null;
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

<div class="home" class:collapsed={!heroOpen || (!hero && !feat)}>
  {#if hero}
    {#key hero.id}
      <div class="backdrop" style="--c: {hero.color}">
        {#if hero.artwork}<img src={hero.artwork} alt="" />{/if}
      </div>
    {/key}
  {:else if feat}
    {#key feat.id}
      <div class="backdrop wide" style="--c: transparent">
        <img src={feat.backdrop} alt="" use:blur={feat.backdropHash} />
      </div>
    {/key}
  {/if}

  <header class="top" data-nav-row>
    <span class="greeting" class:hidden={!greetingVisible}>{greeting}</span>
    <span class="spacer"></span>
    <button class="icon focusable" data-nav data-nav-id="top-search" onclick={() => go({ name: 'search' })} onfocus={() => ((heroOpen = true), leaveContinue())}>
      <Icon name="search" size="1.5rem" /><span>Search</span>
    </button>
    <button class="icon focusable" data-nav data-nav-id="top-settings" onclick={() => go({ name: 'settings' })} onfocus={() => ((heroOpen = true), leaveContinue())}>
      <Icon name="gear" size="1.5rem" /><span>Settings</span>
    </button>
    {#if ui.state && ui.state.profileCount > 1}
      <button class="me focusable" data-nav data-nav-id="top-profile" onclick={() => (ui.picker = true)} onfocus={() => ((heroOpen = true), leaveContinue())} aria-label="Switch profile ({ui.state.profile.name})" style="--c: {ui.state.profile.color}">
        {[...ui.state.profile.name][0]?.toUpperCase()}
      </button>
    {/if}
    <span class="clock">{clock}</span>
  </header>

  {#if partyCard}
    <section class="party" data-nav-row aria-live="polite">
      {#if partyCard.art}<img src={partyCard.art} alt="" />{/if}
      <div class="party-text">
        <p class="reason"><Icon name="cast" size="1.1rem" /> {partyCard.line}</p>
        <p class="party-title">{partyCard.title}</p>
        <p class="meta"><span>{partyCard.count} {partyCard.count === 1 ? 'TV' : 'TVs'}{partyCard.saved ? '' : ' watching'}</span></p>
      </div>
      <button class="pill primary focusable" data-nav data-nav-entry data-nav-id="party-join" onclick={() => (partyCard!.saved ? attempt(api.partyResume(partyCard!.id), "Couldn't pick it up") : joinParty(partyCard!.host))}>
        <Icon name="play" size="1.25rem" /> {partyCard.saved ? 'Resume together' : partyCard.again ? 'Watch again' : 'Join'}
      </button>
      {#if partyCard.saved}
        <button class="pill focusable" data-nav data-nav-id="party-forget" onclick={() => attempt(api.partyForget(partyCard!.id)).then(() => api.party().then((p) => (party = p)))}>Forget</button>
      {:else if partyCard.again}
        <button class="pill focusable" data-nav data-nav-id="party-end" onclick={() => attempt(api.partyEnd(), "Couldn't end it")}>End for everyone</button>
      {:else}
        <button class="pill focusable" data-nav data-nav-id="party-later" onclick={() => (partyHidden = partyCard!.id)}>Not now</button>
      {/if}
    </section>
  {/if}

  <section class="hero" class:banner={!hero && feat} aria-live="polite">
    {#if !hero && feat}
      {#key feat.id}
        <div class="feat">
          <p class="reason">{reasonLabel[feat.reason]}</p>
          {#if feat.logo && !badLogos.has(feat.logo)}
            <img class="logo" src={feat.logo} alt={feat.title} onerror={() => (badLogos = new Set([...badLogos, feat!.logo!]))} />
            {#if feat.type === 'Episode'}<p class="ep">{feat.title}</p>{/if}
          {:else}
            <h1>{feat.type === 'Episode' && feat.subtitle ? feat.subtitle.split(' · ')[0] : feat.title}</h1>
            {#if feat.type === 'Episode'}<p class="ep">{feat.title}</p>{/if}
          {/if}
          <p class="meta">{#each featMeta(feat) as m}<span>{m}</span>{/each}</p>
          {#if feat.overview}<p class="overview">{feat.overview}</p>{/if}
        </div>
      {/key}
      <div class="actions" data-nav-row onfocusin={() => (inBanner = true)} onfocusout={() => (inBanner = false)}>
        <button class="pill primary focusable" data-nav data-nav-entry data-nav-id="hero-play" onclick={() => playFeatured(feat)}>
          <Icon name="play" size="1.25rem" />
          {feat.type === 'Series' ? 'Watch' : feat.reason === 'resume' ? 'Resume' : 'Play'}
        </button>
        <button class="pill focusable" data-nav data-nav-id="hero-info" onclick={() => go({ name: 'jf-item', id: feat.id })}>More info</button>
        {#if featured.length > 1}
          <span class="dots" aria-hidden="true">
            {#each featured as f, i (f.id)}<span class:on={i === fi % featured.length}></span>{/each}
          </span>
        {/if}
      </div>
    {:else if hero}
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
      <div class="track" data-nav-row data-nav-track onfocusin={leaveContinue}>
        {#if ui.installed.length === 0 && !ui.state?.profile.kids}
          <button class="first focusable lift" data-nav data-nav-default data-nav-id="store-first" onclick={() => go({ name: 'store' })}>
            <Icon name="plus" size="2rem" /> Get your first apps
          </button>
        {:else}
          {#each ui.installed as a, i (a.id)}
            <AppTile
              app={a}
              first={i === 0}
              moving={moving === a.id}
              open={ui.state?.running.includes(a.id) ?? false}
              onclick={() => (moving ? (moving = null) : openApp(a))}
              onlongpress={() => appMenu(a)}
            />
          {/each}
          {#if !ui.state?.profile.kids}
            <button class="add focusable lift" data-nav data-nav-id="store-add" onclick={() => go({ name: 'store' })} aria-label="Get more apps">
              <Icon name="plus" size="2.5rem" />
              <span class="label">Store</span>
            </button>
          {/if}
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

    {#each forYou as row (row.id)}
      <section class="row">
        <h2 class="row-title">{row.title}</h2>
        <div class="track" data-nav-row data-nav-track onfocusin={leaveContinue}>
          {#each row.items as c (c.tmdbId || c.name)}
            <PosterTile card={c} onclick={() => cardMenu(c)} />
          {/each}
        </div>
      </section>
    {/each}

    {#if fresh.length}
      <section class="row">
        <h2 class="row-title">New for you</h2>
        <div class="track" data-nav-row data-nav-track onfocusin={leaveContinue}>
          {#each fresh as n (n.appId + n.show)}
            <NewTile item={n} onclick={() => openNew(n)} />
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
  /* The banner's backdrop fills the width and fades into the page. */
  .backdrop.wide {
    height: 82vh;
    background: none;
  }
  .backdrop.wide img {
    width: 100%;
    mask-image: linear-gradient(to right, rgb(0 0 0 / 0.35), #000 55%), linear-gradient(to top, transparent, #000 45%);
    opacity: 1;
  }
  .backdrop.wide::after {
    content: '';
    position: absolute;
    inset: 0;
    background:
      linear-gradient(180deg, color-mix(in srgb, var(--bg) 75%, transparent) 0%, transparent 22%),
      linear-gradient(90deg, var(--bg) 0%, color-mix(in srgb, var(--bg) 70%, transparent) 35%, transparent 65%);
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
  .me {
    width: 3.25rem;
    height: 3.25rem;
    border-radius: 999px;
    display: grid;
    place-items: center;
    font-size: 1.375rem;
    font-weight: 700;
    color: #101114;
    background: var(--c);
    margin-left: 0.25rem;
  }
  .me:focus {
    box-shadow:
      0 0 0 0.25rem var(--bg),
      0 0 0 0.5rem var(--text);
  }
  .clock {
    text-shadow: 0 0.125rem 0.75rem rgb(0 0 0 / 0.5);
    font-size: 1.5rem;
    font-weight: 500;
    color: var(--text-dim);
    margin-left: 1rem;
    font-variant-numeric: tabular-nums;
  }
  .party {
    position: relative;
    z-index: 2;
    display: flex;
    align-items: center;
    gap: 1.25rem;
    margin: 1rem var(--safe-x) 0;
    max-width: 70rem;
    padding: 1rem 1.25rem;
    border-radius: 1.25rem;
    background: color-mix(in srgb, var(--surface) 82%, transparent);
    backdrop-filter: blur(24px);
    box-shadow: 0 0.75rem 2.5rem rgb(0 0 0 / 0.35);
  }
  .party img {
    width: 9rem;
    aspect-ratio: 16 / 9;
    object-fit: cover;
    border-radius: 0.75rem;
  }
  .party-text {
    flex: 1;
    min-width: 0;
  }
  .party .reason {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    color: var(--accent);
    font-weight: 600;
    margin: 0;
  }
  .party-title {
    font-size: 1.6rem;
    font-weight: 700;
    margin: 0.2rem 0;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .party .meta {
    margin: 0;
    opacity: 0.75;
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
  .hero.banner {
    height: 27rem;
    gap: 1.25rem;
  }
  .feat {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
    animation: rise calc(var(--dur) * 3) var(--ease) both;
  }
  @keyframes rise {
    from {
      opacity: 0;
      transform: translateY(0.75rem);
    }
  }
  .reason {
    margin: 0;
    font-size: 1.125rem;
    font-weight: 700;
    letter-spacing: 0.08em;
    text-transform: uppercase;
    color: var(--accent);
  }
  .feat .logo {
    max-width: 30rem;
    max-height: 8rem;
    object-fit: contain;
    object-position: left bottom;
    filter: drop-shadow(0 0.25rem 1.5rem rgb(0 0 0 / 0.5));
  }
  .ep {
    margin: 0;
    font-size: 1.75rem;
    font-weight: 600;
  }
  .overview {
    margin: 0;
    max-width: 48rem;
    font-size: 1.375rem;
    line-height: 1.45;
    color: var(--text-dim);
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .actions {
    display: flex;
    align-items: center;
    gap: 1rem;
    margin-top: 0.5rem;
  }
  .dots {
    display: flex;
    gap: 0.5rem;
    margin-left: 1.5rem;
  }
  .dots span {
    width: 0.5rem;
    height: 0.5rem;
    border-radius: 999px;
    background: var(--text-dim);
    opacity: 0.45;
    transition:
      width var(--dur) var(--ease),
      opacity var(--dur) var(--ease);
  }
  .dots span.on {
    width: 1.5rem;
    opacity: 1;
    background: var(--text);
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
    min-height: 0;
    /* More rows than fit: the remote scrolls them into view (no scrollbar on a TV). */
    overflow-y: auto;
    scrollbar-width: none;
    padding-bottom: 4rem;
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
