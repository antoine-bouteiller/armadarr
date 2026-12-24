<script module lang="ts">
  import StorySection from '@storybook-helpers/story-section.svelte'
  import { phone, widthOf } from '@storybook-helpers/viewports'
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, userEvent, waitFor, within } from 'storybook/test'

  import Button from '@/components/ui/actions/button/button.svelte'

  import Toaster from './toaster.svelte'
  import { showToast } from './toasts.svelte'

  const { Story } = defineMeta({ component: Toaster, title: 'Feedback/Toast' })
</script>

<Story name="Overview" asChild>
  <StorySection title="Toasts">
    <div class="row">
      <Button onclick={() => showToast('Torrent added')}>Default</Button>
      <Button onclick={() => showToast('Could not add torrent', 'error')}>Error</Button>
    </div>
    <Toaster />
  </StorySection>
</Story>

<Story
  name="Interaction"
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(canvas.getByRole('button', { name: 'Default' }))
    const toast = await canvas.findByText('Torrent added')
    await waitFor(() => expect(toast).toBeVisible())
    await waitFor(() => expect(canvas.queryByText('Torrent added')).toBeNull(), { timeout: 5000 })
  }}
>
  {#snippet template()}
    <Button onclick={() => showToast('Torrent added')}>Default</Button>
    <Toaster />
  {/snippet}
</Story>

<Story
  name="Phone toasts"
  asChild
  tags={['!dev']}
  globals={phone}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(window.innerWidth).toBe(widthOf('phone'))
    await userEvent.click(canvas.getByRole('button', { name: 'Show toasts' }))
    await waitFor(() => {
      const added = canvas.getByText('Torrent added').getBoundingClientRect()
      const failed = canvas.getByText('Could not add torrent').getBoundingClientRect()
      expect(added.left).toBe(12)
      expect(added.right).toBe(window.innerWidth - 12)
      expect(added.bottom).toBeLessThan(failed.top)
      expect(failed.bottom).toBe(window.innerHeight - 60 - 12)
    })
  }}
>
  <div class="phone">
    <Button
      onclick={() => {
        showToast('Torrent added')
        showToast('Could not add torrent', 'error')
      }}
    >
      Show toasts
    </Button>
    <Toaster />
  </div>
</Story>

<style>
  .phone {
    --shell-bottom-inset: 60px;
  }

  .row {
    display: flex;
    gap: 12px;
  }
</style>
