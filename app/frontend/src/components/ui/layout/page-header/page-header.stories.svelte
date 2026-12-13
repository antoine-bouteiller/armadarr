<script module lang="ts">
  import StorySection from '@storybook-helpers/story-section.svelte'
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, within } from 'storybook/test'

  import Button from '@/components/ui/actions/button/button.svelte'

  import PageHeader from './page-header.svelte'

  const { Story } = defineMeta({ component: PageHeader, title: 'Layout/Page Header' })
</script>

<Story name="Overview" asChild>
  <div class="stack">
    <StorySection title="Title">
      <PageHeader title="Settings" />
    </StorySection>
    <StorySection title="Lede">
      <PageHeader lede="Find movies and series to request." title="Discover" />
    </StorySection>
    <StorySection title="Actions">
      <PageHeader title="Downloads">
        {#snippet actions()}<Button variant="primary">Add torrent</Button>{/snippet}
      </PageHeader>
    </StorySection>
  </div>
</Story>

<Story
  name="Interaction"
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(canvas.getByRole('heading', { level: 1, name: 'Requests' })).toBeVisible()
    await expect(canvas.getByText('Ask for a movie or series.')).toBeVisible()
    await expect(canvas.getByRole('button', { name: 'Refresh' })).toBeVisible()
  }}
>
  {#snippet template()}
    <PageHeader lede="Ask for a movie or series." title="Requests">
      {#snippet actions()}<Button>Refresh</Button>{/snippet}
    </PageHeader>
  {/snippet}
</Story>

<style>
  .stack {
    display: grid;
    gap: 32px;
  }
</style>
