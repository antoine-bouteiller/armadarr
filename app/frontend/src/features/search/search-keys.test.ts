import { expect, test, vi } from 'vite-plus/test'

import { navigateRows } from './search-keys'

const focusable = () => Object.assign(new EventTarget(), { click: vi.fn(), focus: vi.fn() })

const press = (key: string, target: EventTarget) => ({ key, preventDefault: vi.fn(), target })

test('Enter in the field opens the first row', () => {
  const field = focusable()
  const rows = [focusable(), focusable()]
  const event = press('Enter', field)

  navigateRows(event, field, rows, field)

  expect(rows[0]?.click).toHaveBeenCalledTimes(1)
  expect(rows[1]?.click).not.toHaveBeenCalled()
  expect(event.preventDefault).toHaveBeenCalled()
})

test('Enter on a row is left to the row', () => {
  const field = focusable()
  const rows = [focusable()]
  const event = press('Enter', rows[0])

  navigateRows(event, field, rows, rows[0])

  expect(rows[0]?.click).not.toHaveBeenCalled()
  expect(event.preventDefault).not.toHaveBeenCalled()
})

test('the arrow keys move the focus down the rows and back up to the field', () => {
  const field = focusable()
  const rows = [focusable(), focusable()]

  navigateRows(press('ArrowDown', field), field, rows, field)
  expect(rows[0]?.focus).toHaveBeenCalledTimes(1)

  navigateRows(press('ArrowDown', rows[0]), field, rows, rows[0])
  expect(rows[1]?.focus).toHaveBeenCalledTimes(1)

  navigateRows(press('ArrowUp', rows[0]), field, rows, rows[0])
  expect(field.focus).toHaveBeenCalledTimes(1)
})

test('without rows no key does anything', () => {
  const field = focusable()
  const event = press('ArrowDown', field)

  navigateRows(event, field, [], field)

  expect(event.preventDefault).not.toHaveBeenCalled()
})
