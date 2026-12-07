<script lang="ts">
  import { untrack } from 'svelte';
  import { api, type SearchResult } from '../lib/api';
  import { appById, attempt, go, openApp, showOpening, toast, ui } from '../lib/store.svelte';
  import Icon from './Icon.svelte';
  import Keyboard from './Keyboard.svelte';

  let { q = '' }: { q?: string } = $props();
  let query = $state(untrack(() => q)); // a search sent from the phone remote
  let results = $state<SearchResult[]>([]);
  let loading = $state(false);
  let broken = $state(new Set<string>()); // posters that failed to load: show the title instead
  let seq = 0;

  // Text typed on the phone remote lands in the search box.
  $effect(() => {
    ui.textTarget = (t) => (query = t);
    return () => (ui.textTarget = null);
  });

  $effect(() => {
    const q = query;
    const mine = ++seq;
    if (!q.trim()) {
      results = [];
      return;
    }
    loading = true;
    const t = setTimeout(async () => {
      const r = await api.search(q).catch(() => []);
      if (mine === seq) {
        results = r;
        loading = false;
      }
    }, 250);
    return () => clearTimeout(t);
  });

  // A film or show (TMDB): open the service that has it, at its own search for the title.
  function watchOn(r: SearchResult) {
    const known = (r.services ?? []).filter((p) => p.itemId || (p.appId && appById(p.appId)));
    const mine = known.filter((p) => p.itemId || appById(p.appId!)?.installed);
    const openOn = (p: { appId?: string; name: string; itemId?: string }) => {
      if (p.itemId) return go({ name: 'jf-item', id: p.itemId }); // your own copy
      showOpening(appById(p.appId!));
      attempt(api.searchOpen(p.appId!, r.title), `Couldn't open ${p.name}`).then((ok) => !ok && (ui.opening = null));
    };
    const m = /^tmdb-(movie|tv)-(\d+)$/.exec(r.id);
    const save = m
      ? [{ label: 'Add to your Watchlist', run: async () => void ((await attempt(api.watchlistAdd({ tmdbId: +m[2], type: m[1] as 'movie' | 'tv', name: r.title, poster: r.artwork, year: /\b(19|20)\d\d\b/.exec(r.subtitle)?.[0], services: [] }))) && toast('On your Watchlist', r.title)) }]
      : [];
    if (!known.length) {
      const names = (r.services ?? []).map((p) => p.name).join(', ');
      if (save.length) return (ui.menu = { title: names ? `${r.title} is on ${names}` : `${r.title} isn't streaming here`, items: save });
      return toast(`${r.title} isn't on a service Hearth has`, names ? `It's on ${names}.` : 'No streaming service carries it where you are.');
    }
    const list = mine.length ? [...mine, ...known.filter((p) => !mine.includes(p))] : known;
    ui.menu = {
      title: r.title,
      items: [...list.map((p) => ({ label: (p.itemId ? 'Play from your library' : `Watch on ${p.name}`) + (p.itemId || appById(p.appId!)?.installed ? '' : ' (get the app)'), run: () => openOn(p) })), ...save],
    };
  }

  async function open(r: SearchResult) {
    if (r.kind === 'title') return watchOn(r);
    if (r.kind === 'app') {
      const a = appById(r.id);
      if (a?.installed || a?.builtin) return a && openApp(a);
      return go({ name: 'app', id: r.id });
    }
    go({ name: 'jf-item', id: r.id });
  }
</script>

<div class="page">
  <div class="bar">
    <Icon name="search" size="2rem" />
    <span class="q">{query}<span class="caret"></span></span>
    {#if !query}<span class="placeholder dim">Search apps{ui.state?.jellyfin.connected ? ' and your Jellyfin library' : ''}</span>{/if}
  </div>

  <div class="body">
    <div class="left">
      <Keyboard bind:value={query} />
      <p class="hint dim"><Icon name="phone" size="1.25rem" /> Or type on a keyboard, or on your phone: <b>{ui.state?.remoteUrl ?? ''}</b></p>
    </div>

    <div class="results">
      {#if query && !loading && results.length === 0}
        <p class="dim empty">No results for “{query}”.</p>
      {/if}
      <div class="grid">
        {#each results as r (r.kind + r.id)}
          <button class="result focusable lift" data-nav data-nav-id={'res-' + r.id} onclick={() => open(r)}>
            {#if r.artwork && !broken.has(r.artwork)}
              <img src={r.artwork} alt="" loading="lazy" onerror={() => (broken = new Set([...broken, r.artwork!]))} />
            {:else}
              <span class="ph" style="--c: {r.color ?? 'var(--surface-raised)'}; --ink: {r.ink ?? 'var(--text)'}">{r.title}</span>
            {/if}
            <span class="t">{r.title}</span>
            <span class="s dim">{r.subtitle}</span>
          </button>
        {/each}
      </div>
    </div>
  </div>
</div>

<style>
  .page {
    position: absolute;
    inset: 0;
    padding: var(--safe-y) var(--safe-x);
    display: flex;
    flex-direction: column;
    gap: 2.5rem;
  }
  .bar {
    display: flex;
    align-items: center;
    gap: 1.25rem;
    height: 5rem;
    padding: 0 1.75rem;
    border-radius: var(--radius);
    background: var(--surface);
    font-size: 2.25rem;
    font-weight: 500;
  }
  .caret {
    display: inline-block;
    width: 0.15rem;
    height: 2.25rem;
    background: var(--accent);
    margin-left: 0.15rem;
    vertical-align: middle;
    animation: blink 1s steps(2) infinite;
  }
  @keyframes blink {
    50% {
      opacity: 0;
    }
  }
  .placeholder {
    font-size: 1.75rem;
  }
  .body {
    flex: 1;
    display: flex;
    gap: 4rem;
    min-height: 0;
  }
  .left {
    flex: none;
  }
  .hint {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    margin-top: 2rem;
    font-size: 1.25rem;
  }
  .hint b {
    color: var(--text);
    font-weight: 600;
  }
  .results {
    flex: 1;
    overflow-y: auto;
    scrollbar-width: none;
    padding: 0.75rem;
    margin: -0.75rem;
  }
  .empty {
    font-size: 1.5rem;
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, 12.5rem);
    gap: 2rem 1.5rem;
  }
  .result {
    display: grid;
    gap: 0.5rem;
    text-align: left;
    border-radius: var(--radius);
  }
  img,
  .ph {
    width: 12.5rem;
    height: 18.75rem;
    border-radius: var(--radius);
    object-fit: cover;
    background: var(--surface);
  }
  .ph {
    display: grid;
    place-items: center;
    padding: 1rem;
    text-align: center;
    background: var(--c);
    color: var(--ink);
    font-size: 1.5rem;
    font-weight: 800;
  }
  .t {
    font-size: 1.25rem;
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .s {
    font-size: 1.0625rem;
  }
</style>
