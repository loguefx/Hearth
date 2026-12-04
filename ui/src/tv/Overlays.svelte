<script lang="ts">
  // Everything that floats above the current screen: menus, text prompts, toasts,
  // the pairing code, the quick panel and the "lost connection" banner.
  import { api } from '../lib/api';
  import { focusInitial, onBack } from '../lib/nav';
  import { appById, attempt, goHome, moveMenu, saveSettings, toast, ui } from '../lib/store.svelte';
  import Icon from './Icon.svelte';
  import Keyboard from './Keyboard.svelte';

  let returnFocus: HTMLElement | null = null;

  function opened() {
    const a = document.activeElement as HTMLElement | null;
    if (!returnFocus && a && !a.closest('[data-nav-scope]')) returnFocus = a;
    setTimeout(() => focusInitial(), 0);
  }
  // Return focus to where it was, unless another overlay is now open.
  function closed() {
    setTimeout(() => {
      if (ui.menu || ui.prompt || ui.quick) return focusInitial();
      const el = returnFocus;
      returnFocus = null;
      if (el?.isConnected) el.focus();
      else focusInitial();
    }, 0);
  }

  $effect(() => {
    if (ui.menu || ui.prompt || ui.quick) opened();
  });

  $effect(() =>
    onBack(() => {
      if (ui.opening) {
        // Cancel: Home tells hearthd, so the app won't jump in front when it's ready.
        ui.opening = null;
        api.home().catch(() => {});
        return true;
      }
      if (ui.prompt) {
        ui.prompt = null;
      } else if (ui.menu) {
        ui.menu = null;
      } else if (ui.quick) {
        ui.quick = false;
      } else return false;
      closed();
      return true;
    }),
  );

  async function runItem(run: () => void | Promise<void>) {
    ui.menu = null;
    await run();
    closed();
  }

  async function finishPrompt() {
    const p = ui.prompt;
    if (!p) return;
    ui.prompt = null;
    await p.done(p.value);
    closed();
  }

  const running = $derived((ui.state?.running ?? []).map((id) => appById(id)).filter(Boolean));
  const casting = $derived(!!ui.state && Object.entries(ui.state.settings.casting).some(([k, v]) => k !== 'guests' && v));

  async function key(k: string) {
    await attempt(api.key(k));
  }
</script>

{#if ui.opening}
  <div class="opening" style="--c: {ui.opening.color}; --ink: {ui.opening.ink}">
    <div class="opening-mark">{ui.opening.name}</div>
    <div class="opening-dots"><span></span><span></span><span></span></div>
    <p class="opening-slow">Taking longer than usual… Press Back to return to Home.</p>
  </div>
{/if}

{#if ui.menu}
  <div class="scrim" data-nav-scope>
    <div class="menu">
      {#if ui.menu.title}<p class="mtitle dim">{ui.menu.title}</p>{/if}
      {#each ui.menu.items as item, i}
        <button class="mitem focusable" class:danger={item.danger} data-nav data-nav-default={i === 0 ? '' : undefined} onclick={() => runItem(item.run)}>
          {item.label}
        </button>
      {/each}
    </div>
  </div>
{/if}

{#if ui.prompt}
  <div class="scrim" data-nav-scope>
    <div class="prompt">
      <h2>{ui.prompt.title}</h2>
      <div class="field">{ui.prompt.secret ? '•'.repeat(ui.prompt.value.length) : ui.prompt.value}<span class="caret"></span></div>
      {#if ui.prompt.hint}<p class="dim hint">{ui.prompt.hint}</p>{/if}
      <Keyboard bind:value={ui.prompt.value} onenter={finishPrompt} url={ui.prompt.value.startsWith('http')} />
      <p class="dim hint"><Icon name="phone" size="1.125rem" /> You can also type this on your phone remote.</p>
    </div>
  </div>
{/if}

{#if ui.quick}
  <div class="scrim right" data-nav-scope>
    <aside class="quick">
      <h2>Quick panel</h2>
      {#if running.length}
        <p class="dim label">Now running</p>
        {#each running as a}
          <button class="qrow focusable" data-nav onclick={() => { ui.quick = false; closed(); attempt(api.open(a!.id)); }}>
            <span class="sw" style="background: {a!.color}"></span>{a!.name}<span class="dim go">Return</span>
          </button>
        {/each}
      {/if}
      <div class="qgrid" data-nav-row>
        <button class="qbtn focusable" data-nav data-nav-default onclick={() => key('voldown')}><Icon name="voldown" size="2rem" /><span>Vol −</span></button>
        <button class="qbtn focusable" data-nav onclick={() => key('volup')}><Icon name="volup" size="2rem" /><span>Vol +</span></button>
        <button class="qbtn focusable" data-nav onclick={() => key('mute')}><Icon name="mute" size="2rem" /><span>Mute</span></button>
      </div>
      <div class="qgrid" data-nav-row>
        <button class="qbtn focusable" data-nav onclick={() => attempt(api.cecAction('standby'), 'TV did not respond')}><Icon name="moon" size="2rem" /><span>TV off</span></button>
        <button class="qbtn focusable" data-nav onclick={() => { ui.quick = false; attempt(api.standby('sleep')); }}><Icon name="power" size="2rem" /><span>Sleep</span></button>
        <button class="qbtn focusable" data-nav onclick={() => { ui.quick = false; goHome(); }}><Icon name="tv" size="2rem" /><span>Home</span></button>
        {#if (ui.state?.running.length ?? 0) > 0}
          <button class="qbtn focusable" data-nav onclick={() => { ui.quick = false; moveMenu(); }}><Icon name="cast" size="2rem" /><span>Move to TV</span></button>
        {/if}
      </div>
      <button
        class="qrow focusable"
        data-nav
        onclick={() => {
          const on = !casting;
          saveSettings({ casting: { youtube: on, airplay: on, dlna: on, jellyfin: on } });
          toast(on ? 'Cast receiving on' : 'Cast receiving off');
        }}
      >
        <Icon name="cast" size="1.5rem" /> Cast receiving <span class="go" class:on={casting}>{casting ? 'On' : 'Off'}</span>
      </button>
    </aside>
  </div>
{/if}

{#if ui.pair}
  <div class="pair">
    <Icon name="phone" size="2.5rem" />
    <div>
      <p class="ptitle">Pair <b>{ui.pair.name}</b></p>
      <p class="dim">Enter this code on the phone</p>
    </div>
    <span class="code">{ui.pair.code}</span>
  </div>
{/if}

<div class="toasts" aria-live="polite">
  {#each ui.toasts as t (t.id)}
    <div class="toast">
      {#if t.icon}<span class="ticon">{t.icon}</span>{/if}
      <div>
        <p class="ttitle">{t.title}</p>
        {#if t.detail}<p class="dim tdetail">{t.detail}</p>{/if}
      </div>
    </div>
  {/each}
</div>

{#if !ui.connected}
  <div class="offline">Reconnecting to Hearth…</div>
{/if}

<style>
  .scrim {
    position: fixed;
    inset: 0;
    z-index: 50;
    background: rgb(0 0 0 / 0.55);
    display: grid;
    place-items: center;
    animation: fade var(--dur) var(--ease) both;
  }
  .scrim.right {
    place-items: stretch end;
  }
  @keyframes fade {
    from {
      opacity: 0;
    }
  }
  .menu {
    min-width: 26rem;
    padding: 1rem;
    border-radius: 1.5rem;
    background: var(--surface-raised);
    box-shadow: var(--shadow);
    display: grid;
    gap: 0.25rem;
    max-height: 80vh;
    overflow-y: auto;
    scrollbar-width: none;
  }
  .mtitle {
    font-size: 1.25rem;
    margin: 0.5rem 1.25rem 0.75rem;
    max-width: 30rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .mitem {
    text-align: left;
    font-size: 1.5rem;
    font-weight: 500;
    padding: 1rem 1.25rem;
    border-radius: 0.875rem;
  }
  .mitem:focus {
    background: var(--text);
    color: var(--bg);
    box-shadow: none;
  }
  .mitem.danger {
    color: var(--danger);
  }
  .mitem.danger:focus {
    background: var(--danger);
    color: #fff;
  }
  .prompt {
    padding: 2.5rem;
    border-radius: 1.5rem;
    background: var(--surface-raised);
    box-shadow: var(--shadow);
    max-width: 60rem;
  }
  .prompt h2 {
    margin: 0 0 1.25rem;
    font-size: 2rem;
  }
  .field {
    font-size: 1.75rem;
    padding: 1rem 1.25rem;
    border-radius: 0.875rem;
    background: var(--bg);
    margin-bottom: 1rem;
    min-height: 4rem;
    word-break: break-all;
  }
  .caret {
    display: inline-block;
    width: 0.15rem;
    height: 1.75rem;
    background: var(--accent);
    vertical-align: middle;
    margin-left: 0.15rem;
    animation: blink 1s steps(2) infinite;
  }
  @keyframes blink {
    50% {
      opacity: 0;
    }
  }
  .hint {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    font-size: 1.25rem;
    margin: 0 0 1.25rem;
  }
  .prompt .hint:last-child {
    margin: 1.5rem 0 0;
  }
  .quick {
    width: 32rem;
    height: 100%;
    background: var(--surface-raised);
    padding: var(--safe-y) 2.5rem;
    display: flex;
    flex-direction: column;
    gap: 1rem;
    box-shadow: var(--shadow);
    animation: slide calc(var(--dur) * 1.3) var(--ease) both;
  }
  @keyframes slide {
    from {
      transform: translateX(100%);
    }
  }
  .quick h2 {
    margin: 0 0 1rem;
    font-size: 2rem;
  }
  .label {
    font-size: 1.125rem;
    margin: 0;
  }
  .qrow {
    display: flex;
    align-items: center;
    gap: 1rem;
    font-size: 1.375rem;
    font-weight: 500;
    padding: 1rem 1.25rem;
    border-radius: 0.875rem;
    background: var(--surface);
    text-align: left;
  }
  .qrow:focus,
  .qbtn:focus {
    background: var(--text);
    color: var(--bg);
  }
  .sw {
    width: 1.25rem;
    height: 1.25rem;
    border-radius: 0.3rem;
  }
  .go {
    margin-left: auto;
    font-size: 1.125rem;
  }
  .go.on {
    color: var(--accent);
  }
  .qrow:focus .go {
    color: inherit;
  }
  .qgrid {
    display: grid;
    grid-template-columns: repeat(3, 1fr);
    gap: 0.75rem;
  }
  .qbtn {
    display: grid;
    justify-items: center;
    gap: 0.5rem;
    padding: 1.25rem 0;
    border-radius: 0.875rem;
    background: var(--surface);
    font-size: 1.125rem;
  }
  .pair {
    position: fixed;
    z-index: 60;
    left: 50%;
    bottom: var(--safe-y);
    transform: translateX(-50%);
    display: flex;
    align-items: center;
    gap: 1.5rem;
    padding: 1.5rem 2rem;
    border-radius: 1.5rem;
    background: var(--surface-raised);
    box-shadow: var(--shadow);
  }
  .pair p {
    margin: 0;
    font-size: 1.375rem;
  }
  .ptitle {
    font-weight: 500;
  }
  .code {
    font-size: 3rem;
    font-weight: 700;
    letter-spacing: 0.4em;
    font-variant-numeric: tabular-nums;
    margin-left: 1rem;
    color: var(--accent);
  }
  .toasts {
    position: fixed;
    z-index: 70;
    top: var(--safe-y);
    right: var(--safe-x);
    display: grid;
    gap: 0.75rem;
    justify-items: end;
  }
  .toast {
    display: flex;
    gap: 1rem;
    align-items: center;
    max-width: 34rem;
    padding: 1.125rem 1.5rem;
    border-radius: 1.125rem;
    background: var(--surface-raised);
    box-shadow: var(--shadow);
    animation: drop calc(var(--dur) * 1.3) var(--ease) both;
  }
  @keyframes drop {
    from {
      opacity: 0;
      transform: translateY(-1rem);
    }
  }
  .ticon {
    font-size: 1.75rem;
  }
  .toast p {
    margin: 0;
  }
  .ttitle {
    font-size: 1.375rem;
    font-weight: 600;
  }
  .tdetail {
    font-size: 1.125rem;
    margin-top: 0.25rem !important;
  }
  .offline {
    position: fixed;
    z-index: 80;
    left: 50%;
    top: var(--safe-y);
    transform: translateX(-50%);
    padding: 0.75rem 1.5rem;
    border-radius: 999px;
    background: var(--danger);
    color: #fff;
    font-size: 1.25rem;
    font-weight: 600;
  }
  /* App launch splash: the service's colour and name while its window starts. */
  .opening {
    position: fixed;
    inset: 0;
    z-index: 50;
    display: grid;
    place-content: center;
    justify-items: center;
    gap: 3rem;
    background: radial-gradient(60% 60% at 50% 45%, color-mix(in srgb, var(--c) 35%, var(--bg)), var(--bg) 75%);
    animation: opening-in 220ms var(--ease) both;
  }
  @keyframes opening-in {
    from {
      opacity: 0;
    }
  }
  .opening-mark {
    min-width: 22rem;
    padding: 2.5rem 3.5rem;
    border-radius: 1.75rem;
    background: var(--c);
    color: var(--ink);
    font-size: 3rem;
    font-weight: 800;
    letter-spacing: -0.02em;
    text-align: center;
    box-shadow: 0 2rem 5rem rgb(0 0 0 / 0.45);
    animation: opening-pop 420ms var(--ease) both;
  }
  @keyframes opening-pop {
    from {
      transform: scale(0.92);
      opacity: 0;
    }
  }
  /* Appears only if the app is still starting after 10 seconds. */
  .opening-slow {
    margin: 0;
    font-size: 1.375rem;
    color: var(--text-dim);
    animation: opening-slow 400ms var(--ease) 10s both;
  }
  @keyframes opening-slow {
    from {
      opacity: 0;
    }
    to {
      opacity: 1;
    }
  }
  .opening-dots {
    display: flex;
    gap: 0.75rem;
  }
  .opening-dots span {
    width: 0.75rem;
    height: 0.75rem;
    border-radius: 50%;
    background: var(--text);
    opacity: 0.25;
    animation: opening-dot 1.2s ease-in-out infinite;
  }
  .opening-dots span:nth-child(2) {
    animation-delay: 0.2s;
  }
  .opening-dots span:nth-child(3) {
    animation-delay: 0.4s;
  }
  @keyframes opening-dot {
    50% {
      opacity: 1;
    }
  }
</style>
