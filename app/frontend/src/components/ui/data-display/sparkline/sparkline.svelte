<script lang="ts">
  import type { HTMLAttributes } from 'svelte/elements'

  type SparklineProps = Required<Pick<HTMLAttributes<HTMLElement>, 'aria-label'>> & {
    height?: 'md' | 'sm'
    /** A fixed time window, even while its first samples are still arriving. */
    capacity?: number
    values: number[]
  }

  const { 'aria-label': ariaLabel, height = 'md', capacity, values }: SparklineProps = $props()

  const WIDTH = 300
  const heights = { md: 64, sm: 40 }
  const box = $derived(heights[height])

  const points = $derived.by(() => {
    const max = Math.max(...values) * 1.15 || 1
    const slots = Math.max(capacity ?? values.length, values.length, 2)
    return values.map((value, index): [number, number] => [((slots - values.length + index) / (slots - 1)) * WIDTH, box - (value / max) * box])
  })
  const line = $derived(points.map(([px, py], index) => `${index ? 'L' : 'M'}${px.toFixed(1)} ${py.toFixed(1)}`).join(' '))
  const current = $derived(points.at(-1))
</script>

<div class={['sparkline', height]}>
  <svg aria-label={ariaLabel} preserveAspectRatio="none" role="img" viewBox="0 0 {WIDTH} {box}">
    {#if points[0]}
      <path class="area" d="{line} L {WIDTH} {box} L {points[0][0]} {box} Z" />
      <path class="line" d={line} />
    {/if}
  </svg>
  {#if current}
    <span class="now" style:top="{(current[1] / box) * 100}%"></span>
  {/if}
</div>

<style>
  .sparkline {
    position: relative;
    height: 64px;
  }

  .sm {
    height: 40px;
  }

  svg {
    display: block;
    width: 100%;
    height: 100%;
    overflow: visible;
  }

  .area {
    fill: var(--accent-soft);
  }

  .line {
    fill: none;
    stroke: var(--accent);
    stroke-width: 1.75;
    stroke-linejoin: round;
    vector-effect: non-scaling-stroke;
  }

  .now {
    position: absolute;
    right: 0;
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--accent);
    transform: translate(50%, -50%);
  }
</style>
