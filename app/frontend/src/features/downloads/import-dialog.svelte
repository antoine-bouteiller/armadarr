<script lang="ts">
  import { Code, ConnectError } from '@connectrpc/connect'
  import type { Client } from '@connectrpc/connect'

  import Button from '@/components/ui/actions/button/button.svelte'
  import ErrorText from '@/components/ui/feedback/error-text/error-text.svelte'
  import SelectField from '@/components/ui/forms/select-field/select-field.svelte'
  import Dialog from '@/components/ui/overlays/dialog/dialog.svelte'
  import { issueMessage } from '@/features/issues/issue-message'
  import type { DownloadActivityService } from '@/gen/armadarr/v1/download_activity_pb'
  import type { Issue } from '@/gen/armadarr/v1/issues_pb'
  import type { LibraryService, Series } from '@/gen/armadarr/v1/library_pb'
  import { connectMessage } from '@/lib/i18n/error-message'
  import { m } from '@/lib/paraglide/messages'

  import type { DownloadRow } from './download-table.svelte'
  import { episodeCode } from './link'

  interface Props {
    activity: Client<typeof DownloadActivityService>
    decision: { assign: boolean; issue: Issue; row: DownloadRow }
    library: Client<typeof LibraryService>
    onclose: () => void
    oncomplete: (stale: boolean, issueId: number) => void
  }

  const { activity, decision, library, onclose, oncomplete }: Props = $props()
  const media = $derived(decision.row.item.link?.coverage?.media)
  const movie = $derived(media?.case === 'movieId')
  const seriesId = $derived(decision.assign && media?.case === 'series' ? media.value.seriesId : undefined)
  let open = $state(true)
  let busy = $state(false)
  let catalogFailure = $state<string>()
  let failure = $state<string>()
  let series = $state.raw<Series>()
  let episode = $state('')

  $effect(() => {
    if (!open) {
      onclose()
    }
  })

  $effect(() => {
    if (seriesId === undefined) {
      return
    }
    const controller = new AbortController()
    const { signal } = controller
    void library.getSeries({ id: seriesId }, { signal }).then(
      ({ series: title }) => {
        if (!signal.aborted) {
          series = title
        }
      },
      (error: unknown) => {
        if (!signal.aborted) {
          catalogFailure = connectMessage(error)
        }
      }
    )
    return () => controller.abort()
  })

  const episodes = $derived(
    series?.seasons.flatMap((season) =>
      season.episodes.map(({ id, number, title }) => ({ label: `${episodeCode(season.number, number)} ${title}`.trim(), value: String(id) }))
    ) ?? []
  )
  const episodeId = $derived(episodes.some(({ value }) => value === episode) ? Number(episode) : 0)

  const submit = async () => {
    const { assign, issue, row } = decision
    const identity = { clientId: row.clientId, issueId: issue.id, itemId: row.item.id }
    busy = true
    failure = undefined
    try {
      await (assign
        ? activity.assignImportFile({
            ...identity,
            file: issue.subject,
            target: movie ? { case: 'movie', value: true } : { case: 'episodeId', value: episodeId },
          })
        : activity.retryImport(identity))
      oncomplete(false, issue.id)
      open = false
    } catch (error) {
      if (ConnectError.from(error).code === Code.FailedPrecondition) {
        oncomplete(true, issue.id)
        open = false
      } else {
        failure = connectMessage(error)
      }
    } finally {
      busy = false
    }
  }
</script>

<Dialog bind:open title={decision.assign ? m.downloads_import_assign_title() : m.downloads_import_retry_title()}>
  <p class="context">{decision.row.item.name} · {decision.row.clientName}</p>
  <p class="context"><b>{decision.issue.subject}</b></p>
  <p class="context">{issueMessage(decision.issue)}</p>
  {#if !decision.assign}
    <p>{m.downloads_import_retry_text()}</p>
  {:else if movie}
    <p>{m.downloads_import_assign_movie()}</p>
  {:else if catalogFailure}
    <ErrorText>{catalogFailure}</ErrorText>
  {:else if series === undefined}
    <p aria-busy="true">{m.downloads_loading_episodes()}</p>
  {:else}
    <SelectField label={m.downloads_episode()} options={[{ label: m.downloads_choose_episode(), value: '' }, ...episodes]} bind:value={episode} />
  {/if}
  {#if failure}<ErrorText>{failure}</ErrorText>{/if}
  {#snippet footer()}
    <Button onclick={() => (open = false)} variant="ghost">{m.common_cancel()}</Button>
    <Button disabled={busy || (decision.assign && !movie && episodeId === 0)} onclick={submit} variant="primary">
      {decision.assign ? m.downloads_assign() : m.common_retry()}
    </Button>
  {/snippet}
</Dialog>

<style>
  .context {
    overflow-wrap: anywhere;
  }
</style>
