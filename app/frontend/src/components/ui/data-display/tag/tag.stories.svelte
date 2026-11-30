<script module lang="ts">
  import StorySection from '@storybook-helpers/story-section.svelte'
  import { defineMeta } from '@storybook/addon-svelte-csf'
  import { expect, within } from 'storybook/test'

  import Tag from './tag.svelte'

  const { Story } = defineMeta({ component: Tag, title: 'Data Display/Tag' })
</script>

<Story name="Overview" asChild>
  <StorySection title="Tags">
    <div class="row">
      <Tag>movies</Tag>
      <Tag>tv-sonarr</Tag>
      <Tag>no category</Tag>
    </div>
  </StorySection>
</Story>

<Story
  name="Content"
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    await expect(within(canvasElement).getByText('movies')).toBeVisible()
  }}
>
  {#snippet template()}
    <Tag>movies</Tag>
  {/snippet}
</Story>

<style>
  .row {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }
</style>
