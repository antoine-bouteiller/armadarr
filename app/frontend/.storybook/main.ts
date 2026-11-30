import type { StorybookConfig } from '@storybook/sveltekit'

const config: StorybookConfig = {
  addons: ['@storybook/addon-svelte-csf'],
  core: { disableTelemetry: true },
  framework: '@storybook/sveltekit',
  staticDirs: ['../static'],
  stories: ['../src/**/*.stories.svelte'],
}

export default config
