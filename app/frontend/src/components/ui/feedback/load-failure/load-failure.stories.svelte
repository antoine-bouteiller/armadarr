<script module lang="ts">
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, fn, userEvent, within } from 'storybook/test'

  import LoadFailure from './load-failure.svelte'

  const { Story } = defineMeta({ component: LoadFailure, title: 'Feedback/Load Failure' })
</script>

<Story name="Overview" asChild>
  <LoadFailure detail="connection refused" onretry={() => {}} title="Could not load the issues." />
</Story>

<Story
  name="Interaction"
  tags={['!dev']}
  args={{ detail: 'connection refused', onretry: fn(), title: 'Could not load the issues.' }}
  play={async ({ args, canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(canvas.getByText('Could not load the issues.')).toBeVisible()
    await expect(canvas.getByText('connection refused')).toBeVisible()
    await userEvent.click(canvas.getByRole('button', { name: 'Try again' }))
    await expect(args.onretry).toHaveBeenCalledOnce()
  }}
>
  {#snippet template(args)}
    <LoadFailure {...args} />
  {/snippet}
</Story>
