<script lang="ts">
  import { tick } from 'svelte';
  import { focusInitial, onBack, onTyping } from '../lib/nav';
  import { api } from '../lib/api';
  import { goBack, ui } from '../lib/store.svelte';
  import AppPage from './AppPage.svelte';
  import Files from './Files.svelte';
  import LiveTV from './LiveTV.svelte';
  import Jellyfin from './Jellyfin.svelte';
  import JfItem from './JfItem.svelte';
  import JfLibrary from './JfLibrary.svelte';
  import Home from './Home.svelte';
  import Overlays from './Overlays.svelte';
  import ProfilePicker from './ProfilePicker.svelte';
  import PinPad from './PinPad.svelte';
  import IRLearn from './IRLearn.svelte';
  import TimesUp from './TimesUp.svelte';
  import WhatsNew from './WhatsNew.svelte';
  import type { UpdateNews } from '../lib/api';
  import Calibrate from './Calibrate.svelte';
  import MusicScreen from './MusicScreen.svelte';
  import Screensaver from './Screensaver.svelte';
  import Search from './Search.svelte';
  import Settings from './Settings.svelte';
  import Setup from './Setup.svelte';
  import Sources from './Sources.svelte';
  import Store from './Store.svelte';

  // What's new after an update: once, when Hearth is set up and nothing else is in front.
  let news = $state<UpdateNews | null>(null);
  $effect(() => {
    if (!ui.state?.settings.setupDone) return;
    api.news().then((n) => { if (n.app || n.system) news = n; }).catch(() => {});
  });

  // Back walks the view stack. Overlays register their own handlers on top of this one.
  onBack(() => goBack());

  // After every view change, put focus where it was (or on the view's default).
  $effect(() => {
    void ui.view;
    void ui.state?.settings.setupDone;
    tick().then(() => setTimeout(() => focusInitial(ui.focusId), 0));
  });

  const viewKey = $derived(JSON.stringify(ui.view));

  // Standby: the first key press only wakes Hearth (the server turns the screen back on).
  $effect(() => {
    if (!ui.standby) return;
    const off = onTyping(() => (api.standby('wake').catch(() => {}), true));
    const nav = (e: KeyboardEvent) => {
      if (!ui.standby) return;
      e.preventDefault();
      e.stopImmediatePropagation();
      api.standby('wake').catch(() => {});
    };
    addEventListener('keydown', nav, true);
    return () => {
      off();
      removeEventListener('keydown', nav, true);
    };
  });
  // Someone is using the TV: reset "sleep when idle" (at most once a minute).
  let lastPing = 0;
  $effect(() => {
    const ping = () => {
      if (Date.now() - lastPing > 60_000) {
        lastPing = Date.now();
        api.standby('active').catch(() => {});
      }
    };
    addEventListener('keydown', ping, { passive: true });
    return () => removeEventListener('keydown', ping);
  });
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
        {:else if ui.view.name === 'livetv'}
          <LiveTV />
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
  {#if ui.state?.profile.kids && (ui.state.profile.asleep || (ui.state.profile.allowed > 0 && ui.state.profile.usedToday >= ui.state.profile.allowed)) && !ui.picker}<TimesUp />{/if}
  {#if ui.picker && ui.state?.settings.setupDone}<ProfilePicker />{/if}
  {#if news && !ui.picker && !ui.standby}<WhatsNew {news} ondone={() => (news = null)} />{/if}
  {#if ui.irLearn}<IRLearn ondone={() => (ui.irLearn = false)} />{/if}
  {#if ui.pin}<PinPad />{/if}
  <Overlays />
  {#if ui.calibrate}<Calibrate />{/if}
  {#if ui.spotify?.active && ui.spotify.title && ui.musicHidden !== ui.spotify.title && ui.state?.settings.setupDone && !ui.standby}<MusicScreen />{/if}
  <Screensaver />
  {#if ui.standby}<div class="standby" aria-hidden="true"></div>{/if}
</main>

<style>
  .standby {
    position: fixed;
    inset: 0;
    z-index: 2000;
    background: #000;
    cursor: none;
  }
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
