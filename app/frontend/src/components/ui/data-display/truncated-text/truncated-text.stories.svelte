<script module lang="ts">
  import StorySection from '@storybook-helpers/story-section.svelte'
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, userEvent, within } from 'storybook/test'

  import TruncatedText from './truncated-text.svelte'

  const { Story } = defineMeta({ component: TruncatedText, title: 'Data Display/Truncated Text' })

  const long = "The King's Speech (2010) (1080p BluRay x265 HEVC 10bit AAC 5.1 Tigole)"
</script>

<Story name="Overview" asChild>
  <StorySection title="Width">
    <div class="stack">
      <div class="box"><TruncatedText text="Fits" /></div>
      <div class="box"><TruncatedText text={long} /></div>
    </div>
  </StorySection>
</Story>

<Story
  name="Tooltip"
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const short = canvas.getByText('Fits')
    const cut = canvas.getByText(long)
    await userEvent.hover(short)
    await userEvent.hover(cut)
    await expect(short).not.toHaveAttribute('title')
    await expect(cut).toHaveAttribute('title', long)
  }}
>
  {#snippet template()}
    <div class="box"><TruncatedText text="Fits" /></div>
    <div class="box"><TruncatedText text={long} /></div>
  {/snippet}
</Story>

<style>
  .stack {
    display: grid;
    gap: 8px;
  }

  .box {
    width: 200px;
    padding: 8px;
    border: 1px dashed var(--line-strong);
  }
</style>
