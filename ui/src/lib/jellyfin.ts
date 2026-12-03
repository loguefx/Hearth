// Signing in to Jellyfin: find servers on the network first, so most people only pick
// theirs and type a username and password (on screen or on the phone remote).
import { api } from './api';
import { attempt, loadCatalog, loadContinue, toast, ui } from './store.svelte';

export async function connectJellyfin(then?: () => void) {
  toast('Looking for Jellyfin servers…', undefined, '⌕');
  const found = (await api.jfDiscover().catch(() => [])) ?? [];
  const manual = () => askAddress(ui.state?.jellyfin.server || 'http://', then);
  if (!found.length) return manual();
  ui.menu = {
    title: found.length === 1 ? 'Found your Jellyfin server' : 'Pick your Jellyfin server',
    items: [
      ...found.map((s) => ({ label: `${s.name} · ${s.address.replace(/^https?:\/\//, '')}`, run: () => askUser(s.address, then) })),
      { label: 'Enter an address…', run: manual },
    ],
  };
}

function askAddress(value: string, then?: () => void) {
  ui.prompt = {
    title: 'Jellyfin server address',
    value,
    hint: 'For example 192.168.1.20:8096',
    done: (v) => askUser(v, then),
  };
}

function askUser(server: string, then?: () => void) {
  ui.prompt = {
    title: 'Jellyfin username',
    value: '',
    done: (user) => {
      ui.prompt = {
        title: 'Jellyfin password',
        value: '',
        secret: true,
        done: async (pw) => {
          const st = await attempt(api.jfLogin(server, user, pw), "Couldn't sign in to Jellyfin");
          if (!st) return;
          ui.state = st;
          toast('Jellyfin connected', `Signed in as ${st.jellyfin.user}`, '✓');
          loadCatalog();
          loadContinue();
          then?.();
        },
      };
    },
  };
}
