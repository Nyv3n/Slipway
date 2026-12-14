/// <reference types="vitest/config" />
import { svelte } from '@sveltejs/vite-plugin-svelte';
import { svelteTesting } from '@testing-library/svelte/vite';
// @ts-expect-error -- @types/node is not installed; readFileSync is the one Node function used here.
import { readFileSync } from 'node:fs';
import { defineConfig, type Plugin } from 'vite';
import { logo } from './src/brand';
import { accentPair, faviconHref } from './src/lib/favicon';

// In production the Go server serves the kit's theme.js at a hashed /_kit/ path and rewrites index.html;
// the dev server serves the package's file at the plain path instead.
const kitThemeScript: Plugin = {
  name: 'kit-theme-script',
  configureServer(server) {
    server.middlewares.use((req, _res, next) => {
      const r = req as unknown as { url?: string }; // node's request type; @types/node is not installed
      if (r.url === '/_kit/theme.js') r.url = '/node_modules/@webmcp-kit/ui/theme.js';
      next();
    });
  },
};

// The favicon is the logo entry in the kit's accent colour, written into index.html at build and dev time.
const favicon: Plugin = {
  name: 'slipway-favicon',
  transformIndexHtml(html) {
    const tokens = readFileSync(new URL('../webmcp-kit/web/styles/tokens.css', import.meta.url), 'utf8') as string;
    const [light, dark] = accentPair(tokens);
    return html.replace(
      '<!-- favicon -->',
      `<link rel="icon" type="image/svg+xml" href="${faviconHref(logo, light, dark)}" />`,
    );
  },
};

export default defineConfig({
  plugins: [svelte(), svelteTesting(), kitThemeScript, favicon],
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    sourcemap: false,
    assetsInlineLimit: 0,
  },
  server: {
    host: '127.0.0.1',
    proxy: {
      '/api': 'http://127.0.0.1:8484',
    },
  },
  test: {
    // Pure modules run in node; component tests opt into jsdom with a @vitest-environment comment.
    environment: 'node',
    // Keep stylesheet contents in tests, so they can check the token rules in them.
    css: true,
  },
});
