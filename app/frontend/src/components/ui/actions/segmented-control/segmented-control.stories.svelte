<script module lang="ts">
  import StorySection from '@storybook-helpers/story-section.svelte'
  import { defineMeta } from '@storybook/addon-svelte-csf'
  import { expect, userEvent, within } from 'storybook/test'

  import File from '@/components/ui/data-display/icons/file.svelte'
  import Magnet from '@/components/ui/data-display/icons/magnet.svelte'
  import Monitor from '@/components/ui/data-display/icons/monitor.svelte'
  import Moon from '@/components/ui/data-display/icons/moon.svelte'
  import Sun from '@/components/ui/data-display/icons/sun.svelte'

  import SegmentedControl from './segmented-control.svelte'

  const { Story } = defineMeta({ title: 'Actions/Segmented Control' })

  const themes = [
    { icon: Sun, label: 'Light', value: 'light' },
    { icon: Monitor, label: 'System', value: 'system' },
    { icon: Moon, label: 'Dark', value: 'dark' },
  ] as const
  const sources = [
    { icon: Magnet, label: 'Magnet link', value: 'magnet' },
    { icon: File, label: 'Torrent file', value: 'file' },
  ] as const
</script>

<script lang="ts">
  let theme = $state<'light' | 'system' | 'dark'>('system')
  let source = $state<'magnet' | 'file'>('magnet')
</script>

<Story name="Overview" asChild>
  <div class="stack">
    <StorySection title="Labels">
      <SegmentedControl aria-label="Source" options={sources} bind:value={source} />
    </StorySection>
    <StorySection title="Icons only, full width">
      <div class="narrow">
        <SegmentedControl aria-label="Theme" iconOnly options={themes} width="full" bind:value={theme} />
      </div>
    </StorySection>
  </div>
</Story>

<Story
  name="Selection"
  asChild
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const dark = canvas.getByRole('button', { name: 'Dark' })
    await expect(canvas.getByRole('button', { name: 'System' })).toHaveAttribute('aria-pressed', 'true')
    await userEvent.click(dark)
    await expect(dark).toHaveAttribute('aria-pressed', 'true')
    await expect(canvas.getByRole('button', { name: 'System' })).toHaveAttribute('aria-pressed', 'false')
    await expect(canvas.getByTestId('value')).toHaveTextContent('dark')
  }}
>
  <SegmentedControl aria-label="Theme" iconOnly options={themes} bind:value={theme} />
  <output data-testid="value">{theme}</output>
</Story>

<style>
  .stack {
    display: grid;
    gap: 32px;
  }

  .narrow {
    width: 220px;
  }
</style>
