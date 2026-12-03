<script lang="ts">
  import { api, type FileEntry } from '../lib/api';
  import { focusInitial } from '../lib/nav';
  import { attempt, go, ui } from '../lib/store.svelte';
  import Icon from './Icon.svelte';

  let { path = '' }: { path?: string } = $props();
  let entries = $state<FileEntry[]>([]);
  let loaded = $state(false);

  $effect(() => {
    loaded = false;
    api.files(path).then((r) => {
      entries = r.entries ?? [];
      loaded = true;
      setTimeout(() => focusInitial(ui.focusId), 0);
    }).catch((e) => {
      entries = [];
      loaded = true;
      attempt(Promise.reject(e), "Couldn't open folder");
    });
  });

  const crumbs = $derived(path ? path.split('/').filter(Boolean).slice(-3) : []);

  function size(n?: number) {
    if (!n) return '';
    return n > 1e9 ? (n / 1e9).toFixed(1) + ' GB' : Math.round(n / 1e6) + ' MB';
  }

  async function open(e: FileEntry) {
    if (e.dir) return go({ name: 'files', path: e.path });
    await attempt(api.playFile(e.path), "Couldn't play that file");
  }
</script>

<div class="page">
  <h1 class="screen-title">Local Files</h1>
  <p class="crumbs dim">{path ? '… / ' + crumbs.join(' / ') : 'Folders and USB drives'}</p>

  <div class="list">
    {#if loaded && entries.length === 0}
      <div class="empty dim">
        <Icon name="usb" size="3rem" />
        <p>{path ? 'No videos in this folder.' : 'Plug in a USB drive, or add videos to your Videos folder.'}</p>
      </div>
    {/if}
    {#each entries as e, i (e.path)}
      <button class="item focusable" data-nav data-nav-id={'f-' + e.path} data-nav-default={i === 0 ? '' : undefined} onclick={() => open(e)}>
        <span class="ic"><Icon name={e.dir ? (e.name.startsWith('USB') ? 'usb' : 'folder') : 'film'} size="1.75rem" /></span>
        <span class="name">{e.name}</span>
        <span class="dim">{e.dir ? '' : size(e.size)}</span>
        {#if e.dir}<span class="dim chev">›</span>{:else}<span class="play"><Icon name="play" size="1.25rem" /></span>{/if}
      </button>
    {/each}
  </div>
</div>

<style>
  .page {
    position: absolute;
    inset: 0;
    padding: var(--safe-y) var(--safe-x) 0;
    display: flex;
    flex-direction: column;
  }
  .crumbs {
    font-size: 1.375rem;
    margin: 0.5rem 0 2rem;
  }
  .list {
    flex: 1;
    overflow-y: auto;
    scrollbar-width: none;
    display: grid;
    align-content: start;
    gap: 0.5rem;
    max-width: 90rem;
    padding: 0.5rem 0.5rem 4rem;
    margin: -0.5rem;
  }
  .item {
    display: flex;
    align-items: center;
    gap: 1.25rem;
    padding: 1.125rem 1.5rem;
    border-radius: 0.875rem;
    background: var(--surface);
    font-size: 1.5rem;
    text-align: left;
    scroll-margin: 2rem;
  }
  .item:focus {
    background: var(--surface-raised);
  }
  .ic {
    color: var(--text-dim);
    display: grid;
  }
  .name {
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .chev {
    font-size: 1.75rem;
  }
  .play {
    opacity: 0;
    display: grid;
  }
  .item:focus .play {
    opacity: 1;
    color: var(--accent);
  }
  .empty {
    display: grid;
    justify-items: center;
    gap: 1rem;
    padding: 6rem 0;
    font-size: 1.5rem;
  }
</style>
