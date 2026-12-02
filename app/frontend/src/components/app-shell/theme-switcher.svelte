<script lang="ts">
  import SegmentedControl from '@/components/ui/actions/segmented-control/segmented-control.svelte'
  import Monitor from '@/components/ui/data-display/icons/monitor.svelte'
  import Moon from '@/components/ui/data-display/icons/moon.svelte'
  import Sun from '@/components/ui/data-display/icons/sun.svelte'
  import { setTheme, theme } from '@/lib/client/theme.svelte'

  const { iconOnly = true }: { iconOnly?: boolean } = $props()

  const options = [
    { icon: Sun, label: 'Light', value: 'light' },
    { ariaLabel: 'Follow the system', icon: Monitor, label: 'System', value: 'system' },
    { icon: Moon, label: 'Dark', value: 'dark' },
  ] as const
</script>

<SegmentedControl aria-label="Theme" {iconOnly} {options} width="full" bind:value={() => theme.preference, setTheme} />
