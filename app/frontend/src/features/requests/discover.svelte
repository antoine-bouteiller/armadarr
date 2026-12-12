<script lang="ts">
  import type { Client } from '@connectrpc/connect'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Banner from '@/components/ui/feedback/banner/banner.svelte'
  import Skeleton from '@/components/ui/feedback/skeleton/skeleton.svelte'
  import type { DiscoverRow, RequestService } from '@/gen/armadarr/v1/requests_pb'
  import { connectMessage } from '@/lib/i18n/error-message'
  import { m } from '@/lib/paraglide/messages'

  import { discoverHeading } from './discover-rows'
  import PosterRow from './poster-row.svelte'

  interface Props {
    client: Client<typeof RequestService>
  }

  const { client }: Props = $props()

  let rows = $state.raw<readonly DiscoverRow[]>()
  let failure = $state<string>()

  const load = async () => {
    failure = undefined
    try {
      ;({ rows } = await client.listDiscover({}))
    } catch (error) {
      failure = connectMessage(error)
    }
  }

  $effect(() => {
    void load()
  })
</script>

<svelte:head><title>{m.nav_page_title({ name: m.nav_discover() })}</title></svelte:head>

<div class="page">
  <header>
    <h1>{m.nav_discover()}</h1>
    <p class="lede">{m.discover_lede()}</p>
  </header>

  {#if failure !== undefined}
    <div class="failure">
      <Banner>
        <p><b>{m.discover_unreadable()}</b></p>
        <p>{failure}</p>
      </Banner>
      <span class="retry"><Button onclick={load}>{m.discover_try_again()}</Button></span>
    </div>
  {:else if rows === undefined}
    <div aria-busy="true" class="loading"><Skeleton width="40%" /><Skeleton width="70%" /></div>
  {:else}
    {#each rows as row (row.list)}
      {@const heading = discoverHeading(row.list)}
      {#if heading !== undefined}<PosterRow empty={m.discover_empty_list()} {heading} titles={row.titles} />{/if}
    {/each}
  {/if}
</div>

<style>
  .page {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--s-5);
    min-width: 0;
  }

  h1 {
    font: var(--t-title1);
    letter-spacing: var(--t-title1-track);
  }

  .lede {
    margin-top: var(--s-1);
    color: var(--text-muted);
    font: var(--t-subhead);
  }

  .failure,
  .loading {
    display: grid;
    gap: var(--s-3);
  }

  .retry {
    justify-self: start;
  }

  @media (max-width: 860px) {
    h1 {
      font: var(--t-title2);
      letter-spacing: var(--t-title2-track);
    }
  }
</style>
