<script module lang="ts">
  import StorySection from '@storybook-helpers/story-section.svelte'
  import { defineMeta } from '@storybook/addon-svelte-csf'
  import { expect, within } from 'storybook/test'

  import Alert from '@/components/ui/data-display/icons/alert.svelte'
  import Check from '@/components/ui/data-display/icons/check.svelte'
  import Clock from '@/components/ui/data-display/icons/clock.svelte'
  import Download from '@/components/ui/data-display/icons/download.svelte'

  import PosterCard from './poster-card.svelte'

  const image =
    "data:image/svg+xml;utf8,<svg xmlns='http://www.w3.org/2000/svg' width='200' height='300'><rect width='200' height='300' fill='%23274c7a'/></svg>"

  const { Story } = defineMeta({ component: PosterCard, title: 'Data Display/Poster Card' })
</script>

{#snippet have()}<Check />{/snippet}
{#snippet downloading()}<Download />{/snippet}
{#snippet missing()}<Alert />{/snippet}
{#snippet waiting()}<Clock />{/snippet}

<Story name="Overview" asChild>
  <div class="stack">
    <StorySection title="Image and fallback">
      <div class="grid">
        <PosterCard href="#a" meta="2024 · Film" src={image} title="With image" />
        <PosterCard href="#b" meta="2023 · Series" title="Without image" />
        <PosterCard href="#c" meta="2022 · Film" src="/missing.jpg" title="Broken image" />
      </div>
    </StorySection>
    <StorySection title="Badges">
      <div class="grid">
        <PosterCard badge={{ label: 'In library', tone: 'ok' }} href="#a" icon={have} meta="Have" title="Have" />
        <PosterCard badge={{ label: 'Downloading', tone: 'info' }} href="#b" icon={downloading} meta="Downloading" title="Downloading" />
        <PosterCard badge={{ label: 'Missing', tone: 'fail' }} href="#c" icon={missing} meta="Missing" title="Missing" />
        <PosterCard badge={{ label: 'Waiting', tone: 'wait' }} href="#d" icon={waiting} meta="Waiting" title="Waiting" />
      </div>
    </StorySection>
  </div>
</Story>

<Story
  name="Content"
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const link = canvas.getByRole('link', { name: /Mickey 17/ })
    await expect(link).toHaveAttribute('href', '/movies/1')
    await expect(canvas.getByRole('img', { name: 'Missing' })).toBeVisible()
    await expect(canvas.getByText('2025 · Film')).toBeVisible()
    await expect(canvasElement.querySelector('.fallback')).toHaveTextContent('Mickey 17')
  }}
>
  {#snippet template()}
    <div class="grid">
      <PosterCard badge={{ label: 'Missing', tone: 'fail' }} href="/movies/1" icon={missing} meta="2025 · Film" title="Mickey 17" />
    </div>
  {/snippet}
</Story>

<style>
  .stack {
    display: grid;
    gap: 32px;
  }

  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(148px, 148px));
    gap: 24px 16px;
  }
</style>
