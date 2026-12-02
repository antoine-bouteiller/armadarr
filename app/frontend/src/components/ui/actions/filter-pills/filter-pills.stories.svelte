<script module lang="ts">
  import { phone, widthOf } from '@storybook-helpers/viewports'
  import { defineMeta } from '@storybook/addon-svelte-csf'
  import { expect, userEvent, within } from 'storybook/test'

  import FilterPills from './filter-pills.svelte'

  const { Story } = defineMeta({ parameters: { layout: 'padded' }, title: 'Actions/Filter Pills' })

  const options = [
    { count: 412, label: 'All', value: 'all' },
    { count: 9, label: 'Missing', value: 'missing' },
    { count: 3, label: 'Downloading', value: 'downloading' },
    { label: 'Unmonitored', value: 'unmonitored' },
  ] as const

  const phoneOptions = [
    ...options,
    { label: 'Completed', value: 'completed' },
    { label: 'Paused', value: 'paused' },
    { label: 'Checking', value: 'checking' },
    { label: 'Errored', value: 'errored' },
  ] as const
</script>

<script lang="ts">
  let overviewFilter = $state<(typeof options)[number]['value']>('all')
  let filter = $state<(typeof options)[number]['value']>('all')
  let phoneFilter = $state<(typeof phoneOptions)[number]['value']>('all')
</script>

<Story name="Overview" asChild>
  <FilterPills aria-label="Show" {options} bind:value={overviewFilter} />
</Story>

<Story
  name="Selection"
  asChild
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const missing = canvas.getByRole('button', { name: 'Missing 9' })
    await userEvent.click(missing)
    await expect(missing).toHaveAttribute('aria-pressed', 'true')
    await expect(canvas.getByRole('button', { name: 'All 412' })).toHaveAttribute('aria-pressed', 'false')
    await expect(canvas.getByTestId('value')).toHaveTextContent('missing')
  }}
>
  <FilterPills aria-label="Show" {options} bind:value={filter} />
  <output data-testid="value">{filter}</output>
</Story>

<Story
  name="Phone overflow"
  asChild
  tags={['!dev']}
  globals={phone}
  play={async ({ canvasElement }) => {
    const group = within(canvasElement).getByRole('group', { name: 'Show' })
    const buttons = within(group).getAllByRole('button')
    await expect(window.innerWidth).toBe(widthOf('phone'))
    await expect(buttons).toHaveLength(8)
    await expect(new Set(buttons.map((button) => button.getBoundingClientRect().top)).size).toBe(1)
    await expect(group.scrollWidth).toBeGreaterThan(group.clientWidth)
    group.scrollLeft = group.scrollWidth
    await expect(group.scrollLeft).toBeGreaterThan(0)
    await expect(document.documentElement.scrollWidth).toBe(document.documentElement.clientWidth)
  }}
>
  <FilterPills aria-label="Show" options={phoneOptions} bind:value={phoneFilter} />
</Story>
