<script module lang="ts">
  import StorySection from '@storybook-helpers/story-section.svelte'
  import { defineMeta } from '@storybook/addon-svelte-csf'
  import { expect, within } from 'storybook/test'

  import Kbd from './kbd.svelte'

  const { Story } = defineMeta({ component: Kbd, title: 'Data Display/Kbd' })
</script>

<Story name="Overview" asChild>
  <StorySection title="Shortcuts">
    <div class="row">
      <Kbd>⌘K</Kbd>
      <Kbd>Esc</Kbd>
      <Kbd>/</Kbd>
    </div>
  </StorySection>
</Story>

<Story
  name="Interaction"
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    await expect(within(canvasElement).getByText('⌘K').tagName).toBe('KBD')
  }}
>
  {#snippet template()}
    <Kbd>⌘K</Kbd>
  {/snippet}
</Story>

<style>
  .row {
    display: flex;
    gap: 12px;
  }
</style>
