<script lang="ts">
  import type { Attachment } from 'svelte/attachments'
  import { on } from 'svelte/events'

  const { text }: { text: string } = $props()

  let truncated = $state(false)

  // Measured on hover, so the tooltip follows layout changes without observing them.
  const measure: Attachment<HTMLElement> = (element) =>
    on(element, 'pointerenter', () => {
      truncated = element.scrollWidth > element.clientWidth
    })
</script>

<span class="truncated" title={truncated ? text : undefined} {@attach measure}>{text}</span>

<style>
  .truncated {
    display: inline-block;
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    vertical-align: top;
    white-space: nowrap;
  }
</style>
