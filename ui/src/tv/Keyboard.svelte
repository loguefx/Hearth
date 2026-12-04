<script lang="ts">
  // On-screen keyboard laid out for a remote: a 7-wide grid with the actions one press to
  // the right of every row. A USB/Bluetooth keyboard (or the phone remote's backspace) types
  // straight into it as well.
  import Icon from './Icon.svelte';
  import { onTyping } from '../lib/nav';

  let {
    value = $bindable(''),
    onenter,
    url = false,
    autocap = false,
  }: { value: string; onenter?: () => void; url?: boolean; autocap?: boolean } = $props();

  type Page = 'abc' | '123' | 'sym';
  let page = $state<Page>('abc');
  // Shift: off → next letter only → caps lock → off.
  let shift = $state<'off' | 'once' | 'lock'>('off');
  // Enter submits only after typing on a real keyboard; otherwise it's the remote's OK.
  let typedPhysically = false;

  const pages: Record<Page, string[]> = {
    abc: ['abcdefg', 'hijklmn', 'opqrstu', 'vwxyz.-'],
    '123': ['1234567', '890.-_@', '/:?&=#%', "+!$*()'"],
    sym: ['`",;<>[', '\\]^{|}~', '€£¥¢§°±', '×÷¡¿«»…'],
  };
  const rows = $derived(
    pages[page].map((r, ri) => {
      const keys = [...r];
      if (url && page === 'abc' && ri === 3) keys.splice(5, 2, '.', '/');
      return keys;
    }),
  );
  const upper = $derived(page === 'abc' && shift !== 'off');

  // Capitalize the first letter of each word where asked (the TV's name).
  $effect.pre(() => {
    if (autocap && shift === 'off' && (value === '' || value.endsWith(' '))) shift = 'once';
  });

  function insert(text: string) {
    value += text;
    if (shift === 'once') shift = 'off';
  }
  function press(k: string) {
    insert(upper ? k.toUpperCase() : k);
  }
  function del() {
    value = value.slice(0, -1);
  }
  function cycleShift() {
    shift = shift === 'off' ? 'once' : shift === 'once' ? 'lock' : 'off';
  }

  // The newest keyboard on screen (e.g. a prompt over Search) takes physical typing.
  $effect(() =>
    onTyping((e) => {
      if (e.key.length === 1) {
        typedPhysically = true;
        insert(e.key);
        return true;
      }
      if (e.key === 'Backspace') {
        if (value) {
          del();
          return true;
        }
        // Empty: Back — but not while held down, or for someone typing on a real keyboard (Esc is Back).
        return e.repeat || typedPhysically;
      }
      if (e.key === 'Enter' && typedPhysically && onenter) {
        if (!e.repeat) onenter();
        return true;
      }
      return false;
    }),
  );
</script>

<div class="kb">
  {#each rows as row, ri}
    <div class="krow" data-nav-row data-nav-grid>
      {#each row as k, ki}
        <button
          class="key focusable"
          data-nav
          data-nav-id={`kb-${ri}-${ki}`}
          data-nav-default={ri === 0 && ki === 0 ? '' : undefined}
          onclick={() => press(k)}>{upper ? k.toUpperCase() : k}</button
        >
      {/each}
      <span class="gap"></span>
      {#if ri === 0}
        <button class="key act focusable" data-nav data-nav-id="kb-del" onclick={del}>
          <Icon name="backspace" size="1.5rem" /><span>Delete</span>
        </button>
      {:else if ri === 1}
        <button class="key act focusable" data-nav data-nav-id="kb-space" onclick={() => insert(' ')}>
          <Icon name="space" size="1.5rem" /><span>Space</span>
        </button>
      {:else if ri === 2}
        <!-- The same two buttons on every page, so focus stays put when the page changes. -->
        <button
          class="key half focusable"
          class:on={page === 'abc' && shift !== 'off'}
          class:lock={page === 'abc' && shift === 'lock'}
          data-nav
          data-nav-id="kb-mod"
          aria-label={page === 'abc' ? (shift === 'lock' ? 'Caps lock on' : 'Shift') : undefined}
          onclick={() => (page === 'abc' ? cycleShift() : (page = page === '123' ? 'sym' : '123'))}
          >{page === 'abc' ? '⇧' : page === '123' ? '#+=' : '123'}</button
        >
        <button class="key half focusable" data-nav data-nav-id="kb-page" onclick={() => (page = page === 'abc' ? '123' : 'abc')}
          >{page === 'abc' ? '123' : 'abc'}</button
        >
      {:else if onenter}
        <button class="key act go focusable" data-nav data-nav-id="kb-enter" onclick={onenter}>Done</button>
      {:else}
        <button class="key act focusable" data-nav data-nav-id="kb-clear" class:dim={!value} onclick={() => (value = '')}>
          <Icon name="close" size="1.5rem" /><span>Clear</span>
        </button>
      {/if}
    </div>
  {/each}
</div>

<style>
  .kb {
    --k: 4.5rem;
    --g: 0.5rem;
    display: grid;
    gap: var(--g);
    width: max-content;
  }
  .krow {
    display: flex;
    gap: var(--g);
  }
  .gap {
    width: calc(var(--g) * 2);
  }
  .key {
    width: var(--k);
    height: var(--k);
    border-radius: 1rem;
    background: var(--surface);
    font-size: 1.75rem;
    font-weight: 500;
    display: grid;
    place-items: center;
    transition:
      transform 0.12s ease,
      background 0.12s ease,
      color 0.12s ease;
  }
  .key:focus {
    background: var(--text);
    color: var(--bg);
    transform: scale(1.08);
    box-shadow: 0 0.5rem 1.5rem rgb(0 0 0 / 0.45);
  }
  .act {
    width: calc(var(--k) * 2.5 + var(--g));
    display: flex;
    align-items: center;
    justify-content: flex-start;
    gap: 0.75rem;
    padding: 0 1.25rem;
    font-size: 1.25rem;
    font-weight: 600;
  }
  .half {
    width: calc((var(--k) * 2.5 + var(--g) - var(--g)) / 2);
    font-size: 1.25rem;
    font-weight: 600;
  }
  .on {
    color: var(--accent);
  }
  .lock {
    box-shadow: inset 0 -0.25rem 0 var(--accent);
  }
  .key.on:focus {
    color: var(--accent-ink);
    background: var(--accent);
  }
  .go {
    justify-content: center;
    background: var(--accent);
    color: var(--accent-ink);
    font-weight: 700;
  }
  .go:focus {
    background: var(--text);
  }
  .key.dim:not(:focus) {
    opacity: 0.45;
  }
</style>
