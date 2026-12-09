<script lang="ts">
  // A kids profile's watching time for today is used up.
  import { api } from '../lib/api';
  import { focusInitial, onBack } from '../lib/nav';
  import { askPIN, loadState, toast, ui } from '../lib/store.svelte';

  const p = $derived(ui.state!.profile);
  $effect(() => {
    setTimeout(() => focusInitial('tu-switch'), 0);
    return onBack(() => true); // nowhere to go back to
  });
  function more() {
    ui.menu = {
      title: 'How much more time?',
      items: [15, 30, 60].map((m) => ({
        label: `${m} minutes`,
        run: () =>
          askPIN('Parent PIN', p.asleep ? `${p.name} stays up ${m} more minutes` : `${m} more minutes for ${p.name} today`, async (pin) => {
            await api.parentExtend(m, pin);
            await loadState();
            toast(p.asleep ? `${m} more minutes before bed` : `${m} more minutes`, undefined, '⏱');
          }),
      })),
    };
  }
</script>

<div class="tu" data-nav-scope>
  <div class="moon" aria-hidden="true">🌙</div>
  {#if p.asleep}
    <h1>Bedtime, {p.name}</h1>
    <p class="dim">Sleep well! The TV is back at {p.wakeUp}.</p>
  {:else}
    <h1>That's all for today, {p.name}</h1>
    <p class="dim">Your watching time is used up. See you tomorrow!</p>
  {/if}
  <div class="actions" data-nav-row>
    <button class="pill primary focusable" data-nav data-nav-id="tu-switch" onclick={() => (ui.picker = true)}>Switch profile</button>
    <button class="pill focusable" data-nav onclick={more}>{p.asleep ? 'Stay up a bit' : 'More time'}</button>
  </div>
</div>

<style>
  .tu {
    position: fixed;
    inset: 0;
    z-index: 880;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    background: radial-gradient(ellipse at 50% 35%, #1c2340, #07090f 70%);
    color: #fff;
    text-align: center;
  }
  .moon {
    font-size: 7rem;
  }
  h1 {
    margin: 1.5rem 0 0;
    font-size: 3.5rem;
  }
  p {
    font-size: 1.75rem;
  }
  /* Always dark, whatever the theme. */
  .tu .pill {
    background: rgb(255 255 255 / 0.12);
    color: #fff;
  }
  .tu .pill:focus {
    background: #fff;
    color: #0b0d14;
  }
  .actions {
    display: flex;
    gap: 1.25rem;
    margin-top: 2.5rem;
  }
</style>
