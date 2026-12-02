<script module lang="ts">
  import StorySection from '@storybook-helpers/story-section.svelte'
  import { phone, widthOf } from '@storybook-helpers/viewports'
  import { defineMeta } from '@storybook/addon-svelte-csf'
  import { expect, userEvent, waitFor, within } from 'storybook/test'

  import Button from '@/components/ui/actions/button/button.svelte'

  import Dialog from './dialog.svelte'

  const { Story } = defineMeta({ component: Dialog, title: 'Overlays/Dialog' })
</script>

<script lang="ts">
  let open = $state(false)
</script>

<Story name="Overview" asChild>
  <StorySection title="Dialog">
    <div class="row">
      <Button onclick={() => (open = true)}>Open dialog</Button>
      <span>{open ? 'open' : 'closed'}</span>
    </div>
    <Dialog bind:open title="Add torrent">
      <p>Paste a magnet link to start downloading.</p>
      {#snippet footer()}
        <Button onclick={() => (open = false)} variant="ghost">Cancel</Button>
        <Button onclick={() => (open = false)} variant="primary">Add</Button>
      {/snippet}
    </Dialog>
  </StorySection>
</Story>

<Story
  name="Interaction"
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const trigger = canvas.getByRole('button', { name: 'Open dialog' })
    await userEvent.click(trigger)
    const dialog = await canvas.findByRole('dialog', { name: 'Add torrent' })
    await waitFor(() => expect(dialog).toBeVisible())
    await userEvent.click(canvas.getByRole('button', { name: 'Close' }))
    await waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())
    await expect(canvas.getByText('closed')).toBeVisible()
    await userEvent.click(trigger)
    // Escape is the browser's own behaviour, and synthetic key events do not trigger it.
    await userEvent.click(await canvas.findByRole('dialog'))
    await waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())
    await expect(trigger).toHaveFocus()
  }}
>
  {#snippet template()}
    <Button onclick={() => (open = true)}>Open dialog</Button>
    <span>{open ? 'open' : 'closed'}</span>
    <Dialog bind:open title="Add torrent">
      <p>Paste a magnet link to start downloading.</p>
    </Dialog>
  {/snippet}
</Story>

<Story
  name="Phone sheet"
  tags={['!dev']}
  globals={phone}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(canvas.getByRole('button', { name: 'Open dialog' }))
    const dialog = await canvas.findByRole('dialog', { name: 'Add torrent' })
    await expect(window.innerWidth).toBe(widthOf('phone'))
    await waitFor(() => {
      const rect = dialog.getBoundingClientRect()
      expect(rect.left).toBeCloseTo(0)
      expect(rect.width).toBeCloseTo(window.innerWidth)
      expect(rect.bottom).toBeCloseTo(window.innerHeight)
    })
    await userEvent.click(canvas.getByRole('button', { name: 'Close' }))
  }}
>
  {#snippet template()}
    <Button onclick={() => (open = true)}>Open dialog</Button>
    <Dialog bind:open title="Add torrent">
      <p>Paste a magnet link to start downloading.</p>
    </Dialog>
  {/snippet}
</Story>

<style>
  .row {
    display: flex;
    align-items: center;
    gap: 12px;
  }
</style>
