<script module lang="ts">
  import StorySection from '@storybook-helpers/story-section.svelte'
  import { defineMeta } from '@storybook/addon-svelte-csf'
  import { expect, within } from 'storybook/test'

  import Skeleton from './skeleton.svelte'

  const { Story } = defineMeta({ component: Skeleton, title: 'Feedback/Skeleton' })
</script>

<Story name="Overview" asChild>
  <StorySection title="Widths">
    <div class="stack">
      <Skeleton />
      <Skeleton width="60%" />
      <Skeleton width="140px" />
    </div>
  </StorySection>
</Story>

<Story
  name="Decorative"
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(canvas.queryByRole('img')).toBeNull()
    await expect(canvasElement.querySelector('.skeleton')).toHaveAttribute('aria-hidden', 'true')
    await expect(canvasElement.querySelector('.skeleton')).toHaveStyle({ width: '50px' })
  }}
>
  {#snippet template()}
    <Skeleton width="50px" />
  {/snippet}
</Story>

<style>
  .stack {
    display: grid;
    gap: 12px;
    max-width: 320px;
  }
</style>
