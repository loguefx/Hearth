<script lang="ts">
  // "New for you": a new episode / new season / airing soon, on the app you watch it on.
  import type { NewItem } from '../lib/api';

  let { item, onclick }: { item: NewItem; onclick: () => void } = $props();
  let broken = $state(false);
  const img = $derived(broken ? '' : item.backdrop || item.poster || '');
</script>

<button class="tile focusable lift" data-nav data-nav-id={'new-' + item.appId + '-' + item.show} {onclick}>
  <span class="art" style="--c: {item.color}">
    {#if img}<img src={img} alt="" loading="lazy" onerror={() => (broken = true)} />{:else}<span class="ph">{item.show}</span>{/if}
    <span class="badge" class:soon={item.kind === 'upcoming'}>{item.label}</span>
    <span class="app" style="--c: {item.color}; --ink: {item.ink}">{item.appName}</span>
  </span>
  <span class="t">{item.show}</span>
  <span class="s dim">{item.episode}</span>
</button>

<style>
  .tile {
    flex: none;
    width: 24rem;
    transform-origin: 50% 0; /* zoom downwards: the row clips anything above it */
    display: grid;
    gap: 0.5rem;
    text-align: left;
  }
  /* Focus rings the artwork only (like the Jellyfin cards), not the caption under it. */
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
    aspect-ratio: 16 / 9;
    border-radius: var(--radius);
    overflow: hidden;
    background: color-mix(in srgb, var(--c) 40%, var(--surface));
  }
  img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .ph {
    position: absolute;
    inset: 0;
    display: grid;
    place-items: center;
    font-size: 1.75rem;
    font-weight: 700;
    padding: 1rem;
    text-align: center;
  }
  .badge {
    position: absolute;
    top: 0.75rem;
    left: 0.75rem;
    padding: 0.3rem 0.75rem;
    border-radius: 999px;
    background: var(--accent);
    color: var(--accent-ink);
    font-size: 1rem;
    font-weight: 700;
  }
  .badge.soon {
    background: rgb(0 0 0 / 0.65);
    color: #fff;
  }
  .app {
    position: absolute;
    right: 0.75rem;
    bottom: 0.75rem;
    padding: 0.25rem 0.625rem;
    border-radius: 0.5rem;
    background: var(--c);
    color: var(--ink);
    font-size: 0.875rem;
    font-weight: 800;
  }
  .t {
    font-size: 1.375rem;
    font-weight: 600;
  }
  .s {
    font-size: 1.125rem;
    margin-top: -0.25rem;
  }
</style>
