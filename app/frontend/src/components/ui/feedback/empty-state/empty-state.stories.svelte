<script module lang="ts">
  import StorySection from '@storybook-helpers/story-section.svelte'
  import { defineMeta } from '@storybook/addon-svelte-csf'
  import { expect, within } from 'storybook/test'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Inbox from '@/components/ui/data-display/icons/inbox.svelte'
  import Sliders from '@/components/ui/data-display/icons/sliders.svelte'

  import EmptyState from './empty-state.svelte'

  const { Story } = defineMeta({ component: EmptyState, title: 'Feedback/Empty State' })
</script>

<Story name="Overview" asChild>
  <div class="stack">
    <StorySection title="Medium">
      <EmptyState title="No downloads">
        {#snippet icon()}<Inbox size="lg" />{/snippet}
        Add a magnet link or a torrent file to get started.
        {#snippet action()}<Button variant="primary">Add torrent</Button>{/snippet}
      </EmptyState>
    </StorySection>
    <StorySection title="Large">
      <EmptyState size="lg" title="Settings">
        {#snippet icon()}<Sliders size="xl" />{/snippet}
        Not mocked yet.
      </EmptyState>
    </StorySection>
  </div>
</Story>

<Story
  name="Interaction"
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(canvas.getByRole('heading', { level: 2, name: 'No downloads' })).toBeVisible()
    await expect(canvas.getByRole('heading', { level: 1, name: 'Settings' })).toBeVisible()
    await expect(canvas.getByRole('button', { name: 'Add torrent' })).toBeVisible()
  }}
>
  {#snippet template()}
    <EmptyState title="No downloads">
      Nothing here.
      {#snippet action()}<Button>Add torrent</Button>{/snippet}
    </EmptyState>
    <EmptyState size="lg" title="Settings" />
  {/snippet}
</Story>

<style>
  .stack {
    display: grid;
    gap: 32px;
  }
</style>
