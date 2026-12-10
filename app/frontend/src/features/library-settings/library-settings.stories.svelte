<script module lang="ts">
  import { page } from '$app/state'
  import { create } from '@bufbuild/protobuf'
  import { timestampFromDate } from '@bufbuild/protobuf/wkt'
  import { Code, ConnectError, createClient, createRouterTransport } from '@connectrpc/connect'
  import { desktop, phone, widthOf } from '@storybook-helpers/viewports'
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, fn, userEvent, waitFor, within } from 'storybook/test'

  import AppShell from '@/components/app-shell/app-shell.svelte'
  import { IssueSchema, IssueService } from '@/gen/armadarr/v1/issues_pb'
  import type { Issue } from '@/gen/armadarr/v1/issues_pb'
  import {
    LibraryAddDefaultsSchema,
    LibraryMediaKind,
    LibrarySettingsService,
    MinimumAvailability,
    RootFolderSchema,
  } from '@/gen/armadarr/v1/library_pb'
  import type {
    AddRootFolderRequest,
    LibraryAddDefaults,
    RootFolder,
    UpdateAddDefaultsRequest,
    UpdateLanguagesRequest,
    UpdateMediaManagementRequest,
  } from '@/gen/armadarr/v1/library_pb'
  import { ProfileMediaKind, ProfileService } from '@/gen/armadarr/v1/profiles_pb'
  import { Surface } from '@/gen/armadarr/v1/session_pb'
  import { TaskSchema, TaskService, TaskState } from '@/gen/armadarr/v1/tasks_pb'
  import SettingsLayout from '@/routes/settings/+layout.svelte'

  import LibrarySettings from './library-settings.svelte'

  const { Story } = defineMeta({ component: LibrarySettings, parameters: { layout: 'padded' }, title: 'Library/Settings' })

  const second = 1000
  const minute = 60 * second
  const hour = 60 * minute
  const at = (offset: number) => timestampFromDate(new Date(Date.now() + offset))

  const movies = create(RootFolderSchema, { id: 1, mediaKind: LibraryMediaKind.MOVIE, path: '/mnt/media/library/movies', titleCount: 2n })
  const shows = create(RootFolderSchema, { id: 2, mediaKind: LibraryMediaKind.SERIES, path: '/mnt/media/library/series', titleCount: 1n })

  const profiles = {
    [ProfileMediaKind.MOVIE]: [
      { id: 12, name: 'Remux-2160p' },
      { id: 11, name: 'HD Bluray + WEB' },
    ],
    [ProfileMediaKind.SERIES]: [
      { id: 21, name: 'WEB-1080p' },
      { id: 22, name: 'WEB-2160p' },
    ],
  }

  const issueOf = (id: number, source: string, reason: string, dismissed = false) =>
    create(IssueSchema, {
      dismissedAt: dismissed ? at(-minute) : undefined,
      firstSeenAt: at(-hour),
      id,
      message: `${reason} ${id}`,
      reason,
      scope: '1/titles',
      source,
      subject: `/mnt/media/library/movies/${id}`,
    })

  /** Two unmatched folders and one other library issue count. The dismissed and the foreign issue do not. */
  const libraryIssues = [
    issueOf(1, 'library.scan', 'unmatched_folder'),
    issueOf(2, 'library.scan', 'unmatched_folder'),
    issueOf(3, 'library.refresh', 'episode_number_conflict'),
    issueOf(4, 'library.scan', 'unmatched_folder', true),
    issueOf(5, 'downloads.poller', 'client_unreachable'),
  ]

  const scanTask = (state: TaskState) =>
    create(TaskSchema, {
      finishedAt: at(-3 * hour),
      name: 'library.scan',
      nextAt: state === TaskState.IDLE ? at(9 * hour) : undefined,
      startedAt: at(-3 * hour - 4 * minute - 12 * second),
      state,
    })

  interface Seed {
    defaults?: LibraryAddDefaults
    issues?: readonly Issue[]
    roots?: readonly RootFolder[]
  }

  /** The generated settings, profile, task and issue services over a router transport, with the stores the server keeps. */
  const stubSettings = ({ defaults, issues = libraryIssues, roots = [movies, shows] }: Seed = {}) => {
    const initial =
      defaults ??
      create(LibraryAddDefaultsSchema, { movie: { qualityProfileId: 12, rootFolderId: 1 }, series: { qualityProfileId: 21, rootFolderId: 2 } })
    let storedRoots = [...roots]
    let storedDefaults = initial
    let storedLanguages = { foreign: 'en', native: 'fr' }
    let storedImportMode = 'hardlink'
    let state = TaskState.IDLE

    const listRootFolders = fn(async () => ({ rootFolders: storedRoots }))
    const addRootFolder = fn(async ({ mediaKind, path }: AddRootFolderRequest) => {
      const rootFolder = create(RootFolderSchema, { id: 3, mediaKind, path })
      storedRoots = [...storedRoots, rootFolder]
      return { rootFolder }
    })
    const deleteRootFolder = fn(async ({ id }: { id: number }) => {
      storedRoots = storedRoots.filter((root) => root.id !== id)
      return {}
    })
    const getAddDefaults = fn(async () => ({
      configured: storedDefaults,
      defaults: create(LibraryAddDefaultsSchema, {
        movie: {
          minimumAvailability: storedDefaults.movie?.minimumAvailability || MinimumAvailability.RELEASED,
          qualityProfileId: storedDefaults.movie?.qualityProfileId || 11,
          rootFolderId: storedDefaults.movie?.rootFolderId ?? 0,
        },
        series: {
          qualityProfileId: storedDefaults.series?.qualityProfileId || 21,
          rootFolderId: storedDefaults.series?.rootFolderId ?? 0,
          seasonFolder: storedDefaults.series?.seasonFolder ?? true,
        },
      }),
    }))
    const updateAddDefaults = fn(async ({ defaults: next }: UpdateAddDefaultsRequest) => {
      storedDefaults = next ?? storedDefaults
      return {}
    })
    const getLanguages = fn(async () => ({ languages: storedLanguages, offered: ['en', 'fr', 'de', 'ja'] }))
    const updateLanguages = fn(async ({ languages }: UpdateLanguagesRequest) => {
      storedLanguages = { foreign: languages?.foreign ?? '', native: languages?.native ?? '' }
      return {}
    })
    const getMediaManagement = fn(async () => ({ mediaManagement: { importMode: storedImportMode } }))
    const updateMediaManagement = fn(async ({ mediaManagement }: UpdateMediaManagementRequest) => {
      storedImportMode = mediaManagement?.importMode ?? ''
      return {}
    })
    const listQualityProfiles = fn(async ({ mediaKind }: { mediaKind: ProfileMediaKind }) => ({
      profiles: profiles[mediaKind as keyof typeof profiles] ?? [],
    }))
    const listTasks = fn(async () => ({ tasks: [scanTask(state)] }))
    const runTask = fn(async ({ name }: { name: string }) => {
      if (name !== 'library.scan') {
        throw new ConnectError('unknown task', Code.NotFound)
      }
      state = TaskState.RUNNING
      return {}
    })
    const listIssues = fn(async ({ includeDismissed }: { includeDismissed: boolean }) => ({
      issues: issues.filter((issue) => includeDismissed || issue.dismissedAt === undefined),
    }))

    const transport = createRouterTransport(({ service }) => {
      service(LibrarySettingsService, {
        addRootFolder,
        deleteRootFolder,
        getAddDefaults,
        getLanguages,
        getMediaManagement,
        listRootFolders,
        updateAddDefaults,
        updateLanguages,
        updateMediaManagement,
      })
      service(ProfileService, { listQualityProfiles })
      service(TaskService, { listTasks, runTask })
      service(IssueService, { listIssues })
    })

    return {
      addRootFolder,
      deleteRootFolder,
      issues: createClient(IssueService, transport),
      listRootFolders,
      profiles: createClient(ProfileService, transport),
      reset() {
        storedRoots = [...roots]
        storedDefaults = initial
        storedLanguages = { foreign: 'en', native: 'fr' }
        storedImportMode = 'hardlink'
        state = TaskState.IDLE
        for (const mock of [
          listRootFolders,
          addRootFolder,
          deleteRootFolder,
          getAddDefaults,
          updateAddDefaults,
          getLanguages,
          updateLanguages,
          getMediaManagement,
          updateMediaManagement,
          listQualityProfiles,
          listTasks,
          runTask,
          listIssues,
        ]) {
          mock.mockClear()
        }
      },
      runTask,
      settings: createClient(LibrarySettingsService, transport),
      tasks: createClient(TaskService, transport),
      updateAddDefaults,
      updateLanguages,
      updateMediaManagement,
    }
  }

  const overview = stubSettings()
  const deletion = stubSettings()
  const adding = stubSettings()
  const defaulting = stubSettings({
    defaults: create(LibraryAddDefaultsSchema, { movie: { rootFolderId: 1 }, series: { rootFolderId: 2 } }),
  })
  const refused = stubSettings()
  const languages = stubSettings()
  const importing = stubSettings()
  const scanning = stubSettings()
  const narrow = stubSettings()

  const area = '/settings/library'
  const fullscreen = { layout: 'fullscreen' }
  const atArea = () => {
    page.url = new URL(area, location.origin)
  }

  const choose = (canvas: ReturnType<typeof within>, label: string, option: string) => userEvent.selectOptions(canvas.getByLabelText(label), option)
</script>

<Story name="Overview" asChild beforeEach={() => overview.reset()}>
  <LibrarySettings issues={overview.issues} profiles={overview.profiles} settings={overview.settings} tasks={overview.tasks} />
</Story>

<Story
  name="Deleting a root folder"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => deletion.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const panel = within(await canvas.findByRole('region', { name: 'Root folders' }))
    const rows = await panel.findAllByRole('listitem')
    await expect(rows).toHaveLength(2)
    const movieRow = within(rows[0] as HTMLElement)
    await expect(movieRow.getByText('/mnt/media/library/movies')).toBeVisible()
    await expect(movieRow.getByText('Movies')).toBeVisible()
    await expect(movieRow.getByText('2 movies')).toBeVisible()
    await expect(within(rows[1] as HTMLElement).getByText('1 series')).toBeVisible()

    await userEvent.click(panel.getByRole('button', { name: 'Delete /mnt/media/library/movies' }))
    const dialog = within(await canvas.findByRole('dialog', { name: 'Delete /mnt/media/library/movies?' }))
    await waitFor(() => expect(dialog.getByText(/Its 2 movies leave the library\. Nothing is deleted from disk\./)).toBeVisible())
    await userEvent.click(dialog.getByRole('button', { name: 'Cancel' }))
    await expect(deletion.deleteRootFolder).not.toHaveBeenCalled()

    await userEvent.click(panel.getByRole('button', { name: 'Delete /mnt/media/library/movies' }))
    await userEvent.click(within(await canvas.findByRole('dialog')).getByRole('button', { name: 'Delete root folder' }))
    await waitFor(() => expect(panel.queryByText('/mnt/media/library/movies')).toBeNull())
    await expect(deletion.deleteRootFolder).toHaveBeenCalledTimes(1)
    await expect(deletion.deleteRootFolder.mock.calls[0]?.[0]?.id).toBe(1)
    await expect(panel.getByText('/mnt/media/library/series')).toBeVisible()
  }}
>
  <LibrarySettings issues={deletion.issues} profiles={deletion.profiles} settings={deletion.settings} tasks={deletion.tasks} />
</Story>

<Story
  name="Adding a root folder"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => adding.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    adding.addRootFolder.mockImplementationOnce(() => {
      throw new ConnectError('path is not an absolute path', Code.InvalidArgument)
    })
    await userEvent.click(await canvas.findByRole('button', { name: 'Add root folder' }))
    const dialog = within(await canvas.findByRole('dialog', { name: 'Add root folder' }))
    const add = dialog.getByRole('button', { name: 'Add root folder' })
    await expect(add).toBeDisabled()
    await userEvent.click(dialog.getByRole('button', { name: 'Series' }))
    await userEvent.type(dialog.getByRole('textbox', { name: 'Path' }), 'anime')
    await userEvent.click(add)
    await expect(await dialog.findByText('path is not an absolute path')).toBeVisible()

    await userEvent.clear(dialog.getByRole('textbox', { name: 'Path' }))
    await userEvent.type(dialog.getByRole('textbox', { name: 'Path' }), '/mnt/media/library/anime')
    await userEvent.click(add)
    await waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())
    await expect(adding.addRootFolder).toHaveBeenCalledTimes(2)
    const request = adding.addRootFolder.mock.calls[1]?.[0]
    await expect(request?.mediaKind).toBe(LibraryMediaKind.SERIES)
    await expect(request?.path).toBe('/mnt/media/library/anime')
    await expect(await within(canvas.getByRole('region', { name: 'Root folders' })).findByText('/mnt/media/library/anime')).toBeVisible()
  }}
>
  <LibrarySettings issues={adding.issues} profiles={adding.profiles} settings={adding.settings} tasks={adding.tasks} />
</Story>

<Story
  name="Defaults keep what is unset or off"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => defaulting.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByLabelText('Series quality profile')).toHaveDisplayValue('Not set')
    await expect(canvas.getByLabelText('Movie quality profile')).toHaveDisplayValue('Not set')
    await expect(canvas.getByLabelText('Minimum availability')).toHaveDisplayValue('Released')
    await expect(canvas.getByLabelText('Movie root folder')).toHaveDisplayValue('/mnt/media/library/movies')
    await expect(canvas.getByRole('checkbox', { name: 'Season folders' })).toBeChecked()

    const sent = () => defaulting.updateAddDefaults.mock.calls.map(([request]) => request.defaults)
    await choose(canvas, 'Series quality profile', 'WEB-2160p')
    await waitFor(() => expect(sent()).toHaveLength(1))
    // Changing one value leaves the unset ones unset.
    await expect(sent()[0]?.series?.qualityProfileId).toBe(22)
    await expect(sent()[0]?.series?.seasonFolder).toBeUndefined()
    await expect(sent()[0]?.movie?.minimumAvailability).toBe(MinimumAvailability.UNSPECIFIED)
    await expect(sent()[0]?.movie?.qualityProfileId).toBe(0)

    await userEvent.click(canvas.getByRole('checkbox', { name: 'Season folders' }))
    await waitFor(() => expect(sent()).toHaveLength(2))
    await expect(sent()[1]?.series?.seasonFolder).toBe(false)

    // Off stays off, not unset, when something else changes.
    await choose(canvas, 'Movie quality profile', 'HD Bluray + WEB')
    await waitFor(() => expect(sent()).toHaveLength(3))
    await expect(sent()[2]?.series?.seasonFolder).toBe(false)
    await expect(sent()[2]?.series?.qualityProfileId).toBe(22)
    await expect(sent()[2]?.movie?.qualityProfileId).toBe(11)
    await expect(sent()[2]?.movie?.minimumAvailability).toBe(MinimumAvailability.UNSPECIFIED)

    await choose(canvas, 'Minimum availability', 'In cinemas')
    await waitFor(() => expect(sent()).toHaveLength(4))
    await expect(sent()[3]?.movie?.minimumAvailability).toBe(MinimumAvailability.IN_CINEMAS)
    await expect(sent()[3]?.series?.seasonFolder).toBe(false)

    await choose(canvas, 'Movie quality profile', 'Not set')
    await waitFor(() => expect(sent()).toHaveLength(5))
    await expect(sent()[4]?.movie?.qualityProfileId).toBe(0)
  }}
>
  <LibrarySettings issues={defaulting.issues} profiles={defaulting.profiles} settings={defaulting.settings} tasks={defaulting.tasks} />
</Story>

<Story
  name="Defaults refused"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => refused.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    refused.updateAddDefaults.mockImplementationOnce(() => {
      throw new ConnectError('could not save add defaults', Code.Internal)
    })
    await expect(await canvas.findByLabelText('Movie quality profile')).toHaveDisplayValue('Remux-2160p')
    await choose(canvas, 'Movie quality profile', 'HD Bluray + WEB')
    await expect(await canvas.findByRole('alert')).toHaveTextContent('could not save add defaults')
    // The field shows what the server still has.
    await waitFor(() => expect(canvas.getByLabelText('Movie quality profile')).toHaveDisplayValue('Remux-2160p'))
  }}
>
  <LibrarySettings issues={refused.issues} profiles={refused.profiles} settings={refused.settings} tasks={refused.tasks} />
</Story>

<Story
  name="Languages"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => languages.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByLabelText('Native language')).toHaveDisplayValue('French')
    await expect(canvas.getByLabelText('Foreign language')).toHaveDisplayValue('English')
    await choose(canvas, 'Native language', 'German')
    await waitFor(() => expect(languages.updateLanguages).toHaveBeenCalledTimes(1))
    await expect(languages.updateLanguages.mock.calls[0]?.[0]?.languages).toMatchObject({ foreign: 'en', native: 'de' })
  }}
>
  <LibrarySettings issues={languages.issues} profiles={languages.profiles} settings={languages.settings} tasks={languages.tasks} />
</Story>

<Story
  name="Importing"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => importing.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const panel = within(await canvas.findByRole('region', { name: 'Importing' }))
    await expect(await panel.findByLabelText('Import mode')).toHaveDisplayValue('Hardlink')
    await expect(panel.queryByText(/empty folder/i)).toBeNull()
    await choose(canvas, 'Import mode', 'Copy')
    await waitFor(() => expect(importing.updateMediaManagement).toHaveBeenCalledTimes(1))
    await expect(importing.updateMediaManagement.mock.calls[0]?.[0]?.mediaManagement?.importMode).toBe('copy')

    importing.updateMediaManagement.mockImplementationOnce(() => {
      throw new ConnectError('could not save media management', Code.Internal)
    })
    await choose(canvas, 'Import mode', 'Hardlink')
    await expect(await panel.findByRole('alert')).toHaveTextContent('could not save media management')
    // The field shows what the server still has.
    await waitFor(() => expect(canvas.getByLabelText('Import mode')).toHaveDisplayValue('Copy'))
  }}
>
  <LibrarySettings issues={importing.issues} profiles={importing.profiles} settings={importing.settings} tasks={importing.tasks} />
</Story>

<Story
  name="Scan now and issue counts"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => scanning.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const panel = within(await canvas.findByRole('region', { name: 'Scan' }))
    await expect(await panel.findByText('Idle')).toBeVisible()
    await expect(panel.getByText('3 h ago')).toBeVisible()
    await expect(panel.getByText('4 min 12 s')).toBeVisible()
    await expect(panel.getByText('In 9 h')).toBeVisible()

    await expect(await panel.findByText('2 unmatched folders')).toBeVisible()
    await expect(panel.getByText('3 library issues')).toBeVisible()
    await expect(panel.getByRole('link', { name: 'Match folders' })).toHaveAttribute('href', '/issues')
    await expect(panel.getByRole('link', { name: 'View issues' })).toHaveAttribute('href', '/issues')

    await userEvent.click(panel.getByRole('button', { name: 'Scan now' }))
    await expect(await panel.findByText('Scanning')).toBeVisible()
    await expect(scanning.runTask).toHaveBeenCalledTimes(1)
    await expect(scanning.runTask.mock.calls[0]?.[0]?.name).toBe('library.scan')
  }}
>
  <LibrarySettings issues={scanning.issues} profiles={scanning.profiles} settings={scanning.settings} tasks={scanning.tasks} />
</Story>

<Story
  name="Screen on phone"
  asChild
  tags={['!dev']}
  globals={phone}
  parameters={fullscreen}
  beforeEach={() => {
    narrow.reset()
    atArea()
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(window.innerWidth).toBe(widthOf('phone'))
    await expect(within(await canvas.findByRole('navigation', { name: 'Settings' })).getByRole('link', { name: 'Library' })).toHaveAttribute(
      'aria-current',
      'page'
    )
    const panel = within(await canvas.findByRole('region', { name: 'Root folders' }))
    const remove = await panel.findByRole('button', { name: 'Delete /mnt/media/library/movies' })
    await expect(remove.getBoundingClientRect().right).toBeLessThanOrEqual(window.innerWidth)
    await canvas.findByLabelText('Series quality profile')
    await expect(document.documentElement.scrollWidth).toBeLessThanOrEqual(window.innerWidth)
  }}
>
  <AppShell currentPath={area} surface={Surface.PRIVATE}>
    <SettingsLayout>
      <LibrarySettings issues={narrow.issues} profiles={narrow.profiles} settings={narrow.settings} tasks={narrow.tasks} />
    </SettingsLayout>
  </AppShell>
</Story>
