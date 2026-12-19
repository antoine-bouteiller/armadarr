<script module lang="ts">
  import { page } from '$app/state'
  import { create } from '@bufbuild/protobuf'
  import { Code, ConnectError, createClient, createRouterTransport } from '@connectrpc/connect'
  import { stubLibrary } from '@storybook-helpers/library-stub'
  import { phone } from '@storybook-helpers/viewports'
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, fn, userEvent, waitFor, within } from 'storybook/test'

  import Toaster from '@/components/ui/feedback/toast/toaster.svelte'
  import { LibrarySubtitleFileSchema, MediaSnapshotSchema, SubtitleWantSchema } from '@/gen/armadarr/v1/library_pb'
  import { SubtitlesService } from '@/gen/armadarr/v1/subtitles_pb'
  import type { CheckSubtitleRequest, DeleteSubtitleRequest, ReviewSubtitleRequest, SearchSubtitlesRequest } from '@/gen/armadarr/v1/subtitles_pb'

  import Movie from './movie.svelte'
  import Series from './series.svelte'

  const { Story } = defineMeta({ parameters: { layout: 'fullscreen' }, title: 'Features/Library/Subtitle files' })
  const generation = { device: 18_446_744_073_709_551_615n, inode: 9_007_199_254_740_993n, mtimeNs: 1_700_000_000_000_000_001n, sizeBytes: 84_677n }
  const sidecar = { generation, id: 45, language: 'en', origin: 'provider', path: '/movies/Arrival (2016)/Arrival.en.srt' }
  const video = { id: 87, path: '/movies/Arrival (2016)/Arrival.mkv' }
  const movie = { summary: { id: 7, title: 'Arrival' }, tmdbId: 329_865 }
  const missing = stubLibrary({ movies: [{ ...movie, file: { ...video, missingSubtitles: [{ language: 'en' }] } }] })
  const shared = stubLibrary({
    series: [
      {
        files: [
          {
            id: 81,
            path: '/tv/Severance/shared.mkv',
            subtitleFiles: [{ ...sidecar, path: '/tv/Severance/shared.en.srt', verdict: 'inconclusive' }],
          },
        ],
        seasons: [
          { episodes: [{ fileId: 81, id: 1, number: 1, title: 'Good News About Hell' }], number: 1, selected: true },
          { episodes: [{ fileId: 81, id: 2, number: 1, title: 'Hello, Ms. Cobel' }], number: 2 },
        ],
        summary: { id: 8, title: 'Severance' },
        tmdbId: 600,
      },
    ],
  })
  const currentFile = () => {
    const file = missing.movies[0]?.file
    if (!file) {
      throw new Error('No movie file')
    }
    return file
  }
  const search = fn((_request: SearchSubtitlesRequest) => {
    const file = currentFile()
    file.missingSubtitles = []
    file.subtitleFiles = [create(LibrarySubtitleFileSchema, sidecar)]
    return { subtitleFiles: file.subtitleFiles }
  })
  const check = fn((_request: CheckSubtitleRequest) => {
    const verdict = 'inconclusive'
    currentFile().subtitleFiles = [create(LibrarySubtitleFileSchema, { ...sidecar, verdict })]
    return { verdict }
  })
  const remove = fn((_request: DeleteSubtitleRequest) => {
    const file = currentFile()
    file.subtitleFiles = []
    file.missingSubtitles = [create(SubtitleWantSchema, { language: 'en' })]
    return {}
  })
  const review = fn(({ accept }: ReviewSubtitleRequest) => {
    const file = currentFile()
    file.subtitleFiles = [create(LibrarySubtitleFileSchema, { ...sidecar, verdict: accept ? 'passed' : 'invalid' })]
    if (!accept) {
      file.missingSubtitles = [create(SubtitleWantSchema, { language: 'en' })]
    }
    return {}
  })
  const client = createClient(
    SubtitlesService,
    createRouterTransport(({ service }) => {
      service(SubtitlesService, { checkSubtitle: check, deleteSubtitle: remove, reviewSubtitle: review, searchSubtitles: search })
    })
  )
  const unverified = () => {
    missing.reset()
    review.mockClear()
    const file = currentFile()
    file.missingSubtitles = []
    file.subtitleFiles = [create(LibrarySubtitleFileSchema, { ...sidecar, verdict: 'inconclusive' })]
  }
  const replaceSidecar = () => {
    currentFile().subtitleFiles = [
      create(LibrarySubtitleFileSchema, { ...sidecar, generation: { ...generation, inode: generation.inode + 1n }, verdict: 'passed' }),
    ]
  }
  const stale = () => {
    throw new ConnectError('The subtitle file changed.', Code.FailedPrecondition)
  }
  const decide = async (canvasElement: HTMLElement, accept: boolean) => {
    const media = within(await within(canvasElement).findByRole('region', { name: 'Media' }))
    await expect(media.getByText('Unverified')).toBeVisible()
    await expect(document.documentElement.scrollWidth).toBeLessThanOrEqual(window.innerWidth)
    const action = accept ? 'Accept' : 'Reject'
    await userEvent.click(media.getByRole('button', { name: `${action} English subtitle file` }))
    await expect(await media.findByText(accept ? 'Passed' : 'Invalid')).toBeVisible()
    await expect(review.mock.calls[0]?.[0]).toMatchObject({ accept, generation, subtitleFileId: 45 })
    await expect(media.queryByRole('button', { name: /Accept|Reject/ })).toBeNull()
    await expect(media.queryAllByText('Missing')).toHaveLength(accept ? 0 : 1)
    if (!accept) {
      await expect(media.getByRole('button', { name: 'Search for English subtitles' })).toBeEnabled()
    }
  }
</script>

{#snippet card()}
  <Movie client={missing.client} profiles={missing.profiles} subtitles={client} id={7} ondeleted={() => {}}>
    {#snippet children(parts)}{@render parts.main()}{/snippet}
  </Movie>
  <Toaster />
{/snippet}

<Story
  name="Search, validate and confirm deletion of a subtitle"
  asChild
  globals={phone}
  beforeEach={() => {
    page.url = new URL('/movie/329865?media=87', location.origin)
    missing.reset()
    search.mockClear()
    check.mockClear()
    remove.mockClear()
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const media = within(await canvas.findByRole('region', { name: 'Media' }))
    await expect(media.getByText('Missing')).toBeVisible()
    await userEvent.click(media.getByRole('button', { name: 'Search for English subtitles' }))
    await expect(await media.findByText('Downloaded')).toBeVisible()
    await expect(search.mock.calls[0]?.[0].mediaFileId).toBe(87)
    await expect(media.queryByText('Missing')).toBeNull()
    await userEvent.click(media.getByRole('button', { name: 'Actions for English subtitle file' }))
    await userEvent.click(media.getByRole('button', { name: 'Validate' }))
    await expect(await media.findByText('Unverified')).toBeVisible()
    await expect(check.mock.calls[0]?.[0].subtitleFileId).toBe(45)
    await waitFor(() => expect(canvas.getByText('English subtitles: Unverified')).toBeVisible())
    await userEvent.click(media.getByRole('button', { name: 'Actions for English subtitle file' }))
    await userEvent.click(media.getByRole('button', { name: 'Delete' }))
    const dialog = within(await canvas.findByRole('dialog', { name: 'Delete subtitle file?' }))
    await waitFor(() => expect(dialog.getByText(sidecar.path)).toBeVisible())
    await expect(remove).not.toHaveBeenCalled()
    await userEvent.click(dialog.getByRole('button', { name: 'Delete subtitle' }))
    await expect(await media.findByText('Missing')).toBeVisible()
    await expect(remove.mock.calls[0]?.[0]).toMatchObject({ subtitleFileId: 45, generation })
    await expect(media.queryByText('Downloaded')).toBeNull()
    await expect(media.getByRole('button', { name: 'Search for English subtitles' })).toBeEnabled()
  }}
>
  {@render card()}
</Story>

<Story
  name="A missing forced track alongside a full file without a known generation"
  asChild
  beforeEach={() => {
    missing.reset()
    const file = currentFile()
    file.missingSubtitles = [create(SubtitleWantSchema, { forced: true, language: 'en' })]
    file.subtitleFiles = [create(LibrarySubtitleFileSchema, { ...sidecar, generation: undefined, verdict: 'inconclusive' })]
  }}
  play={async ({ canvasElement }) => {
    const media = within(await within(canvasElement).findByRole('region', { name: 'Media' }))
    await expect(media.getByRole('button', { name: /Search for English subtitles.*Forced/ })).toBeEnabled()
    await expect(media.getByText('Forced')).toBeVisible()
    await expect(media.getByRole('button', { name: 'Accept English subtitle file' })).toBeDisabled()
    await expect(media.getByRole('button', { name: 'Reject English subtitle file' })).toBeDisabled()
    await userEvent.click(media.getByRole('button', { name: 'Actions for English subtitle file' }))
    await expect(media.getByRole('button', { name: 'Delete' })).toBeDisabled()
    await expect(media.getByRole('button', { name: 'Validate' })).toBeEnabled()
  }}
>
  {@render card()}
</Story>

<Story
  name="A file waiting for transcoding lists its embedded track without missing subtitles"
  asChild
  beforeEach={() => {
    missing.reset()
    const file = currentFile()
    file.transcodePending = true
    file.missingSubtitles = []
    file.mediaInfo = create(MediaSnapshotSchema, {
      container: 'matroska,webm',
      tracks: [{ codec: 'subrip', index: 2, kind: 'subtitle', language: 'eng' }],
    })
  }}
  play={async ({ canvasElement }) => {
    const media = within(await within(canvasElement).findByRole('region', { name: 'Media' }))
    await expect(media.getByText('Waiting for transcoding')).toBeVisible()
    await expect(media.getByText('Embedded')).toBeVisible()
    await expect(media.queryByText('No subtitles.')).toBeNull()
    await expect(media.queryByRole('button', { name: /Search for/ })).toBeNull()
  }}
>
  {@render card()}
</Story>

<Story
  name="A transcoded file without subtitles or wants"
  asChild
  beforeEach={() => {
    missing.reset()
    currentFile().missingSubtitles = []
  }}
  play={async ({ canvasElement }) => {
    const media = within(await within(canvasElement).findByRole('region', { name: 'Media' }))
    await expect(media.getByText('No subtitles.')).toBeVisible()
    await expect(media.queryByText('Waiting for transcoding')).toBeNull()
  }}
>
  {@render card()}
</Story>

<Story name="Accept an unverified file" asChild beforeEach={unverified} play={async ({ canvasElement }) => decide(canvasElement, true)}>
  {@render card()}
</Story>

<Story
  name="Reject a file and reopen its want"
  asChild
  globals={phone}
  beforeEach={unverified}
  play={async ({ canvasElement }) => decide(canvasElement, false)}
>
  {@render card()}
</Story>

<Story
  name="Stale review shows the replacement subtitle"
  asChild
  beforeEach={unverified}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const media = within(await canvas.findByRole('region', { name: 'Media' }))
    replaceSidecar()
    review.mockImplementationOnce(stale)
    await userEvent.click(media.getByRole('button', { name: 'Accept English subtitle file' }))
    await expect(await media.findByText('Passed')).toBeVisible()
    await expect(review.mock.calls[0]?.[0]).toMatchObject({ accept: true, generation, subtitleFileId: 45 })
    await expect(media.queryByRole('button', { name: 'Accept English subtitle file' })).toBeNull()
  }}
>
  {@render card()}
</Story>

<Story
  name="Shared episode file shows subtitles without actions"
  asChild
  beforeEach={() => {
    page.url = new URL('/tv/600', location.origin)
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: /^Season 1/ }))
    await userEvent.click(canvas.getByRole('button', { name: /^S01E01/ }))
    const media = within(await canvas.findByRole('region', { name: 'Media' }))
    await expect(media.getByText('shared.mkv')).toBeVisible()
    await expect(media.getByText('Unverified')).toBeVisible()
    await expect(media.queryAllByRole('button', { name: /^(Accept|Reject|Actions for|Search for).*subtitle/ })).toHaveLength(0)
  }}
>
  <Series client={shared.client} id={8} ondeleted={() => {}} profiles={shared.profiles} subtitles={client}>
    {#snippet children(parts)}{@render parts.main()}{/snippet}
  </Series>
</Story>

<Story
  name="Stale delete shows the replacement subtitle"
  asChild
  beforeEach={() => {
    unverified()
    remove.mockClear()
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const media = within(await canvas.findByRole('region', { name: 'Media' }))
    await userEvent.click(media.getByRole('button', { name: 'Actions for English subtitle file' }))
    await userEvent.click(media.getByRole('button', { name: 'Delete' }))
    const dialog = within(await canvas.findByRole('dialog', { name: 'Delete subtitle file?' }))
    await waitFor(() => expect(dialog.getByText(sidecar.path)).toBeVisible())
    replaceSidecar()
    remove.mockImplementationOnce(stale)
    await userEvent.click(dialog.getByRole('button', { name: 'Delete subtitle' }))
    await expect(await media.findByText('Passed')).toBeVisible()
    await expect(remove.mock.calls[0]?.[0]).toMatchObject({ generation, subtitleFileId: 45 })
    await expect(canvas.queryByRole('dialog')).toBeNull()
  }}
>
  {@render card()}
</Story>
