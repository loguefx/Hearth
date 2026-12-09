import './styles/tokens.css';
import { mount } from 'svelte';
import App from './tv/App.svelte';
import { installKeyboard } from './lib/nav';
import { connectEvents, goHome, refreshAll, ui } from './lib/store.svelte';

document.documentElement.classList.add('tv');
installKeyboard(goHome, () => (ui.quick = !ui.quick));
mount(App, { target: document.getElementById('app')! });
refreshAll();
connectEvents();
// Testing: /#debug exposes the interface's state for scripted screenshots.
if (location.hash.includes('debug')) (window as unknown as { hearthUI: typeof ui }).hearthUI = ui;
