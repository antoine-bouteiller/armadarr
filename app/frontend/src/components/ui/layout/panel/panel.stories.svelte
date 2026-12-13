<script module lang="ts">
  import StorySection from '@storybook-helpers/story-section.svelte'
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, within } from 'storybook/test'

  import Button from '@/components/ui/actions/button/button.svelte'

  import Panel from './panel.svelte'

  const { Story } = defineMeta({ component: Panel, title: 'Layout/Panel' })
</script>

<Story name="Overview" asChild>
  <div class="stack">
    <StorySection title="With actions">
      <Panel title="Queue">
        {#snippet actions()}<Button size="sm">Refresh</Button>{/snippet}
        <p class="body">3 items</p>
      </Panel>
    </StorySection>
    <StorySection title="Title only">
      <Panel title="History"><p class="body">Nothing yet</p></Panel>
    </StorySection>
    <StorySection title="With description">
      <Panel description="Accounts created the first time someone signs in." title="Users"><p class="body">2 users</p></Panel>
    </StorySection>
    <StorySection title="Without title">
      <Panel><p class="body">No downloads yet</p></Panel>
    </StorySection>
  </div>
</Story>

<Story
  name="Interaction"
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(canvas.getByRole('region', { name: 'Queue' })).toBeVisible()
    await expect(canvas.getByRole('button', { name: 'Refresh' })).toBeVisible()
    await expect(canvas.getByText('Waiting for a client.')).toBeVisible()
    await expect(canvas.getByRole('region', { name: 'Media' })).toHaveTextContent('No file')
    await expect(canvas.getAllByRole('heading')).toHaveLength(1)
  }}
>
  {#snippet template()}
    <Panel description="Waiting for a client." title="Queue">
      {#snippet actions()}<Button size="sm">Refresh</Button>{/snippet}
      <p>3 items</p>
    </Panel>
    <Panel aria-label="Media"><p>No file</p></Panel>
  {/snippet}
</Story>

<style>
  .stack {
    display: grid;
    gap: 32px;
  }

  .body {
    padding: 20px;
  }
</style>
