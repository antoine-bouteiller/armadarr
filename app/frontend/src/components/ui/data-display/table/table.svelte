<script module lang="ts">
  export interface TableColumn {
    align?: 'end' | 'start'
    key: string
    label: string
    /** Full cells each get a line before the wrapping inline cells. Default: inline. */
    stacked?: 'full' | 'hidden' | 'inline'
    /** Prefixes an inline cell with its column label in the stacked layout. */
    stackedLabel?: boolean
    width?: 'fill' | 'shrink'
  }
</script>

<script lang="ts" generics="T">
  import type { Snippet } from 'svelte'
  import type { HTMLTableAttributes } from 'svelte/elements'

  import Skeleton from '@/components/ui/feedback/skeleton/skeleton.svelte'
  import { m } from '@/lib/paraglide/messages'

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
  <!-- svelte-ignore a11y_no_redundant_roles (Retain table semantics when stacked CSS changes display.) -->
  <table aria-busy={loading} aria-label={ariaLabel} role="table">
    <!-- svelte-ignore a11y_no_redundant_roles (Retain table semantics in the stacked layout.) -->
    <thead role="rowgroup">
      <!-- svelte-ignore a11y_no_redundant_roles (Retain table semantics in the stacked layout.) -->
      <tr role="row">
        {#if selected !== undefined}
          <th class="check" role="columnheader" scope="col">
            <label class="select-all">
              <input
                aria-label={m.ui_table_select_all()}
                checked={allSelected}
                disabled={loading || selectableKeys.length === 0}
                indeterminate={selectedCount > 0 && !allSelected}
                onchange={toggleAll}
                type="checkbox"
              />
              <span>{m.ui_table_select_all()}</span>
            </label>
          </th>
        {/if}
        {#each columns as column (column.key)}
          <th class={[column.align === 'end' && 'end', column.width === 'fill' && 'fill']} role="columnheader" scope="col">{column.label}</th>
        {/each}
      </tr>
    </thead>
    <!-- svelte-ignore a11y_no_redundant_roles (Retain table semantics in the stacked layout.) -->
    <tbody role="rowgroup">
      {#if loading}
        {#each { length: SKELETON_ROWS }, index}
          <!-- svelte-ignore a11y_no_redundant_roles (Retain table semantics in the stacked layout.) -->
          <tr class="loading" role="row">
            {#if selected !== undefined}
              <td class="check" role="cell"></td>
            {/if}
            {#each columns as column (column.key)}
              <td class={[column.width === 'fill' && 'fill', column.stacked ?? 'inline']} role="cell">
                <div class="skeleton" style:--skeleton-width={skeletonWidth(column, index)}><Skeleton /></div>
              </td>
            {/each}
          </tr>
        {/each}
      {:else}
        {#each rows as row (rowKey(row))}
          {@const key = rowKey(row)}
          {@const selectable = isSelectable(row)}
          {@const isSelected = selected?.includes(key) ?? false}
          <!-- svelte-ignore a11y_no_redundant_roles (Retain table semantics in the stacked layout.) -->
          <tr
            class={{ selectable: selected !== undefined && selectable, selected: isSelected, stale: selected !== undefined && !selectable }}
            onclick={
              selected !== undefined && selectable
                ? (event) => {
                    // A control inside a cell, or the tooltip it opens, keeps its own meaning.
                    if (!(event.target instanceof Element && event.target.closest('a, button, input, [popover]'))) {
                      toggle(key)
                    }
                  }
                : undefined
            }
            role="row"
          >
            {#if selected !== undefined}
              <td class="check" role="cell">
                <input
                  aria-label={m.ui_table_select_row({ name: rowLabel(row) })}
                  checked={isSelected}
                  disabled={!selectable}
                  onchange={() => toggle(key)}
                  type="checkbox"
                />
              </td>
            {/if}
            {#each columns as column (column.key)}
              <td
                class={[column.align === 'end' && 'end', column.width === 'fill' && 'fill', column.stacked ?? 'inline']}
                data-label={column.stackedLabel ? column.label : undefined}
                role="cell"
              >
                {@render cell(row, column)}
              </td>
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
    container: table-wrap / inline-size;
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
    top: var(--shell-top-inset, 0px);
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

  .select-all span {
    display: none;
  }

  .skeleton {
    width: var(--skeleton-width);
  }

  @container table-wrap (width > 900px) {
    .fill {
      width: 100%;
      max-width: 0;
      overflow: hidden;
      text-overflow: ellipsis;
    }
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

  @container table-wrap (max-width: 900px) {
    table,
    thead,
    tbody {
      display: block;
    }

    thead {
      position: sticky;
      top: var(--shell-top-inset, 0px);
      z-index: 1;
      border-bottom: 1px solid var(--line);
      border-radius: var(--r-panel) var(--r-panel) 0 0;
      background: var(--surface-2);
    }

    thead:not(:has(.check)),
    thead th:not(.check) {
      display: none;
    }

    thead tr {
      display: flex;
      align-items: center;
      min-height: 44px;
    }

    thead .check {
      position: static;
      width: auto;
      height: auto;
      padding: 0 var(--s-4);
      border: 0;
      background: none;
    }

    .select-all {
      display: flex;
      align-items: center;
      gap: var(--s-3);
    }

    .select-all span {
      display: inline;
    }

    tbody tr {
      position: relative;
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 6px var(--s-3);
      padding: var(--s-3) var(--s-4);
      border-bottom: 1px solid var(--line);
    }

    tbody tr:last-child {
      border-bottom: 0;
    }

    tbody tr:not(.loading):has(.check) {
      padding-left: var(--s-12);
    }

    tbody td {
      width: auto;
      min-width: 0;
      max-width: 100%;
      height: auto;
      padding: 0;
      border: 0;
      white-space: normal;
      overflow-wrap: anywhere;
    }

    tbody td:first-child,
    tbody td:last-child {
      padding: 0;
    }

    tbody td.end {
      text-align: start;
    }

    tbody td.check {
      position: absolute;
      top: var(--s-3);
      left: var(--s-4);
    }

    .full {
      flex: 0 0 100%;
    }

    .inline {
      order: 1;
      color: var(--text-muted);
      font: var(--t-footnote);
    }

    .inline[data-label]::before {
      content: attr(data-label) ' ';
      color: var(--text-faint);
    }

    .hidden,
    .inline:empty,
    .full:empty,
    .loading td:not(.full) {
      display: none;
    }

    .skeleton {
      width: 100%;
    }
  }
</style>
