import type { Preview } from '@storybook/sveltekit'

import '@/styles/global.css'

import { viewports } from './viewports'

const preview: Preview = {
  decorators: [
    (story, { globals: { theme } }) => {
      // On the document, so dialogs in the top layer and toasts inherit the theme too.
      document.documentElement.setAttribute('data-theme', String(theme))
      return story()
    },
  ],
  globalTypes: {
    theme: {
      description: 'Color theme',
      toolbar: { dynamicTitle: true, icon: 'circlehollow', items: ['light', 'dark'] },
    },
  },
  initialGlobals: { theme: 'light' },
  parameters: { layout: 'centered', viewport: { options: viewports } },
}

export default preview
