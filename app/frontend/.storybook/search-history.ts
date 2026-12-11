import { goto } from '$app/navigation'
import { page } from '$app/state'
import { mocked, spyOn } from 'storybook/test'

interface Entry {
  state?: App.PageState
  url: string
}

const entryOf = ({ state = {}, url }: Entry) => ({ state, url: new URL(url, location.origin) })

/** A browser history for a story. `goto` pushes or replaces entries and `history.go` steps through them, each time showing the entry in `page`. */
export const fakeHistory = (start: readonly Entry[]) => {
  const stack = start.map(entryOf)
  let index = stack.length - 1

  const show = () => {
    const entry = stack[index]
    if (entry !== undefined) {
      page.state = entry.state
      page.url = entry.url
    }
  }
  show()

  mocked(goto).mockImplementation(async (url, options) => {
    const entry = entryOf({ state: options?.state, url: String(url) })
    if (options?.replace) {
      stack[index] = entry
    } else {
      stack.splice(index + 1, stack.length, entry)
      index += 1
    }
    show()
  })

  const step = (delta = 0) => {
    index = Math.min(Math.max(index + delta, 0), stack.length - 1)
    show()
  }
  const go = spyOn(history, 'go').mockImplementation(step)
  const back = spyOn(history, 'back').mockImplementation(() => step(-1))

  return {
    /** The address of each entry, oldest first. */
    get addresses() {
      return stack.map(({ url }) => `${url.pathname}${url.search}`)
    },
    /** The address of the entry shown. */
    get current() {
      const url = stack[index]?.url
      return url === undefined ? '' : `${url.pathname}${url.search}`
    },
    go,
    restore() {
      go.mockRestore()
      back.mockRestore()
    },
  }
}
