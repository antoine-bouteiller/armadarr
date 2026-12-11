<script lang="ts">
  import Alert from '@/components/ui/data-display/icons/alert.svelte'
  import Check from '@/components/ui/data-display/icons/check.svelte'
  import Clock from '@/components/ui/data-display/icons/clock.svelte'
  import PosterCard from '@/components/ui/data-display/poster-card/poster-card.svelte'
  import { posterUrl } from '@/features/library/poster'
  import { titleHref } from '@/features/library/title-id'
  import type { DiscoverTitle } from '@/gen/armadarr/v1/requests_pb'

  import { posterBadge } from './title-display'

  interface Props {
    title: DiscoverTitle
  }

  const { title }: Props = $props()

  const badge = $derived(posterBadge(title))
</script>

<PosterCard
  badge={badge === undefined ? undefined : { label: badge.label, tone: badge.tone }}
  href={titleHref(title.kind, title.tmdbId)}
  meta={title.year > 0 ? String(title.year) : undefined}
  src={posterUrl(title.posterPath)}
  title={title.name}
>
  {#snippet icon()}
    {#if badge?.icon === 'check'}
      <Check />
    {:else if badge?.icon === 'clock'}
      <Clock />
    {:else}
      <Alert />
    {/if}
  {/snippet}
</PosterCard>
