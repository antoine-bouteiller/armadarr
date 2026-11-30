<script module lang="ts">
  import StorySection from '@storybook-helpers/story-section.svelte'
  import { defineMeta } from '@storybook/addon-svelte-csf'
  import { expect, userEvent, within } from 'storybook/test'

  import CheckRow from './check-row.svelte'

  const { Story } = defineMeta({ component: CheckRow, title: 'Forms/Check Row' })
</script>

<Story name="Overview" asChild>
  <StorySection title="States">
    <div class="stack">
      <CheckRow description="Start the download right away." title="Start immediately" />
      <CheckRow checked description="Keep the files after removal." title="Keep files" />
      <CheckRow title="Title only" />
    </div>
  </StorySection>
</Story>

<Story
  name="Interaction"
  tags={['!dev']}
  args={{ checked: false, description: 'Start the download right away.', title: 'Start immediately' }}
  play={async ({ canvasElement }) => {
    const box = within(canvasElement).getByRole('checkbox', { name: /Start immediately/ })
    await userEvent.click(within(canvasElement).getByText('Start the download right away.'))
    await expect(box).toBeChecked()
    await userEvent.click(box)
    await expect(box).not.toBeChecked()
  }}
>
  {#snippet template(args)}
    <CheckRow {...args} />
  {/snippet}
</Story>

<style>
  .stack {
    display: grid;
    gap: 8px;
    max-width: 420px;
  }
</style>
