import './styles/tokens.css';
import { mount } from 'svelte';
import Remote from './remote/Remote.svelte';

mount(Remote, { target: document.getElementById('app')! });
