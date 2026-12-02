<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf'
  import { expect, within } from 'storybook/test'

  import TextLink from './text-link.svelte'

  const { Story } = defineMeta({ component: TextLink, title: 'Actions/Text Link' })
</script>

<Story name="Overview" asChild>
  <TextLink href="/calendar">Calendar</TextLink>
</Story>

<Story
  name="Interaction"
  asChild
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    await expect(within(canvasElement).getByRole('link', { name: 'Calendar' })).toHaveAttribute('href', '/calendar')
  }}
>
  <TextLink href="/calendar">Calendar</TextLink>
</Story>
