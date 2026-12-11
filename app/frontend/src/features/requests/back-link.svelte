<script lang="ts">
  import { goto } from '$app/navigation'

  import ChevronRight from '@/components/ui/data-display/icons/chevron-right.svelte'

  import { previousEntry } from './back-link'
  import type { BackTarget } from './back-link'

  interface Props {
    target: BackTarget
  }

  const { target }: Props = $props()

  const canGoBack = () => target.entryId !== undefined && previousEntry()?.id === target.entryId

  const back = (event: MouseEvent) => {
    if (event.button === 0 && !event.metaKey && !event.ctrlKey && !event.shiftKey && !event.altKey && canGoBack()) {
      event.preventDefault()
      history.back()
    }
  }

  const backToSearch = () => {
    if (canGoBack()) {
      history.back()
    } else {
      void goto(target.href)
    }
  }
</script>

{#if target.search}
  <button class="back" onclick={backToSearch} type="button"><ChevronRight size="sm" />{target.label}</button>
{:else}
  <a class="back" href={target.href} onclick={back}><ChevronRight size="sm" />{target.label}</a>
{/if}

<style>
  .back {
    display: inline-flex;
    align-items: center;
    justify-self: start;
    gap: var(--s-1);
    color: var(--text-muted);
    font: var(--t-subhead);
  }

  .back:hover {
    color: var(--text);
  }

  .back :global(svg) {
    transform: rotate(180deg);
  }
</style>
