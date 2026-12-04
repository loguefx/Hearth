<script lang="ts">
  // The TV's side of "set up with your phone": the code to scan (and, with no network yet,
  // Hearth's own setup Wi-Fi to join first), then what the phone has done so far.
  import qrcode from 'qrcode-generator';
  import { api } from '../lib/api';
  import { focusInitial } from '../lib/nav';
  import { ui } from '../lib/store.svelte';
  import Icon from './Icon.svelte';

  let { onremote }: { onremote: () => void } = $props();

  type Start = { mode: 'lan' | 'hotspot' | 'joining' | 'none'; url?: string; ssid?: string; password?: string; wifiQR?: string; error?: string };
  let st = $state<Start | null>(null);
  const phone = $derived(ui.setupPhone);

  function qr(text: string) {
    const q = qrcode(0, 'M');
    q.addData(text);
    q.make();
    return q.createSvgTag({ cellSize: 6, margin: 2, scalable: true });
  }

  // Ask again every few seconds: the TV joining Wi-Fi turns the hotspot code into a home one.
  $effect(() => {
    const get = () => api.setupStart().then((v) => (st = v as Start)).catch(() => {});
    get();
    const t = setInterval(() => {
      if (!phone || st?.mode !== 'lan') get();
    }, 5000);
    setTimeout(() => focusInitial(), 50);
    return () => clearInterval(t);
  });

  const s = $derived(ui.state?.settings);
  const done = $derived([
    { label: 'Phone connected', ok: !!phone },
    { label: s && s.tvName ? `Name: ${s.tvName}` : 'Name', ok: !!phone && !!s?.tvName },
    { label: `Apps${s?.installed.length ? ` · ${s.installed.length}` : ''}`, ok: !!phone && (s?.installed.length ?? 0) > 0 },
    { label: ui.state?.jellyfin.connected ? `Jellyfin: ${ui.state.jellyfin.user}` : 'Jellyfin (optional)', ok: !!ui.state?.jellyfin.connected },
  ]);

  async function useRemote() {
    await api.setupStop().catch(() => {});
    onremote();
  }
</script>

<div class="phone">
  {#if phone}
    <h1>Setting up from {phone}</h1>
    <p class="lead dim">Carry on on your phone. This screen follows along.</p>
    <ul class="check">
      {#each done as d}<li class:ok={d.ok}><Icon name={d.ok ? 'check' : 'chevron'} size="1.5rem" /> {d.label}</li>{/each}
    </ul>
  {:else if st?.mode === 'hotspot'}
    <h1>Set up with your phone</h1>
    <div class="two">
      <div class="step">
        <div class="qr">{@html qr(st.wifiQR!)}</div>
        <p><b>1.</b> Scan to join the TV's Wi-Fi</p>
        <p class="dim small">{st.ssid} · password {st.password}</p>
      </div>
      <div class="step">
        <div class="qr">{@html qr(st.url!)}</div>
        <p><b>2.</b> Scan to start</p>
        <p class="dim small">Most phones open it by themselves once they've joined.</p>
      </div>
    </div>
  {:else if st?.mode === 'joining'}
    <h1>Joining your Wi-Fi…</h1>
    <p class="lead dim">Connect your phone to the same Wi-Fi. A new code appears here in a moment.</p>
  {:else if st?.mode === 'lan'}
    <h1>Set up with your phone</h1>
    <div class="one">
      <div class="qr big">{@html qr(st.url!)}</div>
      <div>
        <p class="lead">Scan with your phone's camera.</p>
        <p class="dim">Your phone needs to be on the same Wi-Fi as the TV. You'll type Wi-Fi and app passwords on the phone instead of with the remote.</p>
      </div>
    </div>
  {:else if st?.mode === 'none'}
    <h1>Set up with your phone</h1>
    <p class="lead dim">{st.error} Plug in an Ethernet cable, or use the remote.</p>
  {:else}
    <h1>Getting ready…</h1>
  {/if}
  <button class="pill focusable" data-nav data-nav-default onclick={useRemote}>Use the remote instead</button>
</div>

<style>
  .phone {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 2rem;
    text-align: center;
  }
  h1 {
    margin: 0;
    font-size: 3rem;
    font-weight: 700;
    letter-spacing: -0.02em;
  }
  .lead {
    font-size: 1.5rem;
    margin: 0;
  }
  p {
    margin: 0;
    font-size: 1.375rem;
  }
  .small {
    font-size: 1.125rem;
  }
  .two {
    display: flex;
    gap: 5rem;
  }
  .step {
    display: grid;
    justify-items: center;
    gap: 0.75rem;
  }
  .one {
    display: flex;
    align-items: center;
    gap: 3rem;
    text-align: left;
    max-width: 62rem;
  }
  .one p + p {
    margin-top: 0.75rem;
  }
  .qr {
    width: 16rem;
    padding: 0.75rem;
    border-radius: 1rem;
    background: #fff;
    line-height: 0;
  }
  .qr.big {
    width: 20rem;
    flex: none;
  }
  .check {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    gap: 1rem;
    text-align: left;
    font-size: 1.75rem;
  }
  .check li {
    display: flex;
    align-items: center;
    gap: 1rem;
    color: var(--text-dim);
  }
  .check li.ok {
    color: var(--text);
  }
  .check li.ok :global(svg) {
    color: var(--accent);
  }
</style>
