<script lang="ts">
  import type { Client } from '@connectrpc/connect'

  import Check from '@/components/ui/data-display/icons/check.svelte'
  import Close from '@/components/ui/data-display/icons/close.svelte'
  import Tag from '@/components/ui/data-display/tag/tag.svelte'
  import Skeleton from '@/components/ui/feedback/skeleton/skeleton.svelte'
  import Dialog from '@/components/ui/overlays/dialog/dialog.svelte'
  import { connectMessage } from '@/features/issues/connect-message'
  import type { ProfileService, QualityProfile } from '@/gen/armadarr/v1/profiles_pb'

  interface Props {
    client: Client<typeof ProfileService>
    /** The synced profile to show. */
    id?: string
    name: string
    open?: boolean
  }

  let { client, id, name, open = $bindable(false) }: Props = $props()

  let profile = $state.raw<QualityProfile>()
  let failure = $state<string>()

  $effect(() => {
    if (!open || id === undefined) {
      return
    }
    const shown = id
    profile = undefined
    failure = undefined
    client.getQualityProfile({ id: shown }).then(
      (response) => {
        if (shown === id) {
          ;({ profile } = response)
        }
      },
      (error: unknown) => {
        if (shown === id) {
          failure = connectMessage(error)
        }
      }
    )
  })

  const scores = $derived(profile?.formats.toSorted((first, second) => second.score - first.score || first.name.localeCompare(second.name)) ?? [])
  const signed = (score: number) => (score > 0 ? `+${score}` : String(score))
</script>

<Dialog bind:open title={name}>
  <p class="note">Read-only. Every value comes from the TRaSH guide and the selection.</p>
  {#if failure !== undefined}
    <p class="failure" role="alert">{failure}</p>
  {:else if profile === undefined}
    <div aria-busy="true" class="loading"><Skeleton width="40%" /><Skeleton width="70%" /></div>
  {:else}
    <dl class="facts">
      <div>
        <dt>Minimum score</dt>
        <dd>{profile.minFormatScore}</dd>
      </div>
      <div>
        <dt>Upgrade until</dt>
        <dd>{profile.cutoffFormatScore}</dd>
      </div>
      <div>
        <dt>Upgrade step</dt>
        <dd>{profile.minUpgradeFormatScore}</dd>
      </div>
      <div>
        <dt>Upgrades</dt>
        <dd>{profile.upgradeAllowed ? 'On' : 'Off'}</dd>
      </div>
    </dl>
    <div class="columns">
      <section>
        <h3 id="ladder-title">Qualities, highest first</h3>
        <ol aria-labelledby="ladder-title" class="ladder">
          {#each profile.items as item (item.name)}
            <li class={{ no: !item.allowed }}>
              {#if item.allowed}<Check size="sm" />{:else}<Close size="sm" />{/if}
              <span class="sr">{item.allowed ? 'Allowed' : 'Not allowed'}</span>
              <span>
                {item.name}
                {#if item.qualities.length > 0}<small>{item.qualities.join(' · ')}</small>{/if}
              </span>
              {#if item.name === profile.cutoff}<span class="cutoff"><Tag>Cutoff</Tag></span>{/if}
            </li>
          {/each}
        </ol>
      </section>
      <section>
        <h3 id="scores-title">Custom format scores</h3>
        <ul aria-labelledby="scores-title" class="scores">
          {#each scores as score (score.trashId)}
            <li>
              <span>{score.name}</span>
              <span class={{ negative: score.score < 0, zero: score.score === 0 }}>{signed(score.score)}</span>
            </li>
          {/each}
        </ul>
      </section>
    </div>
  {/if}
</Dialog>

<style>
  .note {
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .loading {
    display: grid;
    gap: var(--s-3);
  }

  .failure {
    color: var(--fail);
    font: var(--t-footnote);
    overflow-wrap: anywhere;
  }

  .facts {
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: var(--s-4);
  }

  dt {
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  dd {
    margin-top: 2px;
    font: var(--t-subhead);
    font-weight: 600;
  }

  .columns {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: var(--s-5);
  }

  h3 {
    margin-bottom: var(--s-2);
    font: var(--t-subhead);
    font-weight: 600;
  }

  .ladder li,
  .scores li {
    display: flex;
    align-items: center;
    gap: var(--s-2);
    min-height: 32px;
    padding: var(--s-1) 0;
    border-bottom: 1px solid var(--line);
    font: var(--t-subhead);
  }

  .ladder li :global(svg) {
    color: var(--ok);
  }

  .ladder li.no,
  .ladder li.no :global(svg) {
    color: var(--text-faint);
  }

  small {
    color: var(--text-faint);
    font: var(--t-footnote);
  }

  .cutoff {
    margin-left: auto;
  }

  .scores {
    max-height: 360px;
    overflow-y: auto;
  }

  .scores li span:first-child {
    flex: 1;
  }

  .negative {
    color: var(--fail);
  }

  .zero {
    color: var(--text-faint);
  }

  .sr {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }

  @media (max-width: 640px) {
    .facts {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }

    .columns {
      grid-template-columns: 1fr;
    }
  }
</style>
