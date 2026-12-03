<script lang="ts">
  import type { AppInfo } from '../lib/api';

  let {
    app,
    status = '',
    moving = false,
    navId,
    onclick,
    onlongpress,
    small = false,
    first = false,
  }: {
    app: AppInfo;
    status?: string;
    moving?: boolean;
    navId?: string;
    onclick?: () => void;
    onlongpress?: () => void;
    small?: boolean;
    first?: boolean;
  } = $props();
</script>

<button
  class="tile focusable lift"
  class:moving
  class:small
  data-nav
  data-nav-id={navId ?? 'app-' + app.id}
  data-nav-default={first ? '' : undefined}
  style="--c: {app.color}; --ink: {app.ink}"
  {onclick}
  onlongpress={onlongpress}
>
  <span class="wordmark">{app.name}</span>
  {#if status}<span class="status">{status}</span>{/if}
  <span class="label">{app.name}</span>
</button>

<style>
  .tile {
    position: relative;
    flex: none;
    width: 20rem;
    height: 11.25rem;
    border-radius: var(--radius);
    background:
      radial-gradient(120% 90% at 20% 0%, rgb(255 255 255 / 0.08), transparent 60%),
      var(--c);
    color: var(--ink);
    display: grid;
    place-items: center;
    border: 1px solid rgb(255 255 255 / 0.06);
  }
  .small {
    width: 16rem;
    height: 9rem;
  }
  .wordmark {
    font-size: 2rem;
    font-weight: 800;
    letter-spacing: -0.02em;
    text-align: center;
    padding: 0 1rem;
    line-height: 1.05;
  }
  .small .wordmark {
    font-size: 1.625rem;
  }
  .status {
    position: absolute;
    left: 1rem;
    bottom: 0.875rem;
    font-size: 1.125rem;
    font-weight: 600;
    opacity: 0.85;
  }
  .label {
    position: absolute;
    top: calc(100% + 0.875rem);
    left: 0;
    right: 0;
    text-align: center;
    font-size: 1.375rem;
    font-weight: 500;
    color: var(--text);
    opacity: 0;
    transition: opacity var(--dur) var(--ease);
    pointer-events: none;
  }
  .tile:focus .label {
    opacity: 1;
  }
  .moving {
    outline: 0.25rem dashed var(--accent) !important;
    outline-offset: 0.5rem !important;
  }
</style>
