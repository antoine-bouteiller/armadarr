<script module lang="ts">
  import { createClient, createRouterTransport } from '@connectrpc/connect'
  import { phone } from '@storybook-helpers/viewports'
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, within } from 'storybook/test'

  import { LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'
  import { SubtitlesService } from '@/gen/armadarr/v1/subtitles_pb'

  import Subtitles from './subtitles.svelte'

  const { Story } = defineMeta({ component: Subtitles, parameters: { layout: 'fullscreen' }, title: 'Features/Subtitles' })
  const episode = { kind: LibraryMediaKind.SERIES, languages: ['en'], seasonNumber: 2, title: 'Dark', tmdbId: 600 }
  const files = [
    { kind: LibraryMediaKind.MOVIE, languages: ['en', 'fr'], mediaFileId: 17, title: 'Past Lives', tmdbId: 901 },
    { ...episode, episodeNumber: 1, mediaFileId: 81 },
    { ...episode, episodeNumber: 2, mediaFileId: 82 },
  ]
  const overview = (missing = files) =>
    createClient(
      SubtitlesService,
      createRouterTransport(({ service }) => {
        service(SubtitlesService, { listMissingSubtitles: () => ({ files: missing }) })
      })
    )
</script>

<Story
  name="Missing files"
  asChild
  globals={phone}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('link', { name: 'Open Dark · S02E02' })).toHaveAttribute('href', '/tv/600?media=82')
    await expect(canvas.getByRole('link', { name: 'Open Dark · S02E01' })).toHaveAttribute('href', '/tv/600?media=81')
    await expect(canvas.getByRole('link', { name: 'Open Past Lives' })).toHaveAttribute('href', '/movie/901?media=17')
    await expect(canvas.getByText('English, French')).toBeVisible()
    await expect(document.documentElement.scrollWidth).toBeLessThanOrEqual(window.innerWidth)
  }}
>
  <Subtitles client={overview()} />
</Story>

<Story name="No missing files" asChild>
  <Subtitles client={overview([])} />
</Story>
