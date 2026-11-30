<script module lang="ts">
  import StorySection from '@storybook-helpers/story-section.svelte'
  import { defineMeta } from '@storybook/addon-svelte-csf'
  import { expect, fn, userEvent, within } from 'storybook/test'

  import Button from '@/components/ui/actions/button/button.svelte'

  import ActionBar from './action-bar.svelte'

  const onPause = fn()

  const { Story } = defineMeta({ component: ActionBar, title: 'Overlays/Action Bar' })
</script>

<Story name="Overview" asChild>
  <StorySection title="Visible">
    <ActionBar aria-label="Selection actions" label="3 selected" visible>
      <Button size="sm" variant="ghost">Pause</Button>
      <Button size="sm" variant="danger">Delete</Button>
    </ActionBar>
  </StorySection>
</Story>

<Story
  name="Interaction"
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const toolbar = canvas.getByRole('toolbar', { name: 'Selection actions' })
    await expect(toolbar).toBeVisible()
    await userEvent.click(canvas.getByRole('button', { name: 'Pause' }))
    await expect(onPause).toHaveBeenCalledOnce()
    await expect(canvas.getByText('2 selected')).toBeVisible()
    await expect(canvas.queryByRole('toolbar', { name: 'Hidden actions' })).toBeNull()
  }}
>
  {#snippet template()}
    <ActionBar aria-label="Selection actions" label="2 selected" visible>
      <Button onclick={onPause} size="sm" variant="ghost">Pause</Button>
    </ActionBar>
    <ActionBar aria-label="Hidden actions" label="0 selected">
      <Button size="sm">Noop</Button>
    </ActionBar>
  {/snippet}
</Story>
