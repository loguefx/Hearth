<script lang="ts">
  // Shown once after Hearth updated itself (with the release's notes), after an update
  // that didn't start and was undone, or after an overnight system update.
  import { api, type UpdateNews } from '../lib/api';
  import { focusInitial, onBack } from '../lib/nav';

  let { news, ondone }: { news: UpdateNews; ondone: () => void } = $props();
  const app = $derived(news.app);
  function close() {
    api.newsSeen().catch(() => {});
    ondone();
  }
  $effect(() => {
    setTimeout(() => focusInitial('wn-ok'), 0);
    return onBack(() => (close(), true));
  });
  const lines = $derived(
    (app?.notes ?? '')
      .split('\n')
      .map((l) => l.replace(/^\s*[-*•]\s*/, '').trim())
      .filter(Boolean)
      .slice(0, 8),
  );
</script>

<div class="scrim" data-nav-scope>
  <div class="card" role="dialog" aria-label="What's new">
    {#if app?.rolledBack}
      <h1>An update didn't start</h1>
      <p class="dim">Hearth {app.from} couldn't start, so this TV went back to {app.version}. Nothing was lost; Hearth tries again when a fixed version is out.</p>
    {:else if app}
      <p class="eyebrow">Updated</p>
      <h1>What's new in Hearth {app.version}</h1>
      {#if lines.length}
        <ul>
          {#each lines as l}<li>{l}</li>{/each}
        </ul>
      {:else}
        <p class="dim">Fixes and improvements.</p>
      {/if}
    {/if}
    {#if news.system}
      <p class="dim sys">{app ? 'Also: ' : ''}The system (browser, drivers, security fixes) was updated overnight on {new Date(news.system).toLocaleDateString()}.</p>
    {/if}
    <button class="pill primary focusable" data-nav data-nav-id="wn-ok" onclick={close}>OK</button>
  </div>
</div>

<style>
  .scrim {
    position: fixed;
    inset: 0;
    z-index: 860;
    display: grid;
    place-items: center;
    background: rgb(0 0 0 / 0.6);
  }
  .card {
    width: 52rem;
    max-width: 80vw;
    padding: 3rem 3.5rem;
    border-radius: calc(var(--radius) * 1.5);
    background: var(--surface-raised);
    box-shadow: var(--shadow);
  }
  .eyebrow {
    margin: 0;
    color: var(--accent);
    font-size: 1.25rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.08em;
  }
  h1 {
    margin: 0.5rem 0 1.5rem;
    font-size: 2.5rem;
  }
  ul {
    margin: 0 0 2rem;
    padding-left: 1.5rem;
    font-size: 1.5rem;
    line-height: 1.5;
  }
  .dim {
    color: var(--text-dim);
    font-size: 1.5rem;
    line-height: 1.45;
  }
  .sys {
    margin-bottom: 2rem;
  }
  .pill {
    margin-top: 0.5rem;
  }
</style>
