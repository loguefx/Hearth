<script lang="ts">
  import { api } from '../lib/api';
  import { attempt, loadCatalog, saveSettings, toast, ui } from '../lib/store.svelte';
  import Icon from './Icon.svelte';

  const sources = $derived(ui.state?.settings.sources ?? []);

  function add() {
    ui.prompt = {
      title: 'Add a store source',
      value: 'http://',
      hint: 'A link to a catalog.json file, e.g. on your homelab server.',
      done: async (v) => {
        v = v.trim();
        if (!/^https?:\/\/.+/.test(v)) return toast('That needs to be an http(s) link');
        await saveSettings({ sources: [...sources, v] });
        toast('Source added', 'Its apps will appear in the Store shortly.');
      },
    };
  }

  async function remove(src: string) {
    await saveSettings({ sources: sources.filter((s) => s !== src) });
  }

  async function refresh() {
    await attempt(api.refreshCatalog());
    await loadCatalog();
    toast('Store refreshed');
  }
</script>

<div class="page">
  <h1 class="screen-title">Sources</h1>
  <p class="dim lead">Where the Store gets its apps. A source is a single JSON file, so making your own store is easy.</p>

  <ul>
    <li class="row">
      <span class="check"><Icon name="check" size="1.5rem" /></span>
      <span class="name">Hearth official</span>
      <span class="dim">built in</span>
    </li>
    {#each sources as src}
      <li>
        <button class="row focusable" data-nav data-nav-id={'src-' + src} onclick={() => (ui.menu = { title: src, items: [{ label: 'Remove source', danger: true, run: () => remove(src) }] })}>
          <span class="check"><Icon name={ui.sourceErrors[src] ? 'external' : 'check'} size="1.5rem" /></span>
          <span class="name">{src}</span>
          <span class="dim">{ui.sourceErrors[src] ? 'Error: ' + ui.sourceErrors[src] : 'OK'}</span>
        </button>
      </li>
    {/each}
  </ul>

  <div class="actions" data-nav-row>
    <button class="pill primary focusable" data-nav data-nav-default data-nav-id="src-add" onclick={add}><Icon name="plus" size="1.25rem" /> Add source</button>
    <button class="pill focusable" data-nav data-nav-id="src-refresh" onclick={refresh}>Refresh</button>
  </div>
</div>

<style>
  .page {
    position: absolute;
    inset: 0;
    padding: var(--safe-y) var(--safe-x);
    max-width: 90rem;
  }
  .lead {
    font-size: 1.5rem;
    margin: 0.75rem 0 2.5rem;
  }
  ul {
    list-style: none;
    margin: 0 0 2rem;
    padding: 0;
    display: grid;
    gap: 0.5rem;
  }
  .row {
    width: 100%;
    display: flex;
    align-items: center;
    gap: 1.25rem;
    padding: 1.25rem 1.5rem;
    border-radius: var(--radius);
    background: var(--surface);
    font-size: 1.5rem;
    text-align: left;
  }
  .row:focus {
    background: var(--surface-raised);
  }
  .check {
    color: var(--accent);
    display: grid;
  }
  .name {
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .actions {
    display: flex;
    gap: 1rem;
  }
</style>
