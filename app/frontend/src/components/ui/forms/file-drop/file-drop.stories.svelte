<script module lang="ts">
  import StorySection from '@storybook-helpers/story-section.svelte'
  import { defineMeta } from '@storybook/addon-svelte-csf'
  import { expect, userEvent, within } from 'storybook/test'

  import FileDrop from './file-drop.svelte'

  const { Story } = defineMeta({ component: FileDrop, title: 'Forms/File Drop' })
</script>

<Story name="Overview" asChild>
  <StorySection title="Default">
    <div class="box">
      <FileDrop accept=".torrent,application/x-bittorrent" hint="8 MiB at most" maxBytes={8 * 1024 * 1024} />
    </div>
  </StorySection>
</Story>

<Story
  name="Interaction"
  tags={['!dev']}
  args={{ accept: '.torrent', hint: '1 KiB at most', maxBytes: 1024 }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const input = canvasElement.querySelector<HTMLInputElement>('input[type="file"]')!
    await userEvent.upload(input, new File(['x'.repeat(2048)], 'big.torrent'))
    await expect(canvas.getByRole('alert')).toHaveTextContent('big.torrent is 2 KiB, above the 1 KiB limit.')
    await userEvent.upload(input, new File(['ok'], 'small.torrent'))
    await expect(canvas.getByText('small.torrent')).toBeVisible()
    await expect(canvas.queryByRole('alert')).toBeNull()
  }}
>
  {#snippet template(args)}
    <div class="box"><FileDrop {...args} /></div>
  {/snippet}
</Story>

<style>
  .box {
    max-width: 420px;
  }
</style>
