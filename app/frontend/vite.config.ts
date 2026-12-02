import { fileURLToPath } from 'node:url'

import { base, fmt, options, parentImportRestriction, staged, vitePlus } from '@antoine-bouteiller/devkit'
import { storybookTest } from '@storybook/addon-vitest/vitest-plugin'
import adapter from '@sveltejs/adapter-static'
import { sveltekit } from '@sveltejs/kit/vite'
import { defineConfig } from 'vite-plus'
import { playwright } from 'vite-plus/test/browser-playwright'

// Written by `buf generate`; edit proto/ instead.
const generated = ['src/gen/**']

export default defineConfig({
  fmt: { ...fmt, ignorePatterns: [...generated, '.svelte-check/**', '.svelte-kit/**'], svelte: true },
  lint: {
    extends: [base, vitePlus],
    ignorePatterns: [...generated, '.svelte-kit/**'],
    options,
    // Replaces Oxlint's default plugins, which add oxc.
    plugins: ['typescript', 'unicorn', 'import'],
    rules: {
      'filename-case': ['error', { cases: { kebabCase: true } }],
      'max-lines': ['error', { max: 800 }],
      'no-restricted-imports': ['error', { patterns: [parentImportRestriction] }],
    },
  },
  optimizeDeps: { include: ['@bufbuild/protobuf/wkt'] },
  plugins: [
    sveltekit({
      // The fallback page answers every client route; the Go server serves it for paths that are not files.
      adapter: adapter({ fallback: 'index.html', pages: 'dist/client' }),
    }),
  ],
  resolve: {
    alias: [
      { find: /^@\//, replacement: fileURLToPath(new URL('src/', import.meta.url)) },
      { find: /^@storybook-helpers\//, replacement: fileURLToPath(new URL('.storybook/', import.meta.url)) },
    ],
  },
  // The Go server owns /api; `go run ./app/backend/cmd/armadarr` listens on 3000.
  server: { proxy: { '/api': 'http://localhost:3000' } },
  staged,
  test: {
    projects: [
      { extends: true, test: { include: ['src/**/*.test.ts'], name: 'unit' } },
      {
        extends: true,
        plugins: [storybookTest({ configDir: '.storybook' })],
        test: {
          browser: {
            enabled: true,
            headless: true,
            instances: [{ browser: 'chromium' }],
            // The dev shell provides full Chromium only, without Playwright's separate headless shell.
            provider: playwright({ contextOptions: { reducedMotion: 'reduce' }, launchOptions: { channel: 'chromium' } }),
          },
          name: 'storybook',
        },
      },
    ],
  },
})
