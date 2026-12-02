<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf'
  import { expect, within } from 'storybook/test'

  import TextLink from './text-link.svelte'

  const { Story } = defineMeta({ component: TextLink, title: 'Actions/Text Link' })
</script>

<Story name="Overview" asChild>
  <TextLink href="/discover">Discover</TextLink>
</Story>

<Story
  name="Interaction"
  asChild
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    await expect(within(canvasElement).getByRole('link', { name: 'Discover' })).toHaveAttribute('href', '/discover')
  }}
>
  <TextLink href="/discover">Discover</TextLink>
</Story>
