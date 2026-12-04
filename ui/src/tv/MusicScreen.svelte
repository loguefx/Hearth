<script lang="ts">
  // Spotify Connect: what's playing, full screen, like a Chromecast. Any button hides it until
  // the next song; it drifts slowly so nothing sits still on an OLED screen.
  import { intercept, onTyping } from '../lib/nav';
  import { ui } from '../lib/store.svelte';

  const sp = $derived(ui.spotify);
  let pos = $state(0);
  $effect(() => {
    if (!sp) return;
    const base = sp.position, at = Date.now(), playing = sp.playing, dur = sp.duration;
    pos = base;
    if (!playing) return;
    const t = setInterval(() => (pos = Math.min(dur || Infinity, base + (Date.now() - at) / 1000)), 500);
    return () => clearInterval(t);
  });
  $effect(() => {
    const hide = () => ((ui.musicHidden = sp?.title ?? ''), true);
    const a = intercept(hide);
    const b = onTyping(hide);
    return () => (a(), b());
  });
  const clock = (s: number) => `${Math.floor(s / 60)}:${String(Math.floor(s % 60)).padStart(2, '0')}`;
</script>

{#if sp}
  <div class="music" role="dialog" aria-label="Now playing on Spotify">
    {#if sp.cover}<div class="bg" style="background-image: url({sp.cover})"></div>{/if}
    <div class="shade"></div>
    <div class="content">
      {#if sp.cover}<img class="cover" src={sp.cover} alt="" />{:else}<div class="cover none">♪</div>{/if}
      <div class="text">
        <p class="from">Spotify{sp.client ? ` · playing from ${sp.client}` : ''}{sp.playing ? '' : ' · Paused'}</p>
        <h1>{sp.title}</h1>
        <p class="artists">{sp.artists}</p>
        {#if sp.album}<p class="album">{sp.album}</p>{/if}
        {#if sp.duration > 0}
          <div class="bar"><span style="width: {(pos / sp.duration) * 100}%"></span></div>
          <p class="times"><span>{clock(pos)}</span><span>{clock(sp.duration)}</span></p>
        {/if}
      </div>
    </div>
  </div>
{/if}

<style>
  .music {
    position: fixed;
    inset: 0;
    z-index: 900;
    background: #000;
    overflow: hidden;
    animation: in 0.6s ease both;
  }
  @keyframes in {
    from {
      opacity: 0;
    }
  }
  .bg {
    position: absolute;
    inset: -10%;
    background-size: cover;
    background-position: center;
    filter: blur(5rem) saturate(1.4);
    opacity: 0.55;
  }
  .shade {
    position: absolute;
    inset: 0;
    background: radial-gradient(120% 100% at 30% 50%, transparent 30%, rgb(0 0 0 / 0.6));
  }
  .content {
    position: absolute;
    inset: 0;
    display: flex;
    align-items: center;
    gap: 5rem;
    padding: 0 9rem;
    animation: drift 120s ease-in-out infinite alternate;
  }
  @keyframes drift {
    to {
      transform: translate(2.5rem, -1.5rem);
    }
  }
  .cover {
    flex: none;
    width: 30rem;
    height: 30rem;
    border-radius: 1.25rem;
    object-fit: cover;
    box-shadow: 0 2rem 6rem rgb(0 0 0 / 0.6);
  }
  .cover.none {
    display: grid;
    place-items: center;
    font-size: 8rem;
    background: rgb(255 255 255 / 0.08);
    color: #fff;
  }
  .text {
    min-width: 0;
    color: #fff;
  }
  .from {
    margin: 0 0 1rem;
    font-size: 1.375rem;
    font-weight: 600;
    color: #1ed760;
  }
  h1 {
    margin: 0;
    font-size: 4.5rem;
    line-height: 1.05;
    letter-spacing: -0.02em;
  }
  .artists {
    margin: 1rem 0 0;
    font-size: 2.25rem;
    font-weight: 600;
    opacity: 0.9;
  }
  .album {
    margin: 0.5rem 0 0;
    font-size: 1.625rem;
    opacity: 0.6;
  }
  .bar {
    margin-top: 3rem;
    width: 40rem;
    height: 0.375rem;
    border-radius: 999px;
    background: rgb(255 255 255 / 0.2);
    overflow: hidden;
  }
  .bar span {
    display: block;
    height: 100%;
    background: #fff;
  }
  .times {
    width: 40rem;
    display: flex;
    justify-content: space-between;
    margin: 0.75rem 0 0;
    font-size: 1.25rem;
    opacity: 0.7;
    font-variant-numeric: tabular-nums;
  }
  :global([data-motion='reduced']) .content {
    animation: none;
  }
</style>
