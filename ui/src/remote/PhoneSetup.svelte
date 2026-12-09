<script lang="ts">
  // Set up the TV from this phone: Wi-Fi, name, apps, Jellyfin, the people in the house.
  // Typing passwords here beats an on-screen keyboard and a remote.
  import { api, type AppInfo, type WifiNetwork } from '../lib/api';

  let { tvName = $bindable('Hearth'), ondone }: { tvName: string; ondone: () => void } = $props();

  type Step = 'wifi' | 'rejoin' | 'name' | 'apps' | 'jellyfin' | 'people';
  let step = $state<Step>('name');
  let busy = $state(false);
  let err = $state('');

  // Wi-Fi: only when the TV isn't online yet (it's on its own setup Wi-Fi).
  let networks = $state<WifiNetwork[]>([]);
  let ssid = $state('');
  let wifiPass = $state('');
  // Name
  let name = $state('');
  const suggestions = ['Living Room', 'Bedroom', 'Basement', 'Office', 'Kitchen'];
  // Apps
  let apps = $state<AppInfo[]>([]);
  let picked = $state<string[]>(['jellyfin', 'youtube', 'local-files']);
  // Jellyfin
  let servers = $state<{ name: string; address: string }[]>([]);
  let jfServer = $state('');
  let jfUser = $state('');
  let jfPass = $state('');
  // People (Hearth profiles)
  let people = $state<string[]>(['']);

  let needWifi = $state(false);
  const order = $derived<Step[]>(needWifi ? ['wifi', 'name', 'apps', 'jellyfin', 'people'] : ['name', 'apps', 'jellyfin', 'people']);
  const stepNo = $derived(Math.max(1, order.indexOf(step === 'rejoin' ? 'wifi' : step) + 1));

  (async () => {
    const [w, st, cat] = await Promise.all([api.wifi(false).catch(() => null), api.state().catch(() => null), api.catalog().catch(() => null)]);
    name = st?.settings.tvName ?? 'Living Room';
    apps = (cat?.apps ?? []).filter((a) => a.available);
    if (w && w.status.available && !w.status.connected && !w.status.ethernet) {
      networks = w.networks;
      needWifi = true;
      step = 'wifi';
    }
  })();

  async function run(fn: () => Promise<unknown>, then: () => void) {
    err = '';
    busy = true;
    try {
      await fn();
      then();
    } catch (e) {
      err = (e as Error).message;
    } finally {
      busy = false;
    }
  }

  function joinWifi() {
    // The TV leaves its setup Wi-Fi to join yours, so this phone loses the connection:
    // there's no answer to wait for.
    api.wifiConnect(ssid, wifiPass).catch(() => {});
    step = 'rejoin';
  }
  function saveName() {
    run(() => api.settings({ tvName: name.trim() || 'Hearth' }), () => {
      tvName = name.trim() || 'Hearth';
      step = 'apps';
    });
  }
  function saveApps() {
    run(() => api.settings({ installed: picked }), () => {
      step = 'jellyfin';
      api.jfDiscover().then((s) => {
        servers = s;
        if (s.length && !jfServer) jfServer = s[0].address;
      }).catch(() => {});
    });
  }
  function signInJellyfin() {
    run(() => api.jfLogin(jfServer, jfUser, jfPass), () => (step = 'people'));
  }
  function finish() {
    run(
      async () => {
        const names = people.map((p) => p.trim()).filter(Boolean);
        if (names.length) {
          const r = await api.profiles();
          await api.profileUpdate(r.current, { name: names[0] }); // the first person is the profile set up already
          for (const n of names.slice(1)) await api.profileAdd(n);
        }
        await api.settings({ setupDone: true });
      },
      ondone,
    );
  }
  // A new or reset box: one backup file brings back settings, profiles and Continue watching.
  let restoreInput = $state<HTMLInputElement>();
  async function restoreBackup(e: Event) {
    const f = (e.target as HTMLInputElement).files?.[0];
    (e.target as HTMLInputElement).value = '';
    if (!f) return;
    run(async () => {
      const res = await fetch('/api/backup/restore', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' }, body: await f.text() });
      const r = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(r.error || res.statusText);
      tvName = r.tvName || tvName;
    }, ondone);
  }
  const toggle = (id: string) => (picked = picked.includes(id) ? picked.filter((x) => x !== id) : [...picked, id]);
</script>

<div class="setup">
  <p class="dim small">Setting up {tvName} · step {stepNo} of {order.length}</p>

  {#if step === 'wifi'}
    <h1>Which Wi-Fi should the TV use?</h1>
    <div class="list">
      {#each networks as n (n.ssid)}
        <button class="item" class:on={ssid === n.ssid} onclick={() => ((ssid = n.ssid), (wifiPass = ''))}>
          <span>{n.ssid}</span><span class="dim small">{n.secure ? '🔒 ' : ''}{n.signal}%</span>
        </button>
      {:else}
        <p class="dim">No networks found. You can also plug an Ethernet cable into the TV box.</p>
      {/each}
    </div>
    {#if ssid}
      <form class="stack" onsubmit={(e) => { e.preventDefault(); joinWifi(); }}>
        <input type="password" bind:value={wifiPass} placeholder={`Password for ${ssid}`} autocomplete="off" />
        <button class="btn primary" type="submit">Connect the TV</button>
      </form>
    {/if}
  {:else if step === 'rejoin'}
    <h1>The TV is joining {ssid}</h1>
    <p>This phone was on the TV's setup Wi-Fi, which has now turned off.</p>
    <ol>
      <li>Connect this phone to <b>{ssid}</b> again.</li>
      <li>Scan the new code on the TV to carry on.</li>
    </ol>
    <p class="dim small">If the TV couldn't join (a wrong password), it turns its setup Wi-Fi back on and shows that code again.</p>
  {:else if step === 'name'}
    <h1>Name this TV</h1>
    <p class="dim">Phones see this name when they cast or pair.</p>
    <input bind:value={name} maxlength="40" autocomplete="off" />
    <div class="chips">
      {#each suggestions as n}<button class="chip" class:on={name === n} onclick={() => (name = n)}>{n}</button>{/each}
    </div>
    <button class="btn primary" disabled={busy} onclick={saveName}>Next</button>
    <button class="btn" disabled={busy} onclick={() => restoreInput?.click()}>Restore from a backup instead</button>
    <input type="file" accept=".json,application/json" hidden bind:this={restoreInput} onchange={restoreBackup} />
    <p class="dim small">Moving from another Hearth? Phone remote → Apps → Download a backup on the old one, then pick that file here.</p>
  {:else if step === 'apps'}
    <h1>Pick your apps</h1>
    <div class="apps">
      {#each apps as a (a.id)}
        <button class="app" class:on={picked.includes(a.id)} style="--c: {a.color}; --ink: {a.ink}" onclick={() => toggle(a.id)}>
          {a.name}{#if picked.includes(a.id)}<span class="tick">✓</span>{/if}
        </button>
      {/each}
    </div>
    <button class="btn primary sticky" disabled={busy} onclick={saveApps}>Next · {picked.length} apps</button>
  {:else if step === 'jellyfin'}
    <h1>Jellyfin</h1>
    <p class="dim">Your own movies and shows. Skip this if you don't have a Jellyfin server.</p>
    {#if servers.length}
      <div class="chips">
        {#each servers as sv}<button class="chip" class:on={jfServer === sv.address} onclick={() => (jfServer = sv.address)}>{sv.name}</button>{/each}
      </div>
    {/if}
    <form class="stack" onsubmit={(e) => { e.preventDefault(); signInJellyfin(); }}>
      <input bind:value={jfServer} placeholder="Server address, e.g. http://192.168.1.10:8096" inputmode="url" autocomplete="off" />
      <input bind:value={jfUser} placeholder="Username" autocomplete="username" />
      <input type="password" bind:value={jfPass} placeholder="Password" autocomplete="current-password" />
      <button class="btn primary" type="submit" disabled={busy || !jfServer || !jfUser}>Sign in</button>
    </form>
    <button class="btn" onclick={() => (step = 'people')}>Skip</button>
  {:else if step === 'people'}
    <h1>Who watches?</h1>
    <p class="dim">Everyone gets their own Continue watching and app sign-ins. Add more later in Settings.</p>
    {#each people as _, i}
      <input bind:value={people[i]} placeholder={i === 0 ? 'Your name' : 'Another person'} maxlength="24" autocomplete="off" />
    {/each}
    {#if people.length < 6}<button class="btn" onclick={() => (people = [...people, ''])}>+ Add a person</button>{/if}
    <button class="btn primary" disabled={busy} onclick={finish}>Finish</button>
  {/if}

  {#if err}<p class="err">{err}</p>{/if}
</div>

<style>
  /* Same look as the remote page (its styles are its own). */
  input {
    font: inherit;
    font-size: 1.05rem;
    color: var(--text);
    background: var(--surface);
    border: 1px solid var(--line);
    border-radius: 0.9rem;
    padding: 0.9rem 1rem;
    width: 100%;
    outline: none;
  }
  input:focus {
    border-color: var(--accent);
  }
  .btn {
    display: inline-flex;
    justify-content: center;
    align-items: center;
    height: 3.4rem;
    border-radius: 1rem;
    background: var(--surface);
    font-weight: 600;
    font-size: 1.05rem;
    width: 100%;
  }
  .btn.primary {
    background: var(--text);
    color: var(--bg);
  }
  .btn:disabled {
    opacity: 0.4;
  }
  .setup {
    display: flex;
    flex-direction: column;
    gap: 0.9rem;
    padding-bottom: 2rem;
  }
  h1 {
    font-size: 1.6rem;
    margin: 0.25rem 0 0;
  }
  p {
    margin: 0;
  }
  .small {
    font-size: 0.85rem;
  }
  .list {
    display: grid;
    gap: 0.4rem;
  }
  .item {
    display: flex;
    justify-content: space-between;
    padding: 0.9rem 1rem;
    border-radius: 0.9rem;
    background: var(--surface);
    text-align: left;
  }
  .item.on,
  .chip.on {
    outline: 2px solid var(--text);
  }
  .stack {
    display: grid;
    gap: 0.6rem;
  }
  .chips {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
  }
  .chip {
    padding: 0.55rem 0.9rem;
    border-radius: 999px;
    background: var(--surface);
    font-weight: 600;
  }
  .apps {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 0.6rem;
  }
  .app {
    position: relative;
    height: 4.5rem;
    border-radius: 1rem;
    background: var(--c);
    color: var(--ink);
    font-weight: 800;
    opacity: 0.45;
  }
  .app.on {
    opacity: 1;
  }
  .tick {
    position: absolute;
    top: 0.4rem;
    right: 0.6rem;
  }
  .sticky {
    position: sticky;
    bottom: 1rem;
    box-shadow: 0 0 0 0.75rem var(--bg);
  }
  ol {
    margin: 0;
    padding-left: 1.2rem;
    line-height: 1.7;
  }
  .err {
    color: var(--danger);
  }
</style>
