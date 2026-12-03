<script lang="ts">
  import { api, type SystemInfo } from '../lib/api';
  import { focusInitial } from '../lib/nav';
  import { attempt, loadCatalog, loadState, saveSettings, ui } from '../lib/store.svelte';
  import Icon from './Icon.svelte';
  import Keyboard from './Keyboard.svelte';
  import Wifi from './Wifi.svelte';

  let step = $state(0);
  let sys = $state<SystemInfo | null>(null);
  let name = $state(ui.state?.settings.tvName ?? 'Living Room');
  let typing = $state(false);
  let picked = $state<string[]>(['jellyfin', 'youtube', 'local-files']);

  const languages = [
    { id: 'en-US', label: 'English (US)' },
    { id: 'en-GB', label: 'English (UK)' },
    { id: 'es', label: 'Español' },
    { id: 'fr', label: 'Français' },
    { id: 'de', label: 'Deutsch' },
  ];
  const names = ['Living Room', 'Bedroom', 'Basement', 'Office', 'Kitchen'];
  const pickable = $derived(ui.apps.filter((a) => a.available));

  $effect(() => {
    api.system().then((v) => (sys = v));
  });

  function next() {
    step++;
    typing = false;
    setTimeout(() => focusInitial(), 30);
  }

  $effect(() => {
    // Skip the network step when we're already online.
    if (step === 1 && sys?.addresses?.length) {
      const t = setTimeout(next, 1400);
      return () => clearTimeout(t);
    }
  });

  async function finish() {
    await saveSettings({ tvName: name, installed: picked, setupDone: true });
    await attempt(Promise.all([loadState(), loadCatalog()]));
    setTimeout(() => focusInitial(), 50);
  }

  function toggle(id: string) {
    picked = picked.includes(id) ? picked.filter((x) => x !== id) : [...picked, id];
  }
</script>

<div class="setup">
  <p class="brand">Hearth</p>

  {#if step === 0}
    <h1>Choose your language</h1>
    <div class="col">
      {#each languages as l, i}
        <button class="opt focusable" data-nav data-nav-default={i === 0 ? '' : undefined} onclick={() => { saveSettings({ language: l.id }); next(); }}>
          {l.label}
          {#if i > 1}<span class="dim soon">translation coming</span>{/if}
        </button>
      {/each}
    </div>
  {:else if step === 1}
    <h1>Network</h1>
    {#if sys?.addresses?.length}
      <p class="ok"><Icon name="check" size="2rem" /> Connected · {sys.addresses[0]}</p>
    {:else if sys}
      <p class="lead dim">Pick your Wi-Fi network, or plug in an Ethernet cable.</p>
      <div class="wifi"><Wifi onconnected={next} /></div>
      <button class="opt focusable skip" data-nav onclick={next}>Skip for now</button>
    {:else}
      <p class="lead dim">Checking…</p>
    {/if}
  {:else if step === 2}
    <h1>Name this TV</h1>
    <p class="lead dim">This is the name phones see when casting.</p>
    {#if typing}
      <div class="field">{name}<span class="caret"></span></div>
      <Keyboard bind:value={name} onenter={next} />
    {:else}
      <div class="chips" data-nav-row>
        {#each names as n, i}
          <button class="chip focusable" class:active={name === n} data-nav data-nav-default={i === 0 ? '' : undefined} onclick={() => { name = n; next(); }}>{n}</button>
        {/each}
        <button class="chip focusable" data-nav onclick={() => { typing = true; name = ''; setTimeout(() => focusInitial(), 30); }}>Type a name…</button>
      </div>
    {/if}
  {:else}
    <h1>Pick your apps</h1>
    <p class="lead dim">You can change these any time from the Store.</p>
    <div class="grid">
      {#each pickable as a (a.id)}
        <button class="pick focusable lift" class:on={picked.includes(a.id)} data-nav style="--c: {a.color}; --ink: {a.ink}" onclick={() => toggle(a.id)}>
          <span class="nm">{a.name}</span>
          <span class="box">{#if picked.includes(a.id)}<Icon name="check" size="1.25rem" />{/if}</span>
        </button>
      {/each}
    </div>
    <button class="pill primary focusable done" data-nav data-nav-default onclick={finish}>Done · {picked.length} apps</button>
  {/if}

  <div class="dots">
    {#each [0, 1, 2, 3] as i}<span class:cur={i === step}></span>{/each}
  </div>
</div>

<style>
  .setup {
    position: absolute;
    inset: 0;
    display: flex;
    flex-direction: column;
    align-items: center;
    padding: calc(var(--safe-y) + 2rem) var(--safe-x);
    gap: 1rem;
    overflow-y: auto;
    scrollbar-width: none;
  }
  .brand {
    margin: 0 0 2rem;
    font-size: 1.5rem;
    font-weight: 700;
    letter-spacing: 0.02em;
    color: var(--text-dim);
  }
  h1 {
    margin: 0;
    font-size: 3rem;
    font-weight: 700;
    letter-spacing: -0.02em;
  }
  .lead {
    font-size: 1.5rem;
    margin: 0 0 2rem;
    text-align: center;
    max-width: 50rem;
  }
  .col {
    display: grid;
    gap: 0.5rem;
    width: 32rem;
    margin-top: 2rem;
  }
  .opt {
    display: flex;
    justify-content: space-between;
    align-items: center;
    font-size: 1.75rem;
    font-weight: 500;
    padding: 1.25rem 1.75rem;
    border-radius: var(--radius);
    background: var(--surface);
    text-align: left;
  }
  .opt:focus {
    background: var(--text);
    color: var(--bg);
  }
.wifi {
    width: 48rem;
    max-height: 30rem;
    overflow-y: auto;
    scrollbar-width: none;
    display: grid;
    gap: 0.25rem;
  }
  .skip {
    margin-top: 1rem;
    font-size: 1.375rem;
  }
  .soon {
    font-size: 1rem;
  }
  .ok {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    font-size: 1.75rem;
    color: #3ddc84;
    margin-top: 3rem;
  }
  .chips {
    display: flex;
    gap: 1rem;
    flex-wrap: wrap;
    justify-content: center;
  }
  .chip {
    font-size: 1.5rem;
    font-weight: 600;
    padding: 1rem 1.75rem;
    border-radius: 999px;
    background: var(--surface);
  }
  .chip:focus {
    background: var(--text);
    color: var(--bg);
  }
  .field {
    font-size: 2rem;
    min-width: 32rem;
    padding: 1rem 1.5rem;
    border-radius: var(--radius);
    background: var(--surface);
    margin-bottom: 1rem;
  }
  .caret {
    display: inline-block;
    width: 0.15rem;
    height: 2rem;
    background: var(--accent);
    vertical-align: middle;
    margin-left: 0.15rem;
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(5, 16rem);
    gap: 1.25rem;
  }
  .pick {
    position: relative;
    height: 7.5rem;
    border-radius: var(--radius);
    background: var(--c);
    color: var(--ink);
    display: grid;
    place-items: center;
    opacity: 0.55;
    border: 1px solid rgb(255 255 255 / 0.06);
  }
  .pick.on {
    opacity: 1;
  }
  .nm {
    font-size: 1.5rem;
    font-weight: 800;
  }
  .box {
    position: absolute;
    top: 0.75rem;
    right: 0.75rem;
    width: 2rem;
    height: 2rem;
    border-radius: 0.5rem;
    border: 0.15rem solid currentColor;
    display: grid;
    place-items: center;
  }
  .on .box {
    background: var(--accent);
    border-color: var(--accent);
    color: var(--accent-ink);
  }
  .done {
    margin-top: 2rem;
  }
  .dots {
    margin-top: auto;
    display: flex;
    gap: 0.75rem;
    padding-top: 2rem;
  }
  .dots span {
    width: 0.75rem;
    height: 0.75rem;
    border-radius: 50%;
    background: var(--line);
  }
  .dots .cur {
    background: var(--text);
  }
</style>
