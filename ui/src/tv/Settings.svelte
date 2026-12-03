<script lang="ts">
  import qrcode from 'qrcode-generator';
  import { api, type SystemInfo } from '../lib/api';
  import { focusInitial } from '../lib/nav';
  import { attempt, go, loadCatalog, loadContinue, loadState, saveSettings, toast, ui } from '../lib/store.svelte';
  import SettingRow from './SettingRow.svelte';
  import Wifi from './Wifi.svelte';

  let { section = 'display' }: { section?: string } = $props();
  // svelte-ignore state_referenced_locally
  let current = $state(section);
  let sys = $state<SystemInfo | null>(null);
  let devices = $state<{ id: string; name: string; lastSeen: string }[]>([]);
  let tz = $state<{ zone: string; zones: string[]; canChange: boolean } | null>(null);

  const sections = [
    { id: 'display', label: 'Display' },
    { id: 'sound', label: 'Sound' },
    { id: 'network', label: 'Network' },
    { id: 'casting', label: 'Casting' },
    { id: 'cec', label: 'HDMI-CEC' },
    { id: 'remotes', label: 'Remotes' },
    { id: 'media', label: 'Media' },
    { id: 'apps', label: 'Apps' },
    { id: 'privacy', label: 'Privacy' },
    { id: 'updates', label: 'Updates' },
    { id: 'system', label: 'System' },
    { id: 'about', label: 'About' },
  ];

  const s = $derived(ui.state?.settings);
  const cec = $derived(ui.state?.cec);

  $effect(() => {
    if (['network', 'about', 'remotes'].includes(current) && !sys) api.system().then((v) => (sys = v));
    if (current === 'remotes') api.devices().then((d) => (devices = d));
    if (current === 'system' && !tz) api.timezone().then((v) => (tz = v));
  });

  const qr = $derived.by(() => {
    if (!ui.state?.remoteUrl) return '';
    const q = qrcode(0, 'M');
    q.addData(ui.state.remoteUrl);
    q.make();
    return q.createSvgTag({ cellSize: 6, margin: 2, scalable: true });
  });

  function set(patch: Record<string, unknown>) {
    return saveSettings(patch);
  }
  function setCEC(patch: Record<string, unknown>) {
    return saveSettings({ cec: patch });
  }

  // "America/Argentina/Buenos_Aires" → region "America", place "Argentina · Buenos Aires"
  const tzRegion = (z: string) => (z.includes('/') ? z.split('/')[0] : 'UTC');
  const tzPlace = (z: string) => (z.includes('/') ? z.split('/').slice(1).join(' · ') : z).replaceAll('_', ' ');

  // The everyday names, so most people don't scroll through ~150 places in "America".
  const usCanada: [string, string][] = [
    ['Eastern', 'America/New_York'],
    ['Central', 'America/Chicago'],
    ['Mountain', 'America/Denver'],
    ['Mountain (Arizona)', 'America/Phoenix'],
    ['Pacific', 'America/Los_Angeles'],
    ['Alaska', 'America/Anchorage'],
    ['Hawaii', 'Pacific/Honolulu'],
    ['Atlantic', 'America/Halifax'],
    ['Newfoundland', 'America/St_Johns'],
  ];

  function pickTimezone() {
    const t = tz;
    if (!t) return;
    const regions = [...new Set(t.zones.map(tzRegion))];
    const common = usCanada.filter(([, z]) => t.zones.includes(z));
    ui.menu = {
      title: 'Time zone',
      items: [
        ...(common.length
          ? [{
              label: 'United States & Canada',
              run: () => {
                ui.menu = { title: 'United States & Canada', items: common.map(([name, z]) => ({ label: name, run: () => chooseTimezone(z) })) };
              },
            }]
          : []),
        ...regions.map((region) => ({
        label: region,
        run: () => {
          const zones = t.zones.filter((z) => tzRegion(z) === region);
          if (zones.length === 1) return chooseTimezone(zones[0]);
          ui.menu = { title: region, items: zones.map((z) => ({ label: tzPlace(z), run: () => chooseTimezone(z) })) };
        },
      })),
      ],
    };
  }

  async function chooseTimezone(zone: string) {
    if ((await attempt(api.setTimezone(zone), "Couldn't change the time zone")) && tz) tz = { ...tz, zone };
  }

  function editText(title: string, value: string, done: (v: string) => void, secret = false, hint?: string) {
    ui.prompt = { title, value, done, secret, hint };
  }

  function connectJellyfin() {
    let server = ui.state?.jellyfin.server || 'http://';
    let user = '';
    editText('Jellyfin server address', server, (v) => {
      server = v;
      editText('Jellyfin username', user, (u) => {
        user = u;
        editText(
          'Jellyfin password',
          '',
          async (p) => {
            const st = await attempt(api.jfLogin(server, user, p), "Couldn't sign in to Jellyfin");
            if (st) {
              ui.state = st;
              toast('Jellyfin connected', `Signed in as ${st.jellyfin.user}`, '✓');
              loadCatalog();
              loadContinue();
            }
          },
          true,
        );
      });
    }, false, 'For example http://192.168.1.20:8096');
  }

  async function cecDo(action: 'wake' | 'standby' | 'rescan') {
    const st = await attempt(api.cecAction(action), action === 'rescan' ? 'CEC rescan failed' : 'The TV did not respond');
    if (st && ui.state) ui.state.cec = st;
    if (st && action !== 'rescan') toast(action === 'wake' ? 'Sent “TV on”' : 'Sent “TV off”');
  }

  const upd = $derived(ui.update);
  const updValue = $derived.by(() => {
    const u = upd;
    if (!u) return '…';
    switch (u.state) {
      case 'checking': return 'Checking…';
      case 'downloading': return `Downloading ${Math.round((u.progress ?? 0) * 100)}%`;
      case 'installing': return 'Installing…';
      case 'restarting': return 'Restarting…';
    }
    if (u.available) return `${u.latest} available`;
    if (u.checked) return 'Up to date';
    return u.configured ? 'Not checked yet' : 'Not configured';
  });

  async function updateAction() {
    if (upd?.available && upd.canInstall) {
      const st = await attempt(api.installUpdate(), "Couldn't start the update");
      if (st) ui.update = st;
      return;
    }
    const st = await attempt(api.checkUpdate(), "Couldn't check for updates");
    if (st) {
      ui.update = st;
      if (!st.available) toast('Hearth is up to date', st.current);
    }
  }

  const guestLabels = { ask: 'Ask', allow: 'Allow', block: 'Block' } as const;
  const nextGuest = { ask: 'allow', allow: 'block', block: 'ask' } as const;
  const installedWeb = $derived(ui.installed.filter((a) => !a.builtin || a.id === 'local-files'));
</script>

<div class="page">
  <nav class="cats">
    <h1 class="screen-title">Settings</h1>
    {#each sections as sec}
      <button
        class="cat focusable"
        class:active={current === sec.id}
        data-nav
        data-nav-id={'cat-' + sec.id}
        data-nav-default={current === sec.id ? '' : undefined}
        onfocus={() => (current = sec.id)}
        onclick={() => setTimeout(() => focusInitial('first-' + current), 0)}>{sec.label}</button
      >
    {/each}
  </nav>

  <section class="pane">
    {#if s && ui.state}
      <h2 class="pane-title">{sections.find((x) => x.id === current)?.label}</h2>

      {#if current === 'display'}
        <SettingRow navId="first-display" label="Theme" value={s.theme === 'dark' ? 'Dark' : 'Light'} onclick={() => set({ theme: s.theme === 'dark' ? 'light' : 'dark' })} />
        <SettingRow label="Reduce motion" detail="Simple fades instead of zooms and slides. Turns on automatically on slower hardware." toggle={s.reduceMotion} onclick={() => set({ reduceMotion: !s.reduceMotion })} />
        <SettingRow label="Navigation sound" detail="A soft click when moving between items." toggle={s.navSound} onclick={() => set({ navSound: !s.navSound })} />
        <SettingRow label="Resolution" value={ui.state.mode === 'sway' ? 'Auto' : 'Managed by your desktop'} detail="Resolution, frame-rate matching and HDR controls arrive with the device image (Milestone 2)." />

      {:else if current === 'sound'}
        <SettingRow navId="first-sound" label="Volume buttons control" value={s.cec.volumeViaTV ? 'TV / receiver (CEC)' : 'This device'} onclick={() => setCEC({ volumeViaTV: !s.cec.volumeViaTV })} />
        <SettingRow label="Audio output, passthrough (Dolby/DTS)" detail="Arrives with the device image (Milestone 2)." />

      {:else if current === 'network'}
        <SettingRow navId="first-network" label="Addresses" value={sys?.addresses?.join(', ') || '…'} onclick={() => api.system().then((v) => (sys = v))} />
        <SettingRow label="Device name on the network" value={sys?.hostname ?? '…'} />
        <p class="note dim">Wi-Fi</p>
        <Wifi navPrefix="net" />

      {:else if current === 'casting'}
        <SettingRow navId="first-casting" label="TV name" detail="The name phones see when casting." value={s.tvName} onclick={() => editText('TV name', s.tvName, (v) => set({ tvName: v }))} />
        <SettingRow label="YouTube" detail="Cast from the YouTube app on any phone." toggle={s.casting.youtube} onclick={() => set({ casting: { youtube: !s.casting.youtube } })} />
        <SettingRow label="AirPlay" detail="From iPhone, iPad and Mac." toggle={s.casting.airplay} onclick={() => set({ casting: { airplay: !s.casting.airplay } })} />
        <SettingRow label="DLNA / UPnP" detail="From most Android apps and media servers." toggle={s.casting.dlna} onclick={() => set({ casting: { dlna: !s.casting.dlna } })} />
        <SettingRow label="Jellyfin “Play on”" toggle={s.casting.jellyfin} onclick={() => set({ casting: { jellyfin: !s.casting.jellyfin } })} />
        <SettingRow label="Guests (unpaired devices)" value={guestLabels[s.casting.guests]} onclick={() => set({ casting: { guests: nextGuest[s.casting.guests] } })} />
        <p class="note dim">Cast receivers ship in Milestone 3. These switches are saved now and take effect then.</p>

      {:else if current === 'cec'}
        <div class="status" class:ok={cec?.available}>
          <span class="dot"></span>
          <div>
            <p class="st-title">{cec?.available ? (cec.tvName ? `Connected to ${cec.tvName}` : 'CEC adapter ready') : 'CEC not available'}</p>
            <p class="dim st-detail">
              {cec?.message}
              {#if cec?.available}
                · {cec.adapter} · address {cec.physAddr}{cec.keySource === 'rc-input' ? ' · remote keys via kernel' : ''}
              {/if}
            </p>
          </div>
        </div>
        <SettingRow navId="first-cec" label="HDMI-CEC" detail="Use your TV's remote, and let Hearth and the TV turn each other on and off." toggle={s.cec.enabled} onclick={() => setCEC({ enabled: !s.cec.enabled })} />
        <SettingRow label="Turn the TV on" detail="When Hearth starts, or when you open an app or cast to it." toggle={s.cec.powerOnTV} disabled={!s.cec.enabled} onclick={() => setCEC({ powerOnTV: !s.cec.powerOnTV })} />
        <SettingRow label="Switch the TV to Hearth" detail="Change the TV's input automatically at the same moments." toggle={s.cec.switchInput} disabled={!s.cec.enabled} onclick={() => setCEC({ switchInput: !s.cec.switchInput })} />
        <SettingRow label="Pause when the TV turns off" toggle={s.cec.pauseOnTVOff} disabled={!s.cec.enabled} onclick={() => setCEC({ pauseOnTVOff: !s.cec.pauseOnTVOff })} />
        <SettingRow label="Turn the TV off with Hearth" detail="When you choose Power off." toggle={s.cec.standbyTVOnPowerOff} disabled={!s.cec.enabled} onclick={() => setCEC({ standbyTVOnPowerOff: !s.cec.standbyTVOnPowerOff })} />
        <SettingRow label="Volume through TV or receiver" detail="Volume buttons on the phone remote control your TV or soundbar." toggle={s.cec.volumeViaTV} disabled={!s.cec.enabled} onclick={() => setCEC({ volumeViaTV: !s.cec.volumeViaTV })} />
        <SettingRow label="Test: turn TV on" disabled={!cec?.available} onclick={() => cecDo('wake')} />
        <SettingRow label="Test: turn TV off" disabled={!cec?.available} onclick={() => cecDo('standby')} />
        <SettingRow label="Look for CEC again" detail="After plugging in an adapter or a different TV." onclick={() => cecDo('rescan')} />

      {:else if current === 'remotes'}
        <div class="remote">
          <div class="qr">{@html qr}</div>
          <div>
            <p class="st-title">Use your phone as a remote</p>
            <p class="dim st-detail">Scan the code, or open <b>{ui.state.remoteUrl}</b> on a phone on the same Wi-Fi. A code appears here to confirm it.</p>
          </div>
        </div>
        <SettingRow navId="first-remotes" label="TV remote (HDMI-CEC)" value={cec?.available ? 'Connected' : 'Not available'} onclick={() => (current = 'cec')} />
        {#each devices as d}
          <SettingRow label={d.name} detail={'Paired phone · last used ' + new Date(d.lastSeen).toLocaleDateString()} value="Remove" onclick={async () => { await api.removeDevice(d.id); devices = await api.devices(); }} />
        {/each}
        <SettingRow label="Bluetooth remotes and gamepads" detail="Pairing arrives with the device image (Milestone 2)." />

      {:else if current === 'media'}
        {#if ui.state.jellyfin.connected}
          <SettingRow navId="first-media" label="Jellyfin" detail={`${ui.state.jellyfin.user} on ${ui.state.jellyfin.server}`} value="Sign out" onclick={async () => { const st = await attempt(api.jfLogout()); if (st) ui.state = st; loadContinue(); }} />
        {:else}
          <SettingRow navId="first-media" label="Connect Jellyfin" detail="Continue watching, search and native full-quality playback from your server." onclick={connectJellyfin} />
        {/if}
        <SettingRow label="Media folders" detail={s.mediaDirs.join(' · ') + ' · plus USB drives'} />
        <SettingRow label="Player" value={ui.state.mpv ? 'mpv (hardware decoding)' : 'mpv not installed'} />

      {:else if current === 'apps'}
        <SettingRow navId="first-apps" label="Open the Store" onclick={() => go({ name: 'store' })} />
        <SettingRow label="Store sources" value={String(s.sources.length + 1)} onclick={() => go({ name: 'sources' })} />
        <SettingRow label="Apps kept running in the background" detail="More is faster to switch back to, but uses more memory." value={String(s.maxRunningApps)} onclick={() => set({ maxRunningApps: (s.maxRunningApps % 4) + 1 })} />
        <SettingRow label="Browser engine" value={ui.state.browser.name ? ui.state.browser.name + (ui.state.browser.chromium ? '' : ' (limited)') : 'Not installed'} />

      {:else if current === 'privacy'}
        <SettingRow navId="first-privacy" label="Remember what I watch" detail="Powers Continue watching for streaming apps and local files. Stored only on this device." toggle={s.historyEnabled} onclick={() => set({ historyEnabled: !s.historyEnabled })} />
        {#each installedWeb as a}
          <SettingRow
            label={a.name}
            detail="Include in Continue watching"
            toggle={s.historyEnabled && !s.historyOff.includes(a.id)}
            disabled={!s.historyEnabled}
            onclick={async () => {
              const off = s.historyOff.includes(a.id) ? s.historyOff.filter((x) => x !== a.id) : [...s.historyOff, a.id];
              await set({ historyOff: off });
              if (off.includes(a.id)) await api.clearHistory(a.id);
              loadContinue();
            }}
          />
        {/each}
        <SettingRow label="Clear watch history" danger onclick={async () => { await attempt(api.clearHistory()); loadContinue(); toast('Watch history cleared'); }} />
        <SettingRow label="Analytics" value="None collected" detail="Hearth never sends anything about you anywhere." />

      {:else if current === 'updates'}
        <SettingRow
          navId="first-updates"
          label={upd?.available && upd.canInstall ? `Install ${upd.latest}` : 'Check for updates'}
          detail={upd?.available ? (upd.notes || 'A new version of Hearth is ready.') : upd?.checked ? 'Last checked ' + new Date(upd.checked).toLocaleString() : ''}
          value={updValue}
          disabled={!upd?.configured || ['checking', 'downloading', 'installing', 'restarting'].includes(upd?.state ?? '')}
          onclick={updateAction}
        />
        <SettingRow label="Install updates automatically" detail="Checks every 6 hours and installs when nothing is playing. If a new version won't start, Hearth goes back to the previous one." toggle={s.updates.auto} onclick={() => set({ updates: { auto: !s.updates.auto } })} />
        <SettingRow label="Channel" detail="Beta gets new features first." value={s.updates.channel === 'beta' ? 'Beta' : 'Stable'} onclick={() => set({ updates: { channel: s.updates.channel === 'beta' ? 'stable' : 'beta' } })} />
        <SettingRow label="Current version" value={upd?.current ?? ui.state.version} />
        {#if upd && (!upd.canInstall || upd.error)}
          <p class="note dim">{upd.error ? 'Last attempt: ' + upd.error : ''} {upd.reason ?? ''}</p>
        {/if}
        <SettingRow label="Whole-system updates" detail="Kernel, browser and drivers update the same way once the USB image ships (Milestone 2): no re-flashing the stick." />

      {:else if current === 'system'}
        <SettingRow
          navId="first-system"
          label="Time zone"
          value={tz ? tzPlace(tz.zone) : '…'}
          detail={tz && !tz.canChange ? 'Follows your PC in dev mode.' : 'Set automatically when you pair a phone.'}
          disabled={!tz?.canChange}
          onclick={pickTimezone}
        />
        <SettingRow label="Restart" disabled={ui.state.dev} onclick={() => attempt(api.power('reboot'))} />
        <SettingRow label="Power off" disabled={ui.state.dev} onclick={() => attempt(api.power('poweroff'))} />
        <SettingRow label="Run setup again" onclick={async () => { await set({ setupDone: false }); await loadState(); }} />

      {:else if current === 'about'}
        <SettingRow navId="first-about" label="Device" value={sys?.model || '…'} onclick={() => api.system().then((v) => (sys = v))} />
        <SettingRow label="Hardware tier" value={sys ? '★'.repeat(sys.tier) + '☆'.repeat(3 - sys.tier) : '…'} detail={sys?.tierNote} />
        <SettingRow label="Hardware video decoding" value={sys?.hwDecode?.join(', ') || 'Unknown'} />
        <SettingRow label="Processor" value={sys ? `${sys.cpu} · ${sys.cores} cores` : '…'} />
        <SettingRow label="Memory" value={sys ? `${(sys.memoryMB / 1024).toFixed(1)} GB` : '…'} />
        <SettingRow label="Hearth" value={ui.state.version + (ui.state.dev ? ' (dev mode)' : '')} />
      {/if}
    {/if}
  </section>
</div>

<style>
  .page {
    position: absolute;
    inset: 0;
    display: flex;
  }
  .cats {
    flex: none;
    width: 30rem;
    padding: var(--safe-y) 2rem var(--safe-y) var(--safe-x);
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
  }
  .cats h1 {
    margin-bottom: 2rem;
  }
  .cat {
    text-align: left;
    font-size: 1.5rem;
    font-weight: 500;
    padding: 0.875rem 1.25rem;
    border-radius: 0.875rem;
    color: var(--text-dim);
  }
  .cat.active {
    color: var(--text);
    background: var(--surface);
  }
  .cat:focus {
    background: var(--text);
    color: var(--bg);
    box-shadow: none;
  }
  .pane {
    flex: 1;
    padding: calc(var(--safe-y) + 4.5rem) var(--safe-x) var(--safe-y) 2rem;
    overflow-y: auto;
    scrollbar-width: none;
    max-width: 82rem;
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
  }
  .pane-title {
    display: none;
  }
  .note {
    font-size: 1.125rem;
    padding: 1rem 1.5rem;
  }
  .status,
  .remote {
    display: flex;
    gap: 1.25rem;
    align-items: center;
    padding: 1.25rem 1.5rem;
    margin-bottom: 1rem;
    border-radius: var(--radius);
    background: var(--surface);
  }
  .status .dot {
    flex: none;
    width: 1rem;
    height: 1rem;
    border-radius: 50%;
    background: var(--text-dim);
  }
  .status.ok .dot {
    background: #3ddc84;
  }
  .st-title {
    margin: 0;
    font-size: 1.5rem;
    font-weight: 600;
  }
  .st-detail {
    margin: 0.25rem 0 0;
    font-size: 1.125rem;
    line-height: 1.4;
  }
  .st-detail b {
    color: var(--text);
  }
  .qr {
    flex: none;
    width: 9rem;
    height: 9rem;
    border-radius: 0.75rem;
    overflow: hidden;
    background: #fff;
  }
  .qr :global(svg) {
    width: 100%;
    height: 100%;
    display: block;
  }
</style>
