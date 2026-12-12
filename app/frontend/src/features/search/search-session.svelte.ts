import type { Client } from '@connectrpc/connect'

import type { RequestService, SearchRow } from '@/gen/armadarr/v1/requests_pb'
import { connectMessage } from '@/lib/i18n/error-message'

export interface PersonTitles {
  id: number
  name: string
  titles: readonly SearchRow[]
}

/** What the field and the results of one search show. Only the answer to the field's current text is kept. */
export class SearchSession {
  readonly #client: Client<typeof RequestService>
  readonly #delay: number
  #timer: ReturnType<typeof setTimeout> | undefined
  #queryRead?: AbortController
  #personRead?: AbortController
  #asked = 0
  #opened = 0

  text = $state('')
  /** The answer to `text`, unset until it arrives. A blank text has no rows. */
  rows = $state.raw<readonly SearchRow[] | undefined>([])
  failure = $state<string>()
  searching = $state(false)
  /** The person whose titles are shown, from the moment they are asked for. */
  person = $state<number>()
  titles = $state.raw<PersonTitles>()
  titlesFailure = $state<string>()

  constructor(client: Client<typeof RequestService>, delay = 250) {
    this.#client = client
    this.#delay = delay
  }

  /** The field changed: the person's titles and any older answer go, and the new text is asked for once typing pauses. */
  input(text: string) {
    this.hidePerson()
    this.#reset(text)
    if (this.#blank) {
      return
    }
    this.searching = true
    this.#timer = setTimeout(() => void this.#search(), this.#delay)
  }

  /** The text is set from outside, such as the address: it is asked for when the results are shown. */
  set(text: string) {
    if (text !== this.text) {
      this.#reset(text)
    }
  }

  /** Asks for the text without waiting, unless its answer is here or on its way. */
  ensure() {
    if (this.rows === undefined && !this.searching && !this.#blank) {
      void this.#search()
    }
  }

  retry() {
    void this.#search()
  }

  async showPerson(id: number) {
    const mine = ++this.#opened
    this.#personRead?.abort()
    const read = new AbortController()
    this.#personRead = read
    this.person = id
    this.titles = undefined
    this.titlesFailure = undefined
    try {
      const { name, titles } = await this.#client.listPersonTitles({ personId: id }, { signal: read.signal })
      if (mine === this.#opened) {
        this.titles = { id, name, titles }
      }
    } catch (error) {
      if (mine === this.#opened) {
        this.titlesFailure = connectMessage(error)
      }
    } finally {
      if (mine === this.#opened) {
        this.#personRead = undefined
      }
    }
  }

  hidePerson() {
    this.#opened += 1
    this.#personRead?.abort()
    this.#personRead = undefined
    this.person = undefined
    this.titles = undefined
    this.titlesFailure = undefined
  }

  dispose() {
    this.#stopSearch()
    this.hidePerson()
  }

  get idle() {
    return this.person === undefined && this.#blank
  }

  get #blank() {
    return this.text.trim() === ''
  }

  #stopSearch() {
    this.#asked += 1
    clearTimeout(this.#timer)
    this.#queryRead?.abort()
    this.#queryRead = undefined
  }

  #reset(text: string) {
    this.#stopSearch()
    this.text = text
    this.rows = this.#blank ? [] : undefined
    this.failure = undefined
    this.searching = false
  }

  async #search() {
    this.#stopSearch()
    const mine = this.#asked
    const read = new AbortController()
    this.#queryRead = read
    this.searching = true
    this.failure = undefined
    try {
      const { rows } = await this.#client.searchGlobal({ query: this.text }, { signal: read.signal })
      if (mine === this.#asked) {
        this.rows = rows
        this.searching = false
      }
    } catch (error) {
      if (mine === this.#asked) {
        this.failure = connectMessage(error)
        this.searching = false
      }
    } finally {
      if (mine === this.#asked) {
        this.#queryRead = undefined
      }
    }
  }
}
