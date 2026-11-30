<script module lang="ts">
  import StorySection from '@storybook-helpers/story-section.svelte'
  import { defineMeta } from '@storybook/addon-svelte-csf'
  import { expect, fn, userEvent, within } from 'storybook/test'

  import TextField from './text-field.svelte'

  const { Story } = defineMeta({ component: TextField, title: 'Forms/Text Field' })
</script>

<Story name="Overview" asChild>
  <div class="stack">
    <StorySection title="States">
      <TextField label="Name" placeholder="Armadarr" />
      <TextField hint="Shown in the sidebar." label="Server name" value="Home" />
      <TextField error="Not a valid magnet link." label="Magnet link" mono value="not-a-magnet" />
    </StorySection>
    <StorySection title="Mono">
      <TextField label="Magnet link" mono placeholder="magnet:?xt=urn:btih:…" />
    </StorySection>
  </div>
</Story>

<Story
  name="Interaction"
  tags={['!dev']}
  args={{ label: 'Magnet link', oninput: fn(), value: '' }}
  play={async ({ args, canvasElement }) => {
    const input = within(canvasElement).getByRole('textbox', { name: 'Magnet link' })
    await userEvent.type(input, 'abc')
    await expect(args.oninput).toHaveBeenCalled()
    await expect(input).toHaveValue('abc')
    await expect(input).not.toHaveAttribute('aria-invalid')
  }}
>
  {#snippet template(args)}
    <TextField {...args} />
  {/snippet}
</Story>

<Story
  name="Error"
  tags={['!dev']}
  args={{ error: 'Invalid link', hint: 'Paste a link', label: 'Magnet link', value: 'x' }}
  play={async ({ canvasElement }) => {
    const input = within(canvasElement).getByRole('textbox', { name: 'Magnet link' })
    await expect(input).toHaveAttribute('aria-invalid', 'true')
    await expect(input).toHaveAccessibleDescription('Invalid link')
  }}
>
  {#snippet template(args)}
    <TextField {...args} />
  {/snippet}
</Story>

<style>
  .stack {
    display: grid;
    gap: 32px;
    max-width: 420px;
  }
</style>
