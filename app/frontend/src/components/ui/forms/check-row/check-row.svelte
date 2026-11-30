<script lang="ts">
  import Checkbox from '@/components/ui/forms/checkbox/checkbox.svelte'

  interface CheckRowProps {
    title: string
    description?: string
    checked?: boolean
  }

  let { checked = $bindable(false), description, title }: CheckRowProps = $props()
</script>

<label class="check-row">
  <Checkbox bind:checked />
  <span>
    <b>{title}</b>
    {#if description}
      <span class="description">{description}</span>
    {/if}
  </span>
</label>

<style>
  .check-row {
    display: flex;
    gap: var(--s-3);
    align-items: flex-start;
    padding: var(--s-3);
    border-radius: var(--r-btn);
    background: var(--surface-2);
    cursor: pointer;
  }

  .check-row :global(.checkbox) {
    margin-top: 2px;
  }

  b {
    display: block;
    font: var(--t-subhead);
    letter-spacing: var(--t-subhead-track);
    font-weight: 600;
  }

  .description {
    font: var(--t-footnote);
    letter-spacing: var(--t-footnote-track);
    color: var(--text-muted);
  }
</style>
