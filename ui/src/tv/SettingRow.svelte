<script lang="ts">
  let {
    label,
    detail = '',
    value = '',
    toggle,
    onclick,
    danger = false,
    disabled = false,
    navId,
  }: {
    label: string;
    detail?: string;
    value?: string;
    toggle?: boolean;
    onclick?: () => void;
    danger?: boolean;
    disabled?: boolean;
    navId?: string;
  } = $props();
</script>

{#if onclick}
  <button class="row focusable" class:danger class:disabled data-nav data-nav-id={navId ?? 'set-' + label} onclick={disabled ? undefined : onclick}>
    <span class="text">
      <span class="label">{label}</span>
      {#if detail}<span class="detail">{detail}</span>{/if}
    </span>
    {#if toggle !== undefined}
      <span class="switch" class:on={toggle} aria-label={toggle ? 'On' : 'Off'}><span></span></span>
    {:else if value}
      <span class="value">{value} <span class="chev">›</span></span>
    {:else}
      <span class="chev">›</span>
    {/if}
  </button>
{:else}
  <div class="row info">
    <span class="text">
      <span class="label">{label}</span>
      {#if detail}<span class="detail">{detail}</span>{/if}
    </span>
    {#if value}<span class="value">{value}</span>{/if}
  </div>
{/if}

<style>
  .row {
    width: 100%;
    display: flex;
    align-items: center;
    gap: 2rem;
    min-height: 4.75rem;
    padding: 1rem 1.5rem;
    border-radius: 0.875rem;
    text-align: left;
  }
  .row:focus {
    background: var(--surface-raised);
    box-shadow: 0 0 0 0.1875rem var(--accent);
  }
  .text {
    flex: 1;
    display: grid;
    gap: 0.25rem;
  }
  .label {
    font-size: 1.5rem;
    font-weight: 500;
  }
  .detail {
    font-size: 1.125rem;
    color: var(--text-dim);
    line-height: 1.35;
  }
  .value {
    font-size: 1.375rem;
    color: var(--text-dim);
    white-space: nowrap;
  }
  .chev {
    font-size: 1.75rem;
    color: var(--text-dim);
  }
  .danger .label {
    color: var(--danger);
  }
  .disabled {
    opacity: 0.45;
  }
  .switch {
    flex: none;
    width: 4rem;
    height: 2.25rem;
    border-radius: 999px;
    background: var(--line);
    position: relative;
    transition: background var(--dur) var(--ease);
  }
  .switch span {
    position: absolute;
    top: 0.25rem;
    left: 0.25rem;
    width: 1.75rem;
    height: 1.75rem;
    border-radius: 50%;
    background: #fff;
    transition: transform var(--dur) var(--ease);
  }
  .switch.on {
    background: var(--accent);
  }
  .switch.on span {
    transform: translateX(1.75rem);
  }
</style>
