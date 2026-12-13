<script module lang="ts">
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, within } from 'storybook/test'

  import ErrorText from './error-text.svelte'

  const { Story } = defineMeta({ component: ErrorText, title: 'Feedback/Error Text' })
</script>

<Story name="Overview" asChild>
  <ErrorText>The download client refused the torrent.</ErrorText>
</Story>

<Story
  name="Interaction"
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    await expect(within(canvasElement).getByRole('alert')).toHaveTextContent('The download client refused the torrent.')
  }}
>
  {#snippet template()}
    <ErrorText>The download client refused the torrent.</ErrorText>
  {/snippet}
</Story>
