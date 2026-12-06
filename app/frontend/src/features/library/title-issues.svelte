<script lang="ts">
  import IssueDisplay from '@/features/issues/issue-display.svelte'
  import type { Issue } from '@/gen/armadarr/v1/issues_pb'

  interface Props {
    /** The title page's path, so an issue does not link back to it. */
    here: string
    issues: readonly Issue[]
  }

  const { here, issues }: Props = $props()
</script>

{#if issues.length > 0}
  <div class="issues">
    {#each issues as issue (issue.id)}
      <IssueDisplay {here} {issue} />
    {/each}
  </div>
{/if}

<style>
  .issues {
    display: grid;
    gap: var(--s-2);
  }
</style>
