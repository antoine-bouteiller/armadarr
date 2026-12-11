<script lang="ts">
  import SegmentedControl from '@/components/ui/actions/segmented-control/segmented-control.svelte'
  import Monitor from '@/components/ui/data-display/icons/monitor.svelte'
  import Moon from '@/components/ui/data-display/icons/moon.svelte'
  import Sun from '@/components/ui/data-display/icons/sun.svelte'
  import { setTheme, theme } from '@/lib/client/theme.svelte'
  import { m } from '@/lib/paraglide/messages'

  const { iconOnly = true }: { iconOnly?: boolean } = $props()

  const options = $derived([
    { icon: Sun, label: m.shell_theme_light(), value: 'light' },
    { ariaLabel: m.shell_theme_follow_system(), icon: Monitor, label: m.shell_theme_system(), value: 'system' },
    { icon: Moon, label: m.shell_theme_dark(), value: 'dark' },
  ] as const)
</script>

<SegmentedControl aria-label={m.shell_theme()} {iconOnly} {options} bind:value={() => theme.preference, setTheme} />
