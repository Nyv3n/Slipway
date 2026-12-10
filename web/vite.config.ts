/// <reference types="vitest/config" />
import { svelte } from '@sveltejs/vite-plugin-svelte';
import { svelteTesting } from '@testing-library/svelte/vite';
import { defineConfig } from 'vite';

export default defineConfig({
  plugins: [svelte(), svelteTesting()],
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
    include: ['tests/**/*.test.ts'],
    // Keep stylesheet contents in tests: tests/design.test.ts checks the token rules in them.
    css: true,
  },
});
