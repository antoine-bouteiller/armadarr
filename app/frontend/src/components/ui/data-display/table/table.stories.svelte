<script module lang="ts">
  import StorySection from '@storybook-helpers/story-section.svelte'
  import { desktop, phone, widthOf } from '@storybook-helpers/viewports'
  import { defineMeta } from '@storybook/addon-svelte-csf'
  import { expect, userEvent, within } from 'storybook/test'

  import ProgressBar from '@/components/ui/data-display/progress-bar/progress-bar.svelte'
  import Status from '@/components/ui/data-display/status/status.svelte'

  import type { TableColumn } from './table.svelte'
  import Table from './table.svelte'

  interface Download {
    id: string
    name: string
    progress: number
    size: string
    stale?: boolean
    status: string
  }

  const columns: TableColumn[] = [
    { key: 'name', label: 'Name', stacked: 'full', width: 'fill' },
    { key: 'progress', label: 'Progress', stacked: 'full' },
    { key: 'status', label: 'Status' },
    { align: 'end', key: 'size', label: 'Size', stackedLabel: true },
    { key: 'id', label: 'ID', stacked: 'hidden' },
    { key: 'note', label: 'Note', stackedLabel: true },
  ]

  const rows: Download[] = [
    { id: 'a', name: 'Dune.Part.Two.2024.2160p', progress: 0.62, size: '18.4 GB', status: 'Downloading' },
    { id: 'b', name: 'Silo.S02E04.1080p', progress: 1, size: '3.1 GB', status: 'Completed' },
    { id: 'c', name: 'Severance.S02.1080p', progress: 0.3, size: '22 GB', stale: true, status: 'Paused' },
  ]

  const rowKey = (row: Download) => row.id
  const rowLabel = (row: Download) => row.name
  const isSelectable = (row: Download) => !row.stale

  const { Story } = defineMeta({ component: Table, parameters: { layout: 'padded' }, title: 'Data Display/Table' })
</script>

<script lang="ts">
  let overviewSelected = $state<string[]>(['a'])
  let interactiveSelected = $state<string[]>([])
  let phoneSelected = $state<string[]>([])
</script>

{#snippet cell(row: Download, column: TableColumn)}
  {#if column.key === 'name'}
    <b>{row.name}</b>
  {:else if column.key === 'progress'}
    <ProgressBar aria-label="{row.name} progress" value={row.progress} />
  {:else if column.key === 'status'}
    <Status label={row.status} tone="info" />
  {:else if column.key === 'size'}
    {row.size}
  {:else if column.key === 'id'}
    ID: {row.id}
  {/if}
{/snippet}

{#snippet empty()}
  <b>No downloads</b>
  <p>Grabs from your library land here.</p>
{/snippet}

<Story name="Overview" asChild>
  <div class="stack">
    <StorySection title="Read-only">
      <Table aria-label="Read-only downloads" {cell} {columns} {rowKey} {rows} />
    </StorySection>
    <StorySection title="Selectable, one row stale">
      <Table aria-label="Selectable downloads" bind:selected={overviewSelected} {cell} {columns} {isSelectable} {rowKey} {rowLabel} {rows} />
    </StorySection>
    <StorySection title="Loading">
      <Table aria-label="Loading downloads" {cell} {columns} loading {rowKey} rows={[]} selected={[]} />
    </StorySection>
    <StorySection title="Empty">
      <Table aria-label="Empty downloads" {cell} {columns} {empty} {rowKey} rows={[]} />
    </StorySection>
  </div>
</Story>

<Story
  name="Selection"
  tags={['!dev']}
  asChild
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(canvas.getByRole('columnheader', { name: 'Name' })).toBeVisible()
    const all = canvas.getByRole('checkbox', { name: 'Select all' })
    const dune = canvas.getByRole('checkbox', { name: 'Select Dune.Part.Two.2024.2160p' })
    const silo = canvas.getByRole('checkbox', { name: 'Select Silo.S02E04.1080p' })

    await expect(canvas.getByRole('checkbox', { name: 'Select Severance.S02.1080p' })).toBeDisabled()
    await userEvent.click(dune)
    await expect(dune).toBeChecked()
    await expect(all).toHaveProperty('indeterminate', true)
    await expect(canvas.getByTestId('count')).toHaveTextContent('1')

    await userEvent.click(canvas.getByText('Silo.S02E04.1080p'))
    await expect(silo).toBeChecked()
    await expect(all).toBeChecked()

    await userEvent.click(all)
    await expect(dune).not.toBeChecked()
    await expect(canvas.getByTestId('count')).toHaveTextContent('0')

    await userEvent.click(all)
    await expect(canvas.getByTestId('count')).toHaveTextContent('2')
    await userEvent.click(canvas.getByText('Severance.S02.1080p'))
    await expect(canvas.getByTestId('count')).toHaveTextContent('2')
  }}
>
  <Table aria-label="Downloads" bind:selected={interactiveSelected} {cell} {columns} {isSelectable} {rowKey} {rowLabel} {rows} />
  <p data-testid="count">{interactiveSelected.length}</p>
</Story>

<Story
  name="Loading and empty"
  tags={['!dev']}
  asChild
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const loading = canvas.getByRole('table', { name: 'Loading' })
    await expect(loading).toHaveAttribute('aria-busy', 'true')
    await expect(within(loading).getAllByRole('row')).toHaveLength(9)
    await expect(loading.closest('.wrap')).not.toHaveTextContent('No downloads')
    await expect(canvas.getByRole('table', { name: 'Empty' }).closest('.wrap')).toHaveTextContent('No downloads')
  }}
>
  <Table aria-label="Loading" {cell} {columns} loading {rowKey} rows={[]} />
  <Table aria-label="Empty" {cell} {columns} {empty} {rowKey} rows={[]} />
</Story>

<Story
  name="Phone rows"
  asChild
  tags={['!dev']}
  globals={phone}
  play={async ({ canvasElement }) => {
    const table = within(within(canvasElement).getByRole('table', { name: 'Phone downloads' }))
    await expect(window.innerWidth).toBe(widthOf('phone'))
    await expect(table.queryByRole('columnheader', { name: 'Name' })).toBeNull()
    await expect(table.getByText('Select all')).toBeVisible()
    const row = within(table.getByRole('row', { name: /Dune\.Part\.Two/ }))
    await expect(row.getByText('ID: a')).not.toBeVisible()
    const size = row.getByText('18.4 GB')
    await expect(getComputedStyle(size, '::before').content).toContain('Size')
    await expect(row.getAllByRole('cell')).toHaveLength(5)
    const checkbox = row.getByRole('checkbox', { name: 'Select Dune.Part.Two.2024.2160p' })
    await userEvent.click(checkbox)
    await expect(checkbox).toBeChecked()
    await expect(table.getByRole('checkbox', { name: 'Select all' })).toHaveProperty('indeterminate', true)
  }}
>
  <Table aria-label="Phone downloads" bind:selected={phoneSelected} {cell} {columns} {rowKey} {rowLabel} {rows} />
</Story>

<Story
  name="Loading in a narrow container"
  asChild
  tags={['!dev']}
  globals={desktop}
  play={async ({ canvasElement }) => {
    const table = within(within(canvasElement).getByRole('table', { name: 'Loading narrow downloads' }))
    await expect(window.innerWidth).toBe(widthOf('desktop'))
    await expect(table.queryByRole('columnheader', { name: 'Name' })).toBeNull()
    const [row] = table.getAllByRole('row')
    const cells = within(row).getAllByRole('cell')
    await expect(cells).toHaveLength(2)
    const [name, progress] = cells.map((cell) => cell.getBoundingClientRect())
    await expect(name.width).toBeCloseTo(row.getBoundingClientRect().width - 32)
    await expect(progress.width).toBeCloseTo(name.width)
    await expect(name.bottom).toBeLessThan(progress.top)
  }}
>
  <div class="narrow">
    <Table aria-label="Loading narrow downloads" {cell} {columns} loading {rowKey} rows={[]} />
  </div>
</Story>

<style>
  .narrow {
    width: min(100%, 800px);
  }

  .stack {
    display: grid;
    gap: 32px;
  }
</style>
