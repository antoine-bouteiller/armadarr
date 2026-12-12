<script module lang="ts">
  import { page } from '$app/state'
  import { Code, ConnectError } from '@connectrpc/connect'
  import { at, guideFailure, guideFixture, hour, stubProfiles, syncedProfile, task } from '@storybook-helpers/profiles-stub'
  import type { Seed, SettingsInit } from '@storybook-helpers/profiles-stub'
  import { desktop, phone, widthOf } from '@storybook-helpers/viewports'
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, userEvent, waitFor, within } from 'storybook/test'

  import AppShell from '@/components/app-shell/app-shell.svelte'
  import { ErrorDetailSchema } from '@/gen/armadarr/v1/errors_pb'
  import { ProfileMediaKind } from '@/gen/armadarr/v1/profiles_pb'
  import { Surface } from '@/gen/armadarr/v1/session_pb'
  import SettingsLayout from '@/routes/settings/+layout.svelte'

  import Profiles from './profiles.svelte'

  const { Story } = defineMeta({ component: Profiles, parameters: { layout: 'padded' }, title: 'Features/Profiles' })

  /** The dialog called `name`, once its opening animation has made it visible. */
  const openedDialog = async (canvas: ReturnType<typeof within>, name: string) => {
    const dialog = await canvas.findByRole('dialog', { name })
    await waitFor(() => expect(dialog).toBeVisible())
    return dialog
  }

  const closed = (canvas: ReturnType<typeof within>) => waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())

  const streamingProfile = syncedProfile(1, 'movie-sqp1', 'SQP-1 WEB (1080p)', 3)
  const web = syncedProfile(2, 'series-web', 'WEB-1080p', 0, ProfileMediaKind.SERIES)
  const streamingSelected: SettingsInit = {
    movie: { customFormatGroups: {}, qualityProfiles: [{ minFormatScore: 10, trashId: 'movie-sqp1' }] },
  }

  const rowOf = (canvas: ReturnType<typeof within>, name: string) => {
    const row = canvas.getByRole('button', { name: `Edit ${name}` }).closest('li')
    if (row === null) {
      throw new Error(`no row for ${name}`)
    }
    return within(row)
  }

  const hd = syncedProfile(3, 'movie-hd', 'HD Bluray + WEB', 0)
  const usedSeed: Seed = {
    guide: guideFixture,
    profiles: { movie: [streamingProfile, hd], series: [syncedProfile(2, 'series-web', 'WEB-1080p', 1, ProfileMediaKind.SERIES)] },
    settings: {
      movie: { customFormatGroups: {}, qualityProfiles: [{ trashId: 'movie-sqp1' }, { trashId: 'movie-hd' }] },
      series: { customFormatGroups: {}, qualityProfiles: [{ trashId: 'series-web' }] },
    },
  }

  const groupsSeed: Seed = {
    guide: guideFixture,
    profiles: { movie: [streamingProfile, hd] },
    settings: { movie: { customFormatGroups: {}, qualityProfiles: [{ trashId: 'movie-sqp1' }] } },
  }

  /** The row of a group in the custom formats panel, whose button is named after the group. */
  const groupOf = (canvas: ReturnType<typeof within>, name: RegExp) => {
    const row = canvas.getByRole('button', { name }).closest('li')
    if (row === null) {
      throw new Error(`no group ${name}`)
    }
    return within(row)
  }

  const uhd = syncedProfile(4, 'movie-uhd', 'UHD Bluray + WEB', 0)
  const racingSeed: Seed = {
    guide: guideFixture,
    profiles: { movie: [hd, uhd] },
    settings: { movie: { customFormatGroups: {}, qualityProfiles: [{ trashId: 'movie-hd' }, { trashId: 'movie-uhd' }] } },
  }

  const sizesSeed: Seed = { ...groupsSeed, profiles: { movie: [streamingProfile] } }
  const sizeBar = async (canvas: ReturnType<typeof within>) => {
    const bar = await canvas.findByRole('toolbar', { name: 'Unsaved profile selection' })
    await waitFor(() => expect(bar).toBeVisible())
    return within(bar)
  }

  const detail = stubProfiles({
    guide: guideFixture,
    profiles: { movie: [streamingProfile] },
    settings: { movie: { customFormatGroups: {}, qualityProfiles: [{ trashId: 'movie-sqp1' }, { trashId: 'movie-hd' }] } },
  })

  const overrides = stubProfiles({
    guide: guideFixture,
    profiles: { movie: [streamingProfile] },
    settings: { movie: { customFormatGroups: {}, qualityProfiles: [{ minFormatScore: 10, trashId: 'movie-sqp1', upgradeAllowed: false }] } },
  })
  const rejected = stubProfiles({
    guide: guideFixture,
    profiles: { movie: [streamingProfile] },
    settings: { movie: { customFormatGroups: {}, qualityProfiles: [{ trashId: 'movie-sqp1' }, { trashId: 'movie-hd' }] } },
  })
  const screenWide = stubProfiles(usedSeed)
  const screenNarrow = stubProfiles({
    ...usedSeed,
    settings: {
      movie: {
        customFormatGroups: {},
        qualityDefinition: { qualities: [], type: 'sqp-streaming' },
        qualityProfiles: [{ trashId: 'movie-sqp1' }, { trashId: 'movie-hd' }],
      },
      series: { customFormatGroups: {}, qualityProfiles: [{ trashId: 'series-web' }] },
    },
  })
  const area = '/settings/profiles'
  const fullscreen = { layout: 'fullscreen' }
  const atArea = () => {
    page.url = new URL(area, location.origin)
  }

  const obsolete = stubProfiles({
    guide: guideFixture,
    profiles: { movie: [streamingProfile] },
    settings: {
      movie: {
        customFormatGroups: {
          add: [{ exclude: ['cf-extras'], select: ['cf-gone', 'cf-10bit'], trashId: 'grp-unwanted' }],
          skip: ['grp-gone'],
        },
        qualityDefinition: {
          qualities: [
            { min: 1, name: 'Gone-720p' },
            { min: 3, name: 'WEBDL-1080p' },
          ],
          type: 'sqp-streaming',
        },
        qualityProfiles: [{ trashId: 'movie-sqp1' }],
      },
    },
  })
  const orphans = stubProfiles({
    guide: guideFixture,
    profiles: { movie: [streamingProfile, hd, uhd] },
    settings: { movie: { customFormatGroups: {}, qualityProfiles: [{ trashId: 'movie-sqp1' }, { trashId: 'movie-uhd' }] } },
  })
  const racingGuide = stubProfiles({ guide: guideFixture, guideFailures: 1, profiles: { movie: [streamingProfile] }, settings: streamingSelected })
  const inactive = stubProfiles(usedSeed)
  const counted = stubProfiles({
    guide: guideFixture,
    profiles: { movie: [streamingProfile, hd] },
    settings: { movie: { customFormatGroups: {}, qualityProfiles: [{ trashId: 'movie-sqp1' }, { trashId: 'movie-hd' }] } },
  })

  const unavailable = stubProfiles({ guide: 'unavailable', task: () => task({ failure: guideFailure, failures: 1, nextAt: at(hour) }) })
  const overview = stubProfiles({ guide: guideFixture, profiles: { movie: [streamingProfile], series: [web] }, settings: streamingSelected })
  const used = stubProfiles(usedSeed)
  const formats = stubProfiles(groupsSeed)
  const groupChoices = stubProfiles(groupsSeed)
  const racing = stubProfiles(racingSeed)
  const refused = stubProfiles({ guide: guideFixture, profiles: { movie: [streamingProfile] }, settings: streamingSelected })
  const sizes = stubProfiles(sizesSeed)
  const ratio = stubProfiles(sizesSeed)
  const adding = stubProfiles({ guide: guideFixture, profiles: { movie: [streamingProfile] }, settings: streamingSelected })
  const naming = stubProfiles({ guide: guideFixture, settings: { movie: { mediaNaming: { movie: 'plex-tmdb' } } } })
</script>

<Story name="Overview" asChild beforeEach={() => overview.reset()}>
  <Profiles profiles={overview.profiles} sync={overview.sync} />
</Story>

<Story
  name="Guide naming preview and save"
  asChild
  tags={['!dev']}
  beforeEach={() => naming.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const movie = within(await canvas.findByRole('region', { name: 'Naming' }))
    await expect(movie.getByRole('combobox', { name: 'Movie files' })).toHaveValue('plex-tmdb')
    await expect(movie.getByText('Example Movie (2024) {tmdb-12345} - [WEBDL-1080p][EAC3 5.1][x264]-GROUP.mp4')).toBeVisible()
    await userEvent.click(canvas.getByRole('button', { name: 'Series' }))
    const panel = within(canvas.getByRole('region', { name: 'Naming' }))
    const slots = ['Season folders', 'Standard episodes', 'Daily episodes', 'Anime episodes']
    await expect(panel.getAllByRole('combobox')).toHaveLength(slots.length)
    for (const name of slots) {
      await expect(panel.getByRole('combobox', { name })).toHaveValue('default')
    }
    await expect(panel.getByText('Season 01')).toBeVisible()
    await expect(within(panel.getByRole('combobox', { name: 'Daily episodes' })).queryByRole('option', { name: 'p2p-scene' })).toBeNull()
    await userEvent.selectOptions(panel.getByRole('combobox', { name: 'Standard episodes' }), 'p2p-scene')
    await expect(panel.getByText('Example.Series.2024.S01E02.The.Second.Episode.WEBDL-1080p.EAC3.5.1.x264-GROUP.mp4')).toBeVisible()
    await expect(naming.updateSyncSettings).not.toHaveBeenCalled()
    await userEvent.click((await sizeBar(canvas)).getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(naming.updateSyncSettings).toHaveBeenCalledTimes(1))
    const [request] = naming.updateSyncSettings.mock.calls[0] ?? []
    await expect(request?.settings?.series?.mediaNaming?.episodes?.standard).toBe('p2p-scene')
    await expect(request?.settings?.movie?.mediaNaming?.movie).toBe('plex-tmdb')
  }}
>
  <Profiles profiles={naming.profiles} sync={naming.sync} />
</Story>

<Story
  name="Guide not downloaded"
  asChild
  tags={['!dev']}
  beforeEach={() => unavailable.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const status = within(await canvas.findByRole('region', { name: 'TRaSH guide' }))
    await expect(await status.findByText('Download failed')).toBeVisible()
    await expect(status.getByText(/503 Service Unavailable/)).toBeVisible()
    await expect(status.getByRole('link', { name: 'View issue' })).toHaveAttribute('href', '/issues#7')
    await expect(status.getByText('None yet')).toBeVisible()
    await expect(status.getByRole('button', { name: 'Sync now' })).toBeEnabled()
    await expect(await canvas.findByRole('heading', { name: 'The guide isn’t downloaded yet' })).toBeVisible()
    await waitFor(() => expect(unavailable.getGuide).toHaveBeenCalled())
    await expect(canvas.queryByRole('group', { name: 'Media kind' })).toBeNull()
    await expect(canvas.queryByRole('button', { name: 'Add profile' })).toBeNull()
    await expect(canvas.queryByRole('region', { name: 'Quality profiles' })).toBeNull()
    await expect(canvas.queryByRole('region', { name: 'Custom formats' })).toBeNull()
    await expect(canvas.queryByRole('region', { name: 'Quality sizes' })).toBeNull()
    await expect(canvas.queryByRole('region', { name: 'Naming' })).toBeNull()
  }}
>
  <Profiles profiles={unavailable.profiles} sync={unavailable.sync} />
</Story>

<Story
  name="Adding a profile"
  asChild
  tags={['!dev']}
  beforeEach={() => adding.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const list = within(await canvas.findByRole('region', { name: 'Quality profiles' }))
    await expect(await list.findByText('SQP-1 WEB (1080p)')).toBeVisible()
    await userEvent.click(list.getByRole('button', { name: 'Add profile' }))

    const dialog = within(await openedDialog(canvas, 'Add profile'))
    const add = dialog.getByRole('button', { name: 'Add profile' })
    await expect(add).toBeDisabled()
    // A profile already selected is not offered again.
    await expect(dialog.queryByRole('radio', { name: /SQP-1/ })).toBeNull()
    await expect(dialog.getAllByRole('radio')).toHaveLength(2)
    await userEvent.type(dialog.getByRole('textbox', { name: 'Filter profiles' }), 'bluray and web releases up to')
    await expect(dialog.getAllByRole('radio')).toHaveLength(1)
    await userEvent.click(dialog.getByRole('radio', { name: /HD Bluray \+ WEB/ }))
    await userEvent.type(dialog.getByRole('textbox', { name: 'Minimum score' }), '10')
    await userEvent.click(add)
    await closed(canvas)

    await expect(list.getByRole('button', { name: 'Edit HD Bluray + WEB' })).toBeVisible()
    await expect(list.getByText('Not synced yet')).toBeVisible()
    const bar = canvas.getByRole('toolbar', { name: 'Unsaved profile selection' })
    await waitFor(() => expect(bar).toBeVisible())
    await expect(within(bar).getByText('Unsaved changes to movies')).toBeVisible()
    await expect(adding.updateSyncSettings).not.toHaveBeenCalled()
    await userEvent.click(within(bar).getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(adding.updateSyncSettings).toHaveBeenCalledTimes(1))
    const [request] = adding.updateSyncSettings.mock.calls[0] ?? []
    const [first, second] = request?.settings?.movie?.qualityProfiles ?? []
    await expect(first).toMatchObject({ minFormatScore: 10, trashId: 'movie-sqp1' })
    await expect(second).toMatchObject({ minFormatScore: 10, trashId: 'movie-hd' })
    await expect(second?.cutoffFormatScore).toBeUndefined()
    await expect(second?.minUpgradeFormatScore).toBeUndefined()
    await expect(second?.upgradeAllowed).toBeUndefined()
    await expect(request?.settings?.series?.qualityProfiles).toEqual([])
    await waitFor(() => expect(bar).not.toBeVisible())
  }}
>
  <Profiles profiles={adding.profiles} sync={adding.sync} />
</Story>

<Story
  name="Used profiles"
  asChild
  tags={['!dev']}
  beforeEach={() => used.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await canvas.findByRole('region', { name: 'Quality profiles' })
    const sqp = await waitFor(() => rowOf(canvas, 'SQP-1 WEB (1080p)'))
    await expect(await sqp.findByText('Used by 3 movies')).toBeVisible()
    await expect(sqp.getByRole('button', { name: 'Remove SQP-1 WEB (1080p)' })).toBeDisabled()
    const unused = rowOf(canvas, 'HD Bluray + WEB')
    await expect(unused.getByText('Not used')).toBeVisible()
    await expect(unused.getByRole('button', { name: 'Remove HD Bluray + WEB' })).toBeEnabled()

    await userEvent.click(unused.getByRole('button', { name: 'Remove HD Bluray + WEB' }))
    await expect(canvas.queryByRole('button', { name: 'Edit HD Bluray + WEB' })).toBeNull()
    const bar = canvas.getByRole('toolbar', { name: 'Unsaved profile selection' })
    await waitFor(() => expect(bar).toBeVisible())
    await userEvent.click(within(bar).getByRole('button', { name: 'Discard' }))
    await expect(await canvas.findByRole('button', { name: 'Edit HD Bluray + WEB' })).toBeVisible()
    await waitFor(() => expect(bar).not.toBeVisible())
    await expect(used.updateSyncSettings).not.toHaveBeenCalled()

    await userEvent.click(canvas.getByRole('button', { name: 'Series' }))
    const web = rowOf(canvas, 'WEB-1080p')
    await expect(web.getByText('Used by 1 series')).toBeVisible()
    await expect(web.getByRole('button', { name: 'Remove WEB-1080p' })).toBeDisabled()
    await expect(canvas.queryByRole('button', { name: 'Edit SQP-1 WEB (1080p)' })).toBeNull()
  }}
>
  <Profiles profiles={used.profiles} sync={used.sync} />
</Story>

<Story
  name="Formats of a group"
  asChild
  tags={['!dev']}
  beforeEach={() => formats.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const panel = within(await canvas.findByRole('region', { name: 'Custom formats' }))
    // Groups apply through the selected profiles: the anime group lists only UHD Bluray + WEB.
    await expect(await panel.findByRole('button', { name: /\[Unwanted\] Unwanted Formats/ })).toBeVisible()
    await expect(panel.getByRole('button', { name: /\[Optional\] Miscellaneous/ })).toBeVisible()
    await expect(panel.queryByRole('button', { name: /\[Anime\]/ })).toBeNull()

    const unwanted = groupOf(panel, /\[Unwanted\]/)
    await expect(unwanted.getByRole('checkbox', { name: 'Sync [Unwanted] Unwanted Formats' })).toBeChecked()
    await expect(unwanted.getByText('On by default')).toBeVisible()
    await expect(unwanted.queryByText('SQP-1 WEB (1080p)')).toBeNull()
    await expect(unwanted.getByText('3 of 4 formats')).toBeVisible()
    await expect(groupOf(panel, /\[Optional\]/).getByRole('checkbox', { name: 'Sync [Optional] Miscellaneous' })).not.toBeChecked()

    await userEvent.click(unwanted.getByRole('button', { name: /\[Unwanted\]/ }))
    for (const required of ['BR-DISK', 'LQ']) {
      const checkbox = unwanted.getByRole('checkbox', { name: new RegExp(`^${required}`) })
      await expect(checkbox).toBeChecked()
      await expect(checkbox).toBeDisabled()
    }
    await expect(unwanted.getAllByText('Required')).toHaveLength(2)
    const extras = unwanted.getByRole('checkbox', { name: 'Extras' })
    const tenBit = unwanted.getByRole('checkbox', { name: '10bit' })
    await expect(extras).toBeChecked()
    await expect(tenBit).not.toBeChecked()

    await userEvent.click(extras)
    await userEvent.click(tenBit)
    await expect(unwanted.getByText('3 of 4 formats')).toBeVisible()
    const bar = await canvas.findByRole('toolbar', { name: 'Unsaved profile selection' })
    await waitFor(() => expect(bar).toBeVisible())
    await userEvent.click(within(bar).getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(formats.updateSyncSettings).toHaveBeenCalledTimes(1))
    const [request] = formats.updateSyncSettings.mock.calls[0] ?? []
    await expect(request?.settings?.movie?.customFormatGroups?.skip).toEqual([])
    const [entry, ...rest] = request?.settings?.movie?.customFormatGroups?.add ?? []
    await expect(rest).toEqual([])
    await expect(entry).toMatchObject({ exclude: ['cf-extras'], select: ['cf-10bit'], selectAll: false, trashId: 'grp-unwanted' })
  }}
>
  <Profiles profiles={formats.profiles} sync={formats.sync} />
</Story>

<Story
  name="Skipping and adding groups"
  asChild
  tags={['!dev']}
  beforeEach={() => groupChoices.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const panel = within(await canvas.findByRole('region', { name: 'Custom formats' }))
    const unwanted = groupOf(panel, /\[Unwanted\]/)
    const optional = groupOf(panel, /\[Optional\]/)
    await userEvent.click(optional.getByRole('button', { name: /\[Optional\]/ }))
    // Formats of a group that is off cannot be chosen.
    await expect(optional.getByText('Off')).toBeVisible()
    await expect(optional.getByRole('checkbox', { name: 'IMAX Enhanced' })).toBeDisabled()
    await expect(optional.getByRole('checkbox', { name: /All formats/ })).toBeDisabled()

    await userEvent.click(unwanted.getByRole('checkbox', { name: 'Sync [Unwanted] Unwanted Formats' }))
    await expect(unwanted.getByText('Skipped')).toBeVisible()
    await userEvent.click(optional.getByRole('checkbox', { name: 'Sync [Optional] Miscellaneous' }))
    await expect(optional.getByRole('checkbox', { name: 'Hybrid' })).toBeChecked()
    await expect(optional.getByRole('checkbox', { name: 'IMAX Enhanced' })).not.toBeChecked()
    await userEvent.click(optional.getByRole('checkbox', { name: /All formats/ }))
    await expect(optional.getByRole('checkbox', { name: 'IMAX Enhanced' })).toBeChecked()
    await expect(optional.getByText('2 of 2 formats')).toBeVisible()

    const bar = await canvas.findByRole('toolbar', { name: 'Unsaved profile selection' })
    await waitFor(() => expect(bar).toBeVisible())
    await userEvent.click(within(bar).getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(groupChoices.updateSyncSettings).toHaveBeenCalledTimes(1))
    const [request] = groupChoices.updateSyncSettings.mock.calls[0] ?? []
    await expect(request?.settings?.movie?.customFormatGroups?.skip).toEqual(['grp-unwanted'])
    const [entry, ...rest] = request?.settings?.movie?.customFormatGroups?.add ?? []
    await expect(rest).toEqual([])
    await expect(entry).toMatchObject({ exclude: [], select: [], selectAll: true, trashId: 'grp-misc' })
  }}
>
  <Profiles profiles={groupChoices.profiles} sync={groupChoices.sync} />
</Story>

<Story
  name="Edit while saving"
  asChild
  tags={['!dev']}
  beforeEach={() => racing.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const answer = Promise.withResolvers<Record<string, never>>()
    racing.updateSyncSettings.mockImplementationOnce(() => answer.promise)
    await userEvent.click(await canvas.findByRole('button', { name: 'Remove HD Bluray + WEB' }))
    const bar = await canvas.findByRole('toolbar', { name: 'Unsaved profile selection' })
    await waitFor(() => expect(bar).toBeVisible())
    await userEvent.click(within(bar).getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(racing.updateSyncSettings).toHaveBeenCalledTimes(1))
    await userEvent.click(canvas.getByRole('button', { name: 'Remove UHD Bluray + WEB' }))
    answer.resolve({})

    // Only the selection that was sent is saved: the later removal is still an unsaved change.
    await waitFor(() => expect(canvas.getByRole('button', { name: 'Save' })).toBeEnabled())
    await expect(bar).toBeVisible()
    await userEvent.click(within(bar).getByRole('button', { name: 'Discard' }))
    await expect(await canvas.findByRole('button', { name: 'Edit UHD Bluray + WEB' })).toBeVisible()
    await expect(canvas.queryByRole('button', { name: 'Edit HD Bluray + WEB' })).toBeNull()
  }}
>
  <Profiles profiles={racing.profiles} sync={racing.sync} />
</Story>

<Story
  name="Sync now refused"
  asChild
  tags={['!dev']}
  beforeEach={() => refused.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    refused.syncNow.mockImplementationOnce(() => {
      throw new ConnectError('the task manager is shutting down', Code.Unavailable)
    })
    const status = within(await canvas.findByRole('region', { name: 'TRaSH guide' }))
    await userEvent.click(await status.findByRole('button', { name: 'Sync now' }))
    await expect(await status.findByText('Something went wrong. the task manager is shutting down')).toBeVisible()
    // The status read that follows must not wipe the refusal.
    await waitFor(() => expect(refused.getSyncStatus).toHaveBeenCalledTimes(2))
    await expect(status.getByText('Something went wrong. the task manager is shutting down')).toBeVisible()
  }}
>
  <Profiles profiles={refused.profiles} sync={refused.sync} />
</Story>

<Story
  name="Sync now"
  asChild
  tags={['!dev']}
  beforeEach={() => overview.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const status = within(await canvas.findByRole('region', { name: 'TRaSH guide' }))
    await expect(await status.findByText('Synced')).toBeVisible()
    await expect(status.getByRole('link', { name: 'c2d4e6f' })).toHaveAttribute('href', 'https://github.com/TRaSH-Guides/Guides/commit/c2d4e6f8a0b1')
    await expect(status.getByText('In 4 h')).toBeVisible()
    await userEvent.click(status.getByRole('button', { name: 'Sync now' }))
    await waitFor(() => expect(overview.syncNow).toHaveBeenCalledTimes(1))
    await expect(await status.findByText('Syncing')).toBeVisible()
    await expect(status.getByText('Running')).toBeVisible()
  }}
>
  <Profiles profiles={overview.profiles} sync={overview.sync} />
</Story>

<Story
  name="Quality size overrides"
  asChild
  tags={['!dev']}
  beforeEach={() => sizes.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const panel = within(await canvas.findByRole('region', { name: 'Quality sizes' }))
    const preset = await panel.findByRole('combobox', { name: 'Preset' })
    await expect(preset).toHaveValue('')
    await expect(panel.getByText('No preset: every quality accepts any size.')).toBeVisible()
    await expect(panel.queryByRole('textbox', { name: 'WEBDL-1080p min' })).toBeNull()

    await userEvent.selectOptions(preset, 'SQP Streaming')
    // The guide's sizes show as placeholders: empty fields follow the guide.
    const min = panel.getByRole('textbox', { name: 'WEBDL-1080p min' })
    await expect(min).toHaveValue('')
    await expect(min).toHaveAttribute('placeholder', '12.5')
    await expect(panel.getByRole('textbox', { name: 'WEBDL-1080p preferred' })).toHaveAttribute('placeholder', '25')
    await expect(panel.getByRole('textbox', { name: 'WEBDL-1080p max' })).toHaveAttribute('placeholder', '60')
    await expect(panel.getByRole('textbox', { name: 'Bluray-1080p max' })).toHaveAttribute('placeholder', '2000')

    // Zero is an override, and unlimited lifts a limit.
    await userEvent.type(min, '0')
    await userEvent.type(panel.getByRole('textbox', { name: 'WEBDL-1080p preferred' }), 'unlimited')
    await userEvent.type(panel.getByRole('textbox', { name: 'WEBDL-1080p max' }), 'unlimited')
    await userEvent.type(panel.getByRole('textbox', { name: 'Bluray-1080p max' }), '300')
    await userEvent.clear(panel.getByRole('textbox', { name: 'Bluray-1080p max' }))

    const bar = await sizeBar(canvas)
    await userEvent.click(bar.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(sizes.updateSyncSettings).toHaveBeenCalledTimes(1))
    const [request] = sizes.updateSyncSettings.mock.calls[0] ?? []
    const definition = request?.settings?.movie?.qualityDefinition
    await expect(definition).toMatchObject({ type: 'sqp-streaming' })
    await expect(definition?.preferredRatio).toBeUndefined()
    await expect(definition?.qualities).toHaveLength(1)
    const [override] = definition?.qualities ?? []
    await expect(override).toMatchObject({
      max: { limit: { case: 'unlimited' } },
      min: 0,
      name: 'WEBDL-1080p',
      preferred: { limit: { case: 'unlimited' } },
    })
  }}
>
  <Profiles profiles={sizes.profiles} sync={sizes.sync} />
</Story>

<Story
  name="Quality size ratio"
  asChild
  tags={['!dev']}
  beforeEach={() => ratio.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const panel = within(await canvas.findByRole('region', { name: 'Quality sizes' }))
    await expect(await panel.findByRole('textbox', { name: 'Preferred ratio' })).toBeDisabled()
    await userEvent.selectOptions(panel.getByRole('combobox', { name: 'Preset' }), 'SQP Streaming')
    const preferred = panel.getByRole('textbox', { name: 'WEBDL-1080p preferred' })
    const ratioField = panel.getByRole('textbox', { name: 'Preferred ratio' })

    await userEvent.type(ratioField, '1.5')
    await expect(ratioField).toHaveAttribute('aria-invalid', 'true')
    await expect(panel.getByText('The preferred ratio is a number from 0 to 1.')).toBeVisible()
    let bar = await sizeBar(canvas)
    await expect(bar.getByRole('button', { name: 'Save' })).toBeDisabled()

    await userEvent.clear(ratioField)
    await userEvent.type(panel.getByRole('textbox', { name: 'WEBDL-1080p max' }), 'many')
    await expect(panel.getByText(/numbers, or unlimited/)).toBeVisible()
    await expect(bar.getByRole('button', { name: 'Save' })).toBeDisabled()
    await userEvent.clear(panel.getByRole('textbox', { name: 'WEBDL-1080p max' }))

    // A ratio sets every preferred size, so its fields are no longer edited.
    await userEvent.type(ratioField, '0.5')
    await expect(preferred).toBeDisabled()
    await expect(ratioField).not.toHaveAttribute('aria-invalid', 'true')
    bar = await sizeBar(canvas)
    await userEvent.click(bar.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(ratio.updateSyncSettings).toHaveBeenCalledTimes(1))
    const [request] = ratio.updateSyncSettings.mock.calls[0] ?? []
    await expect(request?.settings?.movie?.qualityDefinition).toMatchObject({ preferredRatio: 0.5, qualities: [], type: 'sqp-streaming' })
    await expect(request?.settings?.series?.qualityDefinition).toBeUndefined()
  }}
>
  <Profiles profiles={ratio.profiles} sync={ratio.sync} />
</Story>

<Story
  name="Synced profile"
  asChild
  tags={['!dev']}
  beforeEach={() => detail.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    // A profile the sync has not written has nothing to show yet.
    await expect(await canvas.findByRole('button', { name: 'HD Bluray + WEB' })).toBeDisabled()
    await userEvent.click(canvas.getByRole('button', { name: 'SQP-1 WEB (1080p)' }))

    const dialog = within(await openedDialog(canvas, 'SQP-1 WEB (1080p)'))
    await waitFor(() => expect(detail.getQualityProfile).toHaveBeenCalledTimes(1))
    await expect(detail.getQualityProfile.mock.calls[0]?.[0]).toMatchObject({ id: 1 })
    const fact = async (label: string, value: string) => expect((await dialog.findByText(label)).nextElementSibling).toHaveTextContent(value)
    await fact('Minimum score', '10')
    await fact('Upgrade until', '1000')
    await fact('Upgrade step', '1')
    await fact('Upgrades', 'On')

    const ladder = within(dialog.getByRole('list', { name: 'Qualities, highest first' }))
    const [web1080, bluray, hdtv] = ladder.getAllByRole('listitem')
    await expect(web1080).toHaveTextContent('WEB 1080p')
    await expect(web1080).toHaveTextContent('WEBDL-1080p · WEBRip-1080p')
    await expect(web1080).toHaveTextContent('Cutoff')
    await expect(within(web1080 as HTMLElement).getByText('Allowed')).toBeInTheDocument()
    await expect(bluray).not.toHaveTextContent('Cutoff')
    await expect(within(hdtv as HTMLElement).getByText('Not allowed')).toBeInTheDocument()

    const scores = dialog.getByRole('list', { name: 'Custom format scores' })
    const rows = within(scores).getAllByRole('listitem')
    await expect(rows.map((row) => row.textContent?.replaceAll(/\s+/g, ' ').trim())).toEqual(['WEB Tier 01 +1700', 'Hybrid 0', 'BR-DISK -10000'])
  }}
>
  <Profiles profiles={detail.profiles} sync={detail.sync} />
</Story>

<Story
  name="Profile overrides"
  asChild
  tags={['!dev']}
  beforeEach={() => overrides.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const row = await waitFor(() => rowOf(canvas, 'SQP-1 WEB (1080p)'))
    await expect(row.getByText('Minimum score 10 · Upgrades off')).toBeVisible()
    await userEvent.click(row.getByRole('button', { name: 'Edit SQP-1 WEB (1080p)' }))

    const dialog = within(await openedDialog(canvas, 'Edit SQP-1 WEB (1080p)'))
    await expect(dialog.queryByRole('radio')).toBeNull()
    await expect(dialog.getByRole('textbox', { name: 'Minimum score' })).toHaveValue('10')
    await expect(dialog.getByRole('combobox', { name: 'Upgrades' })).toHaveValue('false')
    const done = dialog.getByRole('button', { name: 'Done' })
    await userEvent.type(dialog.getByRole('textbox', { name: 'Upgrade until score' }), 'many')
    await expect(dialog.getByRole('textbox', { name: 'Upgrade until score' })).toHaveAttribute('aria-invalid', 'true')
    await expect(done).toBeDisabled()
    await userEvent.clear(dialog.getByRole('textbox', { name: 'Upgrade until score' }))
    await userEvent.type(dialog.getByRole('textbox', { name: 'Upgrade until score' }), '0')
    await userEvent.type(dialog.getByRole('textbox', { name: 'Minimum upgrade step' }), '-5')
    await userEvent.clear(dialog.getByRole('textbox', { name: 'Minimum score' }))
    await userEvent.selectOptions(dialog.getByRole('combobox', { name: 'Upgrades' }), 'On')
    await userEvent.click(done)
    await closed(canvas)
    await expect(row.getByText('Upgrade until 0 · Upgrade step -5 · Upgrades on')).toBeVisible()

    await userEvent.click(within(await canvas.findByRole('toolbar', { name: 'Unsaved profile selection' })).getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(overrides.updateSyncSettings).toHaveBeenCalledTimes(1))
    const [request] = overrides.updateSyncSettings.mock.calls[0] ?? []
    const [entry] = request?.settings?.movie?.qualityProfiles ?? []
    // Zero is an override, and an emptied field is none.
    await expect(entry).toMatchObject({ cutoffFormatScore: 0, minUpgradeFormatScore: -5, trashId: 'movie-sqp1', upgradeAllowed: true })
    await expect(entry?.minFormatScore).toBeUndefined()
  }}
>
  <Profiles profiles={overrides.profiles} sync={overrides.sync} />
</Story>

<Story
  name="Selection refused"
  asChild
  tags={['!dev']}
  beforeEach={() => rejected.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    rejected.updateSyncSettings.mockImplementationOnce(() => {
      throw new ConnectError('series web: quality WEBDL-1080p has min 60 above max 25', Code.InvalidArgument, undefined, [
        { desc: ErrorDetailSchema, value: { reason: 'profile_selection_invalid', params: { subject: 'WEBDL-1080p' } } },
      ])
    })
    await userEvent.click(await canvas.findByRole('button', { name: 'Remove HD Bluray + WEB' }))
    const bar = await canvas.findByRole('toolbar', { name: 'Unsaved profile selection' })
    await waitFor(() => expect(bar).toBeVisible())
    await userEvent.click(within(bar).getByRole('button', { name: 'Save' }))
    await expect(await canvas.findByText('The selection could not be saved.')).toBeVisible()
    await expect(canvas.getByText('The TRaSH selection for “WEBDL-1080p” is invalid.')).toBeVisible()
    // The edit stays, so the operator can fix it and save again.
    await expect(bar).toBeVisible()
    await expect(canvas.queryByRole('button', { name: 'Edit HD Bluray + WEB' })).toBeNull()
    await expect(within(bar).getByRole('button', { name: 'Save' })).toBeEnabled()
  }}
>
  <Profiles profiles={rejected.profiles} sync={rejected.sync} />
</Story>

<Story
  name="Screen overview"
  asChild
  parameters={fullscreen}
  beforeEach={() => {
    overview.reset()
    atArea()
  }}
>
  <AppShell currentPath={area} surface={Surface.PRIVATE}>
    <SettingsLayout><Profiles profiles={overview.profiles} sync={overview.sync} /></SettingsLayout>
  </AppShell>
</Story>

<Story
  name="Screen on desktop"
  asChild
  tags={['!dev']}
  globals={desktop}
  parameters={fullscreen}
  beforeEach={() => {
    screenWide.reset()
    atArea()
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(window.innerWidth).toBe(widthOf('desktop'))
    const menu = canvas.getByRole('navigation', { name: 'Settings' })
    await expect(within(menu).getByRole('link', { name: 'Profiles' })).toHaveAttribute('aria-current', 'page')
    await expect(await canvas.findByRole('region', { name: 'Quality profiles' })).toBeVisible()
  }}
>
  <AppShell currentPath={area} surface={Surface.PRIVATE}>
    <SettingsLayout><Profiles profiles={screenWide.profiles} sync={screenWide.sync} /></SettingsLayout>
  </AppShell>
</Story>

<Story
  name="Screen on a phone"
  asChild
  tags={['!dev']}
  globals={phone}
  parameters={fullscreen}
  beforeEach={() => {
    screenNarrow.reset()
    atArea()
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(window.innerWidth).toBe(widthOf('phone'))
    const list = within(await canvas.findByRole('region', { name: 'Quality profiles' }))
    const sqp = await waitFor(() => rowOf(list, 'SQP-1 WEB (1080p)'))
    await expect(await sqp.findByText('Used by 3 movies')).toBeVisible()
    const edit = sqp.getByRole('button', { name: 'Edit SQP-1 WEB (1080p)' }).getBoundingClientRect()
    await expect(edit.right).toBeLessThanOrEqual(window.innerWidth)
    await userEvent.click(canvas.getByRole('button', { name: 'Remove HD Bluray + WEB' }))
    const bar = await canvas.findByRole('toolbar', { name: 'Unsaved profile selection' })
    await waitFor(() => expect(bar).toBeVisible())
    const box = bar.getBoundingClientRect()
    await expect(box.right).toBeLessThanOrEqual(window.innerWidth)
    await expect(box.bottom).toBeLessThanOrEqual(window.innerHeight)
    await expect(document.documentElement.scrollWidth).toBeLessThanOrEqual(window.innerWidth)
  }}
>
  <AppShell currentPath={area} surface={Surface.PRIVATE}>
    <SettingsLayout><Profiles profiles={screenNarrow.profiles} sync={screenNarrow.sync} /></SettingsLayout>
  </AppShell>
</Story>

<Story
  name="Obsolete choices"
  asChild
  tags={['!dev']}
  beforeEach={() => obsolete.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByText('Some choices no longer exist in the guide.')).toBeVisible()
    await expect(obsolete.updateSyncSettings).not.toHaveBeenCalled()
    await userEvent.click(canvas.getByRole('button', { name: 'Remove unavailable choices' }))
    await waitFor(() => expect(canvas.queryByText('Some choices no longer exist in the guide.')).toBeNull())

    // Nothing is saved until the operator saves, and the choices the guide still has stay as they were.
    await expect(obsolete.updateSyncSettings).not.toHaveBeenCalled()
    const bar = await canvas.findByRole('toolbar', { name: 'Unsaved profile selection' })
    await waitFor(() => expect(bar).toBeVisible())
    await userEvent.click(within(bar).getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(obsolete.updateSyncSettings).toHaveBeenCalledTimes(1))
    const [request] = obsolete.updateSyncSettings.mock.calls[0] ?? []
    const movie = request?.settings?.movie
    await expect(movie?.customFormatGroups?.skip).toEqual([])
    await expect(movie?.customFormatGroups?.add).toMatchObject([{ exclude: ['cf-extras'], select: ['cf-10bit'], trashId: 'grp-unwanted' }])
    await expect(movie?.qualityDefinition).toMatchObject({ qualities: [{ min: 3, name: 'WEBDL-1080p' }], type: 'sqp-streaming' })
    await expect(movie?.qualityProfiles).toMatchObject([{ trashId: 'movie-sqp1' }])
  }}
>
  <Profiles profiles={obsolete.profiles} sync={obsolete.sync} />
</Story>

<Story
  name="Synced profiles outside the selection"
  asChild
  tags={['!dev']}
  beforeEach={() => orphans.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    // The sync has written HD Bluray + WEB, but the selection does not name it: an earlier apply failed.
    const orphan = await waitFor(() => canvas.getByRole('button', { name: 'HD Bluray + WEB' }).closest('li') as HTMLElement)
    await expect(within(orphan).getByText('Not in the selection')).toBeVisible()
    await expect(within(orphan).queryByRole('button', { name: /^(Edit|Remove)/ })).toBeNull()
    await userEvent.click(canvas.getByRole('button', { name: 'Remove UHD Bluray + WEB' }))

    // A profile taken out of the draft stays listed until a sync deletes it, and its detail stays reachable.
    const removed = canvas.getByRole('button', { name: 'UHD Bluray + WEB' }).closest('li') as HTMLElement
    await expect(within(removed).getByText('Not in the selection')).toBeVisible()
    await userEvent.click(within(removed).getByRole('button', { name: 'UHD Bluray + WEB' }))
    await openedDialog(canvas, 'UHD Bluray + WEB')
    await waitFor(() => expect(orphans.getQualityProfile).toHaveBeenCalledTimes(1))
    await expect(orphans.getQualityProfile.mock.calls[0]?.[0]).toMatchObject({ id: 4 })
  }}
>
  <Profiles profiles={orphans.profiles} sync={orphans.sync} />
</Story>

<Story
  name="Guide stored while the first read raced"
  asChild
  tags={['!dev']}
  beforeEach={() => racingGuide.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    // The first GetGuide answers Unavailable, but the status already names a commit: the screen asks again without waiting for a new run.
    await expect(await canvas.findByRole('region', { name: 'Quality profiles' })).toBeVisible()
    await expect(canvas.queryByRole('heading', { name: 'The guide isn’t downloaded yet' })).toBeNull()
    await expect(racingGuide.getGuide).toHaveBeenCalledTimes(2)
  }}
>
  <Profiles profiles={racingGuide.profiles} sync={racingGuide.sync} />
</Story>

<Story
  name="Size fields that are not in use"
  asChild
  tags={['!dev']}
  beforeEach={() => inactive.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Remove HD Bluray + WEB' }))
    const bar = await canvas.findByRole('toolbar', { name: 'Unsaved profile selection' })
    await waitFor(() => expect(bar).toBeVisible())
    const panel = within(canvas.getByRole('region', { name: 'Quality sizes' }))
    const save = within(bar).getByRole('button', { name: 'Save' })

    // A ratio that is not a number only counts while a preset uses it.
    await userEvent.selectOptions(panel.getByRole('combobox', { name: 'Preset' }), 'SQP Streaming')
    await userEvent.type(panel.getByRole('textbox', { name: 'Preferred ratio' }), '1.5')
    await expect(save).toBeDisabled()
    await userEvent.selectOptions(panel.getByRole('combobox', { name: 'Preset' }), 'None')
    await expect(save).toBeEnabled()

    // So does a preferred size, once a ratio sets every preferred size.
    await userEvent.selectOptions(panel.getByRole('combobox', { name: 'Preset' }), 'SQP Streaming')
    await userEvent.clear(panel.getByRole('textbox', { name: 'Preferred ratio' }))
    await userEvent.type(panel.getByRole('textbox', { name: 'WEBDL-1080p preferred' }), 'many')
    await expect(save).toBeDisabled()
    await userEvent.type(panel.getByRole('textbox', { name: 'Preferred ratio' }), '0.5')
    await expect(save).toBeEnabled()
    await userEvent.click(save)
    await waitFor(() => expect(inactive.updateSyncSettings).toHaveBeenCalledTimes(1))
    const [request] = inactive.updateSyncSettings.mock.calls[0] ?? []
    await expect(request?.settings?.movie?.qualityDefinition).toMatchObject({ preferredRatio: 0.5, qualities: [], type: 'sqp-streaming' })
  }}
>
  <Profiles profiles={inactive.profiles} sync={inactive.sync} />
</Story>

<Story
  name="Used by titles after a refusal"
  asChild
  tags={['!dev']}
  beforeEach={() => counted.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    // A title took HD Bluray + WEB after the screen read its count, so the server refuses its removal.
    counted.updateSyncSettings.mockImplementationOnce(() => {
      counted.counts.set('movie-hd', 2)
      throw new ConnectError('quality profile HD Bluray + WEB is used by 2 movies', Code.FailedPrecondition, undefined, [
        { desc: ErrorDetailSchema, value: { reason: 'quality_profile_in_use', params: { name: 'HD Bluray + WEB' } } },
      ])
    })
    await userEvent.click(await canvas.findByRole('button', { name: 'Remove HD Bluray + WEB' }))
    const bar = await canvas.findByRole('toolbar', { name: 'Unsaved profile selection' })
    await waitFor(() => expect(bar).toBeVisible())
    await userEvent.click(within(bar).getByRole('button', { name: 'Save' }))
    await expect(await canvas.findByText('The quality profile “HD Bluray + WEB” is still in use.')).toBeVisible()
    await waitFor(() => {
      const found = canvas.getByRole('button', { name: 'HD Bluray + WEB' }).closest('li') as HTMLElement
      expect(within(found).getByText('Used by 2 movies')).toBeVisible()
    })
    await userEvent.click(within(bar).getByRole('button', { name: 'Discard' }))
    await expect(await canvas.findByRole('button', { name: 'Remove HD Bluray + WEB' })).toBeDisabled()
  }}
>
  <Profiles profiles={counted.profiles} sync={counted.sync} />
</Story>
