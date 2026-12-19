import { base, fmt, options, parentImportRestriction, staged, vitePlus } from '@antoine-bouteiller/devkit'
import { defineConfig } from 'vite-plus'

// Type-aware lint loads app/frontend/tsconfig.json, whose Svelte content mapper tsrs-lint only runs with this flag.
process.env.TSRS_LINT_RUN_EXTERNAL_CODE ??= '1'

// Written by `buf generate`; edit proto/ instead.
const generated = ['app/frontend/src/gen/**']
const svelteKit = ['app/frontend/.svelte-kit/**']

export default defineConfig({
  fmt: {
    ...fmt,
    // The hand-built mockup predates the formatter.
    ignorePatterns: [...generated, ...svelteKit, 'app/frontend/.svelte-check/**', 'docs/mockups/index.html', 'vendor/**'],
    svelte: true,
  },
  lint: {
    extends: [base, vitePlus],
    ignorePatterns: [...generated, ...svelteKit],
    options,
    // Replaces Oxlint's default plugins, which add oxc.
    plugins: ['typescript', 'unicorn', 'import'],
    rules: {
      'filename-case': ['error', { cases: { kebabCase: true } }],
      'max-lines': ['error', { max: 800 }],
      'no-restricted-imports': ['error', { patterns: [parentImportRestriction] }],
    },
  },
  staged,
})
