<script module lang="ts">
  import StorySection from '@storybook-helpers/story-section.svelte'
  import { defineMeta } from '@storybook/addon-svelte-csf'
  import { expect, fn, userEvent, within } from 'storybook/test'

  import Add from '@/components/ui/data-display/icons/add.svelte'
  import Close from '@/components/ui/data-display/icons/close.svelte'

  import Button from './button.svelte'

  const { Story } = defineMeta({ component: Button, title: 'Actions/Button' })
</script>

<Story name="Overview" asChild>
  <div class="stack">
    <StorySection title="Variants">
      <div class="row">
        <Button>Default</Button>
        <Button variant="primary"><Add size="sm" />Add torrent</Button>
        <Button variant="danger">Delete</Button>
        <Button variant="ghost">Cancel</Button>
      </div>
    </StorySection>
    <StorySection title="Sizes">
      <div class="row">
        <Button>Medium</Button>
        <Button size="sm">Small</Button>
        <Button aria-label="Close" size="icon" variant="ghost"><Close /></Button>
      </div>
    </StorySection>
    <StorySection title="Disabled">
      <div class="row">
        <Button disabled>Default</Button>
        <Button disabled variant="primary">Primary</Button>
      </div>
    </StorySection>
  </div>
</Story>

<Story
  name="Interaction"
  tags={['!dev']}
  args={{ onclick: fn() }}
  play={async ({ args, canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(canvas.getByRole('button', { name: 'Pause' }))
    await expect(args.onclick).toHaveBeenCalledOnce()
    await expect(canvas.getByRole('button', { name: 'Resume' })).toBeDisabled()
    await expect(canvas.getByRole('link', { name: 'Open' })).toHaveAttribute('href', '/downloads')
  }}
>
  {#snippet template(args)}
    <div class="row">
      <Button onclick={args.onclick}>Pause</Button>
      <Button disabled>Resume</Button>
      <Button href="/downloads" size="sm">Open</Button>
    </div>
  {/snippet}
</Story>

<style>
  .stack {
    display: grid;
    gap: 32px;
  }

  .row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 12px;
  }
</style>
