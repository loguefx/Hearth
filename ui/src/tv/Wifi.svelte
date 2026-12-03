<script lang="ts">
  import { api, type WifiNetwork, type WifiStatus } from '../lib/api';
  import { focusInitial } from '../lib/nav';
  import { attempt, toast, ui } from '../lib/store.svelte';
  import SettingRow from './SettingRow.svelte';

  let { onconnected, navPrefix = 'wifi' }: { onconnected?: () => void; navPrefix?: string } = $props();
  let status = $state<WifiStatus | null>(null);
  let networks = $state<WifiNetwork[]>([]);
  let scanning = $state(true);
  let connecting = $state('');

  async function scan() {
    scanning = true;
    const r = await api.wifi().catch(() => null);
    scanning = false;
    if (!r) return;
    status = r.status;
    networks = r.networks ?? [];
    setTimeout(() => {
      if (document.activeElement === document.body) focusInitial();
    }, 0);
  }
  scan();

  function bars(sig: number) {
    return sig > 75 ? '▂▄▆█' : sig > 50 ? '▂▄▆' : sig > 25 ? '▂▄' : '▂';
  }

  async function join(n: WifiNetwork, password = '') {
    connecting = n.ssid;
    const st = await attempt(api.wifiConnect(n.ssid, password), `Couldn't join ${n.ssid}`);
    connecting = '';
    if (st) {
      toast(`Connected to ${n.ssid}`, undefined, '✓');
      await scan();
      onconnected?.();
    }
  }

  function pick(n: WifiNetwork) {
    if (n.active || connecting) return;
    if (!n.secure) return join(n);
    ui.prompt = { title: `Password for ${n.ssid}`, value: '', secret: true, done: (pw) => join(n, pw) };
  }
</script>

{#if status && !status.available}
  <SettingRow navId={navPrefix + '-none'} label="Wi-Fi" detail={status.message ?? 'Not available'} value={status.ethernet ? 'Using Ethernet' : ''} onclick={scan} />
{:else}
  {#if status?.ethernet}
    <SettingRow label="Ethernet" value="Connected" />
  {/if}
  {#each networks as n, i (n.ssid)}
    <SettingRow
      navId={i === 0 ? navPrefix + '-first' : navPrefix + '-' + n.ssid}
      label={n.ssid}
      detail={n.active ? 'Connected' : connecting === n.ssid ? 'Connecting…' : n.secure ? 'Secured' : 'Open network'}
      value={bars(n.signal)}
      onclick={() => pick(n)}
    />
  {/each}
  <SettingRow navId={networks.length ? navPrefix + '-rescan' : navPrefix + '-first'} label={scanning ? 'Looking for networks…' : 'Scan again'} onclick={scan} />
{/if}
