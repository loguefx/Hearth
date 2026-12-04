<script lang="ts">
  // Learn an infrared remote: press each button once when asked. While learning, the remote's
  // presses come here only; move with another remote, a keyboard or the phone remote to skip.
  import { api } from '../lib/api';
  import { focusInitial, onBack } from '../lib/nav';
  import { attempt, toast, ui } from '../lib/store.svelte';

  let { ondone }: { ondone: () => void } = $props();

  const labels: Record<string, [string, string]> = {
    up: ['▲', 'Up'], down: ['▼', 'Down'], left: ['◀', 'Left'], right: ['▶', 'Right'], ok: ['●', 'OK / Select'],
    back: ['↩', 'Back'], home: ['⌂', 'Home'], menu: ['☰', 'Menu'], playpause: ['⏯', 'Play / Pause'],
    volup: ['+', 'Volume up'], voldown: ['−', 'Volume down'], mute: ['🔇', 'Mute'], power: ['⏻', 'Power'],
    rewind: ['⏪', 'Rewind'], forward: ['⏩', 'Fast forward'],
  };
  const required = ['up', 'down', 'left', 'right', 'ok', 'back'];
  let keys = $state<string[]>([]);
  let i = $state(0);
  let learned = $state<Record<string, string>>({});
  let note = $state('');
  let started = $state(false);
  const cur = $derived(keys[i]);

  $effect(() => {
    api.irState().then((s) => (keys = s.keys));
    attempt(api.irLearn(), "Couldn't start learning").then((r) => (r ? (started = true) : ondone()));
    setTimeout(() => focusInitial('ir-skip'), 50);
    const off = onBack(() => {
      quit();
      return true;
    });
    return () => {
      off();
      api.irStop().catch(() => {});
    };
  });

  // Each button press from the receiver (once: moving to the next button doesn't re-read it).
  let handled = 0;
  $effect(() => {
    const scan = ui.irScan;
    if (!scan || !cur || scan.at === handled) return;
    handled = scan.at;
    const used = Object.entries(learned).find(([, c]) => c === scan.code);
    if (used) {
      note = `That button is already ${labels[used[0]][1]}. Press ${labels[cur][1]}.`;
      return;
    }
    learned = { ...learned, [cur]: scan.code };
    note = '';
    advance();
  });

  function advance() {
    if (i + 1 < keys.length) i++;
    else save();
  }
  function skip() {
    if (required.includes(cur) && !learned[cur]) {
      note = `${labels[cur][1]} is needed to use the remote.`;
      return;
    }
    advance();
  }
  async function save() {
    if (await attempt(api.irSave(learned), "Couldn't save the remote")) {
      toast('Your remote is ready', `${Object.keys(learned).length} buttons learned.`, '✓');
      ondone();
    }
  }
  function quit() {
    api.irStop().catch(() => {});
    ondone();
  }
</script>

<div class="ir" data-nav-scope>
  <h1>Set up your remote</h1>
  {#if !started}
    <p class="dim">Getting the receiver ready…</p>
  {:else if cur}
    <p class="dim">Point your remote at the TV box and press the button shown.</p>
    <div class="big" aria-live="polite">
      <span class="sym">{labels[cur][0]}</span>
      <span class="what">Press <b>{labels[cur][1]}</b></span>
    </div>
    <p class="note" role="status">{note}</p>
    <div class="done">
      {#each keys as k, n}<span class:ok={learned[k]} class:cur={n === i} title={labels[k][1]}>{labels[k][0]}</span>{/each}
    </div>
    <div class="actions" data-nav-row>
      <button class="pill focusable" data-nav data-nav-id="ir-skip" onclick={skip}>{required.includes(cur) ? 'Skip' : "My remote doesn't have it"}</button>
      {#if required.every((k) => learned[k])}<button class="pill primary focusable" data-nav onclick={save}>Done</button>{/if}
      <button class="pill focusable" data-nav onclick={quit}>Cancel</button>
    </div>
  {/if}
</div>

<style>
  .ir {
    position: fixed;
    inset: 0;
    z-index: 920;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    background: var(--bg);
    text-align: center;
  }
  h1 {
    margin: 0;
    font-size: 3rem;
  }
  .big {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 1rem;
    margin-top: 3rem;
  }
  .sym {
    display: grid;
    place-items: center;
    width: 10rem;
    height: 10rem;
    border-radius: 50%;
    background: var(--surface-raised);
    font-size: 4.5rem;
    animation: pulse 1.6s ease-in-out infinite;
  }
  @keyframes pulse {
    50% {
      box-shadow: 0 0 0 1.5rem rgb(122 162 255 / 0.15);
    }
  }
  .what {
    font-size: 2.25rem;
  }
  .note {
    min-height: 2rem;
    color: #ffb547;
    font-size: 1.375rem;
  }
  .done {
    display: flex;
    gap: 0.75rem;
    margin: 1rem 0 2.5rem;
  }
  .done span {
    display: grid;
    place-items: center;
    width: 3rem;
    height: 3rem;
    border-radius: 50%;
    background: var(--surface);
    opacity: 0.45;
    font-size: 1.25rem;
  }
  .done span.ok {
    background: #2f7d4f;
    color: #fff;
    opacity: 1;
  }
  .done span.cur {
    outline: 0.15rem solid var(--accent);
    opacity: 1;
  }
  .actions {
    display: flex;
    gap: 1rem;
  }
</style>
