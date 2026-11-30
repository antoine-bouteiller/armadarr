<script module lang="ts">
  export interface TableColumn {
    align?: 'end' | 'start'
    key: string
    label: string
    width?: 'fill' | 'shrink'
  }
</script>

<script lang="ts" generics="T">
  import type { Snippet } from 'svelte'
  import type { HTMLTableAttributes } from 'svelte/elements'

  import Skeleton from '@/components/ui/feedback/skeleton/skeleton.svelte'

  type TableProps = Required<Pick<HTMLTableAttributes, 'aria-label'>> & {
    cell: Snippet<[T, TableColumn]>
    columns: TableColumn[]
    empty?: Snippet
    isSelectable?: (row: T) => boolean
    loading?: boolean
    rowKey: (row: T) => string
    rowLabel?: (row: T) => string
    rows: T[]
    selected?: string[]
  }

  const SKELETON_ROWS = 8

  let {
    'aria-label': ariaLabel,
    cell,
    columns,
    empty,
    isSelectable = () => true,
    loading = false,
    rowKey,
    rowLabel = rowKey,
    rows,
    selected = $bindable(),
  }: TableProps = $props()

  const selectableKeys = $derived(rows.filter((row) => isSelectable(row)).map((row) => rowKey(row)))
  const selectedCount = $derived(selectableKeys.filter((key) => selected?.includes(key)).length)
  const allSelected = $derived(selectedCount > 0 && selectedCount === selectableKeys.length)

  const toggle = (key: string) => {
    if (selected === undefined) {
      return
    }
    selected = selected.includes(key) ? selected.filter((existing) => existing !== key) : [...selected, key]
  }

  const toggleAll = () => {
    if (selected === undefined) {
      return
    }
    const others = selected.filter((key) => !selectableKeys.includes(key))
    selected = allSelected ? others : [...others, ...selectableKeys]
  }

  const skeletonWidth = (column: TableColumn, index: number) =>
    column.width === 'fill' ? (`${55 + ((index * 13) % 35)}%` as const) : ('64px' as const)
</script>

<div class="wrap">
  <table aria-busy={loading} aria-label={ariaLabel}>
    <thead>
      <tr>
        {#if selected !== undefined}
          <th class="check">
            <input
              aria-label="Select all"
              checked={allSelected}
              disabled={loading || selectableKeys.length === 0}
              indeterminate={selectedCount > 0 && !allSelected}
              onchange={toggleAll}
              type="checkbox"
            />
          </th>
        {/if}
        {#each columns as column (column.key)}
          <th class={[column.align === 'end' && 'end', column.width === 'fill' && 'fill']} scope="col">{column.label}</th>
        {/each}
      </tr>
    </thead>
    <tbody>
      {#if loading}
        {#each { length: SKELETON_ROWS }, index}
          <tr>
            {#if selected !== undefined}
              <td class="check"></td>
            {/if}
            {#each columns as column (column.key)}
              <td class={[column.align === 'end' && 'end', column.width === 'fill' && 'fill']}>
                <Skeleton width={skeletonWidth(column, index)} />
              </td>
            {/each}
          </tr>
        {/each}
      {:else}
        {#each rows as row (rowKey(row))}
          {@const key = rowKey(row)}
          {@const selectable = isSelectable(row)}
          {@const isSelected = selected?.includes(key) ?? false}
          <tr
            class={{ selectable: selected !== undefined && selectable, selected: isSelected, stale: selected !== undefined && !selectable }}
            onclick={selected !== undefined && selectable
              ? (event) => {
                  if (!(event.target instanceof HTMLInputElement)) {
                    toggle(key)
                  }
                }
              : undefined}
          >
            {#if selected !== undefined}
              <td class="check">
                <input aria-label="Select {rowLabel(row)}" checked={isSelected} disabled={!selectable} onchange={() => toggle(key)} type="checkbox" />
              </td>
            {/if}
            {#each columns as column (column.key)}
              <td class={[column.align === 'end' && 'end', column.width === 'fill' && 'fill']}>{@render cell(row, column)}</td>
            {/each}
          </tr>
        {/each}
      {/if}
    </tbody>
  </table>
  {#if !loading && rows.length === 0 && empty}
    <div class="empty">{@render empty()}</div>
  {/if}
</div>

<style>
  .wrap {
    border: 1px solid var(--line);
    border-radius: var(--r-panel);
    background: var(--surface-1);
    overflow-x: clip;
  }

  table {
    width: 100%;
    border-collapse: separate;
    border-spacing: 0;
  }

  th,
  td {
    padding: 0 var(--s-3);
    text-align: left;
    white-space: nowrap;
  }

  th:first-child,
  td:first-child {
    padding-left: var(--s-4);
  }

  th:last-child,
  td:last-child {
    padding-right: var(--s-5);
  }

  thead th {
    position: sticky;
    top: var(--topbar);
    z-index: 1;
    height: 40px;
    border-bottom: 1px solid var(--line);
    background: var(--surface-2);
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  thead th:first-child {
    border-top-left-radius: var(--r-panel);
  }

  thead th:last-child {
    border-top-right-radius: var(--r-panel);
  }

  td {
    height: var(--row);
    border-bottom: 1px solid var(--line);
    font: var(--t-subhead);
    font-weight: 400;
  }

  tbody tr:last-child td {
    border-bottom: 0;
  }

  tbody tr {
    transition: background-color var(--dur-fast);
  }

  tbody tr.selectable {
    cursor: pointer;
  }

  tbody tr:not(.stale):hover {
    background: color-mix(in oklab, var(--surface-2) 70%, transparent);
  }

  tbody tr.selected {
    background: var(--accent-soft);
  }

  tbody tr.selected:hover {
    background: color-mix(in oklab, var(--accent) 22%, transparent);
  }

  tbody tr.stale td:not(:first-child) {
    opacity: 0.5;
  }

  .check {
    width: 44px;
  }

  .fill {
    width: 100%;
    max-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  td.end,
  th.end {
    text-align: right;
  }

  td.end {
    color: var(--text-muted);
  }

  input[type='checkbox'] {
    width: 16px;
    height: 16px;
    margin: 0;
    accent-color: var(--accent);
    cursor: pointer;
  }

  input[type='checkbox']:disabled {
    cursor: default;
  }

  .empty {
    display: grid;
    justify-items: center;
    gap: var(--s-3);
    padding: var(--s-12) var(--s-4);
    text-align: center;
  }
</style>
