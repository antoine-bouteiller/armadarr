<script lang="ts">
  import '@/styles/global.css'
  import { page } from '$app/state'

  import AppShell from '@/components/app-shell/app-shell.svelte'
  import SegmentedControl from '@/components/ui/actions/segmented-control/segmented-control.svelte'
  import { showToast } from '@/components/ui/feedback/toast/toasts.svelte'
  import { PendingRequests, setPendingRequests } from '@/features/requests/pending-requests.svelte'
  import { Surface } from '@/gen/armadarr/v1/session_pb'
  import { requestAdminClient, sessionClient } from '@/lib/client/api'
  import { connectMessage } from '@/lib/i18n/error-message'
  import { applyLocale } from '@/lib/i18n/locale'
  import type { LocalePreference } from '@/lib/i18n/locale'
  import { m } from '@/lib/paraglide/messages'

  import type { LayoutProps } from './$types'

  const { children, data }: LayoutProps = $props()

  let locale = $derived(data.locale)
  let preference = $derived(data.localePreference)
  let savingLocale = false

  const updateLocale = async (choice: LocalePreference) => {
    if (savingLocale || choice === preference) {
      return
    }
    savingLocale = true
    try {
      await sessionClient.updateLocale({ locale: choice })
      preference = choice
      locale = applyLocale(choice)
    } catch (error) {
      showToast(connectMessage(error), 'error')
    } finally {
      savingLocale = false
    }
  }

  const pending = new PendingRequests(requestAdminClient)
  setPendingRequests(pending)

  // Home supplies its own pending count. Elsewhere the shell reads it if it is still unknown.
  const home = $derived(page.url.pathname === '/')
  $effect(() => {
    if (data.surface === Surface.PRIVATE && !home && pending.count === undefined) {
      void pending.load()
    }
  })
</script>

{#snippet localePicker()}
  <SegmentedControl
    aria-label={m.shell_language()}
    bind:value={() => preference, updateLocale}
    options={[
      { label: m.shell_language_automatic(), value: '' },
      { label: 'English', value: 'en' },
      { label: 'Français', value: 'fr' },
    ]}
  />
{/snippet}

{#key locale}
  <AppShell
    counts={{ '/requests': pending.count }}
    currentPath={page.url.pathname}
    localePicker={data.localeEditable ? localePicker : undefined}
    surface={data.surface}
  >
    {@render children()}
  </AppShell>
{/key}
