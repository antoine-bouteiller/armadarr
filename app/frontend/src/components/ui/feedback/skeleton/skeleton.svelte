<script lang="ts">
  interface SkeletonProps {
    width?: `${number}px` | `${number}%`
  }

  const { width = '100%' }: SkeletonProps = $props()
</script>

<span aria-hidden="true" class="skeleton" style:width></span>

<style>
  .skeleton {
    display: block;
    max-width: 100%;
    height: 10px;
    border-radius: 5px;
    background: linear-gradient(100deg, var(--surface-2) 30%, var(--surface-3) 50%, var(--surface-2) 70%) 0 0 / 300% 100%;
    animation: sweep 1.4s linear infinite;
  }

  @keyframes sweep {
    to {
      background-position: -150% 0;
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .skeleton {
      animation: none;
    }
  }
</style>
