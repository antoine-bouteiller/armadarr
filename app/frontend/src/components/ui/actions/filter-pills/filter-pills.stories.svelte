<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf'
  import { expect, userEvent, within } from 'storybook/test'

  import FilterPills from './filter-pills.svelte'

  const { Story } = defineMeta({ title: 'Actions/Filter Pills' })

  const options = [
    { count: 412, label: 'All', value: 'all' },
    { count: 9, label: 'Missing', value: 'missing' },
    { count: 3, label: 'Downloading', value: 'downloading' },
    { label: 'Unmonitored', value: 'unmonitored' },
  ] as const
</script>

<script lang="ts">
  let filter = $state<(typeof options)[number]['value']>('all')
</script>

<Story
  name="Overview"
  asChild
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
