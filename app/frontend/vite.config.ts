import { fileURLToPath } from 'node:url'

import { paraglideVitePlugin } from '@inlang/paraglide-js'
import { storybookTest } from '@storybook/addon-vitest/vitest-plugin'
import adapter from '@sveltejs/adapter-static'
import { sveltekit } from '@sveltejs/kit/vite'
import { defineConfig } from 'vite-plus'
import { playwright } from 'vite-plus/test/browser-playwright'

export default defineConfig({
  optimizeDeps: { include: ['@bufbuild/protobuf/wkt'] },
  plugins: [
    paraglideVitePlugin({ project: './project.inlang' }),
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
            // Stories run in English unless one sets another locale.
            provider: playwright({ contextOptions: { locale: 'en-US', reducedMotion: 'reduce' }, launchOptions: { channel: 'chromium' } }),
          },
          name: 'storybook',
        },
      },
    ],
  },
})
