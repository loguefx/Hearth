<script lang="ts">
  // Ambient screensaver: after a few idle minutes on Hearth's own screens, slowly panning
  // artwork from your library with the time. The clock changes corner with every picture,
  // so nothing sits still on an OLED panel. The first press only wakes it.
  import { untrack } from 'svelte';
  import { api, type Featured } from '../lib/api';
  import { blur } from '../lib/blurhash';
  import { intercept, onTyping } from '../lib/nav';
  import { ui } from '../lib/store.svelte';
  import Fireplace from './Fireplace.svelte';

  let active = $state(false);
  let forcedFire = $state(false); // turned on from a phone ("fireplace in every room")
  const style = $derived(ui.state?.settings.screensaverStyle ?? '');
  const fire = $derived(forcedFire || style === 'fire' || style === 'fire-sound');
  $effect(() => {
    const f = ui.fireplace;
    if (!f) return;
    untrack(() => {
      if (f.on) {
        forcedFire = true;
        start();
      } else if (active) wake();
    });
  });
  let pics = $state<Featured[]>([]);
  let n = $state(0);
  let now = $state(new Date());

  const minutes = $derived(ui.state?.settings.setupDone ? (ui.state.settings.screensaver ?? 5) : 0);
  const pic = $derived(pics.length ? pics[n % pics.length] : null);
  const corner = $derived(['br', 'bl', 'tr', 'tl'][n % 4]);
  const clock = $derived(now.toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' }));
  const date = $derived(now.toLocaleDateString([], { weekday: 'long', month: 'long', day: 'numeric' }));

  // Idle tracking: key presses here, plus remote/phone activity reported by hearthd.
  let last = Date.now();
  const bump = () => (last = Date.now());
  $effect(() => {
    void ui.activity;
    bump();
    if (untrack(() => active)) wake();
  });
  $effect(() => {
    addEventListener('keydown', bump, true);
    addEventListener('mousemove', bump, { passive: true });
    return () => {
      removeEventListener('keydown', bump, true);
      removeEventListener('mousemove', bump);
    };
  });
  $effect(() => {
    if (!minutes) return;
    const t = setInterval(() => {
      if (!active && !ui.opening && !ui.standby && !ui.spotify?.playing && Date.now() - last > minutes * 60_000) start();
    }, 10_000);
    return () => clearInterval(t);
  });

  // Dev only: open with #saver to see it right away.
  $effect(() => {
    if (ui.state?.dev && location.hash === '#saver') setTimeout(start, 500);
  });

  async function start() {
    active = true;
    n = Math.floor(Math.random() * 4);
    pics = (await api.featured().catch(() => [])).filter((f) => f.backdrop);
  }
  function wake() {
    active = false;
    forcedFire = false;
    bump();
  }

  // While showing: swallow the press that wakes it (keyboard, remote, phone).
  $effect(() => {
    if (!active) return;
    const offKey = onTyping(() => (wake(), true));
    const offAction = intercept(() => (wake(), true));
    const onMouse = () => wake();
    addEventListener('mousemove', onMouse, { once: true });
    const tick = setInterval(() => (now = new Date()), 10_000);
    const next = setInterval(() => n++, 14_000);
    return () => {
      offKey();
      offAction();
      removeEventListener('mousemove', onMouse);
      clearInterval(tick);
      clearInterval(next);
    };
  });
</script>

{#if active}
  <div class="saver" role="presentation">
    {#if fire}
      <Fireplace sound={forcedFire || style === 'fire-sound'} />
    {:else if pic}
      {#key n}
        <img class="art" class:alt={n % 2 === 1} src={pic.backdrop} alt="" use:blur={pic.backdropHash} />
      {/key}
    {:else}
      <div class="glow" aria-hidden="true"></div>
    {/if}
    <div class="shade"></div>
    {#key corner}
      <div class="info {corner}">
        <div class="clock">{clock}</div>
        <div class="date">{date}</div>
        {#if pic && !fire}<div class="title">{pic.type === 'Episode' && pic.subtitle ? pic.subtitle.split(' · ')[0] : pic.title}</div>{/if}
      </div>
    {/key}
  </div>
{/if}

<style>
  .saver {
    position: fixed;
    inset: 0;
    z-index: 1000;
    background: #000;
    overflow: hidden;
    animation: in 1.5s ease both;
  }
  @keyframes in {
    from {
      opacity: 0;
    }
  }
  .art {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    object-fit: cover;
    background-size: cover;
    animation:
      in 2s ease both,
      drift 16s linear both;
  }
  .art.alt {
    animation:
      in 2s ease both,
      drift-alt 16s linear both;
  }
  @keyframes drift {
    from {
      transform: scale(1.12) translate(-2%, -1%);
    }
    to {
      transform: scale(1.02) translate(1.5%, 1%);
    }
  }
  @keyframes drift-alt {
    from {
      transform: scale(1.02) translate(1.5%, -1%);
    }
    to {
      transform: scale(1.12) translate(-1.5%, 1%);
    }
  }
  .glow {
    position: absolute;
    inset: -20%;
    background:
      radial-gradient(40% 40% at 30% 40%, color-mix(in srgb, var(--accent) 35%, transparent), transparent 70%),
      radial-gradient(35% 35% at 70% 60%, rgb(255 140 90 / 0.25), transparent 70%);
    animation: wander 40s ease-in-out infinite alternate;
  }
  @keyframes wander {
    to {
      transform: translate(8%, -6%) rotate(20deg);
    }
  }
  .shade {
    position: absolute;
    inset: 0;
    background: radial-gradient(120% 90% at 50% 50%, transparent 55%, rgb(0 0 0 / 0.55));
  }
  .info {
    position: absolute;
    color: #fff;
    text-shadow: 0 0.25rem 2rem rgb(0 0 0 / 0.6);
    animation: in 2s ease both;
  }
  .br {
    right: var(--safe-x);
    bottom: var(--safe-y);
    text-align: right;
  }
  .bl {
    left: var(--safe-x);
    bottom: var(--safe-y);
  }
  .tr {
    right: var(--safe-x);
    top: var(--safe-y);
    text-align: right;
  }
  .tl {
    left: var(--safe-x);
    top: var(--safe-y);
  }
  .clock {
    font-size: 6rem;
    font-weight: 300;
    letter-spacing: -0.03em;
    line-height: 1;
    font-variant-numeric: tabular-nums;
  }
  .date {
    font-size: 1.75rem;
    font-weight: 500;
    opacity: 0.85;
    margin-top: 0.5rem;
  }
  .title {
    margin-top: 1.25rem;
    font-size: 1.25rem;
    opacity: 0.7;
  }
  :global([data-motion='reduced']) .art,
  :global([data-motion='reduced']) .glow {
    animation: in 2s ease both;
  }
</style>
