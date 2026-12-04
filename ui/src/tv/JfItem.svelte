<script module lang="ts">
  // The season picked on each show, so coming back lands on the same season and episode.
  const seasonMemory = new Map<string, string>();
</script>

<script lang="ts">
  import { untrack } from 'svelte';
  import { averageColor, blur } from '../lib/blurhash';
  let logoBroken = $state(false);
  // One movie, episode or show: artwork, description, Play / Resume / Start over,
  // and for a show its seasons and episodes.
  import { api, type JfCard as Card, type JfItem } from '../lib/api';
  import { focusInitial } from '../lib/nav';
  import { attempt, tintFrom, toast, ui } from '../lib/store.svelte';
  import Icon from './Icon.svelte';
  import JfCard from './JfCard.svelte';

  let { id }: { id: string } = $props();
  let data = $state<JfItem | null>(null);
  let error = $state('');
  let loadingSeason = $state('');

  async function load(season?: string) {
    try {
      const d = await api.jfItem(id, season);
      data = d;
      error = '';
    } catch (e) {
      error = (e as Error).message;
    }
  }
  load(seasonMemory.get(untrack(() => id))).then(() => setTimeout(() => focusInitial(ui.focusId), 30));
  // Back from the player: show the new position (Resume from …).
  let seen = ui.played;
  $effect(() => {
    if (ui.played !== seen) {
      seen = ui.played;
      load(data?.season);
    }
  });

  async function pickSeason(s: Card) {
    if (s.id === data?.season) return;
    loadingSeason = s.id;
    seasonMemory.set(id, s.id);
    await load(s.id);
    loadingSeason = '';
  }

  const item = $derived(data?.item);
  $effect(() => {
    if (item) tintFrom(averageColor(item.backdropHash || item.posterHash));
  });
  // What the big button plays: the movie/episode itself, or the show's next episode.
  const target = $derived(item?.type === 'Series' ? data?.next : item);
  const resumable = $derived(!!target && (target.progress ?? 0) > 0.01 && (target.progress ?? 0) < 0.97);

  function clock(sec = 0) {
    const h = Math.floor(sec / 3600);
    const m = Math.floor((sec % 3600) / 60);
    const s = Math.floor(sec % 60);
    return h ? `${h}:${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}` : `${m}:${String(s).padStart(2, '0')}`;
  }
  function epLabel(c?: Card) {
    return c?.type === 'Episode' ? `S${c.season} E${c.episode}` : '';
  }
  // Watch together (Jellyfin SyncPlay): friends join from Hearth or Jellyfin's own apps.
  async function watchTogether(c: Card | undefined) {
    if (c && (await attempt(api.togetherStart(c.id), "Couldn't start a watch party")))
      toast('Watch party started', 'Others join from Hearth (Jellyfin → Watch parties) or the SyncPlay button in a Jellyfin app.', '👥');
  }

  function play(c: Card | undefined, restart = false) {
    if (c) attempt(api.jfPlayFrom(c.id, restart), "Couldn't play this");
  }
  const meta = $derived(
    item
      ? [
          item.type === 'Episode' ? item.subtitle : item.year ? String(item.year) : '',
          item.type === 'Series' ? item.subtitle : '',
          item.rating ?? '',
          item.minutes && item.type !== 'Series' ? `${item.minutes} min` : '',
        ].filter(Boolean)
      : [],
  );
</script>

<div class="page">
  {#if item?.backdrop}
    <div class="backdrop"><img src={item.backdrop} alt="" use:blur={item.backdropHash} /></div>
  {:else if item?.poster}
    <img class="poster" src={item.poster.replace('w=400', 'w=800')} alt="" use:blur={item.posterHash} />
  {/if}

  {#if error}
    <div class="state">
      <p>Couldn't load this from Jellyfin.</p>
      <button class="pill primary focusable" data-nav data-nav-default onclick={() => load()}>Try again</button>
    </div>
  {:else if !item}
    <div class="state dim">Loading…</div>
  {:else}
    <section class="info">
      {#if item.logo && !logoBroken}
        <h1 class="logo-title"><img src={item.logo} alt={item.title} onerror={() => (logoBroken = true)} /></h1>
        {#if item.type === 'Episode'}<p class="ep-title">{item.title}</p>{/if}
      {:else}
        <h1>{item.title}</h1>
      {/if}
      {#if meta.length}<p class="meta">{#each meta as m}<span>{m}</span>{/each}</p>{/if}
      {#if item.overview}<p class="overview">{item.overview}</p>{/if}

      <div class="actions" data-nav-row>
        {#if target}
          <button class="pill primary focusable big" data-nav data-nav-default data-nav-id="play" onclick={() => play(target)}>
            <Icon name="play" size="1.375rem" />
            {#if resumable}
              Resume {epLabel(item.type === 'Series' ? target : undefined)} from {clock(target.position)}
            {:else if item.type === 'Series'}
              Play {epLabel(target)}
            {:else}
              Play
            {/if}
          </button>
          {#if resumable}
            <button class="pill focusable big" data-nav data-nav-id="restart" onclick={() => play(target, true)}>
              <Icon name="restart" size="1.375rem" /> Start over
            </button>
          {/if}
          <button class="pill focusable big" data-nav data-nav-id="together" onclick={() => watchTogether(target)}>
            <Icon name="cast" size="1.375rem" /> Watch together
          </button>
        {/if}
      </div>
    </section>

    {#if item.type === 'Series' && data?.episodes}
      <section class="episodes">
        {#if (data.seasons?.length ?? 0) > 1}
          <div class="seasons" data-nav-row>
            {#each data.seasons ?? [] as s (s.id)}
              <button class="chip focusable" class:active={s.id === data.season} data-nav data-nav-id={'s-' + s.id} onclick={() => pickSeason(s)}>
                {s.title}{loadingSeason === s.id ? ' …' : ''}
              </button>
            {/each}
          </div>
        {:else if data.seasons?.length === 1}
          <h2 class="row-title">{data.seasons[0].title}</h2>
        {/if}
        <div class="track" data-nav-row data-nav-track>
          {#each data.episodes as e (e.id)}
            <JfCard card={e} wide navId={'e-' + e.id} label={`${e.episode}. ${e.title}`} onclick={() => play(e)} />
          {/each}
        </div>
      </section>
    {/if}
  {/if}
</div>

<style>
  .page {
    position: absolute;
    inset: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }
  .backdrop {
    position: absolute;
    inset: 0;
    animation: fade calc(var(--dur) * 2) var(--ease) both;
  }
  .backdrop img {
    position: absolute;
    right: 0;
    top: 0;
    width: 75%;
    height: 85%;
    object-fit: cover;
    mask-image: linear-gradient(to right, transparent, #000 45%), linear-gradient(to top, transparent, #000 50%);
    mask-composite: intersect;
    opacity: 0.8;
  }
  .poster {
    position: absolute;
    right: var(--safe-x);
    top: calc(var(--safe-y) + 2rem);
    height: 34rem;
    aspect-ratio: 2 / 3;
    object-fit: cover;
    border-radius: var(--radius);
    box-shadow: var(--shadow);
    animation: fade calc(var(--dur) * 2) var(--ease) both;
  }
  @keyframes fade {
    from {
      opacity: 0;
    }
  }
  .info {
    position: relative;
    padding: calc(var(--safe-y) + 6rem) var(--safe-x) 0;
    max-width: 62rem;
    display: flex;
    flex-direction: column;
    gap: 1rem;
  }
  h1 {
    margin: 0;
    font-size: 4rem;
    font-weight: 700;
    letter-spacing: -0.025em;
    line-height: 1.04;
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
  .overview {
    margin: 0.5rem 0 0;
    font-size: 1.375rem;
    line-height: 1.5;
    color: color-mix(in srgb, var(--text) 85%, transparent);
    display: -webkit-box;
    -webkit-line-clamp: 4;
    line-clamp: 4;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .actions {
    display: flex;
    gap: 1rem;
    margin-top: 1.5rem;
  }
  .big {
    display: inline-flex;
    align-items: center;
    gap: 0.75rem;
    font-size: 1.5rem;
    padding: 1rem 2rem;
  }
  .episodes {
    position: relative;
    margin-top: auto;
    padding-bottom: var(--safe-y);
    display: flex;
    flex-direction: column;
    gap: 1.25rem;
  }
  .seasons {
    display: flex;
    gap: 0.75rem;
    padding: 0 var(--safe-x);
    overflow-x: auto;
    scrollbar-width: none;
  }
  .chip {
    flex: none;
    font-size: 1.25rem;
    font-weight: 600;
    padding: 0.75rem 1.5rem;
    border-radius: 999px;
    background: var(--surface);
    color: var(--text-dim);
  }
  .chip.active {
    color: var(--text);
    background: var(--surface-raised);
  }
  .chip:focus {
    background: var(--text);
    color: var(--bg);
  }
  .row-title {
    margin: 0;
    padding: 0 var(--safe-x);
    font-size: 1.5rem;
    font-weight: 600;
  }
  .track {
    display: flex;
    gap: var(--gap);
    overflow-x: auto;
    scrollbar-width: none;
    padding: 1rem var(--safe-x);
    margin: -1rem 0;
    align-items: flex-start;
  }
  .state {
    flex: 1;
    display: grid;
    place-content: center;
    justify-items: center;
    gap: 1rem;
    font-size: 1.75rem;
  }
  .state p {
    margin: 0;
  }
  .logo-title img {
    display: block;
    max-width: 32rem;
    max-height: 9rem;
    object-fit: contain;
    object-position: left bottom;
    filter: drop-shadow(0 0.25rem 1.5rem rgb(0 0 0 / 0.5));
  }
  .ep-title {
    margin: 0;
    font-size: 2rem;
    font-weight: 600;
  }
</style>
