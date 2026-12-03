<script lang="ts">
  import { go, ui } from '../lib/store.svelte';
  import AppTile from './AppTile.svelte';
  import Icon from './Icon.svelte';

  let { tab = 'all' }: { tab?: string } = $props();
  // svelte-ignore state_referenced_locally
  let current = $state(tab);

  const tabs = [
    { id: 'all', label: 'All' },
    { id: 'streaming', label: 'Streaming' },
    { id: 'live', label: 'Live TV' },
    { id: 'media', label: 'Your media' },
    { id: 'music', label: 'Music' },
    { id: 'games', label: 'Games' },
  ];
  const sections = $derived(
    (current === 'all' ? tabs.slice(1) : tabs.filter((t) => t.id === current))
      .map((t) => ({ ...t, apps: ui.apps.filter((a) => a.category === t.id) }))
      .filter((s) => s.apps.length),
  );
</script>

<div class="page">
  <header class="head" data-nav-row>
    <h1 class="screen-title">Store</h1>
    <span class="spacer"></span>
    <button class="pill focusable" data-nav data-nav-id="store-search" onclick={() => go({ name: 'search' })}>
      <Icon name="search" size="1.25rem" /> Search
    </button>
    <button class="pill focusable" data-nav data-nav-id="store-sources" onclick={() => go({ name: 'sources' })}>Sources</button>
  </header>

  <nav class="tabs" data-nav-row>
    {#each tabs as t}
      <button
        class="chip focusable"
        class:active={current === t.id}
        data-nav
        data-nav-id={'tab-' + t.id}
        data-nav-default={current === t.id ? '' : undefined}
        onclick={() => (current = t.id)}
        onfocus={() => (current = t.id)}>{t.label}</button
      >
    {/each}
  </nav>

  <div class="scroll">
    {#each sections as s (s.id)}
      <section>
        <h2 class="row-title">{s.label}</h2>
        <div class="grid">
          {#each s.apps as a (a.id)}
            <div class="cell">
              <AppTile
                app={a}
                small
                navId={'store-' + a.id}
                status={a.installed ? '✓ Installed' : a.builtin ? 'Built in' : !a.available ? 'Coming soon' : 'Get'}
                onclick={() => go({ name: 'app', id: a.id })}
              />
            </div>
          {/each}
        </div>
      </section>
    {/each}
  </div>
</div>

<style>
  .page {
    position: absolute;
    inset: 0;
    display: flex;
    flex-direction: column;
    padding: var(--safe-y) 0 0;
  }
  .head {
    display: flex;
    align-items: center;
    gap: 1rem;
    padding: 0 var(--safe-x);
  }
  .spacer {
    flex: 1;
  }
  .tabs {
    display: flex;
    gap: 0.75rem;
    padding: 2rem var(--safe-x) 1rem;
  }
  .chip {
    height: 3.25rem;
    padding: 0 1.5rem;
    border-radius: 999px;
    font-size: 1.375rem;
    font-weight: 600;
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
  .scroll {
    flex: 1;
    overflow-y: auto;
    scrollbar-width: none;
    padding: 1.5rem var(--safe-x) 6rem;
  }
  section {
    margin-bottom: var(--row-gap);
  }
  .row-title {
    margin-bottom: 1.25rem;
  }
  .grid {
    display: flex;
    flex-wrap: wrap;
    gap: 3.5rem var(--gap);
  }
  .cell {
    scroll-margin: 6rem 0 8rem;
  }
</style>
