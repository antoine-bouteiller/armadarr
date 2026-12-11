import type { TitleOpener } from '@/features/requests/back-link'
import type { SearchEntry } from '@/features/search/search-url'

declare global {
  namespace App {
    interface PageState {
      search?: SearchEntry
      titleOpener?: TitleOpener
    }
  }
}
