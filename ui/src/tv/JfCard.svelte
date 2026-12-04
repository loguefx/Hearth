<script lang="ts">
  // A Jellyfin movie/show (poster, 2:3) or episode (wide, 16:9) card.
  import type { JfCard } from '../lib/api';
  import Icon from './Icon.svelte';
  import { blur } from '../lib/blurhash';

  let {
    card,
    wide = false,
    first = false,
    navId,
    label,
    onclick,
    onfocus,
  }: {
    card: JfCard;
    wide?: boolean;
    first?: boolean;
    navId?: string;
    label?: string; // overrides the title line
    onclick: () => void;
    onfocus?: () => void;
  } = $props();

  let broken = $state(false);
  const img = $derived(broken ? '' : wide ? card.wide || card.backdrop || '' : card.poster || '');
  const hash = $derived(wide ? (card.wide ? card.wideHash : card.backdropHash) : card.posterHash);
  const pct = $derived(Math.round((card.progress ?? 0) * 100));
</script>

<button
  class="card focusable lift"
  class:wide
  data-nav
  data-nav-id={navId ?? 'jf-' + card.id}
  data-nav-default={first ? '' : undefined}
  {onclick}
  {onfocus}
>
  <span class="art">
    {#if img}
      <img src={img} alt="" loading="lazy" use:blur={hash} onerror={() => (broken = true)} />
    {:else}
      <span class="placeholder">{card.title}</span>
    {/if}
    {#if pct > 0 && pct < 100}
      <span class="bar"><span style="width: {pct}%"></span></span>
    {:else if card.played}
      <span class="seen"><Icon name="check" size="1rem" /></span>
    {/if}
  </span>
  <span class="text">
    <span class="title">{label ?? card.title}</span>
    {#if card.subtitle && !label}<span class="sub">{card.subtitle}</span>{/if}
  </span>
</button>

<style>
  .card {
    flex: none;
    width: 12rem;
    display: grid;
    gap: 0.75rem;
    text-align: left;
    border-radius: var(--radius);
  }
  .wide {
    width: 22.5rem;
  }
  /* The ring goes around the artwork only, not the text under it. */
  .card:focus {
    box-shadow: none;
  }
  .card:focus .art {
    box-shadow:
      0 0 0 0.25rem var(--bg),
      0 0 0 0.4375rem var(--accent),
      var(--shadow);
  }
  .art {
    position: relative;
    display: block;
    aspect-ratio: 2 / 3;
    border-radius: var(--radius);
    overflow: hidden;
    background: linear-gradient(160deg, #2b3040, #17191e);
  }
  .wide .art {
    aspect-ratio: 16 / 9;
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
    inset: 1rem;
    display: flex;
    align-items: flex-end;
    font-size: 1.375rem;
    font-weight: 700;
    line-height: 1.15;
    color: var(--text-dim);
  }
  .bar {
    position: absolute;
    left: 0.75rem;
    right: 0.75rem;
    bottom: 0.75rem;
    height: 0.3125rem;
    border-radius: 1rem;
    background: rgb(255 255 255 / 0.3);
    overflow: hidden;
  }
  .bar span {
    display: block;
    height: 100%;
    background: var(--accent);
  }
  .seen {
    position: absolute;
    top: 0.625rem;
    right: 0.625rem;
    width: 1.75rem;
    height: 1.75rem;
    border-radius: 50%;
    display: grid;
    place-items: center;
    background: var(--accent);
    color: var(--accent-ink);
  }
  .text {
    display: grid;
    gap: 0.125rem;
    padding: 0 0.25rem;
    min-width: 0;
  }
  .title,
  .sub {
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .title {
    font-size: 1.25rem;
    font-weight: 600;
  }
  .sub {
    font-size: 1.125rem;
    color: var(--text-dim);
  }
</style>
