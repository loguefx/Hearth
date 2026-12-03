<script lang="ts">
  // Every movie or show in one Jellyfin library, A–Z, loading more as you scroll down.
  import { api, type JfCard as Card } from '../lib/api';
  import { focusInitial } from '../lib/nav';
  import { attempt, go, ui } from '../lib/store.svelte';
  import JfCard from './JfCard.svelte';

  let { id, title }: { id: string; title: string } = $props();
  let items = $state<Card[]>([]);
  let total = $state(-1);
  let loading = false;

  async function more() {
    if (loading || (total >= 0 && items.length >= total)) return;
    loading = true;
    const r = await attempt(api.jfLibrary(id, items.length), "Couldn't load this library");
    loading = false;
    if (!r) return;
    const first = !items.length;
    items = [...items, ...r.items];
    total = r.total;
    if (first) setTimeout(() => focusInitial(ui.focusId), 30);
  }
  more();

  function focused(i: number) {
    // Load the next page while there are still two rows to go.
    if (i >= items.length - 16) more();
  }
  function open(c: Card) {
    go({ name: 'jf-item', id: c.id });
  }
</script>

<div class="page">
  <header>
    <h1 class="screen-title">{title}</h1>
    {#if total >= 0}<span class="dim count">{total} {total === 1 ? 'title' : 'titles'}</span>{/if}
  </header>
  {#if total === 0}
    <p class="dim empty">Nothing here yet.</p>
  {/if}
  <div class="grid">
    {#each items as c, i (c.id)}
      <JfCard card={c} first={i === 0} onclick={() => open(c)} onfocus={() => focused(i)} />
    {/each}
  </div>
</div>

<style>
  .page {
    position: absolute;
    inset: 0;
    overflow-y: auto;
    scrollbar-width: none;
    padding: var(--safe-y) var(--safe-x);
  }
  header {
    display: flex;
    align-items: baseline;
    gap: 1.25rem;
    margin-bottom: 2rem;
  }
  .count {
    font-size: 1.375rem;
  }
  .empty {
    font-size: 1.5rem;
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, 12rem);
    gap: 2.25rem var(--gap);
    justify-content: space-between;
    padding: 0.75rem 0;
  }
</style>
