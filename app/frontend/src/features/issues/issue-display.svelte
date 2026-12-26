<script lang="ts">
  import { timestampDate } from '@bufbuild/protobuf/wkt'
  import type { Snippet } from 'svelte'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Alert from '@/components/ui/data-display/icons/alert.svelte'
  import ChevronRight from '@/components/ui/data-display/icons/chevron-right.svelte'
  import Tag from '@/components/ui/data-display/tag/tag.svelte'
  import TruncatedText from '@/components/ui/data-display/truncated-text/truncated-text.svelte'
  import ErrorText from '@/components/ui/feedback/error-text/error-text.svelte'
  import type { Issue } from '@/gen/armadarr/v1/issues_pb'
  import { m } from '@/lib/paraglide/messages'

  import { ago } from './age'
  import { isPendingRemoval } from './download-activity'
  import { fixLink } from './fix-link'
  import { issueMessage } from './issue-message'
  import { sourceLabel } from './source-label'

  interface Props {
    /** Controls shown after the links, in a row. */
    actions?: Snippet
    /** A sentence after the message, in a note. */
    detail?: string
    /** Why a row's action failed. */
    error?: string
    /** The path of the screen showing the issue. Links to that screen are left out. */
    here?: string
    issue: Issue
    /** A note sits on the object an issue concerns. A row is one entry in a list of issues. */
    variant?: 'note' | 'row'
  }

  const { actions, detail, error, here, issue, variant = 'note' }: Props = $props()

  const viewIssue = $derived(`/issues#${encodeURIComponent(issue.id)}` as const)
  const fix = $derived.by(() => {
    const link = fixLink(issue)
    return link !== undefined && link.href.split('?')[0] !== here ? link : undefined
  })
  const showView = $derived(here !== '/issues')
  const dismissed = $derived(issue.dismissedAt !== undefined)
</script>

<div class="issue">
  {#if variant === 'row'}
    <div class={['row', { dismissed }]}>
      <span class="dot"><Alert size="sm" /></span>
      <div class="body">
        <p class="message">
          <b class:multiline={issue.source === 'downloads.activity' && isPendingRemoval(issue.reason)}>{issueMessage(issue)}</b>
          {#if dismissed}<Tag>{m.issues_dismissed()}</Tag>{/if}
        </p>
        <p class={['subject', { path: !issue.title }]}><TruncatedText text={issue.title || issue.subject} /></p>
        <p class="meta">{sourceLabel(issue.source)}{issue.firstSeenAt ? ` · ${ago(timestampDate(issue.firstSeenAt))}` : ''}</p>
        {#if error !== undefined}<ErrorText>{error}</ErrorText>{/if}
      </div>
      <div class="controls">
        {#if fix}<Button href={fix.href} size="sm">{fix.label}</Button>{/if}
        {#if showView}<Button href={viewIssue} size="sm">{m.issues_view()}</Button>{/if}
        {@render actions?.()}
      </div>
    </div>
  {:else}
    <div class="note">
      <p>
        {issueMessage(issue)}{#if detail !== undefined}{' '}<span>{detail}</span>{/if}
      </p>
      {#if fix}
        <a class="link" href={fix.href}>{fix.label}<ChevronRight size="sm" /></a>
      {/if}
      {#if showView}
        <a class="link" href={viewIssue}>{m.issues_view()}<ChevronRight size="sm" /></a>
      {/if}
    </div>
  {/if}
</div>

<style>
  .issue {
    container-type: inline-size;
  }

  .note {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--s-2) var(--s-4);
    padding: var(--s-2) var(--s-3);
    border-radius: var(--r-btn);
    background: var(--fail-soft);
  }

  .note p {
    flex: 1 1 280px;
    min-width: 0;
    color: var(--fail);
    font: var(--t-footnote);
    overflow-wrap: anywhere;
  }

  .note span {
    color: var(--text-muted);
  }

  .link {
    display: inline-flex;
    align-items: center;
    gap: var(--s-1);
    color: var(--accent-text);
    font: var(--t-footnote);
    font-weight: 600;
  }

  .link:hover {
    text-decoration: underline;
    text-underline-offset: 3px;
  }

  .row {
    --c: var(--fail);
    --c-soft: var(--fail-soft);
    display: grid;
    grid-template-columns: 32px minmax(0, 1fr) auto;
    align-items: center;
    gap: var(--s-3) var(--s-4);
  }

  .dismissed {
    --c: var(--idle);
    --c-soft: var(--idle-soft);
  }

  .dot {
    display: grid;
    place-items: center;
    width: 32px;
    height: 32px;
    border-radius: 9px;
    background: var(--c-soft);
    color: var(--c);
  }

  .message {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s-2);
  }

  b {
    font: var(--t-subhead);
    font-weight: 600;
    overflow-wrap: anywhere;
  }

  .multiline {
    white-space: pre-line;
  }

  .subject,
  .meta {
    margin-top: 2px;
    font: var(--t-footnote);
    overflow-wrap: anywhere;
  }

  .subject {
    color: var(--text-muted);
  }

  .path {
    font-family: var(--font-mono);
  }

  .meta {
    color: var(--text-muted);
  }

  .body > :global(.error) {
    margin-top: 2px;
  }

  .controls {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: var(--s-2);
  }

  @container (max-width: 520px) {
    .row {
      align-items: start;
      grid-template-columns: 32px minmax(0, 1fr);
    }

    .controls {
      grid-column: 2;
      justify-content: flex-start;
    }
  }
</style>
