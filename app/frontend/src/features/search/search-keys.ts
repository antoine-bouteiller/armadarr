import { arrowTarget } from './search-rows'

interface Focusable {
  click: () => void
  focus: () => void
}

/** Enter in the field opens the first row, and the arrow keys move between the rows and the field. */
export const navigateRows = (
  event: Pick<KeyboardEvent, 'key' | 'preventDefault' | 'target'>,
  field: (EventTarget & Focusable) | undefined,
  rows: readonly Focusable[],
  active: unknown
) => {
  if (rows.length === 0) {
    return
  }
  if (event.key === 'Enter' && event.target === field) {
    event.preventDefault()
    rows[0]?.click()
    return
  }
  if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
    event.preventDefault()
    const current = (rows as readonly unknown[]).indexOf(active)
    const target = arrowTarget(event.key, current, rows.length)
    if (target === -1) {
      field?.focus()
    } else {
      rows[target]?.focus()
    }
  }
}
