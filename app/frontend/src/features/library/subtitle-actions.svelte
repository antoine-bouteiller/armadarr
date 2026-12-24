<script lang="ts">
  import Button from '@/components/ui/actions/button/button.svelte'
  import Check from '@/components/ui/data-display/icons/check.svelte'
  import Trash from '@/components/ui/data-display/icons/trash.svelte'
  import type { LibrarySubtitleFile } from '@/gen/armadarr/v1/library_pb'
  import { m } from '@/lib/paraglide/messages'

  interface Props {
    busy: boolean
    language: string
    ondelete: () => void
    onreview: (accept: boolean) => void
    onvalidate: () => void
    sidecar: LibrarySubtitleFile
  }
  const { busy, language, ondelete, onreview, onvalidate, sidecar }: Props = $props()
  const id = $props.id()
</script>

<div class="actions">
  {#if sidecar.verdict === 'inconclusive'}
    <Button aria-label={m.subtitles_accept_file({ language })} disabled={busy || !sidecar.generation} onclick={() => onreview(true)} size="sm">
      {m.subtitles_accept()}
    </Button>
    <Button
      aria-label={m.subtitles_reject_file({ language })}
      disabled={busy || !sidecar.generation}
      onclick={() => onreview(false)}
      size="sm"
      variant="danger"
    >
      {m.subtitles_reject()}
    </Button>
  {/if}
  <button aria-label={m.subtitles_actions({ language })} class="trigger" disabled={busy} popovertarget={id} type="button">
    <span aria-hidden="true"></span>
  </button>
  <div class="menu" {id} popover="auto">
    <button disabled={busy} onclick={onvalidate} popovertarget={id} popovertargetaction="hide" type="button">
      <Check size="sm" />{m.subtitles_validate()}
    </button>
    <button class="danger" disabled={busy || !sidecar.generation} onclick={ondelete} popovertarget={id} popovertargetaction="hide" type="button">
      <Trash size="sm" />{m.common_delete()}
    </button>
  </div>
</div>

<style>
  .actions {
    display: flex;
    gap: var(--s-2);
    align-items: center;
    flex-wrap: wrap;
    justify-content: flex-end;
  }
  .danger {
    color: var(--fail);
  }
  button:disabled {
    opacity: 0.45;
  }
  button {
    display: flex;
    align-items: center;
    gap: var(--s-2);
    height: 30px;
    padding: 0 var(--s-3);
    border-radius: var(--r-btn);
    font: var(--t-subhead);
  }
  button:hover {
    background: var(--surface-2);
  }
  .trigger {
    width: 30px;
    justify-content: center;
    color: var(--text-muted);
  }
  .trigger span {
    width: 3px;
    height: 3px;
    background: currentColor;
    border-radius: 50%;
    box-shadow:
      -5px 0,
      5px 0;
  }
  .menu {
    inset: auto;
    position-area: block-end span-inline-start;
    position-try-fallbacks: flip-block;
    margin: var(--s-1) 0;
    padding: var(--s-1);
    border: 1px solid var(--line-strong);
    border-radius: var(--r-btn);
    background: var(--surface-1);
    color: var(--text);
    box-shadow: var(--shadow-modal);
  }
  .menu:popover-open {
    display: grid;
  }
</style>
