<script lang="ts">
  import { untrack } from 'svelte';
  import qrcode from 'qrcode-generator';
  import { api, type ChannelDef, type Profile, type BtDevice, type BtStatus, type DisplayStatus, type SoundOutput, type SoundStatus, type SystemInfo, type ProfileRules, type InstallInfo, type InstallDisk, type ShareInfo, type HwItem } from '../lib/api';
  import { focusInitial } from '../lib/nav';
  import { connectJellyfin } from '../lib/jellyfin';
  import { pickZone, tzName, type TZInfo } from '../lib/timezone';
  import { attempt, go, loadCatalog, loadContinue, loadState, saveSettings, toast, ui, askPIN, asParent, goBack } from '../lib/store.svelte';
  import SettingRow from './SettingRow.svelte';
  import Wifi from './Wifi.svelte';

  let { section = 'display' }: { section?: string } = $props();
  // svelte-ignore state_referenced_locally
  let current = $state(section);
  let sys = $state<SystemInfo | null>(null);
  let devices = $state<{ id: string; name: string; lastSeen: string }[]>([]);
  let tz = $state<TZInfo | null>(null);
  let snd = $state<SoundStatus | null>(null);
  let disp = $state<DisplayStatus | null>(null);
  let bt = $state<BtStatus | null>(null);
  let slots = $state<Awaited<ReturnType<typeof api.slots>> | null>(null);

  const sections = [
    { id: 'profiles', label: 'Profiles' },
    { id: 'display', label: 'Display' },
    { id: 'sound', label: 'Sound' },
    { id: 'access', label: 'Accessibility' },
    { id: 'bluetooth', label: 'Bluetooth' },
    { id: 'network', label: 'Network' },
    { id: 'casting', label: 'Casting' },
    { id: 'tvs', label: 'Other TVs' },
    { id: 'together', label: 'Watch together' },
    { id: 'channels', label: 'Live TV & channels' },
    { id: 'cec', label: 'HDMI-CEC' },
    { id: 'remotes', label: 'Remotes' },
    { id: 'media', label: 'Media' },
    { id: 'apps', label: 'Apps' },
    { id: 'privacy', label: 'Privacy' },
    { id: 'updates', label: 'Updates' },
    { id: 'system', label: 'System' },
    { id: 'about', label: 'About' },
    { id: 'hwcheck', label: 'Hardware check' },
  ];

  const s = $derived(ui.state?.settings);
  const cec = $derived(ui.state?.cec);

  $effect(() => {
    if (['network', 'about', 'remotes'].includes(current) && !sys) api.system().then((v) => (sys = v));
    if (current === 'remotes') api.devices().then((d) => (devices = d));
    if (current === 'system' && !tz) api.timezone().then((v) => (tz = v));
    if (current === 'system') api.standbyState().then((v) => (deepSleep = v.deepSleep)).catch(() => {});
    if (current === 'system') api.powerUse().then((v) => (pwr = v)).catch(() => {});
    if (current === 'sound') api.sound().then((v) => (snd = v)).catch(() => {});
    if (current === 'display' && !disp) api.display().then((v) => (disp = v)).catch(() => {});
    if (current === 'updates' && !slots) api.slots().then((v) => (slots = v)).catch(() => {});
    if (current === 'bluetooth') api.bluetooth().then((v) => (bt = v)).catch(() => {});
    if (current === 'remotes') api.irState().then((v) => (ir = v)).catch(() => {});
  });

  // Remote test (HDMI-CEC section): keys that reach this screen directly count too.
  const actionNames: Record<string, string> = { up: '▲ Up', down: '▼ Down', left: '◀ Left', right: '▶ Right', ok: 'OK', back: 'Back', home: 'Home', menu: 'Menu', playpause: 'Play / pause', play: 'Play', pause: 'Pause', stop: 'Stop', rewind: 'Rewind', forward: 'Fast forward', volup: 'Volume +', voldown: 'Volume −', mute: 'Mute' };
  const keyActions: Record<string, string> = { ArrowUp: 'up', ArrowDown: 'down', ArrowLeft: 'left', ArrowRight: 'right', Enter: 'ok', Escape: 'back', BrowserBack: 'back', GoBack: 'back', MediaPlayPause: 'playpause', ContextMenu: 'menu' };
  $effect(() => {
    if (current !== 'cec') return;
    const onKey = (e: KeyboardEvent) => {
      ui.inputs = [{ action: keyActions[e.key] ?? e.key, from: 'Remote / keyboard', at: Date.now() }, ...ui.inputs].slice(0, 6);
    };
    addEventListener('keydown', onKey, true);
    return () => removeEventListener('keydown', onKey, true);
  });

  function eraseMenu() {
    ui.menu = {
      title: 'Erase everything on this Hearth?',
      items: [
        { label: 'Cancel', run: () => {} },
        { label: 'Erase and reset', danger: true, run: () => void asParent(() => api.factoryReset(), "Couldn't reset") },
      ],
    };
  }

  // --- other Hearth TVs in the house ---
  let tvs = $state<Awaited<ReturnType<typeof api.peers>> | null>(null);
  let looking = $state(false);
  $effect(() => {
    void ui.peersRev;
    if (current !== 'tvs') return;
    looking = true;
    api.peers().then((v) => (tvs = v)).catch(() => {}).finally(() => (looking = false));
  });
  async function linkTV(t: { name: string; url: string }) {
    const start = await attempt(api.peersLinkStart(t.url), `Couldn't reach ${t.name}`);
    if (!start) return;
    editText(`Enter the code shown on ${t.name}`, '', async (code) => {
      const r = await attempt(api.peersLinkFinish(t.url, start.pairId, code.trim()), 'Linking failed');
      if (r) toast(`Linked with ${r.name}`, 'Profiles and Continue watching are shared now.', '✓');
    }, false, 'Four digits, at the bottom of that TV.');
  }
  // Hearth Channels.
  let chans = $state<Awaited<ReturnType<typeof api.channels>> | null>(null);
  $effect(() => {
    if (current === 'channels') api.channels().then((c) => (chans = c)).catch(() => {});
  });
  function ruleText(c: ChannelDef) {
    const what =
      c.kind === 'genre' ? (c.values ?? []).join(', ') : c.kind === 'series' ? `${(c.values ?? []).length} series` : c.kind === 'movies' ? 'All films' : 'Everything';
    return what + (c.shuffle ? ' · shuffled' : ' · in order');
  }
  async function saveChans(list: ChannelDef[]) {
    const r = await attempt(api.saveChannels(list), "Couldn't save the channels");
    if (r) chans = { ...chans!, channels: r };
  }
  function addChannel() {
    const list = chans?.channels ?? [];
    const add = (c: ChannelDef) => saveChans([...list, c]);
    ui.menu = {
      title: 'A new channel plays…',
      items: [
        { label: 'A genre…', run: () => void setTimeout(() => (ui.menu = { title: 'Genre', items: (chans?.genres ?? []).map((g) => ({ label: g, run: () => add({ name: `${g} 24/7`, kind: 'genre', values: [g], shuffle: true }) })) }), 50) },
        { label: 'A series…', run: () => void setTimeout(() => (ui.menu = { title: 'Series', items: (chans?.series ?? []).map((x) => ({ label: x.name, run: () => add({ name: x.name, kind: 'series', values: [x.id], shuffle: false }) })) }), 50) },
        { label: 'All films', run: () => add({ name: 'Movies', kind: 'movies', shuffle: true }) },
        { label: 'Everything', run: () => add({ name: 'Everything', kind: 'all', shuffle: true }) },
      ],
    };
  }
  // Free TV (iptv-org's list of channels broadcasters stream for free) and your own lists.
  const countries: [string, string][] = [
    ['us', 'United States'], ['ca', 'Canada'], ['gb', 'United Kingdom'], ['ie', 'Ireland'], ['au', 'Australia'], ['nz', 'New Zealand'],
    ['de', 'Germany'], ['fr', 'France'], ['es', 'Spain'], ['it', 'Italy'], ['nl', 'Netherlands'], ['mx', 'Mexico'], ['br', 'Brazil'], ['in', 'India'],
  ];
  function pickFreeTV() {
    const cur = s?.freeTV ?? '';
    ui.menu = {
      title: 'Free TV channels from',
      items: [
        { label: (cur === '' ? '✓  ' : '') + 'Off', run: () => set({ freeTV: '' }) },
        ...countries.map(([cc, name]) => ({ label: (cc === cur ? '✓  ' : '') + name, run: () => set({ freeTV: cc }) })),
      ],
    };
  }
  function addList() {
    editText('Channel list address (M3U)', 'https://', (u) => {
      const url = u.trim();
      if (!/^https?:\/\/./.test(url)) return;
      editText('Its guide (XMLTV), if separate', '', (g) => {
        const lists = [...(s?.lists ?? []), { id: Math.random().toString(36).slice(2, 8), name: new URL(url).hostname, url, guide: g.trim() || undefined }];
        set({ lists });
      }, false, 'Leave empty if the list names its own guide');
    });
  }
  function listMenu(l: { id: string; name: string; url: string }) {
    ui.menu = {
      title: l.name,
      items: [
        { label: 'Rename', run: () => void setTimeout(() => editText('Name', l.name, (n) => set({ lists: (s?.lists ?? []).map((x) => (x.id === l.id ? { ...x, name: n.trim() || x.name } : x)) })), 50) },
        { label: 'Remove this list', run: () => set({ lists: (s?.lists ?? []).filter((x) => x.id !== l.id) }) },
      ],
    };
  }

  function channelMenu(c: ChannelDef) {
    const list = chans?.channels ?? [];
    const others = list.filter((x) => x.id !== c.id);
    const items: { label: string; run: () => void | Promise<void> }[] = [
      { label: c.shuffle ? 'Play in order' : 'Shuffle', run: () => saveChans(list.map((x) => (x.id === c.id ? { ...x, shuffle: !x.shuffle } : x))) },
    ];
    if (c.kind === 'series')
      items.push({
        label: 'Add another series…',
        run: () =>
          void setTimeout(
            () =>
              (ui.menu = {
                title: 'Add to ' + c.name,
                items: (chans?.series ?? []).filter((x) => !(c.values ?? []).includes(x.id)).map((x) => ({
                  label: x.name,
                  run: () => saveChans(list.map((y) => (y.id === c.id ? { ...y, values: [...(y.values ?? []), x.id] } : y))),
                })),
              }),
            50,
          ),
      });
    items.push({ label: 'Remove this channel', run: () => saveChans(others) });
    ui.menu = { title: `${c.number} · ${c.name}`, items };
  }

  // Watch together: this TV's sound delay, and the sound check that lines up every room.
  let partyInfo = $state<Awaited<ReturnType<typeof api.party>> | null>(null);
  $effect(() => {
    void ui.partyRev;
    if (current === 'together') api.party().then((p) => (partyInfo = p)).catch(() => {});
  });
  function delayMenu() {
    const d = partyInfo?.soundDelay ?? 0;
    const set = async (v: number | null) => {
      if (await attempt(api.partyMyDelay(v), "Couldn't change it")) partyInfo = await api.party();
      if (v !== null) setTimeout(delayMenu, 50);
    };
    ui.menu = {
      title: `Sound delay · ${d} ms`,
      items: [
        { label: 'Plays later by 10 ms', run: () => set(Math.min(500, d + 10)) },
        { label: 'Plays later by 1 ms', run: () => set(Math.min(500, d + 1)) },
        { label: 'Plays sooner by 1 ms', run: () => set(Math.max(0, d - 1)) },
        { label: 'Plays sooner by 10 ms', run: () => set(Math.max(0, d - 10)) },
        { label: 'Automatic (what the TV says)', run: () => set(null) },
        { label: 'Done', run: () => {} },
      ],
    };
  }
  async function soundCheck() {
    const r = await attempt(api.partySoundCheck(), "Couldn't start the sound check");
    if (r) toast('Sound check', r.notReached.length ? `Couldn't reach ${r.notReached.join(', ')}` : 'Every TV is clicking. Line them up from each TV\'s menu or the phone.');
  }

  function tvMenu(t: { id: string; name: string }) {
    ui.menu = {
      title: t.name,
      items: [
        { label: 'Unlink', danger: true, run: async () => { if (await attempt(api.peersUnlink(t.id))) toast(`Unlinked ${t.name}`); } },
        { label: 'Cancel', run: () => {} },
      ],
    };
  }

  // A kids profile with a parent PIN: Settings is for grown-ups.
  $effect(() => {
    if (ui.state?.profile.kids && ui.state.parentPIN)
      untrack(() =>
        api.profiles().then((r) => {
          if (!r.unlocked) askPIN('Settings', 'Ask a grown-up for the parent PIN', (pin) => api.parentUnlock(pin), () => goBack());
        }),
      );
  });

  // --- profiles (Hearth's own users; not app accounts) ---
  let people = $state<Profile[]>([]);
  let colors = $state<string[]>([]);
  $effect(() => {
    void ui.profilesRev;
    if (current === 'profiles') api.profiles().then((r) => ((people = r.profiles), (colors = r.colors)));
  });
  const colorNames: Record<string, string> = { '#7AA2FF': 'Blue', '#FF7AA8': 'Pink', '#FFB547': 'Amber', '#5FD68E': 'Green', '#B18CFF': 'Violet', '#4FD1D9': 'Teal', '#FF8A5C': 'Orange', '#E8E8E8': 'White' };
  function profileMenu(p: Profile) {
    const inUse = p.id === ui.state?.profile.id;
    ui.menu = {
      title: p.name,
      items: [
        ...(inUse ? [] : [{ label: `Switch to ${p.name}`, run: async () => { if (await attempt(api.profileSwitch(p.id))) { await loadState(); toast(`Hi, ${p.name}`, undefined, '👋'); } } }]),
        { label: 'Rename', run: () => editText('Rename profile', p.name, async (v) => { await attempt(api.profileUpdate(p.id, { name: v })); }) },
        {
          label: 'Change colour',
          run: () =>
            setTimeout(() => {
              ui.menu = {
                title: `${p.name}'s colour`,
                items: colors.map((c) => ({ label: (c === p.color ? '✓  ' : '') + (colorNames[c] ?? c), run: async () => { await attempt(api.profileUpdate(p.id, { color: c })); await loadState(); } })),
              };
            }, 0),
        },
        { label: p.kids ? 'Kids profile: On' : 'Make it a kids profile', run: () => rules(p, p.kids ? { kids: false } : { kids: true, apps: (p.apps?.length ? p.apps : ui.apps.filter((a) => a.installed && (a.id === 'jellyfin' || a.category === 'media')).map((a) => a.id)), maxAge: p.maxAge || 9 }) },
        ...(p.kids
          ? [
              { label: `Apps it can open (${p.apps?.length ?? 0})`, run: () => setTimeout(() => kidsApps(p), 0) },
              { label: `Ratings: ${ageNames[p.maxAge ?? 0] ?? 'Any'}`, run: () => setTimeout(() => pick(`${p.name}: Jellyfin ratings`, [6, 9, 13, 16, 0], p.maxAge ?? 0, (v) => ageNames[v], (v) => rules(p, { maxAge: v })), 0) },
              { label: `Bedtime: ${p.bedtime ? `${p.bedtime}–${p.wakeUp}` : 'None'}`, run: () => setTimeout(() => bedtimeMenu(p), 0) },
              { label: `Watching time: ${minutesName(p.dailyMinutes ?? 0)}`, run: () => setTimeout(() => pick(`${p.name}: watching time a day`, [0, 30, 60, 90, 120, 180], p.dailyMinutes ?? 0, minutesName, (v) => rules(p, { dailyMinutes: v })), 0) },
            ]
          : [{ label: p.locked ? 'Locked with the parent PIN: On' : 'Lock with the parent PIN', run: () => (pinSet ? rules(p, { locked: !p.locked }) : toast('Set a parent PIN first', 'Settings → Profiles → Parent PIN.')) }]),
        ...(inUse || people.length < 2
          ? []
          : [{ label: 'Remove profile', danger: true, run: async () => { if (await attempt(api.profileRemove(p.id))) toast(`${p.name} removed`, 'Their Continue watching and app sign-ins are deleted.'); } }]),
        {
          label: `Erase ${p.name}'s data`,
          danger: true,
          run: () =>
            void setTimeout(() => {
              ui.menu = {
                title: `Erase ${p.name}'s Continue watching, app sign-ins and Jellyfin sign-in? The profile stays.`,
                items: [
                  { label: 'Cancel', run: () => {} },
                  { label: 'Erase', danger: true, run: async () => { if (await asParent(() => api.profileErase(p.id), "Couldn't erase")) { toast(`${p.name}'s data is erased`); loadContinue(); await loadState(); } } },
                ],
              };
            }, 50),
        },
      ],
    };
  }

  // Kids profiles and the parent PIN.
  let pinSet = $state(false);
  $effect(() => {
    void ui.profilesRev;
    if (current === 'profiles') api.profiles().then((r) => (pinSet = r.pin));
  });
  const ageNames: Record<number, string> = { 0: 'Any', 6: 'Little kids (G, TV-Y, TV-G)', 9: 'Kids (up to TV-Y7)', 13: 'Older kids (up to PG-13)', 16: 'Teens (up to TV-14)' };
  const minutesName = (m: number) => (m === 0 ? 'No limit' : m < 60 ? `${m} minutes a day` : `${m / 60} hour${m === 60 ? '' : 's'} a day`.replace('1.5 hours', '1½ hours'));
  function bedtimeMenu(p: Profile) {
    const times = ['', '19:00', '19:30', '20:00', '20:30', '21:00', '21:30', '22:00'];
    ui.menu = {
      title: `${p.name}: bedtime`,
      items: times.map((t) => ({
        label: (t === (p.bedtime ?? '') ? '✓  ' : '') + (t || 'No bedtime'),
        run: () => {
          if (!t) return void rules(p, { bedtime: '', wakeUp: '' });
          setTimeout(() => {
            const wakes = ['06:00', '06:30', '07:00', '07:30', '08:00'];
            ui.menu = { title: `${p.name}: TV again from`, items: wakes.map((w) => ({ label: (w === (p.wakeUp || '07:00') ? '✓  ' : '') + w, run: () => void rules(p, { bedtime: t, wakeUp: w }) })) };
          }, 50);
        },
      })),
    };
  }
  async function rules(p: Profile, patch: Partial<ProfileRules>) {
    const next: ProfileRules = { kids: p.kids, locked: p.locked, apps: p.apps ?? [], maxAge: p.maxAge ?? 0, dailyMinutes: p.dailyMinutes ?? 0, bedtime: p.bedtime ?? '', wakeUp: p.wakeUp ?? '', ...patch };
    if (await asParent(() => api.profileRules(p.id, next), "Couldn't change the profile")) {
      ui.profilesRev++;
      await loadState();
    }
  }
  function kidsApps(p: Profile) {
    const on = new Set(p.apps ?? []);
    ui.menu = {
      title: `Apps ${p.name} can open`,
      items: ui.apps.filter((a) => a.installed || a.id === 'jellyfin').map((a) => ({
        label: (on.has(a.id) ? '✓  ' : '      ') + a.name,
        run: async () => {
          on.has(a.id) ? on.delete(a.id) : on.add(a.id);
          await rules(p, { apps: [...on] });
          const fresh = (await api.profiles()).profiles.find((x) => x.id === p.id);
          if (fresh) setTimeout(() => kidsApps(fresh), 0);
        },
      })),
    };
  }
  function parentPINMenu() {
    const setNew = (old: string) =>
      askPIN('New parent PIN', '4 to 8 digits', async (pin) => {
        await api.parentPIN(old, pin);
        ui.profilesRev++;
        toast('Parent PIN set', 'Kids profiles now need it to change things or leave.', '🔒');
      });
    if (!pinSet) return setNew('');
    ui.menu = {
      title: 'Parent PIN',
      items: [
        { label: 'Change PIN', run: () => askPIN('Current parent PIN', undefined, async (old) => { await api.parentUnlock(old); setTimeout(() => setNew(old), 0); }) },
        { label: 'Remove PIN', danger: true, run: () => askPIN('Current parent PIN', 'Kids profiles keep their apps, ratings and time, but anyone can change them.', async (old) => { await api.parentPIN(old, ''); ui.profilesRev++; toast('Parent PIN removed'); }) },
      ],
    };
  }

  function haMenu() {
    const hook = ui.state?.settings.homeAssistant?.webhook ?? '';
    const edit = () =>
      editText('Home Assistant webhook', hook, async (v) => {
        if (await attempt(api.homeAssistant(v), "Couldn't reach Home Assistant")) {
          await loadState();
          toast(v ? 'Home Assistant connected' : 'Webhook removed', v ? 'A test was sent; it shows as state "test".' : undefined);
        }
      }, false, 'In Home Assistant: an automation with a Webhook trigger shows its address, like http://homeassistant.local:8123/api/webhook/hearth-tv');
    if (!hook) return edit();
    ui.menu = { title: 'Home Assistant', items: [{ label: 'Change webhook', run: () => void setTimeout(edit, 0) }, { label: 'Remove webhook', danger: true, run: async () => { await attempt(api.homeAssistant('')); await loadState(); } }] };
  }

  let ir = $state<{ receivers: { id: string; name: string }[]; learned: number } | null>(null);

  let deepSleep = $state(false);

  // Hardware check: what only a real TV can show.
  let hw = $state<HwItem[] | null>(null);
  $effect(() => {
    if (current === 'hwcheck') api.hwCheck().then((r) => (hw = r.items)).catch(() => {});
  });
  const hwMark = (it: HwItem) =>
    it.answer === 'yes' ? '✓ Works' : it.answer === 'no' ? '✗ Problem' : it.auto === 'fail' ? '✗ Not found' : it.auto === 'warn' ? '! Check' : it.ask ? 'To check' : it.auto === 'ok' ? '✓' : '';
  function testSound() {
    // A two-note chime through the TV interface's own sound (the same path apps use).
    const ac = new AudioContext();
    [660, 880].forEach((f, i) => {
      const o = ac.createOscillator();
      const g = ac.createGain();
      o.frequency.value = f;
      const t = ac.currentTime + i * 0.45;
      g.gain.setValueAtTime(0.0001, t);
      g.gain.exponentialRampToValueAtTime(0.35, t + 0.03);
      g.gain.exponentialRampToValueAtTime(0.0001, t + 0.8);
      o.connect(g).connect(ac.destination);
      o.start(t);
      o.stop(t + 0.85);
    });
    setTimeout(() => ac.close(), 2000);
  }
  async function hwAnswer(it: HwItem, a: 'yes' | 'no' | '') {
    await attempt(api.hwAnswer(it.id, a));
    hw = (await api.hwCheck()).items;
    if (a === 'no' && it.note) toast(it.title, it.note);
  }
  function hwMenu(it: HwItem) {
    const tries: Record<string, { label: string; run: () => void }> = {
      sound: { label: 'Play the test sound', run: testSound },
      fit: { label: 'Open Fit to screen', run: () => (ui.calibrate = true) },
      'cec-wake': { label: 'Wake TV', run: () => void cecDo('wake') },
      remote: { label: 'Open the remote test', run: () => (current = 'cec') },
      play: { label: 'Open Local Files', run: () => go({ name: 'files' }) },
      drm: { label: 'Go Home to open an app', run: () => go({ name: 'home' }) },
    };
    const t = tries[it.try];
    ui.menu = {
      title: it.ask || it.found,
      items: [
        ...(t ? [t] : []),
        ...(it.ask ? [{ label: 'Yes, it works', run: () => void hwAnswer(it, 'yes') }, { label: "No, there's a problem", run: () => void hwAnswer(it, 'no') }] : []),
        ...(it.answer ? [{ label: 'Clear my answer', run: () => void hwAnswer(it, '') }] : []),
        ...(it.note ? [{ label: 'What can I do?', run: () => toast(it.title, it.note) }] : []),
      ],
    };
  }
  let pwr = $state<Awaited<ReturnType<typeof api.powerUse>> | null>(null);
  const hrs = (h: number) => (h < 1 ? `${Math.round(h * 60)} min` : `${Math.round(h)} h`);

  // Privacy: what this TV keeps and what it sends out, from the real settings.
  let priv = $state<Awaited<ReturnType<typeof api.privacy>> | null>(null);
  $effect(() => {
    void s?.tmdbSet;
    if (current === 'privacy') api.privacy().then((v) => (priv = v)).catch(() => {});
  });
  const mb = (b?: number) => (!b ? '' : b < 1e6 ? `${Math.max(1, Math.round(b / 1e3))} KB` : `${(b / 1e6).toFixed(b < 1e8 ? 1 : 0)} MB`);

  // Network folders (SMB / NFS) for Local Files.
  let shares = $state<ShareInfo[]>([]);
  $effect(() => {
    if (current === 'media') api.shares().then((r) => (shares = r.shares ?? [])).catch(() => {});
  });
  function addShare() {
    const ask = (kind: 'smb' | 'nfs') =>
      editText(kind === 'smb' ? 'Server' : 'NFS server', '', (server) => {
        if (!server.trim()) return;
        editText(kind === 'smb' ? 'Shared folder' : 'Exported folder', '', (path) => {
          const finish = (user: string, password: string) =>
            editText('Name in Local Files', path.split('/').filter(Boolean).pop() ?? 'Network', async (name) => {
              toast('Opening the folder…');
              const r = await asParent(() => api.shareAdd({ kind, server, path, user, password, name }), "Couldn't add the folder");
              if (r) toast(r.mounted ? `${name} is in Local Files` : "Added, but it didn't open", r.error);
              shares = (await api.shares().catch(() => ({ shares }))).shares ?? [];
            });
          if (kind === 'nfs') return finish('', '');
          editText('User name', '', (user) => {
            if (!user.trim()) return finish('', '');
            editText('Password', '', (pw) => finish(user, pw), true);
          }, false, 'Leave empty if the folder is open to guests. A domain goes first: OFFICE\\sam');
        }, false, kind === 'smb' ? 'Like Films, or Media/Films' : 'Like /volume1/video');
      }, false, kind === 'smb' ? 'Its name or address, like nas.local or 192.168.1.20. You can paste \\\\nas\\Films too.' : 'Like nas.local or 192.168.1.20');
    ui.menu = {
      title: 'Add a network folder',
      items: [
        { label: 'Windows, Mac or NAS share (SMB)', run: () => void setTimeout(() => ask('smb'), 50) },
        { label: 'NFS export', run: () => void setTimeout(() => ask('nfs'), 50) },
      ],
    };
  }
  function shareMenu(sh: ShareInfo) {
    ui.menu = {
      title: sh.name,
      items: [
        ...(!sh.mounted ? [{ label: 'Try again', run: async () => { const r = await attempt(api.shareRetry(sh.id), "Couldn't open it"); if (r) shares = (await api.shares()).shares ?? []; } }] : []),
        { label: 'Remove', danger: true, run: async () => { if (await asParent(() => api.shareRemove(sh.id))) shares = shares.filter((x) => x.id !== sh.id); } },
      ],
    };
  }

  // Install on this device (from the USB stick / SD card onto an internal drive).
  let inst = $state<InstallInfo | null>(null);
  $effect(() => {
    if (current !== 'system' || ui.state?.mode !== 'sway') return;
    const load = () => api.diskInstall().then((v) => (inst = v)).catch(() => {});
    load();
    const t = setInterval(() => { if (inst?.status.state === 'running') load(); }, 2000);
    return () => clearInterval(t);
  });
  const gb = (b: number) => (b >= 1e12 ? (b / 1e12).toFixed(1) + ' TB' : Math.round(b / 1e9) + ' GB');
  const installSteps: Record<string, string> = { checking: 'Checking the drive', boot: 'Copying the boot files', partitions: 'Preparing the drive', system: 'Copying the system', data: 'Copying your settings', bootloader: 'Setting up start-up' };
  const instValue = $derived(
    !inst ? '' : inst.status.state === 'running' ? `${inst.status.percent}%` : inst.status.state === 'done' ? 'Done' : inst.status.state === 'failed' ? "Didn't finish" : '',
  );
  const instDetail = $derived(
    !inst
      ? ''
      : inst.status.state === 'running'
        ? `${installSteps[inst.status.step] ?? 'Installing'}… Keep watching if you like; don't unplug anything.`
        : inst.status.state === 'done'
          ? `Hearth is on ${inst.status.disk}. Turn it off, remove the USB stick or SD card, and turn it on again.`
          : inst.status.state === 'failed'
            ? `${inst.status.error || 'Something went wrong'}. Nothing on the USB stick was changed.`
            : !inst.available
              ? inst.reason ?? ''
              : 'Copy Hearth onto a drive inside this device, with everything set up as it is now. Faster to start and to open apps than a USB stick.',
  );
  function installMenu() {
    if (!inst?.available) return;
    if (inst.status.state === 'running') return;
    if (inst.status.state === 'done') {
      ui.menu = { title: 'Remove the USB stick first', items: [{ label: 'Power off', run: () => void attempt(api.power('poweroff')) }, { label: 'Cancel', run: () => {} }] };
      return;
    }
    const disks = inst.disks ?? [];
    if (!disks.length) return toast('No other drive found', 'Hearth can go on a drive inside this device (SSD, NVMe or eMMC) or a USB SSD.');
    ui.menu = {
      title: 'Install Hearth on',
      items: disks.map((d) => ({
        label: `${d.name} · ${gb(d.size)}${d.tooSmall ? ' · too small' : ''}`,
        run: () => {
          if (d.tooSmall) return toast('That drive is too small', 'Hearth needs 16 GB or more.');
          setTimeout(() => confirmInstall(d), 50);
        },
      })),
    };
  }
  function confirmInstall(d: InstallDisk) {
    const has = d.parts?.length ? ` It has ${d.parts.join(', ')} on it.` : '';
    ui.menu = {
      title: `Erase ${d.name} (${gb(d.size)})?${has} Everything on it will be lost.`,
      items: [
        { label: 'Cancel', run: () => {} },
        {
          label: 'Erase it and install Hearth',
          danger: true,
          run: async () => {
            if (await asParent(() => api.diskInstallStart(d.path), "Couldn't start installing")) {
              inst = await api.diskInstall().catch(() => inst);
            }
          },
        },
      ],
    };
  }
  /** A pick-one menu for numeric settings (✓ on the current choice). */
  function pick(title: string, options: number[], cur: number, label: (v: number) => string, run: (v: number) => void) {
    ui.menu = { title, items: options.map((v) => ({ label: (v === cur ? '✓  ' : '') + label(v), run: () => run(v) })) };
  }

  const codecName: Record<string, string> = { ac3: 'Dolby Digital', eac3: 'Dolby Digital Plus / Atmos', truehd: 'Dolby TrueHD / Atmos', dts: 'DTS', 'dts-hd': 'DTS-HD' };

  // --- display ---
  const accentNames: Record<string, string> = { '': 'Blue (default)', blue: 'Blue', violet: 'Violet', rose: 'Rose', amber: 'Amber', green: 'Green', teal: 'Teal' };
  function pickAccent() {
    const cur = s?.accent || '';
    ui.menu = {
      title: 'Accent colour',
      items: (['', 'violet', 'rose', 'amber', 'green', 'teal'] as const).map((a) => ({
        label: (a === cur ? '✓  ' : '') + (a ? accentNames[a] : 'Blue'),
        run: () => set({ accent: a }),
      })),
    };
  }
  function pickSaver() {
    const cur = s?.screensaver ?? 5;
    ui.menu = {
      title: 'Start the screensaver after',
      items: [
        ...[2, 5, 10, 15, 30, 0].map((m) => ({ label: (m === cur ? '✓  ' : '') + (m ? `${m} minutes` : 'Never'), run: () => set({ screensaver: m }) })),
        { label: 'Show…', run: () => void setTimeout(pickSaverStyle, 50) },
      ],
    };
  }
  function pickSaverStyle() {
    const cur = s?.screensaverStyle ?? '';
    const opt = (v: '' | 'fire' | 'fire-sound', label: string) => ({ label: (v === cur ? '✓  ' : '') + label, run: () => set({ screensaverStyle: v }) });
    ui.menu = {
      title: 'The screensaver shows',
      items: [opt('', 'Artwork from your library'), opt('fire', 'A fireplace'), opt('fire-sound', 'A fireplace, with its crackle')],
    };
  }
  const dispValue = $derived.by(() => {
    if (!disp) return '…';
    const cur = disp.modes.find((m) => m.current)?.label ?? '';
    return disp.auto ? `Automatic${cur ? ' · ' + cur : ''}` : cur;
  });
  function pickResolution() {
    const d = disp;
    if (!d?.available) return;
    const prev = d.auto ? '' : (d.current ?? '');
    const mark = (on: boolean) => (on ? '✓  ' : '');
    ui.menu = {
      title: 'Resolution',
      items: [
        { label: mark(d.auto) + 'Automatic (best for this TV)', run: () => tryMode('', prev) },
        ...d.modes.map((m) => ({ label: mark(!d.auto && m.current) + m.label, run: () => tryMode(m.id, prev) })),
      ],
    };
  }
  // Switch, then ask; anything but "Keep" (including doing nothing for 15 s, e.g. because
  // the TV shows a black screen) goes back.
  async function tryMode(mode: string, prev: string) {
    const r = await attempt(api.setDisplay(mode, false), "Couldn't change the resolution");
    if (!r) return;
    disp = r;
    let left = 15;
    let decided = false;
    const finish = async (keep: boolean) => {
      if (decided) return;
      decided = true;
      clearInterval(timer);
      if (ui.menu?.items === menu.items) ui.menu = null;
      const v = await attempt(api.setDisplay(keep ? mode : prev, true), "Couldn't change the resolution");
      if (v) disp = v;
      if (!keep) toast('Went back to the previous resolution');
    };
    const menu = {
      title: `Keep this resolution? Going back in ${left} s`,
      items: [
        { label: 'Keep', run: () => finish(true) },
        { label: 'Go back', run: () => finish(false) },
      ],
    };
    setTimeout(() => (ui.menu = menu), 0);
    const timer = setInterval(() => {
      left--;
      if (ui.menu && ui.menu.items === menu.items) ui.menu.title = `Keep this resolution? Going back in ${left} s`;
      else if (!decided && left < 14) return finish(false); // menu closed with Back
      if (left <= 0) finish(false);
    }, 1000);
  }

  // --- sound ---
  async function vol(delta: number) {
    if (!snd) return;
    const v = Math.max(0, Math.min(100, (snd.muted ? 0 : snd.volume) + delta));
    snd = { ...snd, volume: v, muted: false };
    const r = await api.setSound({ volume: v }).catch(() => null);
    if (r) snd = r;
  }
  async function mute() {
    if (!snd) return;
    const r = await attempt(api.setSound({ muted: !snd.muted }));
    if (r) snd = r;
  }
  async function setOutput(o: SoundOutput) {
    if (o.current) return;
    const r = await attempt(api.setSound({ output: o.id }), `Couldn't switch to ${o.name}`);
    if (r) {
      snd = r;
      toast(`Sound: ${o.name}`, undefined, '♪');
    }
  }

  // --- Bluetooth ---
  const btPaired = $derived(bt?.devices.filter((d) => d.paired) ?? []);
  const btNearby = $derived(bt?.devices.filter((d) => !d.paired) ?? []);
  const kindLabel: Record<BtDevice['kind'], string> = {
    audio: 'Headphones / speaker', remote: 'Remote', keyboard: 'Keyboard', gamepad: 'Game controller', phone: 'Phone', other: 'Device',
  };
  $effect(() => {
    if (current !== 'bluetooth' || !bt?.scanning) return;
    const t = setInterval(() => api.bluetooth().then((v) => (bt = v)).catch(() => {}), 2000);
    return () => clearInterval(t);
  });
  async function btDo(action: 'scan' | 'pair' | 'connect' | 'disconnect' | 'forget' | 'power', d?: BtDevice, on = false) {
    const r = await attempt(api.btAction(action, d?.address ?? '', on), d ? `Couldn't ${action} ${d.name}` : 'Bluetooth error');
    if (r) bt = r;
    return r;
  }
  async function btPair(d: BtDevice) {
    toast(`Pairing with ${d.name}…`, 'Keep it in pairing mode.', '⋯');
    if (await btDo('pair', d)) toast(`${d.name} connected`, undefined, '✓');
  }
  function btMenu(d: BtDevice) {
    ui.menu = {
      title: d.name,
      items: [
        d.connected ? { label: 'Disconnect', run: () => void btDo('disconnect', d) } : { label: 'Connect', run: () => void btDo('connect', d) },
        { label: 'Forget this device', danger: true, run: () => void btDo('forget', d) },
      ],
    };
  }

  // The QR code pairs a phone on scan (a one-time invite, renewed while this is open).
  let invite = $state('');
  $effect(() => {
    if (current !== 'remotes') return;
    const get = () => api.pairInvite().then((r) => (invite = r.url)).catch(() => {});
    get();
    const t = setInterval(get, 4 * 60_000);
    return () => clearInterval(t);
  });
  const qr = $derived.by(() => {
    const url = invite || ui.state?.remoteUrl;
    if (!url) return '';
    const q = qrcode(0, 'M');
    q.addData(url);
    q.make();
    return q.createSvgTag({ cellSize: 6, margin: 2, scalable: true });
  });

  function set(patch: Record<string, unknown>) {
    return saveSettings(patch);
  }
  function setCEC(patch: Record<string, unknown>) {
    return saveSettings({ cec: patch });
  }

  function pickTimezone() {
    if (tz) pickZone(tz, (zone) => tz && (tz = { ...tz, zone }));
  }

  function editText(title: string, value: string, done: (v: string) => void, secret = false, hint?: string) {
    ui.prompt = { title, value, done, secret, hint };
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

      {#if current === 'profiles'}
        {#each people as p, i (p.id)}
          <SettingRow
            navId={i === 0 ? 'first-profiles' : 'prof-' + p.id}
            label={p.name + (p.id === ui.state.profile.id ? ' (watching now)' : '')}
            detail={(p.kids ? `Kids · ${p.apps?.length ?? 0} apps · ${ageNames[p.maxAge ?? 0]}${p.allowed ? ` · ${Math.max(0, p.allowed - p.usedToday)} min left today` : ''}${p.bedtime ? ` · bed ${p.bedtime}` : ''} · ` : p.locked && pinSet ? '🔒 Locked · ' : '') + (p.jellyfinUser ? `Jellyfin: ${p.jellyfinUser}` : 'No Jellyfin sign-in linked')}
            value={colorNames[p.color] ?? ''}
            onclick={() => profileMenu(p)}
          />
        {/each}
        {#if people.length < 8}
          <SettingRow label="Add profile" detail="Everyone in your home can have their own Continue watching and app sign-ins." onclick={() => editText('New profile', '', async (v) => { await attempt(api.profileAdd(v), "Couldn't add the profile"); })} />
        {/if}
        <SettingRow label="Parent PIN" value={pinSet ? 'On' : 'Off'} detail="Kids profiles need it to leave their profile, change settings or add apps; locked profiles need it to switch to them." onclick={parentPINMenu} />
        <SettingRow label="Ask who's watching" detail="Show the profile picker when Hearth starts (with two or more profiles)." toggle={s.profilesAsk} onclick={() => set({ profilesAsk: !s.profilesAsk })} />
        <p class="note dim">Profiles are people in this home, not app accounts. Each profile signs in to Netflix, YouTube and the rest separately, and links its own Jellyfin account by signing in to Jellyfin while it's in use.</p>

      {:else if current === 'display'}
        <SettingRow navId="first-display" label="Theme" value={s.theme === 'dark' ? 'Dark' : 'Light'} onclick={() => set({ theme: s.theme === 'dark' ? 'light' : 'dark' })} />
        <SettingRow label="Fit to screen" value={s.overscan ? `${s.overscan}% smaller` : 'Full size'} detail="If the edges of the picture are cut off on your TV. (Or turn on your TV's “Just scan” / “Screen fit” picture setting.)" onclick={() => (ui.calibrate = true)} />
        <SettingRow label="Accent colour" value={accentNames[s.accent || '']} detail="The colour of highlights, progress bars and buttons." onclick={pickAccent} />
        <SettingRow label="Match artwork" detail="Highlights take on the colours of what's on screen." toggle={s.artTint} onclick={() => set({ artTint: !s.artTint })} />
        <SettingRow label="Screensaver" value={s.screensaver ? `${s.screensaverStyle ? 'Fireplace' : 'Artwork'} · after ${s.screensaver} min` : 'Off'} detail="Artwork from your library, or a fireplace (the same flames on every TV in the house), with the time, when nothing has been pressed for a while. Protects OLED screens." onclick={pickSaver} />
        <SettingRow label="Reduce motion" detail="Simple fades instead of zooms and slides. Turns on automatically on slower hardware." toggle={s.reduceMotion} onclick={() => set({ reduceMotion: !s.reduceMotion })} />
        <SettingRow label="Navigation sound" detail="A soft click when moving between items." toggle={s.navSound} onclick={() => set({ navSound: !s.navSound })} />
        <SettingRow label="Resolution" value={ui.state.mode === 'sway' ? dispValue : 'Managed by your desktop'} detail={ui.state.mode === 'sway' ? (disp?.screen ? `Connected to ${disp.screen}.` : 'Automatic uses the best mode your TV offers.') : undefined} onclick={ui.state.mode === 'sway' ? pickResolution : undefined} />
        <SettingRow label="Match frame rate" detail="Films (24 frames a second) play at 24 Hz, so pans don't judder. The screen may go dark for a second when a video starts." toggle={s.display.matchRate} onclick={() => set({ display: { ...s.display, matchRate: !s.display.matchRate } })} />
        <SettingRow label="HDR" detail="Turn on HDR for HDR videos when the TV and system support it; otherwise HDR videos are converted to look right in normal mode." toggle={s.display.hdr} onclick={() => set({ display: { ...s.display, hdr: !s.display.hdr } })} />

      {:else if current === 'sound'}
        {#if snd?.available}
          <div class="volume" data-nav-row>
            <span class="vlabel">Volume</span>
            <button class="vbtn focusable" data-nav data-nav-id="first-sound" onclick={() => vol(-5)} aria-label="Quieter">−</button>
            <span class="vbar"><span style="width: {snd.muted ? 0 : snd.volume}%"></span></span>
            <button class="vbtn focusable" data-nav data-nav-id="vol-up" onclick={() => vol(5)} aria-label="Louder">+</button>
            <span class="vval">{snd.muted ? 'Muted' : snd.volume + '%'}</span>
            <button class="vbtn wide focusable" data-nav data-nav-id="vol-mute" onclick={mute}>{snd.muted ? 'Unmute' : 'Mute'}</button>
          </div>
          <p class="note dim">Sound comes out of</p>
          {#each snd.outputs as o (o.id)}
            <SettingRow navId={'out-' + o.id} label={o.name} detail={o.detail} value={o.current ? '✓ In use' : ''} onclick={() => setOutput(o)} />
          {/each}
          {#if !snd.outputs.length}<p class="note dim">No sound outputs found. Check the HDMI cable, or pair Bluetooth headphones.</p>{/if}
        {:else}
          <SettingRow navId="first-sound" label="Audio output" value={snd ? 'Not available' : '…'} detail="Sound goes to your TV or receiver over HDMI." />
        {/if}
        <SettingRow
          label="Surround sound passthrough"
          detail={snd?.codecs?.length
            ? `Dolby and DTS go to ${snd.receiver || 'your TV or receiver'} untouched for it to decode (${snd.codecs.map((c) => codecName[c] ?? c).join(', ')}).`
            : 'Dolby and DTS go untouched to a TV or receiver that decodes them. None is connected that lists them (over HDMI), so sound is decoded here.'}
          toggle={s.passthrough}
          onclick={() => set({ passthrough: !s.passthrough })}
        />
        <SettingRow label="Volume buttons control" value={s.cec.volumeViaTV ? 'TV / receiver (CEC)' : 'This device'} detail="Which volume the remote's volume buttons change." onclick={() => setCEC({ volumeViaTV: !s.cec.volumeViaTV })} />

      {:else if current === 'access'}
        {@const a = s.accessibility}
        {@const setA = (p: Partial<typeof a>) => set({ accessibility: { ...a, ...p } })}
        <SettingRow navId="first-access" label="Text size" value={{ '': 'Normal', large: 'Large', larger: 'Larger' }[a.textSize]} detail="Makes text and everything with it bigger. Fewer tiles fit on a row." onclick={() => setA({ textSize: a.textSize === '' ? 'large' : a.textSize === 'large' ? 'larger' : '' })} />
        <SettingRow label="High contrast" detail="White on black with a thick yellow highlight, and no dimmed text." toggle={a.highContrast} onclick={() => setA({ highContrast: !a.highContrast })} />
        <SettingRow
          label="Spoken feedback"
          detail={ui.state.voice ? 'Reads out what you move to and messages on screen. Streaming apps are their own websites and aren\'t read.' : 'Needs a voice (espeak-ng), which this system doesn\'t have.'}
          toggle={a.speak}
          disabled={!ui.state.voice && !a.speak}
          onclick={() => setA({ speak: !a.speak })}
        />
        {#if a.speak}
          <SettingRow label="Speaking rate" value={{ 130: 'Slow', 0: 'Normal', 170: 'Normal', 220: 'Fast', 280: 'Very fast' }[a.speakRate] ?? 'Normal'} onclick={() => setA({ speakRate: a.speakRate === 130 ? 0 : !a.speakRate || a.speakRate === 170 ? 220 : a.speakRate === 220 ? 280 : 130 })} />
        {/if}
        <SettingRow label="Reduce motion" detail="Simple fades instead of zooms and slides." toggle={s.reduceMotion} onclick={() => set({ reduceMotion: !s.reduceMotion })} />
        <p class="st-title section-gap">Subtitles</p>
        <SettingRow label="Always show subtitles" detail="Turns subtitles on whenever a video has them, even in your language." toggle={a.subAlways} onclick={() => setA({ subAlways: !a.subAlways })} />
        <SettingRow label="Subtitle size" value={`${a.subSize || 100}%`} onclick={() => pick('Subtitle size', [75, 100, 125, 150, 200], a.subSize || 100, (v) => `${v}%`, (v) => setA({ subSize: v === 100 ? 0 : v }))} />
        <SettingRow label="Subtitle style" value={{ '': 'White with outline', box: 'On a dark band', yellow: 'Yellow' }[a.subStyle]} detail="For Jellyfin, your files, Live TV and Channels. Streaming apps have their own subtitle settings." onclick={() => setA({ subStyle: a.subStyle === '' ? 'box' : a.subStyle === 'box' ? 'yellow' : '' })} />

      {:else if current === 'bluetooth'}
        {#if !bt}
          <p class="note dim">Checking Bluetooth…</p>
        {:else if !bt.available}
          <div class="status">
            <span class="dot"></span>
            <div>
              <p class="st-title">No Bluetooth adapter</p>
              <p class="dim st-detail">{bt.message}</p>
            </div>
          </div>
          <SettingRow navId="first-bluetooth" label="Check again" onclick={() => api.bluetooth().then((v) => (bt = v))} />
        {:else}
          <SettingRow navId="first-bluetooth" label="Bluetooth" toggle={bt.powered} onclick={() => btDo('power', undefined, !bt?.powered)} />
          <SettingRow label={bt.scanning ? 'Looking for devices…' : 'Pair a new device'} detail="Put your remote, game controller, headphones or speaker in pairing mode, then choose it below." disabled={!bt.powered || bt.scanning} onclick={() => btDo('scan')} />
          {#if btPaired.length}<p class="note dim">Your devices</p>{/if}
          {#each btPaired as d (d.address)}
            <SettingRow navId={'bt-' + d.address} label={d.name} detail={kindLabel[d.kind] + (d.battery ? ` · battery ${d.battery}%` : '')} value={d.connected ? 'Connected' : 'Not connected'} onclick={() => btMenu(d)} />
          {/each}
          {#if btNearby.length}<p class="note dim">Nearby</p>{/if}
          {#each btNearby as d (d.address)}
            <SettingRow navId={'bt-' + d.address} label={d.name} detail={kindLabel[d.kind]} value="Pair" onclick={() => btPair(d)} />
          {/each}
          {#if bt.scanning && !btNearby.length}<p class="note dim">Nothing found yet…</p>{/if}
        {/if}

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
        <SettingRow label="Spotify Connect" detail="Pick this TV in the Spotify app's device list (Spotify Premium)." toggle={s.casting.spotify} onclick={() => set({ casting: { ...s.casting, spotify: !s.casting.spotify } })} />
        <SettingRow label="Jellyfin “Play on”" toggle={s.casting.jellyfin} onclick={() => set({ casting: { jellyfin: !s.casting.jellyfin } })} />
        <SettingRow label="Guests (unpaired devices)" value={guestLabels[s.casting.guests]} onclick={() => set({ casting: { guests: nextGuest[s.casting.guests] } })} />
        <SettingRow
          label="Home Assistant"
          value={s.homeAssistant?.webhook ? 'Webhook on' : ''}
          detail={s.casting.dlna
            ? "“" + s.tvName + "” shows up in Home Assistant by itself as a media player (DLNA). For automations, add a webhook: Hearth tells it when something starts, pauses or stops."
            : 'Turn on DLNA for the TV to show up in Home Assistant. For automations, add a webhook.'}
          onclick={haMenu}
        />
        <p class="note dim">Phones on the same Wi-Fi see “{s.tvName}” in the YouTube app's cast button, in DLNA apps such as BubbleUPnP and Windows' “Cast to device”, in the Jellyfin app, and as an AirPlay speaker on Apple devices. You can also send links from the Hearth phone remote.</p>

      {:else if current === 'tvs'}
        {#each tvs?.linked ?? [] as t, i (t.id)}
          <SettingRow navId={i === 0 ? 'first-tvs' : 'tv-' + t.id} label={t.name} value={t.online ? 'Linked' : 'Linked · off'} detail="Shares profiles and Continue watching with this TV." onclick={() => tvMenu(t)} />
        {/each}
        {#each tvs?.nearby ?? [] as t, i (t.id)}
          <SettingRow navId={!tvs?.linked.length && i === 0 ? 'first-tvs' : 'near-' + t.id} label={t.name} value="Link" detail="Another Hearth TV on your network." onclick={() => linkTV(t)} />
        {/each}
        {#if tvs && !tvs.linked.length && !tvs.nearby.length}
          <SettingRow navId="first-tvs" label={looking ? 'Looking…' : 'No other Hearth TVs found'} detail="Other Hearth TVs on the same network show up here. Linked TVs share profiles and Continue watching, and you can move what's playing between them (the player's menu, or the Menu button)." />
        {/if}
        <p class="note dim">Linking needs both TVs on the same network. Jellyfin sign-ins aren't shared: sign in on each TV.</p>

      {:else if current === 'channels'}
        <SettingRow
          navId="first-channels"
          label="Free TV"
          value={s.freeTV ? (countries.find(([cc]) => cc === s.freeTV)?.[1] ?? s.freeTV) : 'Off'}
          detail="Official free channels — news, local stations, and hundreds of free channels from the networks themselves — in Live TV with a guide, no accounts. Unofficial re-streams are left out."
          onclick={pickFreeTV}
        />
        {#each s.lists ?? [] as l (l.id)}
          <SettingRow navId={'list-' + l.id} label={l.name} value="Channel list" detail={l.url} onclick={() => listMenu(l)} />
        {/each}
        <SettingRow navId="list-add" label="Add a channel list" detail="Any M3U playlist of live channels (an IPTV service, an ErsatzTV or Tunarr server) with its XMLTV guide." onclick={addList} />
        <p class="st-title section-gap">Hearth Channels</p>
        {#if chans && !chans.connected}
          <SettingRow navId="ch-signin" label="Sign in to Jellyfin first" detail="Hearth Channels are made from your Jellyfin library." onclick={() => go({ name: 'jellyfin' })} />
        {:else}
          {#each chans?.channels ?? [] as c, i (c.id)}
            <SettingRow navId={'ch-' + c.id} label={`${c.number} · ${c.name}`} value={ruleText(c)} onclick={() => channelMenu(c)} />
          {/each}
          <SettingRow navId="ch-add" label="Add a channel" detail="Your library as always-on TV: a genre, some series, all your films or everything, back to back. Channels appear in Live TV, with a guide." onclick={addChannel} />
          <p class="note dim">Every TV in the house shows the same programme at the same time on a channel. Tuning in starts what's on from the right minute.</p>
        {/if}

      {:else if current === 'together'}
        <SettingRow
          navId="first-together"
          label="This TV's sound delay"
          value={partyInfo ? `${partyInfo.soundDelay} ms${partyInfo.soundDelayAuto ? ' · from the TV' : ''}` : ''}
          detail="How late this TV (or its soundbar or receiver) plays sound. Hearth plays that much early, so every room is heard at the same moment."
          onclick={delayMenu}
        />
        <SettingRow
          label="Address for friends"
          value={s.partyAddress || 'Not set'}
          detail="Friends in other houses join through your homelab: an HTTPS name (e.g. https://party.example.net) that forwards /party/ to this TV. Only invites can use it."
          onclick={() => editText('Address for friends', s.partyAddress || 'https://', (v) => set({ partyAddress: v.trim() === 'https://' ? '' : v.trim() }), false, 'Forward only /party/ to this TV')}
        />
        {#if s.partyAddress}
          <SettingRow
            label="Test the address"
            detail="Asks for this TV through the address, the way a friend's TV would."
            onclick={async () => {
              if (await attempt(api.partyAddressTest(), "The address doesn't reach this TV")) toast('Friends can reach this TV', s.partyAddress);
            }}
          />
        {/if}
        <SettingRow
          label="Music in every room"
          detail="Everything this TV plays — Spotify, AirPlay, music — plays on every linked TV too, in step."
          onclick={async () => {
            const r = await attempt(api.partyMusic(), "Couldn't start it");
            if (r) toast('Music in every room', r.notReached.length ? `Couldn't reach ${r.notReached.join(', ')}` : 'Every TV plays this TV\'s music now.');
          }}
        />
        <SettingRow
          label="Line up the sound"
          detail="Every linked TV plays the same click each second. Change a TV's sound delay (in its menu, or on the phone) until the clicks sound like one."
          onclick={soundCheck}
        />
        <p class="note dim">
          To watch together, press Down or Menu while something plays and choose Watch together. Each TV can have its own picture, sound,
          volume and language — change them from any TV's menu or the phone remote's Watch together tab. Works with Jellyfin, your own files and Live TV.
        </p>

      {:else if current === 'cec'}
        <div class="rtest">
          <p class="st-title">Test your remote</p>
          <p class="dim st-detail">Press buttons on the TV's remote (or a controller): each one appears here as Hearth receives it.</p>
          <div class="presses">
            {#each ui.inputs as p (p.at)}
              <span class="press"><b>{actionNames[p.action] ?? p.action}</b> <span class="dim">{p.from}</span></span>
            {:else}
              <span class="dim">Nothing yet</span>
            {/each}
          </div>
        </div>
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
            <p class="dim st-detail">Scan the code with your phone's camera to pair it straight away. Or open <b>{ui.state.remoteUrl}</b> on a phone on the same Wi-Fi and enter the code that appears here.</p>
          </div>
        </div>
        <SettingRow navId="first-remotes" label="TV remote (HDMI-CEC)" value={cec?.available ? 'Connected' : 'Not available'} onclick={() => (current = 'cec')} />
        <SettingRow
          label="Secure address"
          value={s.remoteAddress ? new URL(s.remoteAddress).host : 'Not set'}
          detail="An https address for this TV from your homelab (e.g. https://tv.home.example.net, pointing at this TV). Phones opened there can use the microphone: voice search and measuring sound delays. Keep it on your home network only."
          onclick={() =>
            editText('Secure address for the phone remote', s.remoteAddress || 'https://', async (v) => {
              const a = v.trim().replace(/\/+$/, '').replace(/\/remote$/, '');
              if (a && !/^https:\/\/[^/\s]+$/.test(a)) return toast('That should look like https://tv.home.example.net');
              await set({ remoteAddress: a === 'https:' ? '' : a });
              await loadState();
            }, false, 'Leave empty to use the plain address. Phones pair again at the new address.')}
        />
        {#each devices as d}
          <SettingRow label={d.name} detail={'Paired phone · last used ' + new Date(d.lastSeen).toLocaleDateString()} value="Remove" onclick={async () => { await api.removeDevice(d.id); devices = await api.devices(); }} />
        {/each}
        {#if ir?.receivers.length}
          <SettingRow label={ir.learned ? 'Set up the infrared remote again' : 'Set up an infrared remote'} detail={`Receiver: ${ir.receivers[0].name}. Press each button when asked; any TV-box or universal remote works.` + (ir.learned ? ` ${ir.learned} buttons learned.` : '')} onclick={() => (ui.irLearn = true)} />
        {:else}
          <SettingRow label="Infrared remotes" detail="Plug in a USB infrared receiver (or, on a Raspberry Pi, wire one to GPIO 18) to set up any TV-box or universal remote here. USB dongles like FLIRC work by themselves, like a keyboard." />
        {/if}
        <SettingRow label="Bluetooth remotes, air mice and game controllers" detail="Home, Back, Menu, Search, volume and power buttons work everywhere; power puts the TV to sleep." value="Bluetooth" onclick={() => { current = 'bluetooth'; setTimeout(() => focusInitial('first-bluetooth'), 30); }} />

      {:else if current === 'media'}
        {#if ui.state.jellyfin.connected}
          <SettingRow navId="first-media" label="Jellyfin" detail={`${ui.state.jellyfin.user} on ${ui.state.jellyfin.server}`} value="Signed in" onclick={() => (ui.menu = { title: 'Jellyfin', items: [{ label: 'Sign out of Jellyfin', danger: true, run: async () => { const st = await attempt(api.jfLogout()); if (st) ui.state = st; loadContinue(); } }, { label: 'Cancel', run: () => {} }] })} />
        {:else}
          <SettingRow navId="first-media" label="Connect Jellyfin" detail="Continue watching, search and native full-quality playback from your server." onclick={() => connectJellyfin()} />
        {/if}
        <SettingRow label="Media folders" detail={s.mediaDirs.join(' · ') + ' · plus USB drives'} />
        {#each shares as sh (sh.id)}
          <SettingRow label={sh.name} detail={`${sh.kind === 'smb' ? '\\\\' + sh.server + '\\' + sh.path.replaceAll('/', '\\') : sh.server + ':/' + sh.path}${sh.user ? ' · ' + sh.user : ''}${sh.error ? ' · ' + sh.error : ''}`} value={sh.mounted ? 'Connected' : 'Not connected'} onclick={() => shareMenu(sh)} />
        {/each}
        <SettingRow label="Add a network folder" detail="Films and shows on a PC, Mac or NAS (SMB or NFS) appear in Local Files, read-only." onclick={addShare} />
        <SettingRow label="Player" value={ui.state.mpv ? 'mpv (hardware decoding)' : 'mpv not installed'} />

      {:else if current === 'apps'}
        <SettingRow navId="first-apps" label="Open the Store" onclick={() => go({ name: 'store' })} />
        <SettingRow label="Store sources" value={String(s.sources.length + 1)} onclick={() => go({ name: 'sources' })} />
        <SettingRow label="Apps kept running in the background" detail="More is faster to switch back to, but uses more memory." value={String(s.maxRunningApps)} onclick={() => set({ maxRunningApps: (s.maxRunningApps % 4) + 1 })} />
        <SettingRow label="Browser engine" value={ui.state.browser.name ? ui.state.browser.name + (ui.state.browser.chromium ? '' : ' (limited)') : 'Not installed'} />

      {:else if current === 'privacy'}
        <SettingRow
          navId="first-privacy"
          label="Find films and shows on any service"
          value={s.tmdbSet ? 'On' : 'Off'}
          detail="Search also lists films and shows from The Movie Database and which of your services has them. Needs a free API key from themoviedb.org; what you search for is sent to TMDB."
          onclick={() =>
            editText('TMDB API key', '', async (v) => {
              if (await attempt(api.searchKey(v), "That key didn't work")) toast(v ? 'Search now finds films and shows' : 'TMDB search is off');
            }, true, 'Paste the API key (or read access token) from themoviedb.org → Settings → API. Leave empty to turn it off.')}
        />
        <SettingRow label="Country" value={s.region} detail="Which country's streaming catalogue to check." onclick={() => editText('Country (two letters, e.g. US, GB, CA)', s.region, (v) => set({ region: v }))} />
        <SettingRow label="Remember what I watch" detail="Powers Continue watching for streaming apps and local files. Stored only on this device." toggle={s.historyEnabled} onclick={() => set({ historyEnabled: !s.historyEnabled })} />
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
        <SettingRow label="Analytics" value="None collected" detail="Hearth has no tracking, ads or usage reports. Below is everything it keeps and every place it connects to." />
        {#if priv}
          <p class="st-title section-gap">What this TV keeps</p>
          {#each priv.keeps as k}
            <SettingRow label={k.what} value={mb(k.size)} detail={k.detail} />
          {/each}
          <p class="note dim">To erase one person's data, open their profile in Profiles. To erase everything, System → Erase and reset.</p>
          <p class="st-title section-gap">What it connects to</p>
          {#each priv.sends as x}
            <SettingRow label={x.to} value={x.when} detail={x.what + (x.setting ? ` (Settings → ${x.setting})` : '')} />
          {/each}
        {/if}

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
        <SettingRow
          label="System updates"
          value={ui.state.mode !== 'sway' ? 'Managed by your PC' : slots?.ab ? 'Automatic · safe' : 'Automatic'}
          detail={ui.state.mode !== 'sway'
            ? undefined
            : slots?.ab
              ? `The browser, drivers and security fixes install overnight into a second copy of the system, which Hearth restarts into while nobody is watching. If it doesn't start properly, the previous copy comes back on its own. Running copy ${(slots.current ?? 'a').toUpperCase()}${slots.prepared ? ' · an update is ready' : ''}${slots.updated ? ' · last updated ' + new Date(slots.updated).toLocaleDateString() : ''}${slots['rolled-back'] ? ' · the last update was rolled back' : ''}.`
              : 'The browser, drivers and security fixes update on their own, overnight.'}
        />

      {:else if current === 'system'}
        <SettingRow
          navId="first-system"
          label="Sleep"
          detail="Hearth rests with the screen off and wakes in a second, right where you were. Wake it with any remote, your phone or by turning the TV on."
          onclick={() => attempt(api.standby('sleep'))}
        />
        <SettingRow label="Sleep with the TV" detail="Rest when the TV turns off (needs HDMI-CEC)." toggle={s.standby.withTV} onclick={() => set({ standby: { ...s.standby, withTV: !s.standby.withTV } })} />
        <SettingRow label="Sleep when idle" value={s.standby.idleHours ? `After ${s.standby.idleHours} h on Home` : 'Never'} onclick={() => pick('Sleep when nothing has been pressed for', [1, 2, 4, 8, 0], s.standby.idleHours, (h) => (h ? `${h} hours` : 'Never'), (h) => set({ standby: { ...s.standby, idleHours: h } }))} />
        {#if deepSleep}
          <SettingRow label="Deep sleep" detail="Uses almost no power after a while asleep. Waking takes a few seconds; a USB remote or keyboard wakes it." value={s.standby.deepMins ? `After ${s.standby.deepMins} min` : 'Never'} onclick={() => pick('Deep sleep after sleeping for', [10, 30, 60, 0], s.standby.deepMins, (m) => (m ? `${m} minutes` : 'Never'), (m) => set({ standby: { ...s.standby, deepMins: m } }))} />
        {/if}
        {#if pwr && pwr.week.on + pwr.week.asleep + pwr.week.deep > 0}
          <SettingRow
            label="Power use this week"
            value={`${hrs(pwr.week.on)} on`}
            detail={`${hrs(pwr.week.on)} on · ${hrs(pwr.week.asleep)} asleep${pwr.deepSleep ? ` · ${hrs(pwr.week.deep)} in deep sleep` : ''}. Asleep, the box is idle with the screen off${pwr.deepSleep ? '; in deep sleep it uses almost nothing' : ''}.`}
          />
        {/if}
        <SettingRow
          label="Time zone"
          value={tz ? tzName(tz.zone) : '…'}
          detail={tz && !tz.canChange ? 'Follows your PC in dev mode.' : 'Set automatically when you pair a phone.'}
          disabled={!tz?.canChange}
          onclick={pickTimezone}
        />
        <SettingRow label="Restart" disabled={ui.state.dev} onclick={() => attempt(api.power('reboot'))} />
        <SettingRow label="Power off" disabled={ui.state.dev} onclick={() => attempt(api.power('poweroff'))} />
        <SettingRow label="Run setup again" onclick={async () => { await set({ setupDone: false }); await loadState(); }} />
        {#if ui.state.mode === 'sway' && inst && (inst.available || inst.status.state)}
          <SettingRow label="Install on this device" value={instValue} detail={instDetail} onclick={installMenu} />
        {/if}
        <SettingRow label="Back up settings" detail="On the phone remote: Apps → Download a backup. Restore it there on a new or reset Hearth." />
        <SettingRow label="Erase and reset" danger disabled={ui.state.dev} detail={ui.state.dev ? 'Off in dev mode.' : 'Erases profiles, settings, sign-ins, Continue watching, Wi-Fi networks and Bluetooth pairings, then starts setup again. Without a working screen: put a file named hearth-reset on the drive\'s HEARTHBOOT partition.'} onclick={eraseMenu} />

      {:else if current === 'hwcheck'}
        <p class="note dim">Things only a real TV can show. Hearth fills in what it can tell by itself; check the rest by eye and ear. Your answers go into the diagnostics download (phone remote → Apps).</p>
        {#each hw ?? [] as it, i (it.id)}
          <SettingRow navId={i === 0 ? 'first-hwcheck' : undefined} label={it.title} value={hwMark(it)} detail={[it.found, it.ask && !it.answer ? it.ask : ''].filter(Boolean).join(' · ')} onclick={() => hwMenu(it)} />
        {/each}

      {:else if current === 'about'}
        <SettingRow navId="first-about" label="Device" value={sys?.model || '…'} onclick={() => api.system().then((v) => (sys = v))} />
        <SettingRow label="Hardware tier" value={sys ? '★'.repeat(sys.tier) + '☆'.repeat(3 - sys.tier) : '…'} detail={sys?.tierNote} />
        <SettingRow label="Diagnostics" detail="For help with a problem: on the phone remote, Apps → Download diagnostics. It has the system's logs and settings, without passwords or sign-ins." />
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
  .section-gap {
    margin: 1.5rem 0 0.25rem;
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
  .volume {
    display: flex;
    align-items: center;
    gap: 1rem;
    padding: 1rem 1.5rem;
    margin-bottom: 0.5rem;
    border-radius: var(--radius);
    background: var(--surface);
  }
  .vlabel {
    font-size: 1.375rem;
    font-weight: 500;
    margin-right: auto;
  }
  .vbtn {
    min-width: 3rem;
    height: 3rem;
    border-radius: 999px;
    background: var(--surface-raised);
    font-size: 1.5rem;
    font-weight: 600;
    display: grid;
    place-items: center;
  }
  .vbtn.wide {
    padding: 0 1.25rem;
    font-size: 1.125rem;
  }
  .vbtn:focus {
    background: var(--text);
    color: var(--bg);
  }
  .vbar {
    width: 16rem;
    height: 0.5rem;
    border-radius: 1rem;
    background: rgb(255 255 255 / 0.15);
    overflow: hidden;
  }
  .vbar span {
    display: block;
    height: 100%;
    background: var(--accent);
    transition: width 120ms var(--ease);
  }
  .vval {
    width: 4.5rem;
    font-size: 1.25rem;
    color: var(--text-dim);
    font-variant-numeric: tabular-nums;
  }
  .rtest {
    padding: 1.25rem 1.5rem;
    border-radius: var(--radius);
    background: var(--surface);
    margin-bottom: 1.5rem;
  }
  .presses {
    display: flex;
    flex-wrap: wrap;
    gap: 0.75rem;
    margin-top: 1rem;
    min-height: 2.75rem;
  }
  .press {
    padding: 0.5rem 1rem;
    border-radius: 999px;
    background: var(--surface-raised);
    font-size: 1.125rem;
  }
  .press:first-child {
    background: var(--accent);
    color: var(--accent-ink);
  }
  .press:first-child .dim {
    color: inherit;
    opacity: 0.75;
  }
</style>
