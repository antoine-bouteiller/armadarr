<script module lang="ts">
  import StorySection from '@storybook-helpers/story-section.svelte'
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, within } from 'storybook/test'

  import Banner from './banner.svelte'

  const { Story } = defineMeta({ component: Banner, title: 'Feedback/Banner' })
</script>

<Story name="Overview" asChild>
  <StorySection title="Warning">
    <Banner>
      <p><b>Download client unreachable.</b></p>
      <p>Check the connection settings.</p>
    </Banner>
  </StorySection>
</Story>

<Story
  name="Interaction"
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(canvas.getByRole('status')).toHaveTextContent('Download client unreachable.')
  }}
>
  {#snippet template()}
    <Banner>
      <p><b>Download client unreachable.</b></p>
    </Banner>
  {/snippet}
</Story>
