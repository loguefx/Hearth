<script lang="ts">
  import { api } from '../lib/api';
  import { attempt, appById, canSignOut, goBack, loadCatalog, openApp, signOutApp, toast } from '../lib/store.svelte';
  import { focusInitial } from '../lib/nav';
  import Icon from './Icon.svelte';

  let { id }: { id: string } = $props();
  const app = $derived(appById(id));
  let busy = $state(false);
  let progress = $state(0);

  const kindLabel: Record<string, string> = {
    native: 'Native',
    web: 'Web app',
    leanback: 'Leanback',
    custom: 'Custom',
  };

  async function get() {
    if (!app || busy) return;
    busy = true;
    if (app.flatpak) {
      // A real download (minutes): Hearth tells us when it's ready; meanwhile the page says so.
      const r = await attempt(api.install(app.id), `Couldn't install ${app.name}`);
      await loadCatalog();
      busy = false;
      if (r?.state === 'downloading') toast(`Downloading ${app.name}`, `${app.size ?? ''} · it appears on Home when it's ready.`);
      else if (r) toast(`${app.name} added to Home`);
      setTimeout(() => focusInitial(r?.state === 'downloading' ? 'app-back' : 'app-open'), 0);
      return;
    }
    // Web apps install instantly; the bar is just honest feedback that something happened.
    for (progress = 0; progress < 100; progress += 20) await new Promise((r) => setTimeout(r, 60));
    await attempt(api.install(app.id), `Couldn't add ${app.name}`);
    await loadCatalog();
    busy = false;
    toast(`${app.name} added to Home`);
    setTimeout(() => focusInitial('app-open'), 0);
  }

  async function remove() {
    if (!app) return;
    await attempt(api.uninstall(app.id));
    await loadCatalog();
    setTimeout(() => focusInitial('app-get'), 0);
  }
</script>

{#if app}
  <div class="page">
    <button class="crumb focusable" data-nav data-nav-id="app-back" onclick={goBack}>
      <Icon name="back" size="1.25rem" /> Store
    </button>

    <div class="top">
      <div class="art" style="--c: {app.color}; --ink: {app.ink}">{app.name}</div>
      <div class="info">
        <h1 class="screen-title">{app.name}</h1>
        <p class="kind dim">{app.category === 'live' ? 'Live TV' : app.category[0].toUpperCase() + app.category.slice(1)} · {kindLabel[app.kind] ?? app.kind}{app.source !== 'official' ? ' · ' + app.source : ''}</p>
        <p class="desc">{app.description}</p>
        <div class="actions" data-nav-row>
          {#if busy && !app.flatpak}
            <div class="progress"><span style="width: {progress}%"></span></div>
          {:else if app.downloading}
            <div class="downloading" role="status"><span class="spin"></span> Downloading… it appears on Home when it's ready.</div>
          {:else if app.installed || app.builtin}
            <button class="pill primary focusable" data-nav data-nav-default data-nav-id="app-open" onclick={() => openApp(app)}>
              <Icon name="play" size="1.25rem" /> Open
            </button>
            {#if canSignOut(app)}
              <button class="pill focusable" data-nav data-nav-id="app-signout" onclick={() => signOutApp(app)}>Sign out</button>
            {/if}
            {#if app.installed}
              <button class="pill focusable" data-nav data-nav-id="app-remove" onclick={remove}>Remove from Home</button>
            {:else}
              <button class="pill focusable" data-nav data-nav-id="app-get" onclick={get}>Add to Home</button>
            {/if}
          {:else if !app.available}
            <button class="pill focusable" data-nav data-nav-default data-nav-id="app-get" onclick={() => toast(`${app.name} isn't available here`, app.note)}>{app.note === 'Not available on this device' ? 'Not on this device' : 'Coming soon'}</button>
          {:else}
            <button class="pill primary focusable" data-nav data-nav-default data-nav-id="app-get" onclick={get}>Get</button>
          {/if}
        </div>
      </div>
    </div>

    <section class="expect">
      <h2 class="row-title">What to expect on this device</h2>
      <dl>
        <dt>Max quality</dt>
        <dd>{app.maxQuality}</dd>
        <dt>Remote</dt>
        <dd>{app.remote}</dd>
        <dt>Casting</dt>
        <dd>{app.casting}</dd>
        <dt>Continue watching</dt>
        <dd>
          {#if app.id === 'jellyfin'}Exact episode and second, from your server
          {:else if app.id === 'local-files'}Exact file and second
          {:else if app.live}Reopens the channel you were on
          {:else}Reopens {app.name} at the episode you were watching
          {/if}
        </dd>
        <dt>Size</dt>
        <dd>{app.size}</dd>
      </dl>
    </section>
  </div>
{/if}

<style>
  .downloading {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    font-size: 1.25rem;
    opacity: 0.85;
  }
  .spin {
    width: 1.25rem;
    height: 1.25rem;
    border-radius: 50%;
    border: 0.2rem solid rgb(255 255 255 / 0.25);
    border-top-color: #fff;
    animation: spin 0.9s linear infinite;
  }
  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }
  .page {
    position: absolute;
    inset: 0;
    padding: var(--safe-y) var(--safe-x);
    overflow-y: auto;
    scrollbar-width: none;
  }
  .crumb {
    display: inline-flex;
    align-items: center;
    gap: 0.5rem;
    font-size: 1.375rem;
    color: var(--text-dim);
    height: 3rem;
    padding: 0 1rem 0 0.5rem;
    border-radius: 999px;
  }
  .crumb:focus {
    color: var(--bg);
    background: var(--text);
  }
  .top {
    display: flex;
    gap: 3rem;
    margin-top: 2rem;
    align-items: flex-start;
  }
  .art {
    flex: none;
    width: 26rem;
    height: 14.625rem;
    border-radius: var(--radius);
    background:
      radial-gradient(120% 90% at 20% 0%, rgb(255 255 255 / 0.1), transparent 60%),
      var(--c);
    color: var(--ink);
    display: grid;
    place-items: center;
    font-size: 2.75rem;
    font-weight: 800;
    letter-spacing: -0.02em;
    border: 1px solid rgb(255 255 255 / 0.06);
  }
  .info {
    max-width: 52rem;
  }
  .kind {
    font-size: 1.375rem;
    margin: 0.5rem 0 1rem;
  }
  .desc {
    font-size: 1.5rem;
    line-height: 1.4;
    margin: 0 0 2rem;
  }
  .actions {
    display: flex;
    gap: 1rem;
  }
  .progress {
    width: 16rem;
    height: 3.5rem;
    border-radius: 999px;
    background: var(--surface-raised);
    overflow: hidden;
  }
  .progress span {
    display: block;
    height: 100%;
    background: var(--accent);
    transition: width 60ms linear;
  }
  .expect {
    margin-top: 4rem;
    max-width: 70rem;
    padding: 2rem 2.5rem;
    border-radius: var(--radius);
    background: var(--surface);
  }
  dl {
    display: grid;
    grid-template-columns: 16rem 1fr;
    gap: 1rem 2rem;
    margin: 0;
    font-size: 1.375rem;
  }
  dt {
    color: var(--text-dim);
  }
  dd {
    margin: 0;
  }
</style>
