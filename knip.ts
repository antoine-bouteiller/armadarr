import { defineKnipConfig } from '@antoine-bouteiller/devkit'
import { svelte2tsx } from 'svelte2tsx'

export default defineKnipConfig({
  // The default Svelte compiler only reads <script> blocks; svelte2tsx keeps template references and type-only imports.
  compilers: { svelte: (text: string, filename: string) => svelte2tsx(text, { filename, isTsFile: true, mode: 'ts' }).code },
  // The design system is built ahead of the features that will use it; until then only its stories use most of it.
  ignoreIssues: { 'app/frontend/src/components/ui/**': ['files', 'exports'] },
  workspaces: {
    'app/frontend': {
      ignore: ['src/gen/**'],
      // Root tooling runs this: buf.gen.yaml calls protoc-gen-es. project.inlang/settings.json loads the message format plugin.
      ignoreDependencies: ['@typescript/native', '@bufbuild/protoc-gen-es', '@inlang/plugin-message-format'],
      project: ['src/**/*.{ts,svelte}!', '!**/*.stories.svelte!'],
    },
  },
})
