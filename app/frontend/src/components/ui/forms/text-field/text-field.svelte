<script lang="ts">
  import type { HTMLInputAttributes } from 'svelte/elements'

  type TextFieldProps = Pick<HTMLInputAttributes, 'autocomplete' | 'oninput' | 'placeholder' | 'spellcheck'> & {
    label: string
    value?: string
    hint?: string
    error?: string
    mono?: boolean
  }

  let { error, hint, label, mono = false, value = $bindable(''), ...rest }: TextFieldProps = $props()

  const id = $props.id()
  const message = $derived(error || hint)
</script>

<div class="field">
  <label for="{id}-input">{label}</label>
  <input
    {...rest}
    id="{id}-input"
    class={['input', { mono }]}
    aria-describedby={message ? `${id}-hint` : undefined}
    aria-invalid={error ? true : undefined}
    bind:value
  />
  {#if message}
    <span id="{id}-hint" class={['hint', { error }]}>{message}</span>
  {/if}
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

  .input {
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

  .input::placeholder {
    color: var(--text-faint);
  }

  .input:focus {
    border-color: var(--accent);
    box-shadow: 0 0 0 3px var(--accent-soft);
  }

  .input[aria-invalid='true'] {
    border-color: var(--fail);
  }

  .mono {
    font-family: var(--font-mono);
  }

  .hint {
    font: var(--t-footnote);
    letter-spacing: var(--t-footnote-track);
    color: var(--text-muted);
  }

  .hint.error {
    color: var(--fail);
  }
</style>
