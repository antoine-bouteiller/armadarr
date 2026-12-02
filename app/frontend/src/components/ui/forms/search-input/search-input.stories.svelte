<script module lang="ts">
  import StorySection from '@storybook-helpers/story-section.svelte'
  import { desktop } from '@storybook-helpers/viewports'
  import { defineMeta } from '@storybook/addon-svelte-csf'
  import { expect, userEvent, within } from 'storybook/test'

  import SearchInput from './search-input.svelte'

  const { Story } = defineMeta({ component: SearchInput, title: 'Forms/Search Input' })
</script>

<Story name="Overview" asChild>
  <div class="stack">
    <StorySection title="Medium with shortcut">
      <SearchInput label="Search" placeholder="Search movies, series and people" shortcut="⌘K" />
    </StorySection>
    <StorySection title="Small">
      <SearchInput label="Filter by name" placeholder="Filter by name" size="sm" />
    </StorySection>
  </div>
</Story>

<Story
  name="Interaction"
  tags={['!dev']}
  globals={desktop}
  args={{ label: 'Filter by name', placeholder: 'Filter by name', shortcut: '⌘K', value: '' }}
  play={async ({ canvasElement }) => {
    const input = within(canvasElement).getByRole('textbox', { name: 'Filter by name' })
    await userEvent.type(input, 'dune')
    await expect(input).toHaveValue('dune')
    await expect(within(canvasElement).getByText('⌘K')).toBeVisible()
  }}
>
  {#snippet template(args)}
    <SearchInput {...args} />
  {/snippet}
</Story>

<style>
  .stack {
    display: grid;
    gap: 32px;
  }
</style>
