import type { Client } from '@connectrpc/connect'
import { createContext } from 'svelte'

import type { RequestAdminService } from '@/gen/armadarr/v1/requests_pb'

import { adminRows, countPending } from './request-list'

/** How many requests wait for the admin, which the navigation shows. */
export class PendingRequests {
  readonly #admin: Client<typeof RequestAdminService>

  #count = $state<number>()
  #generation = 0

  get count() {
    return this.#count
  }

  set count(count: number | undefined) {
    this.#generation += 1
    this.#count = count
  }

  constructor(admin: Client<typeof RequestAdminService>) {
    this.#admin = admin
  }

  async load() {
    const mine = ++this.#generation
    try {
      const { requests } = await this.#admin.listRequests({})
      if (mine === this.#generation) {
        this.#count = countPending(adminRows(requests))
      }
    } catch {
      // The Requests page reports a failed read itself. Until then the entry shows no count.
    }
  }
}

export const [getPendingRequests, setPendingRequests] = createContext<PendingRequests>()
