<script module lang="ts">
  import StorySection from '@storybook-helpers/story-section.svelte'
  import { phone, widthOf } from '@storybook-helpers/viewports'
  import { defineMeta } from '@storybook/addon-svelte-csf'
  import { expect, fn, userEvent, within } from 'storybook/test'

  import Button from '@/components/ui/actions/button/button.svelte'

  import ActionBar from './action-bar.svelte'

  const onPause = fn()
  const onDismiss = fn()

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

<Story
  name="Phone actions"
  asChild
  tags={['!dev']}
  globals={phone}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const toolbar = canvas.getByRole('toolbar', { name: 'Selection actions' })
    const pause = canvas.getByRole('button', { name: 'Pause' }).getBoundingClientRect()
    const remove = canvas.getByRole('button', { name: 'Delete' }).getBoundingClientRect()
    const clear = canvas.getByRole('button', { name: 'Clear' })
    const label = canvas.getByText('3 selected').getBoundingClientRect()
    const rect = toolbar.getBoundingClientRect()
    await expect(window.innerWidth).toBe(widthOf('phone'))
    await expect(toolbar).toBeVisible()
    await expect(rect.left).toBe(12)
    await expect(rect.right).toBe(window.innerWidth - 12)
    await expect(rect.bottom).toBe(window.innerHeight - 60 - 12)
    await expect(clear.getBoundingClientRect().bottom).toBeLessThan(pause.top)
    await expect(label.bottom).toBeLessThan(pause.top)
    await expect(pause.top).toBe(remove.top)
    await expect(pause.width).toBeCloseTo(remove.width)
    await userEvent.click(clear)
    await expect(onDismiss).toHaveBeenCalledOnce()
  }}
>
  <div class="phone">
    <ActionBar aria-label="Selection actions" label="3 selected" {onDismiss} visible>
      <Button size="sm" variant="ghost">Pause</Button>
      <Button size="sm" variant="danger">Delete</Button>
    </ActionBar>
  </div>
</Story>

<style>
  .phone {
    --shell-bottom-inset: 60px;
  }
</style>
