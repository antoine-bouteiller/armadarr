<script module lang="ts">
  import StorySection from '@storybook-helpers/story-section.svelte'
  import { defineMeta } from '@storybook/addon-svelte-csf'
  import { expect, within } from 'storybook/test'

  import ProgressBar from './progress-bar.svelte'

  const { Story } = defineMeta({ component: ProgressBar, title: 'Data Display/Progress Bar' })
</script>

<Story name="Overview" asChild>
  <div class="stack">
    <StorySection title="Tones">
      <div class="column">
        <ProgressBar aria-label="Default" value={0.4} />
        <ProgressBar aria-label="Info" tone="info" value={0.62} />
        <ProgressBar aria-label="Idle" tone="idle" value={0.3} />
        <ProgressBar aria-label="Wait" tone="wait" value={0.8} />
        <ProgressBar aria-label="Check" tone="check" value={0.95} />
        <ProgressBar aria-label="Ok" tone="ok" value={1} />
        <ProgressBar aria-label="Fail" tone="fail" value={0.17} />
      </div>
    </StorySection>
    <StorySection title="Sizes">
      <div class="column">
        <ProgressBar aria-label="Medium" value={0.5} />
        <ProgressBar aria-label="Small" size="sm" value={0.5} />
      </div>
    </StorySection>
  </div>
</Story>

<Story
  name="Semantics"
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const bar = canvas.getByRole('progressbar', { name: 'Ubuntu ISO' })
    await expect(bar).toHaveAttribute('aria-valuenow', '62')
    await expect(canvas.getByRole('progressbar', { name: 'Overflow' })).toHaveAttribute('aria-valuenow', '100')
  }}
>
  {#snippet template()}
    <ProgressBar aria-label="Ubuntu ISO" value={0.62} />
    <ProgressBar aria-label="Overflow" value={1.4} />
  {/snippet}
</Story>

<style>
  .stack {
    display: grid;
    gap: 32px;
  }

  .column {
    display: grid;
    gap: 12px;
    max-width: 320px;
  }
</style>
