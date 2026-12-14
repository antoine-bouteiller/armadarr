<script module lang="ts">
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, within } from 'storybook/test'

  import Add from './add.svelte'
  import Alert from './alert.svelte'
  import ArrowDown from './arrow-down.svelte'
  import Calendar from './calendar.svelte'
  import Captions from './captions.svelte'
  import Check from './check.svelte'
  import ChevronRight from './chevron-right.svelte'
  import Clock from './clock.svelte'
  import Close from './close.svelte'
  import Download from './download.svelte'
  import File from './file.svelte'
  import Film from './film.svelte'
  import History from './history.svelte'
  import Home from './home.svelte'
  import Inbox from './inbox.svelte'
  import Info from './info.svelte'
  import Magnet from './magnet.svelte'
  import Menu from './menu.svelte'
  import Monitor from './monitor.svelte'
  import Moon from './moon.svelte'
  import Pause from './pause.svelte'
  import Play from './play.svelte'
  import Radar from './radar.svelte'
  import Refresh from './refresh.svelte'
  import Search from './search.svelte'
  import Server from './server.svelte'
  import Sliders from './sliders.svelte'
  import Sparkles from './sparkles.svelte'
  import Sun from './sun.svelte'
  import Trash from './trash.svelte'
  import Tv from './tv.svelte'
  import User from './user.svelte'

  const { Story } = defineMeta({ title: 'Data Display/Icons' })

  const icons = [
    ['add', Add],
    ['alert', Alert],
    ['arrow-down', ArrowDown],
    ['calendar', Calendar],
    ['captions', Captions],
    ['check', Check],
    ['chevron-right', ChevronRight],
    ['clock', Clock],
    ['close', Close],
    ['download', Download],
    ['file', File],
    ['film', Film],
    ['history', History],
    ['home', Home],
    ['inbox', Inbox],
    ['info', Info],
    ['magnet', Magnet],
    ['menu', Menu],
    ['monitor', Monitor],
    ['moon', Moon],
    ['pause', Pause],
    ['play', Play],
    ['radar', Radar],
    ['refresh', Refresh],
    ['search', Search],
    ['server', Server],
    ['sliders', Sliders],
    ['sparkles', Sparkles],
    ['sun', Sun],
    ['trash', Trash],
    ['tv', Tv],
    ['user', User],
  ] as const
</script>

<Story name="Gallery" asChild>
  <div class="gallery">
    {#each icons as [name, Icon] (name)}
      <div class="cell">
        <Icon size="lg" />
        <span>{name}</span>
      </div>
    {/each}
  </div>
</Story>

<Story name="Sizes" asChild>
  <div class="sizes">
    {#each ['xs', 'sm', 'md', 'lg', 'xl'] as const as size (size)}
      <Search {size} />
    {/each}
  </div>
</Story>

<Story
  name="Accessibility"
  asChild
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(canvas.getByRole('img', { name: 'Search' })).toBeInTheDocument()
    await expect(canvas.getAllByRole('img')).toHaveLength(1)
    await expect(canvasElement.querySelector('[data-testid=decorative] svg')).toHaveAttribute('aria-hidden', 'true')
  }}
>
  <span data-testid="decorative"><Search /></span>
  <Search aria-label="Search" />
</Story>

<style>
  .gallery {
    display: grid;
    grid-template-columns: repeat(6, 1fr);
    gap: 12px;
  }

  .cell {
    display: grid;
    justify-items: center;
    gap: 8px;
    padding: 16px;
    border: 1px solid var(--line);
    border-radius: var(--r-btn);
    font: var(--t-footnote);
    color: var(--text-muted);
  }

  .sizes {
    display: flex;
    align-items: center;
    gap: 16px;
  }

  @media (max-width: 640px) {
    .gallery {
      grid-template-columns: repeat(3, minmax(0, 1fr));
    }
  }
</style>
