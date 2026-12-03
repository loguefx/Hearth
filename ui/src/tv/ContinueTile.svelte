<script lang="ts">
  import type { Tile } from '../lib/api';
  import Icon from './Icon.svelte';

  let {
    tile,
    onclick,
    onlongpress,
    onfocus,
    first = false,
  }: { tile: Tile; onclick: () => void; onlongpress: () => void; onfocus: () => void; first?: boolean } = $props();

  const pct = $derived(tile.duration > 0 ? Math.min(100, (tile.position / tile.duration) * 100) : 0);
  let broken = $state(false);
  const hasArt = $derived(!!tile.artwork && !broken);
  // With artwork the title goes on the tile; without it the big placeholder already shows it.
  const line = $derived(hasArt ? tile.title : tile.subtitle);
</script>

<button
  class="tile focusable lift"
  data-nav
  data-nav-id={'cw-' + tile.id}
  data-nav-default={first ? '' : undefined}
  style="--c: {tile.color || '#2b3040'}; --ink: {tile.ink || '#fff'}"
  {onclick}
  {onlongpress}
  {onfocus}
>
  {#if hasArt}
    <img src={tile.artwork} alt="" loading="lazy" onerror={() => (broken = true)} />
  {:else}
    <span class="placeholder">{tile.title}</span>
  {/if}
  <span class="shade"></span>
  <span class="meta">
    {#if line}<span class="title">{line}</span>{/if}
    {#if tile.live}
      <span class="live">● LIVE</span>
    {:else if !tile.exact}
      <span class="fallback"><Icon name="external" size="1rem" /> Open in {tile.appName}</span>
    {:else}
      <span class="bar"><span style="width: {pct}%"></span></span>
    {/if}
    <span class="badge"><span class="dot"></span>{tile.appName}</span>
  </span>
</button>

<style>
  .tile {
    position: relative;
    flex: none;
    width: 26.25rem;
    height: 14.75rem;
    border-radius: var(--radius);
    overflow: hidden;
    background: linear-gradient(135deg, var(--c), color-mix(in srgb, var(--c) 55%, #000));
    text-align: left;
  }
  img {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .placeholder {
    position: absolute;
    inset: 1.25rem 1.25rem auto;
    font-size: 2.125rem;
    font-weight: 800;
    letter-spacing: -0.02em;
    color: var(--ink);
    line-height: 1.05;
    opacity: 0.9;
  }
  .shade {
    position: absolute;
    inset: 0;
    background: linear-gradient(to top, rgb(0 0 0 / 0.85), rgb(0 0 0 / 0) 60%);
  }
  .meta {
    position: absolute;
    left: 1.125rem;
    right: 1.125rem;
    bottom: 1rem;
    display: grid;
    gap: 0.625rem;
    color: #fff;
  }
  .title {
    font-size: 1.375rem;
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .bar {
    height: 0.3125rem;
    border-radius: 1rem;
    background: rgb(255 255 255 / 0.25);
    overflow: hidden;
  }
  .bar span {
    display: block;
    height: 100%;
    background: var(--accent);
    border-radius: inherit;
  }
  .live {
    font-size: 1rem;
    font-weight: 700;
    color: var(--live);
    letter-spacing: 0.04em;
  }
  .fallback {
    display: inline-flex;
    gap: 0.375rem;
    align-items: center;
    font-size: 1rem;
    color: rgb(255 255 255 / 0.8);
  }
  .badge {
    display: inline-flex;
    align-items: center;
    gap: 0.5rem;
    font-size: 1rem;
    font-weight: 600;
    color: rgb(255 255 255 / 0.85);
  }
  .dot {
    width: 0.75rem;
    height: 0.75rem;
    border-radius: 0.2rem;
    background: var(--c);
    box-shadow: inset 0 0 0 0.1875rem var(--ink);
  }
</style>
