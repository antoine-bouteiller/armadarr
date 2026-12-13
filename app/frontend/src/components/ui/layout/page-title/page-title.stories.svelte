<script module lang="ts">
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, within } from 'storybook/test'

  import PageTitle from './page-title.svelte'

  const { Story } = defineMeta({ component: PageTitle, title: 'Layout/Page Title' })
</script>

<Story name="Overview" asChild>
  <PageTitle>Downloads</PageTitle>
</Story>

<Story
  name="Interaction"
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    await expect(within(canvasElement).getByRole('heading', { level: 1, name: 'Downloads' })).toBeVisible()
  }}
>
  {#snippet template()}
    <PageTitle>Downloads</PageTitle>
  {/snippet}
</Story>
