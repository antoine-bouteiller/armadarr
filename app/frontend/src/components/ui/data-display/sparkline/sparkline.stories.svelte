<script module lang="ts">
  import StorySection from '@storybook-helpers/story-section.svelte'
  import { defineMeta } from '@storybook/addon-svelte-csf'
  import { expect, within } from 'storybook/test'

  import Sparkline from './sparkline.svelte'

  const values = [3, 5, 4, 8, 12, 9, 14, 18, 15, 22, 19, 24]

  const { Story } = defineMeta({ component: Sparkline, title: 'Data Display/Sparkline' })
</script>

<Story name="Overview" asChild>
  <div class="stack">
    <StorySection title="Medium">
      <div class="frame"><Sparkline aria-label="Download speed, last hour" {values} /></div>
    </StorySection>
    <StorySection title="Small">
      <div class="frame"><Sparkline aria-label="Download speed, last hour" height="sm" {values} /></div>
    </StorySection>
    <StorySection title="Edge cases">
      <div class="frame"><Sparkline aria-label="Flat" values={[0, 0, 0]} /></div>
      <div class="frame"><Sparkline aria-label="Single value" values={[5]} /></div>
    </StorySection>
  </div>
</Story>

<Story
  name="Semantics"
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(canvas.getByRole('img', { name: 'Speed' })).toBeVisible()
    await expect(canvasElement.querySelector('.line')).toHaveAttribute('d', expect.stringMatching(/^M0\.0 /))
  }}
>
  {#snippet template()}
    <Sparkline aria-label="Speed" {values} />
  {/snippet}
</Story>

<style>
  .stack {
    display: grid;
    gap: 32px;
  }

  .frame {
    width: 320px;
    padding: 4px 0;
  }
</style>
