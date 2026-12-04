<script lang="ts">
  // The parent PIN, entered with the remote (a number pad to move around), a keyboard or the
  // remote's number buttons.
  import { focusInitial, onBack, onTyping } from '../lib/nav';
  import { ui } from '../lib/store.svelte';

  const req = $derived(ui.pin!);
  let pin = $state('');
  let error = $state('');
  let busy = $state(false);

  async function submit() {
    if (busy || pin.length < 4) return;
    busy = true;
    const err = await req.submit(pin).catch((e: Error) => e.message);
    busy = false;
    if (err) {
      error = err;
      pin = '';
      return;
    }
    ui.pin = null;
  }
  function press(k: string) {
    error = '';
    if (k === '⌫') pin = pin.slice(0, -1);
    else if (k === 'OK') submit();
    else if (pin.length < 8) {
      pin += k;
      if (pin.length === 8) submit();
    }
  }
  $effect(() => {
    setTimeout(() => focusInitial('pin-1'), 0);
    const a = onBack(() => {
      ui.pin = null;
      req.cancel?.();
      return true;
    });
    const b = onTyping((e) => {
      if (/^[0-9]$/.test(e.key)) press(e.key);
      else if (e.key === 'Backspace') press('⌫');
      else if (e.key === 'Enter') submit();
      else return false;
      return true;
    });
    return () => (a(), b());
  });
  const keys = ['1', '2', '3', '4', '5', '6', '7', '8', '9', '⌫', '0', 'OK'];
</script>

<div class="scrim" data-nav-scope role="dialog" aria-label={req.title}>
  <div class="box">
    <h2>{req.title}</h2>
    {#if req.detail}<p class="dim detail">{req.detail}</p>{/if}
    <div class="dots" aria-live="polite">
      {#each { length: Math.max(4, pin.length) } as _, i}<span class:on={i < pin.length}></span>{/each}
    </div>
    <p class="error" role="alert">{error}</p>
    <div class="pad">
      {#each [0, 1, 2, 3] as row}
        <div class="row" data-nav-row>
          {#each keys.slice(row * 3, row * 3 + 3) as k}
            <button class="key focusable" class:ok={k === 'OK'} data-nav data-nav-id={'pin-' + k} disabled={busy || (k === 'OK' && pin.length < 4)} onclick={() => press(k)}>{k}</button>
          {/each}
        </div>
      {/each}
    </div>
  </div>
</div>

<style>
  .scrim {
    position: fixed;
    inset: 0;
    z-index: 950;
    display: grid;
    place-items: center;
    background: rgb(0 0 0 / 0.72);
    backdrop-filter: blur(1rem);
  }
  .box {
    text-align: center;
    padding: 3rem 4rem;
    border-radius: calc(var(--radius) * 2);
    background: var(--bg);
    color: var(--text);
    box-shadow: 0 2rem 6rem rgb(0 0 0 / 0.5);
  }
  h2 {
    margin: 0;
    font-size: 2.5rem;
  }
  .detail {
    margin: 0.75rem 0 0;
    font-size: 1.375rem;
  }
  .dots {
    display: flex;
    justify-content: center;
    gap: 1.25rem;
    margin-top: 2.5rem;
  }
  .dots span {
    width: 1.25rem;
    height: 1.25rem;
    border-radius: 50%;
    border: 0.15rem solid var(--text);
    opacity: 0.5;
  }
  .dots span.on {
    background: var(--text);
    opacity: 1;
  }
  .error {
    min-height: 2rem;
    margin: 1rem 0;
    color: #ff8a8a;
    font-size: 1.25rem;
  }
  .pad {
    display: inline-flex;
    flex-direction: column;
    gap: 1rem;
  }
  .row {
    display: flex;
    gap: 1rem;
  }
  .key {
    width: 6rem;
    height: 5rem;
    border-radius: var(--radius);
    background: var(--surface-raised);
    color: var(--text);
    font-size: 2rem;
    font-weight: 600;
    border: 0;
  }
  .key.ok {
    background: var(--accent);
    color: var(--on-accent, #fff);
    font-size: 1.5rem;
  }
  .key:disabled {
    opacity: 0.4;
  }
</style>
