<script lang="ts">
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
  <select id="{id}-select" class="select" bind:value>
    {#each options as option (option.value)}
      <option value={option.value}>{option.label}</option>
    {/each}
  </select>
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

  .select {
    height: 40px;
    width: 100%;
    padding: 0 var(--s-3);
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
</style>
