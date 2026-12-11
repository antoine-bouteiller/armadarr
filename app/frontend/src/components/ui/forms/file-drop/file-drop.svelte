<script lang="ts">
  import type { HTMLInputAttributes } from 'svelte/elements'

  import FileIcon from '@/components/ui/data-display/icons/file.svelte'
  import { numberFormat } from '@/lib/i18n/format'
  import { m } from '@/lib/paraglide/messages'

  type FileDropProps = Pick<HTMLInputAttributes, 'accept'> & {
    file?: File | null
    hint?: string
    maxBytes?: number
  }

  let { accept, file = $bindable(null), hint, maxBytes }: FileDropProps = $props()

  const id = $props.id()
  let over = $state(false)
  let oversized = $state<File | null>(null)
  let input = $state<HTMLInputElement>()

  const formatBytes = (bytes: number) => {
    const mib = bytes / 1024 / 1024
    return mib >= 1
      ? m.ui_size_mib({ value: numberFormat({ maximumFractionDigits: 1, useGrouping: false }).format(mib) })
      : m.ui_size_kib({ value: Math.ceil(bytes / 1024) })
  }

  const pick = (picked: File | undefined) => {
    const tooBig = picked !== undefined && maxBytes !== undefined && picked.size > maxBytes
    oversized = tooBig ? picked : null
    file = picked && !tooBig ? picked : null
  }

  const error = $derived(
    oversized && maxBytes !== undefined
      ? m.ui_file_drop_too_large({ limit: formatBytes(maxBytes), name: oversized.name, size: formatBytes(oversized.size) })
      : undefined
  )
</script>

<!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
<label
  class={['drop', { over }]}
  tabindex="0"
  ondragleave={() => (over = false)}
  ondragover={(event) => {
    event.preventDefault()
    over = true
  }}
  ondrop={(event) => {
    event.preventDefault()
    over = false
    pick(event.dataTransfer?.files[0])
  }}
  onkeydown={(event) => {
    if (event.key === 'Enter' || event.key === ' ') {
      event.preventDefault()
      input?.click()
    }
  }}
>
  <FileIcon size="lg" />
  <span
    >{file ? file.name : m.ui_file_drop_prompt()}
    {#if !file}<u>{m.ui_file_drop_browse()}</u>{/if}</span
  >
  {#if error}
    <small id="{id}-hint" class="hint error" role="alert">{error}</small>
  {:else if hint}
    <small id="{id}-hint" class="hint">{hint}</small>
  {/if}
  <input bind:this={input} {accept} class="visually-hidden" tabindex="-1" type="file" onchange={(event) => pick(event.currentTarget.files?.[0])} />
</label>

<style>
  .drop {
    display: grid;
    place-items: center;
    gap: var(--s-2);
    padding: var(--s-6);
    border: 1.5px dashed var(--line-strong);
    border-radius: var(--r-card);
    color: var(--text-muted);
    text-align: center;
    cursor: pointer;
    font: var(--t-subhead);
    letter-spacing: var(--t-subhead-track);
    transition:
      border-color var(--dur-fast),
      background-color var(--dur-fast);
  }

  .drop:hover,
  .over {
    border-color: var(--accent);
    background: var(--accent-soft);
    color: var(--text);
  }

  .hint {
    font: var(--t-footnote);
    letter-spacing: var(--t-footnote-track);
    color: var(--text-muted);
  }

  .hint.error {
    color: var(--fail);
  }

  .visually-hidden {
    position: absolute;
    width: 1px;
    height: 1px;
    margin: -1px;
    padding: 0;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
</style>
