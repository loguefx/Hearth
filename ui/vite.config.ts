import { defineConfig } from 'vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';

export default defineConfig({
  plugins: [svelte()],
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    rollupOptions: { input: { index: 'index.html', remote: 'remote.html' } },
  },
  // `npm run dev` serves the UI with hot reload and forwards the API to hearthd.
  server: { proxy: { '/api': { target: 'http://127.0.0.1:7300', changeOrigin: true } } },
});
