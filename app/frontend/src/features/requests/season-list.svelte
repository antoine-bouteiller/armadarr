<script lang="ts">
  import Status from '@/components/ui/data-display/status/status.svelte'
  import Panel from '@/components/ui/layout/panel/panel.svelte'
  import { availability } from '@/features/library/availability'
  import { seasonName } from '@/features/library/format'
  import { TitleSeasonState } from '@/gen/armadarr/v1/requests_pb'
  import type { TitleSeason } from '@/gen/armadarr/v1/requests_pb'
  import { m } from '@/lib/paraglide/messages'

  import { orderedSeasons } from './request-action'
  import { isoDate } from './title-display'

  interface Props {
    seasons: readonly TitleSeason[]
  }

  const { seasons }: Props = $props()

  const summary = (season: TitleSeason) =>
    season.episodeCount === 0
      ? m.library_no_episodes_announced()
      : [
          m.library_episode_count({ count: season.episodeCount }),
          season.nextAirDate === '' ? '' : m.library_season_next({ date: isoDate(season.nextAirDate) }),
        ]
          .filter((part) => part !== '')
          .join(' · ')
</script>

<Panel title={m.library_seasons()}>
  <p class="hint">{m.library_wanted_season_hint()}</p>
  {#each orderedSeasons(seasons) as season (season.number)}
    <div class="season">
      <span>
        <b>{seasonName(season.number)}</b>
        <small>{summary(season)}</small>
      </span>
      {#if season.state === TitleSeasonState.SELECTED}
        {@const presentation = availability(season.availability)}
        <Status label={presentation.label} tone={presentation.tone} />
      {:else if season.state === TitleSeasonState.REQUESTED}
        <Status label={m.title_requested()} tone="info" />
      {:else}
        <span class="faint">{m.library_not_wanted()}</span>
      {/if}
    </div>
  {/each}
</Panel>

<style>
  .hint {
    padding: var(--s-3) var(--s-5);
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .season {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--s-3);
    min-height: 60px;
    padding: var(--s-2) var(--s-5);
    border-top: 1px solid var(--line);
  }

  b {
    display: block;
    font: var(--t-subhead);
    font-weight: 600;
  }

  small {
    display: block;
    margin-top: 2px;
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .faint {
    color: var(--text-faint);
    font: var(--t-footnote);
  }
</style>
