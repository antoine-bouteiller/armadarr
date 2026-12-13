<script lang="ts">
  import Button from '@/components/ui/actions/button/button.svelte'
  import Banner from '@/components/ui/feedback/banner/banner.svelte'
  import { m } from '@/lib/paraglide/messages'

  interface LoadFailureProps {
    detail: string
    disabled?: boolean
    onretry: () => void
    title: string
  }

  const { detail, disabled = false, onretry, title }: LoadFailureProps = $props()
</script>

<div class="failure">
  <Banner>
    <p><b>{title}</b></p>
    <p>{detail}</p>
  </Banner>
  <span class="retry"><Button {disabled} onclick={onretry}>{m.common_try_again()}</Button></span>
</div>

<style>
  .failure {
    display: grid;
    gap: var(--s-3);
  }

  .retry {
    justify-self: start;
  }
</style>
