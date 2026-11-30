<script module lang="ts">
  import StorySection from '@storybook-helpers/story-section.svelte'
  import { defineMeta } from '@storybook/addon-svelte-csf'
  import { expect, within } from 'storybook/test'

  import Status from './status.svelte'

  const { Story } = defineMeta({ component: Status, title: 'Data Display/Status' })
</script>

<Story name="Overview" asChild>
  <div class="stack">
    <StorySection title="Tones">
      <div class="row">
        <Status label="Downloading" tone="info" />
        <Status label="Queued" tone="idle" />
        <Status label="Stalled" tone="wait" />
        <Status label="Checking" tone="check" />
        <Status label="Completed" tone="ok" />
        <Status label="Failed" tone="fail" />
      </div>
    </StorySection>
    <StorySection title="With detail">
      <div class="row">
        <Status detail="Last known state" label="Paused" tone="idle" />
      </div>
    </StorySection>
  </div>
</Story>

<Story
  name="Content"
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(canvas.getByText('Failed')).toBeVisible()
    await expect(canvas.getByText('Out of space')).toBeVisible()
  }}
>
  {#snippet template()}
    <Status detail="Out of space" label="Failed" tone="fail" />
  {/snippet}
</Story>

<style>
  .stack {
    display: grid;
    gap: 32px;
  }

  .row {
    display: flex;
    flex-wrap: wrap;
    gap: 20px;
  }
</style>
