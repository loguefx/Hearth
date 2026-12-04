<script lang="ts">
  import { tick } from 'svelte';
  import { focusInitial, onBack } from '../lib/nav';
  import { goBack, ui } from '../lib/store.svelte';
  import AppPage from './AppPage.svelte';
  import Files from './Files.svelte';
  import Jellyfin from './Jellyfin.svelte';
  import JfItem from './JfItem.svelte';
  import JfLibrary from './JfLibrary.svelte';
  import Home from './Home.svelte';
  import Overlays from './Overlays.svelte';
  import ProfilePicker from './ProfilePicker.svelte';
  import Calibrate from './Calibrate.svelte';
  import Screensaver from './Screensaver.svelte';
  import Search from './Search.svelte';
  import Settings from './Settings.svelte';
  import Setup from './Setup.svelte';
  import Sources from './Sources.svelte';
  import Store from './Store.svelte';

  // Back walks the view stack. Overlays register their own handlers on top of this one.
  onBack(() => goBack());

  // After every view change, put focus where it was (or on the view's default).
  $effect(() => {
    void ui.view;
    void ui.state?.settings.setupDone;
    tick().then(() => setTimeout(() => focusInitial(ui.focusId), 0));
  });

  const viewKey = $derived(JSON.stringify(ui.view));
</script>

<main class="stage">
  {#if !ui.state}
    <div class="boot">Hearth</div>
  {:else if !ui.state.settings.setupDone}
    <Setup />
  {:else}
    {#key viewKey}
      <div class="view">
        {#if ui.view.name === 'home'}
          <Home />
        {:else if ui.view.name === 'store'}
          <Store tab={ui.view.tab} />
        {:else if ui.view.name === 'app'}
          <AppPage id={ui.view.id} />
        {:else if ui.view.name === 'sources'}
          <Sources />
        {:else if ui.view.name === 'settings'}
          <Settings section={ui.view.section} />
        {:else if ui.view.name === 'search'}
          <Search q={ui.view.q} />
        {:else if ui.view.name === 'files'}
          <Files path={ui.view.path} />
        {:else if ui.view.name === 'jellyfin'}
          <Jellyfin />
        {:else if ui.view.name === 'jf-library'}
          <JfLibrary id={ui.view.id} title={ui.view.title} />
        {:else if ui.view.name === 'jf-item'}
          <JfItem id={ui.view.id} />
        {/if}
      </div>
    {/key}
  {/if}
  {#if ui.picker && ui.state?.settings.setupDone}<ProfilePicker />{/if}
  <Overlays />
  {#if ui.calibrate}<Calibrate />{/if}
  <Screensaver />
</main>

<style>
  .stage {
    position: fixed;
    inset: 0;
    overflow: hidden;
  }
  .view {
    position: absolute;
    inset: 0;
    animation: enter calc(var(--dur) * 1.2) var(--ease) both;
  }
  @keyframes enter {
    from {
      opacity: 0;
      transform: scale(0.985);
    }
  }
  .boot {
    position: absolute;
    inset: 0;
    display: grid;
    place-items: center;
    font-size: 2.5rem;
    font-weight: 700;
    color: var(--text-dim);
    letter-spacing: 0.02em;
  }
</style>
