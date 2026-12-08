<script module lang="ts">
  import StorySection from '@storybook-helpers/story-section.svelte'
  import { phone, widthOf } from '@storybook-helpers/viewports'
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, userEvent, within } from 'storybook/test'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Dialog from '@/components/ui/overlays/dialog/dialog.svelte'

  import Combobox from './combobox.svelte'

  const options = [
    { label: 'Movies', value: 2000 },
    { label: 'Movies › SD', value: 2030 },
    { label: 'Movies › HD', value: 2040 },
    { label: 'Movies › UHD', value: 2045 },
  ]

  const { Story } = defineMeta({ component: Combobox, title: 'Forms/Combobox' })
</script>

<script lang="ts">
  let value = $state<number[]>([])
</script>

<Story name="Overview" asChild>
  <div class="examples">
    <StorySection title="No selection"><Combobox emptyLabel="All categories" label="Movie categories" {options} /></StorySection>
    <StorySection title="One selection"><Combobox emptyLabel="All categories" label="Movie categories" {options} value={[2040]} /></StorySection>
    <StorySection title="Multiple selections">
      <Combobox emptyLabel="All categories" label="Movie categories" {options} value={[2040, 2045]} />
    </StorySection>
    <StorySection title="Disabled"><Combobox disabled emptyLabel="All categories" label="Movie categories" options={[]} /></StorySection>
  </div>
</Story>

<Story
  name="Selection"
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const trigger = canvas.getByRole('button', { name: 'Movie categories All categories' })
    await userEvent.click(trigger)
    const group = within(await canvas.findByRole('group', { name: 'Movie categories' }))
    const hd = group.getByRole('button', { name: 'Movies › HD', pressed: false })
    const uhd = group.getByRole('button', { name: 'Movies › UHD', pressed: false })

    await userEvent.click(hd)
    await expect(trigger).toHaveAccessibleName('Movie categories Movies › HD')
    await expect(group.getByRole('button', { name: 'Movies › HD', pressed: true })).toBe(hd)
    await expect(hd.querySelector('svg')).toBeVisible()
    await expect(uhd.querySelector('svg')).toBeNull()

    await userEvent.tab()
    await expect(uhd).toHaveFocus()
    await userEvent.keyboard(' ')
    await expect(trigger).toHaveAccessibleName('Movie categories 2 selected')
    await expect(canvas.getByLabelText('Selected values')).toHaveTextContent('[2040,2045]')

    await userEvent.click(hd)
    await expect(group.getByRole('button', { name: 'Movies › HD', pressed: false })).toBe(hd)
    await userEvent.click(uhd)
    await expect(trigger).toHaveAccessibleName('Movie categories All categories')
    await expect(canvas.getByLabelText('Selected values')).toHaveTextContent('[]')
  }}
>
  {#snippet template()}
    <Combobox bind:value emptyLabel="All categories" label="Movie categories" {options} />
    <output aria-label="Selected values">{JSON.stringify(value)}</output>
  {/snippet}
</Story>

<Story
  name="Disabled"
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const trigger = canvas.getByRole('button', { name: 'Movie categories All categories' })
    await expect(trigger).toBeVisible()
    await expect(trigger).toBeDisabled()
    await userEvent.click(trigger)
    await expect(canvas.queryByRole('group', { name: 'Movie categories' })).toBeNull()
  }}
>
  {#snippet template()}
    <Combobox disabled emptyLabel="All categories" label="Movie categories" {options} />
  {/snippet}
</Story>

<Story
  name="Phone sheet"
  tags={['!dev']}
  globals={phone}
  play={async ({ canvasElement }) => {
    const sheet = within(await within(canvasElement).findByRole('dialog', { name: 'Indexer settings' }))
    const trigger = sheet.getByRole('button', { name: 'Movie categories All categories' })
    await userEvent.click(trigger)
    const optionsBox = (await sheet.findByRole('group', { name: 'Movie categories' })).getBoundingClientRect()
    const triggerBox = trigger.getBoundingClientRect()

    await expect(window.innerWidth).toBe(widthOf('phone'))
    await expect(optionsBox.left).toBeCloseTo(triggerBox.left)
    await expect(optionsBox.width).toBeCloseTo(triggerBox.width)
    await expect(optionsBox.top).toBeGreaterThanOrEqual(0)
    await expect(optionsBox.bottom).toBeLessThanOrEqual(triggerBox.top)
    await userEvent.click(sheet.getByRole('button', { name: 'Close' }))
  }}
>
  {#snippet template()}
    <Dialog open title="Indexer settings">
      <Combobox emptyLabel="All categories" label="Movie categories" {options} />
      {#snippet footer()}<Button variant="primary">Save</Button>{/snippet}
    </Dialog>
  {/snippet}
</Story>

<style>
  .examples {
    max-width: 320px;
  }
</style>
