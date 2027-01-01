import { svelte } from '@sveltejs/vite-plugin-svelte';
import tailwindcss from '@tailwindcss/vite';
import { defineConfig } from 'vite';

// `make run` has the server at :8080, and external_url has to be http://localhost:3000 then.
const server = { target: 'http://localhost:8080' };

export default defineConfig({
  plugins: [tailwindcss(), svelte()],
  resolve: { alias: { '@': '/src' } },
  build: { outDir: '../internal/server/dist', emptyOutDir: true, assetsInlineLimit: 0 },
  server: {
    port: 3000,
    proxy: {
      '/api': server,
      '/oauth': server,
      '/logout': server,
      '^/login/(pass|callback|register|info)': server,
    },
  },
});
