<script lang="ts">
  import Panel from '@/components/ui/layout/panel/panel.svelte'
  import type { TitleView } from '@/gen/armadarr/v1/requests_pb'
  import { m } from '@/lib/paraglide/messages'

  import { detailRows } from './details'

  interface Props {
    /** The library folder, for a title in the library. */
    folder?: string
    title: TitleView
  }

  const { folder, title }: Props = $props()

  const rows = $derived(detailRows(title, folder))
</script>

<Panel title={m.title_details()}>
  <dl class="kv">
    {#each rows as row (row.label)}
      <dt>{row.label}</dt>
      <dd class={{ mono: row.mono }}>
        {#if row.links !== undefined}
          {#each row.links as link, index (link.label)}
            {#if index > 0}<span aria-hidden="true" class="faint">·</span>{/if}<a href={link.href} rel="noreferrer" target="_blank">{link.label}</a>
          {/each}
        {:else}
          {row.value}
        {/if}
      </dd>
    {/each}
  </dl>
</Panel>

<style>
  .kv {
    display: grid;
    grid-template-columns: max-content minmax(0, 1fr);
    gap: var(--s-2) var(--s-5);
    padding: var(--s-4) var(--s-5);
  }

  dt {
    padding-top: 2px;
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  dd {
    font: var(--t-subhead);
    overflow-wrap: anywhere;
  }

  .mono {
    font: var(--t-footnote);
    font-family: var(--font-mono);
  }

  .faint {
    margin-inline: var(--s-2);
    color: var(--text-faint);
  }

  a {
    color: var(--accent-text);
    font-weight: 600;
  }

  a:hover {
    text-decoration: underline;
    text-underline-offset: 3px;
  }
</style>
