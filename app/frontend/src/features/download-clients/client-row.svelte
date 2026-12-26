<script lang="ts">
  import Button from '@/components/ui/actions/button/button.svelte'
  import Monitor from '@/components/ui/data-display/icons/monitor.svelte'
  import Status from '@/components/ui/data-display/status/status.svelte'
  import Tag from '@/components/ui/data-display/tag/tag.svelte'
  import TruncatedText from '@/components/ui/data-display/truncated-text/truncated-text.svelte'
  import IssueDisplay from '@/features/issues/issue-display.svelte'
  import type { DownloadClient } from '@/gen/armadarr/v1/download_clients_pb'
  import type { Issue } from '@/gen/armadarr/v1/issues_pb'
  import { m } from '@/lib/paraglide/messages'

  export interface ClientRowState {
    label: string
    tone: 'check' | 'idle' | 'ok' | 'wait'
  }

  interface Props {
    client: DownloadClient
    issue?: Issue
    onedit: () => void
    ondefault: () => void
    switching: boolean
    state: ClientRowState
  }

  const { client, issue, ondefault, onedit, state, switching }: Props = $props()

  const settings = $derived(client.settings.case === 'qbittorrent' ? client.settings.value : undefined)
  const login = $derived(
    [settings?.username || m.download_clients_no_login(), settings?.hasPassword ? m.download_clients_password_stored() : undefined]
      .filter(Boolean)
      .join(' · ')
  )
</script>

<li class={['row', state.tone]}>
  <span class="icon"><Monitor size="sm" /></span>
  <div class="identity">
    <p class="name">
      <b>{client.name}</b>{#if settings}<Tag>qBittorrent</Tag>{/if}{#if client.isDefault}<Tag>{m.download_clients_default()}</Tag>{/if}
    </p>
    {#if settings}
      <p class="detail">
        <span class="url"><TruncatedText text={settings.url} /></span><span class="login">{login}</span>
      </p>
    {/if}
    {#if client.enabled && !client.isDefault}
      <span class="default-action">
        <Button disabled={switching} onclick={ondefault} size="sm" variant="ghost">{m.download_clients_make_default()}</Button>
      </span>
    {/if}
    {#if issue}<IssueDisplay {issue} here="/settings/download-clients" />{/if}
  </div>
  <span class="state"><Status label={state.label} tone={state.tone} /></span>
  <span class="action">
    <Button aria-label={m.download_clients_edit_named({ name: client.name })} onclick={onedit} size="sm">{m.common_edit()}</Button>
  </span>
</li>

<style>
  .row {
    display: grid;
    grid-template-columns: 32px minmax(0, 1fr) auto auto;
    align-items: center;
    gap: var(--s-3) var(--s-4);
    padding: var(--s-4) var(--s-5);
  }

  .row:not(:first-child) {
    border-top: 1px solid var(--line);
  }

  .ok {
    --c: var(--ok);
    --c-soft: var(--ok-soft);
  }

  .check {
    --c: var(--check);
    --c-soft: var(--check-soft);
  }

  .wait {
    --c: var(--wait);
    --c-soft: var(--wait-soft);
  }

  .idle {
    --c: var(--idle);
    --c-soft: var(--idle-soft);
  }

  .icon {
    display: grid;
    place-items: center;
    width: 32px;
    height: 32px;
    border-radius: 9px;
    background: var(--c-soft);
    color: var(--c);
  }

  .name {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s-2);
  }

  b {
    font: var(--t-subhead);
    font-weight: 600;
  }

  .detail {
    display: flex;
    flex-wrap: wrap;
    column-gap: var(--s-2);
    margin-top: 2px;
    color: var(--text-muted);
  }

  .default-action {
    display: inline-block;
    margin-top: var(--s-2);
  }

  .url {
    min-width: 0;
    max-width: 100%;
    font-family: var(--font-mono);
  }

  .login {
    min-width: 0;
    overflow-wrap: anywhere;
  }

  .login::before {
    content: '· ';
  }

  /* The list is the size container: the status drops under the name when it gets narrow. */
  @container (max-width: 560px) {
    .row {
      grid-template-columns: 32px minmax(0, 1fr) auto;
      align-items: start;
    }

    .state {
      grid-column: 2;
      grid-row: 2;
    }

    .action {
      grid-column: 3;
      grid-row: 1;
    }

    .detail {
      flex-direction: column;
    }

    .login::before {
      content: none;
    }
  }
</style>
