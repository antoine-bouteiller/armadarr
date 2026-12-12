import type { Snippet } from 'svelte'

/** What a title's library block puts on the title page, for the page to place. */
export interface LibraryParts {
  /** Buttons for the header, such as Refresh metadata and Delete. */
  actions: Snippet
  /** The title's folder, once the title is read. */
  folder?: string
  /** The issues of the title. */
  issues: Snippet
  /** The file card of a movie, or the seasons of a series, with their loading and failure states. */
  main: Snippet
  overview?: string
  /** The button that opens the settings dialog. */
  settings: Snippet
}
