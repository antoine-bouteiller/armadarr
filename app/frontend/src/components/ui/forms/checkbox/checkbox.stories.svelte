<script module lang="ts">
  import StorySection from '@storybook-helpers/story-section.svelte'
  import { defineMeta } from '@storybook/addon-svelte-csf'
  import { expect, userEvent, within } from 'storybook/test'

  import Checkbox from './checkbox.svelte'

  const { Story } = defineMeta({ component: Checkbox, title: 'Forms/Checkbox' })
</script>

<Story name="Overview" asChild>
  <StorySection title="States">
    <div class="row">
      <Checkbox aria-label="Unchecked" />
      <Checkbox aria-label="Checked" checked />
      <Checkbox aria-label="Indeterminate" indeterminate />
      <Checkbox aria-label="Disabled" disabled />
    </div>
  </StorySection>
</Story>

<Story
  name="Interaction"
  tags={['!dev']}
  args={{ 'aria-label': 'Select all', checked: false }}
  play={async ({ canvasElement }) => {
    const box = within(canvasElement).getByRole('checkbox', { name: 'Select all' })
    await expect(box).not.toBeChecked()
    await userEvent.click(box)
    await expect(box).toBeChecked()
    await userEvent.keyboard(' ')
    await expect(box).not.toBeChecked()
  }}
>
  {#snippet template(args)}
    <Checkbox {...args} />
  {/snippet}
</Story>

<style>
  .row {
    display: flex;
    gap: 16px;
  }
</style>
