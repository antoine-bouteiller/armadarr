import type { StorybookConfig } from '@storybook/sveltekit'

const config: StorybookConfig = {
  core: { disableTelemetry: true },
  framework: '@storybook/sveltekit',
  staticDirs: ['../static'],
  stories: ['../src/**/*.stories.svelte'],
}

export default config
