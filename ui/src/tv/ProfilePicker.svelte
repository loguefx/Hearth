<script lang="ts">
  // "Who's watching?": Hearth's own profiles (people in this home, not app accounts).
  import { api, ApiError, type Profile } from '../lib/api';
  import { focusInitial, onBack } from '../lib/nav';
  import { askPIN, attempt, goHome, loadContinue, loadState, toast, ui } from '../lib/store.svelte';
  import Icon from './Icon.svelte';

  let list = $state<Profile[]>([]);
  let current = $state('');
  let pinSet = $state(false);

  $effect(() => {
    void ui.profilesRev;
    api.profiles().then((r) => {
      list = r.profiles;
      current = r.current;
      pinSet = r.pin;
      setTimeout(() => focusInitial('who-' + r.current), 30);
    });
  });
  $effect(() =>
    onBack(() => {
      ui.picker = false; // keep whoever is using it now
      return true;
    }),
  );

  async function pick(p: Profile) {
    if (p.id !== current) {
      try {
        await api.profileSwitch(p.id);
      } catch (e) {
        if (!(e instanceof ApiError && e.pin)) return toast("Couldn't switch profile", (e as Error).message);
        return askPIN(`${p.name}'s profile`, 'Enter the parent PIN', async (pin) => {
          await api.profileSwitch(p.id, pin);
          switched(p);
        });
      }
    }
    switched(p);
  }
  async function switched(p: Profile) {
    ui.picker = false;
    ui.timesUp = false;
    await loadState();
    loadContinue();
    goHome();
    if (p.id !== current) toast(`Hi, ${p.name}`, undefined, '👋');
  }
  function add() {
    ui.prompt = {
      title: 'New profile',
      value: '',
      hint: 'Their own Continue watching and app sign-ins.',
      done: async (name) => {
        const p = await attempt(api.profileAdd(name), "Couldn't add the profile");
        if (p) pick(p);
      },
    };
  }
  const initial = (n: string) => [...n.trim()][0]?.toUpperCase() ?? '?';
</script>

<div class="who" data-nav-scope>
  <h1>Who's watching?</h1>
  <div class="people" data-nav-row>
    {#each list as p (p.id)}
      <button class="person" data-nav data-nav-id={'who-' + p.id} onclick={() => pick(p)}>
        <span class="avatar" style="--c: {p.color}">{initial(p.name)}</span>
        <span class="name">{p.name}{#if p.locked && pinSet} 🔒{/if}</span>
        {#if p.kids}<span class="kids">Kids</span>{/if}
      </button>
    {/each}
    {#if list.length < 8}
      <button class="person" data-nav data-nav-id="who-add" onclick={add}>
        <span class="avatar add"><Icon name="plus" size="3rem" /></span>
        <span class="name dim">Add profile</span>
      </button>
    {/if}
  </div>
</div>

<style>
  .kids {
    margin-top: 0.25rem;
    padding: 0.15rem 0.75rem;
    border-radius: 999px;
    background: #ffb547;
    color: #1a1200;
    font-size: 1rem;
    font-weight: 700;
  }
  .who {
    position: fixed;
    inset: 0;
    z-index: 45; /* under menus and text prompts (Add profile) */
    background: radial-gradient(80% 70% at 50% 40%, var(--surface), var(--bg));
    display: grid;
    place-content: center;
    justify-items: center;
    gap: 4rem;
    animation: in calc(var(--dur) * 1.5) var(--ease) both;
  }
  @keyframes in {
    from {
      opacity: 0;
    }
  }
  h1 {
    margin: 0;
    font-size: 3.5rem;
    font-weight: 700;
    letter-spacing: -0.02em;
  }
  .people {
    display: flex;
    gap: 3rem;
  }
  .person {
    display: grid;
    justify-items: center;
    gap: 1.25rem;
    border-radius: 1.5rem;
    padding: 0.75rem;
  }
  .avatar {
    width: 10rem;
    height: 10rem;
    border-radius: 999px;
    display: grid;
    place-items: center;
    font-size: 4.25rem;
    font-weight: 700;
    color: #101114;
    background: linear-gradient(145deg, color-mix(in srgb, var(--c) 85%, #fff), var(--c));
    transition:
      transform var(--dur) var(--ease),
      box-shadow var(--dur) var(--ease);
  }
  .avatar.add {
    background: var(--surface-raised);
    color: var(--text-dim);
    border: 2px dashed var(--line);
  }
  .name {
    font-size: 1.75rem;
    font-weight: 600;
  }
  .person:focus {
    outline: none;
  }
  .person:focus .avatar {
    transform: scale(1.1);
    box-shadow:
      0 0 0 0.375rem var(--bg),
      0 0 0 0.6875rem var(--text),
      var(--shadow);
  }
</style>
