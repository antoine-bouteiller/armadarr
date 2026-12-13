<script module lang="ts">
  import StorySection from '@storybook-helpers/story-section.svelte'
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, within } from 'storybook/test'

  import Fact from './fact.svelte'
  import Facts from './facts.svelte'

  const { Story } = defineMeta({ component: Facts, title: 'Data Display/Facts' })
</script>

<Story name="Overview" asChild>
  <div class="stack">
    <StorySection title="Three columns">
      <Facts>
        <Fact href="/movies" label="Movies">1,204</Fact>
        <Fact href="/series" label="Series">86</Fact>
        <Fact label="Episodes">5,312</Fact>
      </Facts>
    </StorySection>
    <StorySection title="Four columns">
      <Facts columns={4}>
        <Fact label="Minimum">0</Fact>
        <Fact label="Cutoff">1,500</Fact>
        <Fact label="Step">100</Fact>
        <Fact label="Upgrades">On</Fact>
      </Facts>
    </StorySection>
  </div>
</Story>

<Story
  name="Interaction"
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(canvas.getByText('Last scan').tagName).toBe('DT')
    await expect(canvas.getByText('2 hours ago').tagName).toBe('DD')
    await expect(canvas.getByRole('link', { name: 'Movies' })).toHaveAttribute('href', '/movies')
  }}
>
  {#snippet template()}
    <Facts>
      <Fact label="Last scan">2 hours ago</Fact>
    </Facts>
    <Facts>
      <Fact href="/movies" label="Movies">1,204</Fact>
    </Facts>
  {/snippet}
</Story>

<style>
  .stack {
    display: grid;
    gap: 32px;
  }
</style>
