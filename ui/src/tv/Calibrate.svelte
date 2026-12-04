<script lang="ts">
  // Fit to screen: arrows in the corners; ◀ ▶ (or ▲ ▼) shrink or grow the picture until all
  // four are fully visible, OK keeps it. For TVs that crop the edges (overscan).
  import { intercept } from '../lib/nav';
  import { saveSettings, ui } from '../lib/store.svelte';

  const start = ui.state?.settings.overscan ?? 0;
  let o = $state(start);
  const preview = (v: number) => document.documentElement.style.setProperty('--overscan', String(v / 100));

  $effect(() =>
    intercept((a) => {
      if (a === 'left' || a === 'down') o = Math.min(6, o + 1);
      else if (a === 'right' || a === 'up') o = Math.max(0, o - 1);
      else if (a === 'ok') {
        ui.calibrate = false;
        saveSettings({ overscan: o });
      } else if (a === 'back') {
        preview(start);
        ui.calibrate = false;
      }
      if (ui.calibrate) preview(o);
      return true;
    }),
  );
</script>

<div class="cal" role="dialog" aria-label="Fit to screen">
  <span class="corner tl">↖</span><span class="corner tr">↗</span><span class="corner bl">↙</span><span class="corner br">↘</span>
  <div class="frame"></div>
  <div class="box">
    <h2>Fit to screen</h2>
    <p>Adjust until you can see all four arrows in the corners.</p>
    <p class="keys"><b>◀</b> smaller · <b>▶</b> bigger · <b>OK</b> done · <b>Back</b> cancel</p>
    <p class="val">{o === 0 ? 'Full size' : `${o}% smaller at each edge`}</p>
  </div>
</div>

<style>
  .cal {
    position: fixed;
    inset: 0;
    z-index: 90;
    background: var(--bg);
  }
  .frame {
    position: absolute;
    inset: 0;
    border: 0.375rem solid var(--accent);
  }
  .corner {
    position: absolute;
    font-size: 4rem;
    line-height: 1;
    color: var(--accent);
    padding: 0.75rem 1rem;
  }
  .tl {
    top: 0;
    left: 0;
  }
  .tr {
    top: 0;
    right: 0;
  }
  .bl {
    bottom: 0;
    left: 0;
  }
  .br {
    bottom: 0;
    right: 0;
  }
  .box {
    position: absolute;
    inset: 0;
    display: grid;
    place-content: center;
    text-align: center;
    gap: 0.75rem;
  }
  h2 {
    margin: 0;
    font-size: 3rem;
  }
  p {
    margin: 0;
    font-size: 1.5rem;
    color: var(--text-dim);
  }
  .keys b {
    color: var(--text);
  }
  .val {
    margin-top: 1.5rem;
    font-size: 2rem;
    font-weight: 700;
    color: var(--text);
  }
</style>
