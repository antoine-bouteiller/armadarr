<script module lang="ts">
  import StorySection from '@storybook-helpers/story-section.svelte'
  import { defineMeta } from '@storybook/addon-svelte-csf'
  import { expect, userEvent, within } from 'storybook/test'

  import SelectField from './select-field.svelte'

  const options = [
    { label: 'Movies', value: 'movies' },
    { label: 'Series', value: 'series' },
  ]

  const { Story } = defineMeta({ component: SelectField, title: 'Forms/Select Field' })
</script>

<Story name="Overview" asChild>
  <StorySection title="Default">
    <div class="box">
      <SelectField label="Category" {options} value="movies" />
    </div>
  </StorySection>
</Story>

<Story
  name="Interaction"
  tags={['!dev']}
  args={{ label: 'Category', options, value: 'movies' }}
  play={async ({ canvasElement }) => {
    const select = within(canvasElement).getByRole('combobox', { name: 'Category' })
    await expect(select).toHaveValue('movies')
    await userEvent.selectOptions(select, 'series')
    await expect(select).toHaveValue('series')
  }}
>
  {#snippet template(args)}
    <SelectField {...args} />
  {/snippet}
</Story>

<style>
  .box {
    max-width: 320px;
  }
</style>
