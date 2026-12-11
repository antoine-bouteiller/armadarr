<script lang="ts">
  import { SvelteSet } from 'svelte/reactivity'

  import { profileUrl } from '@/features/library/poster'
  import type { TitleCastMember } from '@/gen/armadarr/v1/requests_pb'
  import { m } from '@/lib/paraglide/messages'

  import Shelf from './shelf.svelte'

  interface Props {
    cast: readonly TitleCastMember[]
  }

  const { cast }: Props = $props()

  const initials = (name: string) =>
    name
      .split(' ')
      .map((word) => word.at(0) ?? '')
      .join('')
      .slice(0, 2)

  const failed = new SvelteSet<number>()
</script>

{#if cast.length > 0}
  <Shelf heading={m.title_cast()} people>
    {#each cast as member, index (index)}
      {@const src = profileUrl(member.profilePath)}
      <div class="card">
        <span aria-hidden="true" class="face">
          {#if src === undefined || failed.has(index)}
            {initials(member.name)}
          {:else}
            <img alt="" onerror={() => failed.add(index)} {src} />
          {/if}
        </span>
        <b>{member.name}</b>
        {#if member.character !== ''}<small>{member.character}</small>{/if}
      </div>
    {/each}
  </Shelf>
{/if}

<style>
  .card {
    display: grid;
    justify-items: center;
    gap: 2px;
    min-width: 0;
    text-align: center;
  }

  .face {
    display: grid;
    place-items: center;
    width: 88px;
    aspect-ratio: 1;
    margin-bottom: var(--s-2);
    overflow: hidden;
    border-radius: 50%;
    background: var(--accent-soft);
    color: var(--accent-text);
    font: 600 22px / 1 var(--font-display);
  }

  img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }

  b {
    font: var(--t-subhead);
    font-weight: 600;
  }

  small {
    color: var(--text-muted);
    font: var(--t-footnote);
  }
</style>
