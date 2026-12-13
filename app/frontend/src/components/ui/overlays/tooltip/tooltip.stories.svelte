<script module lang="ts">
  import StorySection from '@storybook-helpers/story-section.svelte'
  import { phone, widthOf } from '@storybook-helpers/viewports'
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, userEvent, within } from 'storybook/test'

  import Tooltip from './tooltip.svelte'

  const { Story } = defineMeta({ component: Tooltip, title: 'Overlays/Tooltip' })
</script>

<Story name="Overview" asChild>
  <StorySection title="Tooltip">
    <p class="example">
      Score
      <Tooltip>
        3250
        {#snippet content()}Atmos +3000 · Remux +250{/snippet}
      </Tooltip>
    </p>
  </StorySection>
</Story>

<Story
  name="Hover"
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const trigger = canvas.getByRole('button', { name: '3250' })
    const tip = canvas.getByRole('tooltip', { hidden: true })
    await expect(tip).not.toBeVisible()
    await expect(trigger).toHaveAccessibleDescription('Atmos +3000')

    await userEvent.hover(trigger)
    await expect(tip).toBeVisible()
    await expect(tip.getBoundingClientRect().bottom).toBeLessThanOrEqual(trigger.getBoundingClientRect().top)
    await userEvent.unhover(trigger)
    await expect(tip).not.toBeVisible()
  }}
>
  {#snippet template()}
    <p class="example">
      <Tooltip>
        3250
        {#snippet content()}Atmos +3000{/snippet}
      </Tooltip>
    </p>
  {/snippet}
</Story>

<Story
  name="Touch"
  tags={['!dev']}
  globals={phone}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const trigger = canvas.getByRole('button', { name: '3250' })
    const tip = canvas.getByRole('tooltip', { hidden: true })

    await userEvent.pointer({ keys: '[TouchA]', target: trigger })
    await expect(tip).toBeVisible()
    const box = tip.getBoundingClientRect()
    await expect(box.left).toBeGreaterThanOrEqual(0)
    await expect(box.right).toBeLessThanOrEqual(widthOf('phone'))
  }}
>
  {#snippet template()}
    <p class="example">
      <Tooltip>
        3250
        {#snippet content()}A long custom format name that wraps on a narrow screen +3000{/snippet}
      </Tooltip>
    </p>
  {/snippet}
</Story>

<style>
  .example {
    padding-top: 96px;
  }
</style>
