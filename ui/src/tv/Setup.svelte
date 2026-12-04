<script lang="ts">
  // First-boot setup: quick screens (network, a remote, name, time zone, apps).
  import { api, type BtDevice, type BtStatus, type SystemInfo, type WifiStatus } from '../lib/api';
  import { focusInitial, onBack } from '../lib/nav';
  import { attempt, loadCatalog, loadState, saveSettings, toast, ui } from '../lib/store.svelte';
  import { pickZone, setZone, timeIn, usCanada, type TZInfo } from '../lib/timezone';
  import Icon from './Icon.svelte';
  import Keyboard from './Keyboard.svelte';
  import Wifi from './Wifi.svelte';
  import SetupByPhone from './SetupByPhone.svelte';

  // First a choice: set up from a phone (recommended) or with the remote.
  let mode = $state<'choose' | 'phone' | 'remote'>('choose');

  const STEPS = 5;
  let step = $state(0);
  let sys = $state<SystemInfo | null>(null);
  let net = $state<WifiStatus | null>(null);
  let tz = $state<TZInfo | null>(null);
  let name = $state(ui.state?.settings.tvName ?? 'Living Room');
  let typing = $state(false);
  let picked = $state<string[]>(['jellyfin', 'youtube', 'local-files']);
  let now = $state(new Date());

  const names = ['Living Room', 'Bedroom', 'Basement', 'Office', 'Kitchen'];
  const pickable = $derived(ui.apps.filter((a) => a.available));
  const online = $derived(!!sys?.addresses?.length);
  // The common zones, plus the current one if it's somewhere else (e.g. set by a phone).
  const zoneChoices = $derived.by(() => {
    const list = usCanada.slice(0, 7);
    if (tz && tz.zone.includes('/') && !tz.zone.startsWith('Etc/') && !list.some(([, z]) => z === tz!.zone)) list.unshift([tz.zone.split('/').pop()!.replaceAll('_', ' '), tz.zone]);
    return list;
  });

  api.system().then((v) => (sys = v));
  api.wifi(false).then((r) => (net = r.status)).catch(() => {});
  api.timezone().then((v) => (tz = v)).catch(() => {});

  $effect(() => {
    const t = setInterval(() => (now = new Date()), 15000);
    return () => clearInterval(t);
  });

  // Back while typing a name: return to the name suggestions.
  $effect(() =>
    onBack(() => {
      if (!typing) return false;
      typing = false;
      setTimeout(() => focusInitial(), 30);
      return true;
    }),
  );

  // Step 1, a remote: Bluetooth remotes, air mice and controllers nearby, or an IR remote.
  let bt = $state<BtStatus | null>(null);
  let irReceivers = $state(0);
  let pairing = $state('');
  const remotes = $derived((bt?.devices ?? []).filter((d) => !d.paired && ['remote', 'keyboard', 'gamepad', 'other'].includes(d.kind) && d.name));
  const paired = $derived((bt?.devices ?? []).filter((d) => d.paired && ['remote', 'keyboard', 'gamepad'].includes(d.kind)));
  $effect(() => {
    if (step !== 1 || mode !== 'remote') return;
    let stop = false;
    (async () => {
      const [b, ir] = await Promise.all([api.bluetooth().catch(() => null), api.irState().catch(() => null)]);
      irReceivers = ir?.receivers.length ?? 0;
      if (!b?.available && !irReceivers) return next(); // nothing to pair with
      bt = b;
      if (b?.available) {
        if (!b.powered) bt = await api.btAction('power', '', true).catch(() => b);
        bt = await api.btAction('scan', '', false).catch(() => bt);
      }
      while (!stop) {
        await new Promise((r) => setTimeout(r, 2000));
        if (!stop && bt?.available) bt = await api.bluetooth().catch(() => bt);
      }
    })();
    return () => (stop = true);
  });
  async function pairRemote(d: BtDevice) {
    pairing = d.address;
    const r = await attempt(api.btAction('pair', d.address, false), `Couldn't pair ${d.name}`);
    pairing = '';
    if (r) {
      bt = r;
      toast(`${d.name} is ready`, 'Try its arrows.', '✓');
    }
  }

  function next() {
    step++;
    typing = false;
    // The time zone follows the PC in dev mode: nothing to ask.
    if (step === 3 && tz && !tz.canChange) step++;
    setTimeout(() => focusInitial(), 30);
  }

  $effect(() => {
    // Already online (Ethernet, or Wi-Fi set up before): say so briefly and move on.
    if (mode === 'remote' && step === 0 && online) {
      const t = setTimeout(next, 1600);
      return () => clearTimeout(t);
    }
  });

  async function chooseZone(z: string) {
    if (tz?.zone === z || (await setZone(z))) next();
  }

  function otherZone() {
    if (tz) pickZone(tz, () => next(), false);
  }

  async function finish() {
    await saveSettings({ tvName: name.trim() || 'Hearth', installed: picked, setupDone: true });
    await attempt(Promise.all([loadState(), loadCatalog()]));
    setTimeout(() => focusInitial(), 50);
  }

  function toggle(id: string) {
    picked = picked.includes(id) ? picked.filter((x) => x !== id) : [...picked, id];
  }
</script>

<div class="setup">
  <p class="brand">Hearth</p>

  <section class="body">
  {#if mode === 'choose'}
    <h1>Welcome to Hearth</h1>
    <p class="lead dim">Let's get your TV ready. It takes about a minute.</p>
    <div class="choices" data-nav-row>
      <button class="choice focusable" data-nav data-nav-default onclick={() => (mode = 'phone')}>
        <Icon name="phone" size="2.5rem" />
        <span class="ct">Set up with your phone</span>
        <span class="cd dim">Recommended: type passwords on your phone</span>
      </button>
      <button class="choice focusable" data-nav onclick={() => { mode = 'remote'; setTimeout(() => focusInitial(), 30); }}>
        <Icon name="tv" size="2.5rem" />
        <span class="ct">Use the remote</span>
        <span class="cd dim">Everything on the TV screen</span>
      </button>
    </div>
  {:else if mode === 'phone'}
    <SetupByPhone onremote={() => { mode = 'remote'; setTimeout(() => focusInitial(), 30); }} />
  {:else if step === 0}
    {#if online}
      <h1>You're connected</h1>
      <p class="ok"><Icon name="check" size="2rem" /> {net?.connected ? `Wi-Fi · ${net.connected}` : net?.ethernet ? 'Ethernet' : 'Online'}</p>
    {:else if sys}
      <h1>Connect to the internet</h1>
      <p class="lead dim">Pick your Wi-Fi network, or plug in an Ethernet cable.</p>
      <div class="wifi"><Wifi onconnected={() => api.system().then((v) => (sys = v))} /></div>
      <button class="opt focusable skip" data-nav onclick={next}>Skip for now</button>
    {:else}
      <h1>Connect to the internet</h1>
      <p class="lead dim">Checking…</p>
    {/if}
  {:else if step === 1}
    <h1>Pair a remote</h1>
    <p class="lead dim">Have a Bluetooth remote, air mouse or game controller? Put it in pairing mode now. Or keep using this remote.</p>
    <div class="remotes">
      {#each paired as d (d.address)}
        <p class="ok"><Icon name="check" size="1.5rem" /> {d.name}</p>
      {/each}
      {#each remotes as d (d.address)}
        <button class="chip focusable" data-nav disabled={!!pairing} onclick={() => pairRemote(d)}>{pairing === d.address ? 'Pairing…' : d.name}</button>
      {/each}
      {#if bt?.available && !remotes.length}<p class="dim">Looking for remotes…</p>{/if}
    </div>
    <div class="chips" data-nav-row>
      {#if irReceivers}<button class="chip focusable" data-nav onclick={() => (ui.irLearn = true)}>Set up an infrared remote</button>{/if}
      <button class="chip focusable" data-nav data-nav-default onclick={next}>{paired.length ? 'Next' : 'Skip'}</button>
    </div>
  {:else if step === 2}
    <h1>Name this TV</h1>
    <p class="lead dim">Phones see this name when they cast or pair.</p>
    {#if typing}
      <div class="field">{name}<span class="caret"></span></div>
      <Keyboard bind:value={name} onenter={next} autocap />
    {:else}
      <div class="chips" data-nav-row>
        {#each names as n, i}
          <button class="chip focusable" class:active={name === n} data-nav data-nav-default={i === 0 ? '' : undefined} onclick={() => { name = n; next(); }}>{n}</button>
        {/each}
        <button class="chip focusable" data-nav onclick={() => { typing = true; name = ''; setTimeout(() => focusInitial(), 30); }}>Type a name…</button>
      </div>
    {/if}
  {:else if step === 3}
    <h1>What time is it?</h1>
    <p class="lead dim">Pick the time that matches your clock.</p>
    <div class="times">
      {#each zoneChoices as [label, z], i}
        <button class="time focusable" data-nav data-nav-default={(tz?.zone === z || (i === 0 && !zoneChoices.some(([, x]) => x === tz?.zone))) ? '' : undefined} onclick={() => chooseZone(z)}>
          <span class="clock">{timeIn(z, now)}</span>
          <span class="zname">{label}</span>
        </button>
      {/each}
      <button class="time focusable other" data-nav onclick={otherZone}>
        <span class="zname">Somewhere else…</span>
      </button>
    </div>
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
  </section>

  <div class="dots" class:hidden={mode !== 'remote'}>
    {#each Array(STEPS) as _, i}<span class:cur={i === step}></span>{/each}
  </div>
</div>

<style>
  .remotes {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: 1rem;
    min-height: 4rem;
    margin: 1.5rem 0;
  }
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
  .body {
    flex: 1;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 1rem;
    /* Sit a little above the true middle: it reads as centred on a TV. */
    padding-bottom: 6vh;
  }
  .brand {
    margin: 0;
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
  .choices {
    display: flex;
    gap: 2rem;
  }
  .choice {
    width: 26rem;
    display: grid;
    justify-items: center;
    gap: 0.75rem;
    padding: 2.5rem 2rem;
    border-radius: 1.5rem;
    background: var(--surface);
  }
  .choice:focus {
    background: var(--text);
    color: var(--bg);
  }
  .choice:focus .dim {
    color: inherit;
    opacity: 0.7;
  }
  .ct {
    font-size: 1.75rem;
    font-weight: 700;
  }
  .cd {
    font-size: 1.25rem;
  }
  .hidden {
    visibility: hidden;
  }
  .lead {
    font-size: 1.5rem;
    margin: 0 0 2rem;
    text-align: center;
    max-width: 50rem;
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
  .times {
    display: grid;
    grid-template-columns: repeat(2, 26rem);
    gap: 1rem;
  }
  .time {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 1rem;
    padding: 1.25rem 1.75rem;
    border-radius: var(--radius);
    background: var(--surface);
    text-align: left;
  }
  .time:focus {
    background: var(--text);
    color: var(--bg);
  }
  .clock {
    font-size: 2rem;
    font-weight: 700;
    font-variant-numeric: tabular-nums;
  }
  .zname {
    font-size: 1.375rem;
    font-weight: 500;
    opacity: 0.75;
  }
  .other {
    justify-content: center;
    align-items: center;
  }
  .other .zname {
    opacity: 1;
  }
  .ok {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    font-size: 1.75rem;
    color: #3ddc84;
    margin: 0.5rem 0 0;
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
    border: 1px solid rgb(255 255 255 / 0.08);
  }
  /* Selected: an accent border drawn inside the tile (the focus ring stays outside). */
  .pick::after {
    content: '';
    position: absolute;
    inset: 0;
    border-radius: inherit;
    border: 0.1875rem solid transparent;
    transition: border-color var(--dur) var(--ease);
    pointer-events: none;
  }
  .pick.on::after {
    border-color: var(--accent);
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
    border-radius: 50%;
    border: 0.15rem solid rgb(255 255 255 / 0.55);
    background: rgb(0 0 0 / 0.25);
    display: grid;
    place-items: center;
  }
  .on .box {
    background: var(--accent);
    border-color: var(--accent);
    color: var(--accent-ink);
  }
  .done {
    margin-top: 2.5rem;
    font-size: 1.5rem;
    padding: 1rem 3rem;
  }
  .dots {
    display: flex;
    gap: 0.75rem;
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
