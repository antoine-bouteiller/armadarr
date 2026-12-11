<script lang="ts" generics="T extends string | number">
  import Check from '@/components/ui/data-display/icons/check.svelte'
  import ChevronRight from '@/components/ui/data-display/icons/chevron-right.svelte'
  import { m } from '@/lib/paraglide/messages'

  interface ComboboxProps {
    disabled?: boolean
    emptyLabel: string
    label: string
    options: readonly { label: string; value: T }[]
    value?: T[]
  }

  let { disabled = false, emptyLabel, label, options, value = $bindable([]) }: ComboboxProps = $props()

  const id = $props.id()
  const optionsId = `${id}-options`
  const selected = $derived(options.filter((option) => value.includes(option.value)))
  const summary = $derived(selected.length > 1 ? m.ui_combobox_selected({ count: selected.length }) : (selected[0]?.label ?? emptyLabel))

  const toggle = (optionValue: T) => {
    value = value.includes(optionValue) ? value.filter((item) => item !== optionValue) : [...value, optionValue]
  }
</script>

<div class="field">
  <span class="caption" id="{id}-label">{label}</span>
  <button aria-labelledby="{id}-label {id}-summary" class="trigger" {disabled} popovertarget={disabled ? undefined : optionsId} type="button">
    <span class="summary" id="{id}-summary">{summary}</span>
    <span class="chevron"><ChevronRight size="sm" /></span>
  </button>
  {#if !disabled}
    <div aria-labelledby="{id}-label" class="options" id={optionsId} popover="auto" role="group">
      {#each options as option (option.value)}
        {@const checked = value.includes(option.value)}
        <button aria-pressed={checked} class="option" onclick={() => toggle(option.value)} type="button">
          {#if checked}<Check size="sm" />{/if}
          <span>{option.label}</span>
        </button>
      {/each}
    </div>
  {/if}
</div>

<style>
  .field {
    display: grid;
    gap: 6px;
    min-width: 0;
  }

  .caption {
    font: var(--t-footnote);
    letter-spacing: var(--t-footnote-track);
    color: var(--text-muted);
  }

  .trigger {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--s-2);
    height: 40px;
    min-width: 0;
    padding: 0 var(--s-3);
    border: 1px solid var(--line);
    border-radius: var(--r-btn);
    background: var(--surface-2);
    text-align: start;
    transition:
      border-color var(--dur-fast),
      box-shadow var(--dur-fast);
  }

  .trigger:focus {
    border-color: var(--accent);
    box-shadow: 0 0 0 3px var(--accent-soft);
  }

  .trigger:disabled {
    opacity: 0.45;
  }

  .summary {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .chevron {
    flex: none;
    transform: rotate(90deg);
  }

  .options {
    inset: auto;
    margin: var(--s-1) 0;
    position-area: block-end span-inline-end;
    position-try-fallbacks: flip-block;
    width: anchor-size(width);
    max-height: 40dvh;
    overflow: auto;
    padding: var(--s-1);
    border: 1px solid var(--line-strong);
    border-radius: var(--r-btn);
    background: var(--surface-1);
    color: var(--text);
    box-shadow: var(--shadow-modal);
  }

  .options:popover-open {
    display: grid;
  }

  .option {
    display: grid;
    grid-template-columns: 15px minmax(0, 1fr);
    align-items: center;
    gap: var(--s-2);
    min-height: 28px;
    padding: var(--s-1) var(--s-2);
    border-radius: var(--r-sm);
    overflow-wrap: anywhere;
    text-align: start;
  }

  .option:hover {
    background: var(--surface-2);
  }

  .option span {
    grid-column: 2;
  }
</style>
