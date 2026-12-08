<script lang="ts">
  import ChevronRight from '@/components/ui/data-display/icons/chevron-right.svelte'

  interface SelectFieldProps {
    label: string
    options: { value: string; label: string }[]
    value?: string
  }

  let { label, options, value = $bindable() }: SelectFieldProps = $props()

  const id = $props.id()
</script>

<div class="field">
  <label for="{id}-select">{label}</label>
  <div class="control">
    <select id="{id}-select" class="select" bind:value>
      {#each options as option (option.value)}
        <option value={option.value}>{option.label}</option>
      {/each}
    </select>
    <span class="chevron"><ChevronRight size="sm" /></span>
  </div>
</div>

<style>
  .field {
    display: grid;
    gap: 6px;
  }

  label {
    font: var(--t-footnote);
    letter-spacing: var(--t-footnote-track);
    color: var(--text-muted);
  }

  .control {
    display: grid;
  }

  .select,
  .chevron {
    grid-area: 1 / 1;
  }

  .select {
    appearance: none;
    height: 40px;
    width: 100%;
    min-width: 0;
    padding: 0 var(--s-3);
    padding-inline-end: calc(var(--s-3) + var(--s-2) + var(--s-4));
    text-overflow: ellipsis;
    border-radius: var(--r-btn);
    background: var(--surface-2);
    border: 1px solid var(--line);
    outline: 0;
    color: var(--text);
    transition:
      border-color var(--dur-fast),
      box-shadow var(--dur-fast);
  }

  .select:focus {
    border-color: var(--accent);
    box-shadow: 0 0 0 3px var(--accent-soft);
  }

  .chevron {
    place-self: center end;
    margin-inline-end: calc(var(--s-3) + 1px);
    color: var(--text);
    pointer-events: none;
    transform: rotate(90deg);
  }
</style>
