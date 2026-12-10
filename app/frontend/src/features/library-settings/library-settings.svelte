<script lang="ts">
  import type { Client } from '@connectrpc/connect'

  import { connectMessage } from '@/features/issues/connect-message'
  import type { IssueService } from '@/gen/armadarr/v1/issues_pb'
  import type { LibrarySettingsService, RootFolder } from '@/gen/armadarr/v1/library_pb'
  import type { ProfileService } from '@/gen/armadarr/v1/profiles_pb'
  import type { TaskService } from '@/gen/armadarr/v1/tasks_pb'

  import AddDefaults from './add-defaults.svelte'
  import Importing from './importing.svelte'
  import Languages from './languages.svelte'
  import RootFolders from './root-folders.svelte'
  import ScanPanel from './scan-panel.svelte'

  interface Props {
    issues: Client<typeof IssueService>
    profiles: Client<typeof ProfileService>
    settings: Client<typeof LibrarySettingsService>
    tasks: Client<typeof TaskService>
  }

  const { issues, profiles, settings, tasks }: Props = $props()

  let roots = $state.raw<readonly RootFolder[]>()
  let failure = $state<string>()

  const load = async () => {
    try {
      const response = await settings.listRootFolders({})
      roots = response.rootFolders
      failure = undefined
    } catch (error) {
      failure = connectMessage(error)
    }
  }

  $effect(() => {
    void load()
  })
</script>

<div class="stack">
  <RootFolders {failure} onreload={load} {roots} {settings} />
  <ScanPanel {issues} {tasks} />
  {#if roots !== undefined}<AddDefaults {profiles} {roots} {settings} />{/if}
  <Languages {settings} />
  <Importing {settings} />
</div>

<style>
  .stack {
    display: grid;
    gap: var(--s-5);
    min-width: 0;
  }
</style>
