<script lang="ts">
  import Icon from './Icon.svelte';

  let {
    value = $bindable(''),
    onenter,
    url = false,
  }: { value: string; onenter?: () => void; url?: boolean } = $props();

  let shift = $state(false);
  let symbols = $state(false);

  const letters = ['abcdefghijklm', 'nopqrstuvwxyz', '1234567890'];
  const syms = ['.-_@:/?&=#%+', "!$*()[]{}~'\",", '1234567890'];
  const rows = $derived((symbols ? syms : letters).map((r) => [...r]));

  function press(k: string) {
    value += shift ? k.toUpperCase() : k;
    if (shift) shift = false;
  }
</script>

<div class="kb">
  {#each rows as row, ri}
    <div class="krow" data-nav-row data-nav-grid>
      {#each row as k, ki}
        <button class="key focusable" data-nav data-nav-id={`kb-${ri}-${ki}`} data-nav-default={ri === 0 && ki === 0 ? '' : undefined} onclick={() => press(k)}>
          {shift ? k.toUpperCase() : k}
        </button>
      {/each}
    </div>
  {/each}
  <div class="krow" data-nav-row data-nav-grid>
    <button class="key wide focusable" class:on={shift} data-nav data-nav-id="kb-shift" onclick={() => (shift = !shift)}>⇧</button>
    <button class="key wide focusable" data-nav data-nav-id="kb-sym" onclick={() => (symbols = !symbols)}>{symbols ? 'abc' : '#+='}</button>
    {#if url}
      <button class="key wide focusable" data-nav data-nav-id="kb-dotcom" onclick={() => (value += '.com')}>.com</button>
    {/if}
    <button class="key space focusable" data-nav data-nav-id="kb-space" onclick={() => (value += ' ')} aria-label="Space"><Icon name="space" /></button>
    <button class="key wide focusable" data-nav data-nav-id="kb-del" onclick={() => (value = value.slice(0, -1))} aria-label="Delete"><Icon name="backspace" /></button>
    {#if onenter}
      <button class="key wide go focusable" data-nav data-nav-id="kb-enter" onclick={onenter}>Done</button>
    {/if}
  </div>
</div>

<style>
  .kb {
    display: grid;
    gap: 0.5rem;
  }
  .krow {
    display: flex;
    gap: 0.5rem;
  }
  .key {
    width: 3.5rem;
    height: 3.5rem;
    border-radius: 0.75rem;
    background: var(--surface);
    font-size: 1.5rem;
    font-weight: 500;
    display: grid;
    place-items: center;
  }
  .key:focus {
    background: var(--text);
    color: var(--bg);
    transform: scale(1.08);
  }
  .wide {
    width: auto;
    padding: 0 1.25rem;
    font-size: 1.25rem;
  }
  .space {
    flex: 1;
  }
  .on {
    color: var(--accent);
  }
  .go {
    background: var(--accent);
    color: var(--accent-ink);
    font-weight: 700;
  }
</style>
