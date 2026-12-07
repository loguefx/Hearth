<script lang="ts">
  // A For You title: its poster, the year, and where you can watch it.
  import type { ForYouCard } from '../lib/api';
  import { appById } from '../lib/store.svelte';

  let { card, onclick }: { card: ForYouCard; onclick: () => void } = $props();
  let broken = $state(false);
  const first = $derived(card.services[0]);
  const where = $derived(
    first ? (first.appId === 'jellyfin' ? 'In your library' : (appById(first.appId ?? '')?.name ?? first.name)) + (card.services.length > 1 ? ` +${card.services.length - 1}` : '') : '',
  );
  const color = $derived(first?.appId ? (appById(first.appId)?.color ?? '#333') : '#333');
  const ink = $derived(first?.appId ? (appById(first.appId)?.ink ?? '#fff') : '#fff');
</script>

<button class="tile focusable lift" data-nav data-nav-id={'fy-' + (card.tmdbId || card.name)} {onclick}>
  <span class="art">
    {#if card.poster && !broken}<img src={card.poster} alt="" loading="lazy" onerror={() => (broken = true)} />{:else}<span class="ph">{card.name}</span>{/if}
    {#if card.listed}<span class="saved" aria-label="On your Watchlist">✓</span>{/if}
    {#if where}<span class="app" style="--c: {color}; --ink: {ink}">{where}</span>{/if}
  </span>
  <span class="t">{card.name}</span>
  {#if card.year}<span class="s dim">{card.year}</span>{/if}
</button>

<style>
  .tile {
    flex: none;
    width: 13rem;
    transform-origin: 50% 0;
    display: grid;
    gap: 0.4rem;
    text-align: left;
  }
  .tile:focus {
    box-shadow: none;
    outline: none;
  }
  .tile:focus .art {
    box-shadow:
      0 0 0 0.25rem var(--bg),
      0 0 0 0.4375rem var(--accent),
      var(--shadow);
  }
  .art {
    position: relative;
    aspect-ratio: 2 / 3;
    border-radius: var(--radius, 1rem);
    overflow: hidden;
    background: var(--surface-raised);
  }
  img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .ph {
    display: grid;
    place-items: center;
    height: 100%;
    padding: 1rem;
    text-align: center;
    font-weight: 700;
  }
  .app {
    position: absolute;
    left: 0.5rem;
    bottom: 0.5rem;
    max-width: calc(100% - 1rem);
    padding: 0.2rem 0.55rem;
    border-radius: 0.5rem;
    background: var(--c);
    color: var(--ink);
    font-size: 0.8rem;
    font-weight: 700;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .saved {
    position: absolute;
    top: 0.5rem;
    right: 0.5rem;
    width: 1.7rem;
    height: 1.7rem;
    display: grid;
    place-items: center;
    border-radius: 50%;
    background: var(--accent);
    color: var(--accent-ink);
    font-weight: 800;
  }
  .t {
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .s {
    font-size: 0.9rem;
  }
</style>
